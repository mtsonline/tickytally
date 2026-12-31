package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/secret"
)

// Groups from a claim of the ID token (or userinfo), logging out at the
// provider (RP-Initiated Logout 1.0) and logging out by the provider
// (Back-Channel Logout 1.0).

// maxClaimGroups limits how many groups one login may bring along.
const maxClaimGroups = 200

// groupNames splits a list of group names (comma or line separated), trims
// them and drops empty ones and duplicates (case-insensitive).
func groupNames(v string) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		f = strings.TrimSpace(f)
		if f != "" && !seen[strings.ToLower(f)] {
			seen[strings.ToLower(f)] = true
			out = append(out, f)
		}
	}
	return out
}

// claimGroups reads the groups claim: a list of strings or one string.
// Names that are empty, too long or contain control characters are left out.
func claimGroups(v any) []string {
	var raw []string
	switch x := v.(type) {
	case string:
		raw = []string{x}
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok {
				raw = append(raw, s)
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, g := range raw {
		g = strings.TrimSpace(g)
		bad := g == "" || utf8.RuneCountInString(g) > 200 || strings.ContainsFunc(g, unicode.IsControl)
		if bad || seen[strings.ToLower(g)] {
			continue
		}
		seen[strings.ToLower(g)] = true
		out = append(out, g)
		if len(out) == maxClaimGroups {
			break
		}
	}
	return out
}

// oidcGroups makes the person a member of exactly the groups the provider
// names (only the allowed ones, if a list is set). Missing groups are
// created; a name that an ordinary group already has is skipped, so a
// provider can never take over a group made in Tickytally. The last
// administrator keeps the group that makes them one.
func (s *Service) oidcGroups(ctx context.Context, tx pgx.Tx, uid int64, claim any, allowed string) error {
	allow := map[string]bool{}
	for _, a := range groupNames(allowed) {
		allow[strings.ToLower(a)] = true
	}
	gids := []int64{} // not nil: with NULL the DELETE below would keep every group
	for _, name := range claimGroups(claim) {
		if len(allow) > 0 && !allow[strings.ToLower(name)] {
			continue
		}
		var gid int64
		err := tx.QueryRow(ctx, `SELECT id FROM groups WHERE external_source='oidc' AND lower(external_id)=lower($1) ORDER BY id LIMIT 1`, name).Scan(&gid)
		if errors.Is(err, pgx.ErrNoRows) {
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM groups WHERE lower(name)=lower($1))`, name).Scan(&taken); err != nil {
				return err
			}
			if taken {
				slog.Info("OIDC group skipped: a group with this name exists", "group", name)
				continue
			}
			if err := tx.QueryRow(ctx, `INSERT INTO groups (name, external_source, external_id) VALUES ($1,'oidc',$1) RETURNING id`, name).Scan(&gid); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, 0, "group.save", "group", gid, nil, map[string]any{"name": name, "via": "oidc"}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		gids = append(gids, gid)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO user_groups (user_id, group_id) SELECT $1, g FROM unnest($2::bigint[]) g ON CONFLICT DO NOTHING`, uid, gids); err != nil {
		return err
	}
	// the others go, first those that make nobody an administrator
	const leave = `DELETE FROM user_groups ug USING groups g WHERE ug.user_id=$1 AND g.id=ug.group_id
		AND g.external_source='oidc' AND NOT (g.id = ANY($2))`
	if _, err := tx.Exec(ctx, leave+` AND g.id NOT IN (`+adminGroups+`)`, uid, gids); err != nil {
		return err
	}
	var more bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_groups ug JOIN groups g ON g.id=ug.group_id WHERE ug.user_id=$1
		AND g.external_source='oidc' AND NOT (g.id = ANY($2)))`, uid, gids).Scan(&more); err != nil || !more {
		return err
	}
	if err := LockAdmins(ctx, tx); err != nil {
		return err
	}
	had := hasAdmin(ctx, tx)
	try, err := tx.Begin(ctx) // savepoint
	if err != nil {
		return err
	}
	if _, err := try.Exec(ctx, leave, uid, gids); err != nil {
		return err
	}
	if !had || hasAdmin(ctx, try) {
		return try.Commit(ctx)
	}
	// nobody would be left: the last administrator keeps the group until there is another one
	if err := try.Rollback(ctx); err != nil {
		return err
	}
	slog.Warn("OIDC groups: the last administrator keeps the administration", "user", uid)
	return LogAdminKept(ctx, tx, uid, "oidc")
}

// LogoutRedirect returns where to send the browser after the session ends:
// the end_session_endpoint of the provider, if the session came from an
// OIDC login, single logout is on and the provider offers it; else "".
// Problems with the provider only go to the log: the local logout counts.
func (s *Service) LogoutRedirect(ctx context.Context, token string) string {
	var issuer, hint *string
	if err := s.Pool.QueryRow(ctx, `SELECT oidc_issuer, oidc_id_token FROM sessions WHERE token_hash=$1`, Hash(token)).Scan(&issuer, &hint); err != nil || issuer == nil {
		return ""
	}
	l, err := s.loginSettings(ctx, s.Pool)
	if err != nil || !l.OIDCSingleLogout {
		return ""
	}
	prov, cfg, err := s.oidcConfig(ctx, l)
	if err != nil {
		return ""
	}
	var md struct {
		EndSession string `json:"end_session_endpoint"`
		Issuer     string `json:"issuer"`
	}
	if err := prov.Claims(&md); err != nil || md.EndSession == "" || md.Issuer != *issuer {
		return "" // no single logout at this provider, or the session is from another one
	}
	u, err := url.Parse(md.EndSession)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(u.Hostname()))) {
		slog.Warn("OIDC end_session_endpoint refused", "url", md.EndSession)
		return ""
	}
	q := u.Query()
	q.Set("client_id", cfg.ClientID)
	if hint != nil && *hint != "" {
		if idToken, err := secret.OIDCIDToken.Open(*hint); err != nil {
			slog.Warn("OIDC ID token of the session unreadable", "err", err)
		} else {
			q.Set("id_token_hint", idToken)
		}
	}
	q.Set("post_logout_redirect_uri", s.logoutReturnURL())
	u.RawQuery = q.Encode()
	return u.String()
}

// backchannelEvent is the event of a back-channel logout token.
const backchannelEvent = "http://schemas.openid.net/event/backchannel-logout"

// OIDCBackchannel ends the sessions a logout token of the provider names.
// The token must be signed by the provider for this client (signature,
// issuer, audience, expiry), carry the logout event, sub or sid, a fresh
// iat and an unused jti, and no nonce. It returns how many sessions ended.
func (s *Service) OIDCBackchannel(ctx context.Context, raw string) (int64, error) {
	if raw == "" {
		return 0, apperr.BadRequest("err.bad_request")
	}
	l, err := s.loginSettings(ctx, s.Pool)
	if err != nil {
		return 0, err
	}
	prov, cfg, err := s.oidcConfig(ctx, l)
	if err != nil {
		return 0, err
	}
	tctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, s.httpClient()), 20*time.Second)
	defer cancel()
	tok, err := prov.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(tctx, raw)
	if err != nil {
		return 0, logoutRefused("verify", err)
	}
	var c struct {
		Sid    string         `json:"sid"`
		Jti    string         `json:"jti"`
		Iat    int64          `json:"iat"`
		Nonce  *string        `json:"nonce"`
		Events map[string]any `json:"events"`
	}
	if err := tok.Claims(&c); err != nil {
		return 0, logoutRefused("claims", err)
	}
	switch _, event := c.Events[backchannelEvent]; {
	case !event:
		return 0, logoutRefused("no back-channel logout event", nil)
	case c.Nonce != nil:
		return 0, logoutRefused("nonce not allowed", nil)
	case tok.Subject == "" && c.Sid == "":
		return 0, logoutRefused("neither sub nor sid", nil)
	case c.Jti == "":
		return 0, logoutRefused("jti missing", nil)
	}
	if iat := time.Unix(c.Iat, 0); c.Iat == 0 || time.Since(iat) > 10*time.Minute || time.Until(iat) > 2*time.Minute {
		return 0, logoutRefused("iat missing or not recent", nil)
	}
	tag, err := s.Pool.Exec(ctx, `INSERT INTO oidc_logout_tokens (key, expires_at) VALUES ($1, now() + interval '15 minutes') ON CONFLICT DO NOTHING`,
		tok.Issuer+"|"+c.Jti)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, logoutRefused("jti already used", nil)
	}
	// sid: that session at the provider; sub alone: all sessions of the person from this provider
	tag, err = s.Pool.Exec(ctx, `DELETE FROM sessions WHERE oidc_issuer=$1 AND ($2 = '' OR oidc_sid=$2) AND ($3 = '' OR oidc_subject=$3)`,
		tok.Issuer, c.Sid, tok.Subject)
	if err != nil {
		return 0, err
	}
	slog.Info("OIDC back-channel logout", "sessions", tag.RowsAffected())
	return tag.RowsAffected(), nil
}

func logoutRefused(why string, err error) error {
	slog.Warn("OIDC logout token refused", "reason", why, "err", err)
	return apperr.BadRequest("err.oidc_logout_token")
}
