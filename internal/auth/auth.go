// Package auth: login by e-mail link and passkey, sessions, API keys and
// permission checks. There are no passwords.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/db"
	imail "github.com/mtsonline/tickytally/internal/mail"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/plugin"
	"github.com/mtsonline/tickytally/internal/push"
)

const (
	LinkTTL      = 15 * time.Minute
	WelcomeTTL   = 7 * 24 * time.Hour
	linksPerHour = 5
)

// Principal is the person behind a request.
type Principal struct {
	UserID int64  `json:"id"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	// Username: optional, set by an admin, the directory or an external login ('' = none)
	Username string `json:"username"`
	Kind     string `json:"kind"` // user | guest
	Lang     string `json:"lang"`
	// TimeZone: IANA name; '' = automatic (device in the app, default zone in mails)
	TimeZone string  `json:"time_zone"`
	Groups   []int64 `json:"groups"`
	// Suggest: the person may be suggested to others while they type an address.
	Suggest bool `json:"suggest"`
	// How notifications come: by mail, to devices (push), or both.
	NotifyMail bool `json:"notify_mail"`
	NotifyPush bool `json:"notify_push"`
	PushAsked  bool `json:"push_asked"` // the one offer to allow notifications was shown
	perms      map[string]bool
	admin      bool
	key        *keyLimits // set when an API key acts
}

// Guest reports an account that was created only to sign up on a list.
func (p *Principal) Guest() bool { return p != nil && p.Kind == "guest" }

// Admin reports the permission core.admin.
func (p *Principal) Admin() bool { return p != nil && p.admin }

// Has checks a permission. Keys that no manifest declares are refused.
func (p *Principal) Has(key string) bool {
	def, ok := plugin.PermissionDef(key)
	if !ok {
		slog.Error("undeclared permission checked", "key", key)
		return false
	}
	if p == nil || p.Guest() {
		return false
	}
	if def.List() {
		slog.Error("list permission checked globally", "key", key)
		return false
	}
	return p.admin || p.perms[key]
}

// Perms lists the permissions the person has (for the frontend).
func (p *Principal) Perms() []string {
	out := []string{}
	for _, d := range plugin.Permissions() {
		if !d.List() && p.Has(d.Key) {
			out = append(out, d.Key)
		}
	}
	return out
}

type Service struct {
	Pool         *pgxpool.Pool
	Sender       *imail.Sender
	BaseURL      *url.URL
	Registration bool
	WA           *webauthn.WebAuthn
	// OIDCSecret (TT_OIDC_CLIENT_SECRET) wins over the secret stored in the settings.
	// It is only sent to OIDCIssuer (TT_OIDC_ISSUER); without it the login is off.
	OIDCSecret string
	OIDCIssuer string
	// HTTPClient for the calls to the OIDC provider (nil: default with time limit).
	HTTPClient *http.Client
	oidcCache  oidcCache
}

func New(pool *pgxpool.Pool, sender *imail.Sender, base *url.URL, registration bool) (*Service, error) {
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          base.Hostname(),
		RPDisplayName: "Tickytally",
		RPOrigins:     []string{base.Scheme + "://" + base.Host},
	})
	if err != nil {
		return nil, err
	}
	return &Service{Pool: pool, Sender: sender, BaseURL: base, Registration: registration, WA: wa}, nil
}

// NewToken returns a random token and its SHA-256 (only the hash is stored).
func NewToken(prefix string) (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	t := prefix + base64.RawURLEncoding.EncodeToString(b)
	return t, Hash(t)
}

func Hash(t string) []byte {
	h := sha256.Sum256([]byte(t))
	return h[:]
}

// NormEmail checks and lower-cases an address.
func NormEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 {
		return "", apperr.BadRequest("err.email")
	}
	return s, nil
}

// SafeNext keeps only local paths as return target.
func SafeNext(n string) string {
	if n == "" || !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") || strings.ContainsAny(n, "\\\r\n") {
		return "/"
	}
	return n
}

// RequestLink sends a login link if the address may log in. The answer is
// always the same, so nobody learns which addresses have an account.
// guestOK: the request comes from a list that allows sign-up without account.
// inviteList: the request comes through the invitation link of this list
// (0: none); redeeming the link records the invitation.
func (s *Service) RequestLink(ctx context.Context, email, next, lang string, guestOK bool, inviteList int64) error {
	email, err := NormEmail(email)
	if err != nil {
		return err
	}
	next = SafeNext(next)
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM login_links WHERE email=$1 AND created_at > now() - interval '1 hour'`, email).Scan(&n); err != nil {
			return err
		}
		if n >= linksPerHour {
			return nil // silently: same answer as always
		}
		var disabled *time.Time
		var userLang, userTZ string
		err := tx.QueryRow(ctx, `SELECT disabled_at, lang, time_zone FROM users WHERE email=$1`, email).Scan(&disabled, &userLang, &userTZ)
		exists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if exists {
			lang = userLang
		}
		if (exists && disabled != nil) || (!exists && !s.Registration && !guestOK) {
			return nil
		}
		token, hash := NewToken("")
		var inv *int64
		if inviteList > 0 {
			inv = &inviteList
		}
		expires := time.Now().Add(LinkTTL)
		if _, err := tx.Exec(ctx, `INSERT INTO login_links (token_hash, email, guest, next, expires_at, invite_list) VALUES ($1,$2,$3,$4,$5,$6)`,
			hash, email, !exists && !s.Registration, next, expires, inv); err != nil {
			return err
		}
		link := s.BaseURL.String() + "/#/login/" + token
		subj, body, err := mailtpl.Render(ctx, tx, "login", lang, email, map[string]string{"link": link, "expires": mailtpl.FmtTime(expires, lang, userTZ)})
		if err != nil {
			return err
		}
		return imail.Enqueue(ctx, tx, email, subj, body)
	})
}

// sendWelcome mails a new account its first login link: valid for
// WelcomeTTL and once. A link sent before is no longer valid.
func (s *Service) sendWelcome(ctx context.Context, tx pgx.Tx, uid int64) error {
	var email, lang, tz string
	var confirmed, disabled *time.Time
	err := tx.QueryRow(ctx, `SELECT email, lang, time_zone, confirmed_at, disabled_at FROM users WHERE id=$1 AND kind='user'`, uid).Scan(&email, &lang, &tz, &confirmed, &disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("err.not_found")
	}
	if err != nil {
		return err
	}
	if confirmed != nil || disabled != nil {
		return apperr.Conflict("err.welcome_not_needed")
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM login_links WHERE email=$1 AND created_at > now() - interval '1 hour'`, email).Scan(&n); err != nil {
		return err
	}
	if n >= linksPerHour {
		return apperr.RateLimited("err.welcome_wait")
	}
	if _, err := tx.Exec(ctx, `UPDATE login_links SET expires_at = least(expires_at, now()) WHERE email=$1 AND welcome AND used_at IS NULL`, email); err != nil {
		return err
	}
	token, hash := NewToken("")
	expires := time.Now().Add(WelcomeTTL)
	if _, err := tx.Exec(ctx, `INSERT INTO login_links (token_hash, email, next, expires_at, welcome) VALUES ($1,$2,'/',$3,true)`, hash, email, expires); err != nil {
		return err
	}
	link := s.BaseURL.String() + "/#/login/" + token
	subj, body, err := mailtpl.Render(ctx, tx, "welcome", lang, email, map[string]string{"link": link, "expires": mailtpl.FmtTime(expires, lang, tz)})
	if err != nil {
		return err
	}
	return imail.Enqueue(ctx, tx, email, subj, body)
}

// SendWelcome sends the welcome mail again (admin), for accounts that
// have not logged in yet.
func (s *Service) SendWelcome(ctx context.Context, p *Principal, uid int64) error {
	if err := needAdmin(p); err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := s.sendWelcome(ctx, tx, uid); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "user.welcome", "user", uid, nil, nil)
	})
}

// ConsumeLink redeems a login link (POST from the page, never on GET, so
// mail scanners that open links do not use it up) and starts a session.
func (s *Service) ConsumeLink(ctx context.Context, token string) (session string, next string, err error) {
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var email string
		var guest bool
		var inviteList *int64
		e := tx.QueryRow(ctx, `UPDATE login_links SET used_at = now() WHERE token_hash=$1 AND used_at IS NULL AND expires_at > now()
			RETURNING email, guest, next, invite_list`, Hash(token)).Scan(&email, &guest, &next, &inviteList)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperr.BadRequest("err.link_invalid")
		}
		if e != nil {
			return e
		}
		var uid int64
		var disabled *time.Time
		e = tx.QueryRow(ctx, `SELECT id, disabled_at FROM users WHERE email=$1`, email).Scan(&uid, &disabled)
		switch {
		case errors.Is(e, pgx.ErrNoRows):
			kind := "user"
			if guest {
				kind = "guest"
			}
			if e = tx.QueryRow(ctx, `INSERT INTO users (email, kind) VALUES ($1,$2) RETURNING id`, email, kind).Scan(&uid); e != nil {
				return e
			}
			if e = audit.Log(ctx, tx, uid, "user.create", "user", uid, nil, map[string]any{"email": email, "kind": kind, "via": "login_link"}); e != nil {
				return e
			}
		case e != nil:
			return e
		case disabled != nil:
			return apperr.Forbidden("err.disabled")
		}
		if inviteList != nil { // came through an invitation link that is still valid
			tag, e := tx.Exec(ctx, `INSERT INTO list_invitees (list_id, user_id) SELECT id, $2 FROM lists
				WHERE id=$1 AND invite_token IS NOT NULL AND deleted_at IS NULL ON CONFLICT DO NOTHING`, *inviteList, uid)
			if e != nil {
				return e
			}
			if tag.RowsAffected() > 0 {
				if e = audit.Log(ctx, tx, uid, "list.join", "list", *inviteList, nil, nil); e != nil {
					return e
				}
			}
		}
		session, e = s.newSession(ctx, tx, uid, false)
		return e
	})
	return session, next, err
}

// newSession starts a session. How long it lasts is set by admins, per way
// of login (passkey or mail link); 0 days = until logout.
func (s *Service) newSession(ctx context.Context, q db.Querier, uid int64, passkey bool) (string, error) {
	col := "session_link_days"
	if passkey {
		col = "session_passkey_days"
	}
	var days int
	if err := q.QueryRow(ctx, `SELECT `+col+` FROM retention`).Scan(&days); err != nil {
		return "", err
	}
	exp := time.Now().Add(unlimitedSession)
	if days > 0 {
		exp = time.Now().Add(time.Duration(days) * 24 * time.Hour)
	}
	if _, err := q.Exec(ctx, `UPDATE users SET confirmed_at = coalesce(confirmed_at, now()) WHERE id=$1`, uid); err != nil {
		return "", err
	}
	t, h := NewToken("")
	_, err := q.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1,$2,$3)`, h, uid, exp)
	return t, err
}

// unlimitedSession stands for "until logout".
const unlimitedSession = 100 * 365 * 24 * time.Hour

// SessionExpiry returns when a session ends.
func (s *Service) SessionExpiry(ctx context.Context, token string) (time.Time, error) {
	var t time.Time
	err := s.Pool.QueryRow(ctx, `SELECT expires_at FROM sessions WHERE token_hash=$1`, Hash(token)).Scan(&t)
	return t, err
}

// LogoutAll ends every session of the person (API keys stay).
func (s *Service) LogoutAll(ctx context.Context, p *Principal) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, p.UserID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "user.logout_all", "user", p.UserID, nil, nil)
	})
}

// SessionDays are the session lengths in days (0 = until logout).
type SessionDays struct {
	Passkey int `json:"passkey_days"`
	Link    int `json:"link_days"`
}

// GetSessionDays returns the session lengths (admin).
func (s *Service) GetSessionDays(ctx context.Context, p *Principal) (SessionDays, error) {
	var d SessionDays
	if err := needAdmin(p); err != nil {
		return d, err
	}
	err := s.Pool.QueryRow(ctx, `SELECT session_passkey_days, session_link_days FROM retention`).Scan(&d.Passkey, &d.Link)
	return d, err
}

// SaveSessionDays changes the session lengths for new logins (admin).
func (s *Service) SaveSessionDays(ctx context.Context, p *Principal, d SessionDays) error {
	if err := needAdmin(p); err != nil {
		return err
	}
	if d.Passkey < 0 || d.Passkey > 3650 || d.Link < 0 || d.Link > 3650 {
		return apperr.BadRequest("err.session_days")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var before SessionDays
		if err := tx.QueryRow(ctx, `SELECT session_passkey_days, session_link_days FROM retention FOR UPDATE`).Scan(&before.Passkey, &before.Link); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE retention SET session_passkey_days=$1, session_link_days=$2`, d.Passkey, d.Link); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "session_days.save", "retention", 0, before, d)
	})
}

// PushUrgency is the default urgency of notifications for all devices (admin).
type PushUrgency struct {
	Urgency string `json:"urgency"` // "high" or "normal"
}

// GetPushUrgency returns the default urgency of notifications (admin).
func (s *Service) GetPushUrgency(ctx context.Context, p *Principal) (PushUrgency, error) {
	var d PushUrgency
	if err := needAdmin(p); err != nil {
		return d, err
	}
	err := s.Pool.QueryRow(ctx, `SELECT push_urgency FROM retention`).Scan(&d.Urgency)
	return d, err
}

// SavePushUrgency changes the default urgency of notifications (admin).
func (s *Service) SavePushUrgency(ctx context.Context, p *Principal, d PushUrgency) error {
	if err := needAdmin(p); err != nil {
		return err
	}
	if !push.ValidUrgency(d.Urgency) {
		return apperr.BadRequest("err.push_urgency")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var before PushUrgency
		if err := tx.QueryRow(ctx, `SELECT push_urgency FROM retention FOR UPDATE`).Scan(&before.Urgency); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE retention SET push_urgency=$1`, d.Urgency); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "push_urgency.save", "retention", 0, before, d)
	})
}

// Logout ends a session.
func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash=$1`, Hash(token))
	return err
}

// FromSession resolves a session cookie.
func (s *Service) FromSession(ctx context.Context, token string) (*Principal, error) {
	var uid int64
	err := s.Pool.QueryRow(ctx, `SELECT user_id FROM sessions WHERE token_hash=$1 AND expires_at > now()`, Hash(token)).Scan(&uid)
	if err != nil {
		return nil, err
	}
	return s.Load(ctx, uid)
}

// FromAPIKey resolves a bearer token.
func (s *Service) FromAPIKey(ctx context.Context, token string) (*Principal, error) {
	var uid int64
	var k keyLimits
	err := s.Pool.QueryRow(ctx, `UPDATE api_keys SET last_used = now() WHERE token_hash=$1 AND (expires_at IS NULL OR expires_at > now())
		RETURNING user_id, expires_at IS NOT NULL, read_only`, Hash(token)).Scan(&uid, &k.expires, &k.readOnly)
	if errors.Is(err, pgx.ErrNoRows) {
		var expired bool
		if err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM api_keys WHERE token_hash=$1)`, Hash(token)).Scan(&expired); err != nil {
			return nil, err
		}
		if expired {
			return nil, apperr.Unauthorized("err.api_key_expired")
		}
		return nil, apperr.Unauthorized("err.api_key")
	}
	if err != nil {
		return nil, err
	}
	p, err := s.Load(ctx, uid)
	if err != nil {
		return nil, apperr.Unauthorized("err.api_key")
	}
	p.key = &k
	return p, nil
}

// keyLimits are the limits of the API key that acts for a person.
type keyLimits struct{ expires, readOnly bool }

// ReadOnly says that the caller uses an API key that may only read.
func (p *Principal) ReadOnly() bool { return p.key != nil && p.key.readOnly }

// Expiring says that the caller uses an API key with an end. It must not
// create access that lasts longer (keys, passkeys, calendar link, devices).
func (p *Principal) Expiring() bool { return p.key != nil && p.key.expires }

// Load reads a person with groups and permissions; disabled accounts fail.
func (s *Service) Load(ctx context.Context, uid int64) (*Principal, error) {
	p := &Principal{UserID: uid, perms: map[string]bool{}, Groups: []int64{}}
	var disabled *time.Time
	if err := s.Pool.QueryRow(ctx, `SELECT email, name, coalesce(username, ''), kind, lang, time_zone, suggest, notify_mail, notify_push, push_asked, disabled_at FROM users WHERE id=$1`, uid).
		Scan(&p.Email, &p.Name, &p.Username, &p.Kind, &p.Lang, &p.TimeZone, &p.Suggest, &p.NotifyMail, &p.NotifyPush, &p.PushAsked, &disabled); err != nil {
		return nil, err
	}
	if disabled != nil {
		return nil, errors.New("disabled")
	}
	rows, err := s.Pool.Query(ctx, `SELECT group_id FROM user_groups WHERE user_id=$1 ORDER BY group_id`, uid)
	if err != nil {
		return nil, err
	}
	if p.Groups, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
		return nil, err
	}
	if p.Kind == "guest" {
		return p, nil // guests never have permissions
	}
	rows, err = s.Pool.Query(ctx, `SELECT DISTINCT unnest(r.perms) FROM roles r WHERE r.scope='global' AND (r.builtin='everyone' OR EXISTS (
		SELECT 1 FROM role_members m WHERE m.role_id=r.id AND m.list_id IS NULL AND (m.user_id=$1 OR m.group_id = ANY($2))))`, uid, p.Groups)
	if err != nil {
		return nil, err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		p.perms[k] = true
	}
	p.admin = p.perms["core.admin"]
	return p, nil
}

// KeyInput describes a new API key. Without ExpiresAt it has no end.
type KeyInput struct {
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expires_at"`
	ReadOnly  bool       `json:"read_only"`
}

// NewAPIKey creates a key for scripts and other tools; the token is shown once.
func (s *Service) NewAPIKey(ctx context.Context, p *Principal, in KeyInput) (int64, string, error) {
	if p.Guest() {
		return 0, "", apperr.Forbidden("err.forbidden")
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return 0, "", apperr.BadRequest("err.name")
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		return 0, "", apperr.BadRequest("err.api_key_past")
	}
	t, h := NewToken("tt_")
	var id int64
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO api_keys (user_id, name, token_hash, expires_at, read_only) VALUES ($1,$2,$3,$4,$5) RETURNING id`, p.UserID, in.Name, h, in.ExpiresAt, in.ReadOnly).Scan(&id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "apikey.create", "api_key", id, nil, in)
	})
	return id, t, err
}

// Cleanup removes expired sessions, links and challenges.
func (s *Service) Cleanup(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now();
		DELETE FROM login_links WHERE expires_at < now() - interval '1 day';
		DELETE FROM webauthn_challenges WHERE expires_at < now();
		DELETE FROM oidc_states WHERE expires_at < now();
		DELETE FROM oidc_logout_tokens WHERE expires_at < now()`)
	return err
}
