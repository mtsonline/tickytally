package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/secret"
	"golang.org/x/oauth2"
)

// Login with OpenID Connect and through a reverse proxy that has already
// authenticated the person (REMOTE_USER), plus the labels of the login
// buttons. Both ways are off until an admin turns them on.

// LoginSettings are the settings of the login page (admin). The client
// secret is never sent back: SecretSet tells whether one is stored, an
// empty ClientSecret on save keeps it, as long as the issuer stays the same.
type LoginSettings struct {
	PasskeyLabelDE   string `json:"passkey_label_de"`
	PasskeyLabelEN   string `json:"passkey_label_en"`
	OIDCEnabled      bool   `json:"oidc_enabled"`
	OIDCLabelDE      string `json:"oidc_label_de"`
	OIDCLabelEN      string `json:"oidc_label_en"`
	OIDCIssuer       string `json:"oidc_issuer"`
	OIDCClientID     string `json:"oidc_client_id"`
	OIDCClientSecret string `json:"oidc_client_secret,omitempty"`
	OIDCSecretSet    bool   `json:"oidc_secret_set"`
	OIDCSecretEnv    bool   `json:"oidc_secret_env"`     // TT_OIDC_CLIENT_SECRET is set and wins
	OIDCIssuerEnv    bool   `json:"oidc_issuer_env"`     // TT_OIDC_ISSUER is set too: the issuer is fixed
	OIDCIssuerLack   bool   `json:"oidc_issuer_missing"` // TT_OIDC_CLIENT_SECRET without TT_OIDC_ISSUER: the login is off
	OIDCScopes       string `json:"oidc_scopes"`
	OIDCClaimEmail   string `json:"oidc_claim_email"`
	OIDCClaimName    string `json:"oidc_claim_name"`
	OIDCTrustEmail   bool   `json:"oidc_trust_email"`
	OIDCDomains      string `json:"oidc_domains"`
	OIDCNewAccounts  string `json:"oidc_new_accounts"`
	OIDCRedirectURI  string `json:"oidc_redirect_uri"`    // to register at the provider (read only)
	OIDCClaimGroups  string `json:"oidc_claim_groups"`    // empty: groups are not taken over
	OIDCGroupsAllow  string `json:"oidc_groups_allowed"`  // only these group names (empty: all)
	OIDCSingleLogout bool   `json:"oidc_single_logout"`   // logging out also logs out at the provider
	OIDCLogoutURI    string `json:"oidc_logout_uri"`      // post logout redirect URI to register (read only)
	OIDCBackchannel  string `json:"oidc_backchannel_uri"` // back-channel logout URI to register (read only)
	OIDCMatch        string `json:"oidc_match"`           // email | username: how an account is found the first time
	OIDCClaimUser    string `json:"oidc_claim_username"`  // claim with the user name
	ProxyMatch       string `json:"proxy_match"`          // email | username
	ProxyEmailHeader string `json:"proxy_email_header"`   // header with the address (user names; optional)
	ProxyEnabled     bool   `json:"proxy_enabled"`
	ProxyHeader      string `json:"proxy_header"`
	ProxyNameHeader  string `json:"proxy_name_header"`
	ProxyEmailDomain string `json:"proxy_email_domain"`
	ProxyTrusted     string `json:"proxy_trusted"`
	ProxyNewAccounts string `json:"proxy_new_accounts"`
}

const loginCols = `passkey_label_de, passkey_label_en, oidc_enabled, oidc_label_de, oidc_label_en, oidc_issuer, oidc_client_id,
	oidc_client_secret, oidc_scopes, oidc_claim_email, oidc_claim_name, oidc_trust_email, oidc_domains, oidc_new_accounts,
	proxy_enabled, proxy_header, proxy_name_header, proxy_email_domain, proxy_trusted, proxy_new_accounts,
	oidc_claim_groups, oidc_groups_allowed, oidc_single_logout, oidc_match, oidc_claim_username, proxy_match, proxy_email_header`

func scanLogin(row pgx.Row) (LoginSettings, error) {
	var l LoginSettings
	err := row.Scan(&l.PasskeyLabelDE, &l.PasskeyLabelEN, &l.OIDCEnabled, &l.OIDCLabelDE, &l.OIDCLabelEN, &l.OIDCIssuer, &l.OIDCClientID,
		&l.OIDCClientSecret, &l.OIDCScopes, &l.OIDCClaimEmail, &l.OIDCClaimName, &l.OIDCTrustEmail, &l.OIDCDomains, &l.OIDCNewAccounts,
		&l.ProxyEnabled, &l.ProxyHeader, &l.ProxyNameHeader, &l.ProxyEmailDomain, &l.ProxyTrusted, &l.ProxyNewAccounts,
		&l.OIDCClaimGroups, &l.OIDCGroupsAllow, &l.OIDCSingleLogout, &l.OIDCMatch, &l.OIDCClaimUser, &l.ProxyMatch, &l.ProxyEmailHeader)
	if err == nil {
		l.OIDCClientSecret, err = secret.OIDCClientSecret.Open(l.OIDCClientSecret)
	}
	return l, err
}

// loginSettings returns the settings as they apply. A client secret from
// the environment is only ever used with the issuer from the environment:
// whoever may change the settings cannot have it sent anywhere else.
func (s *Service) loginSettings(ctx context.Context, q db.Querier) (LoginSettings, error) {
	l, err := scanLogin(q.QueryRow(ctx, `SELECT `+loginCols+` FROM login_settings`))
	if err == nil && s.OIDCSecret != "" {
		l.OIDCClientSecret, l.OIDCIssuer = s.OIDCSecret, s.OIDCIssuer
		l.OIDCEnabled = l.OIDCEnabled && s.OIDCIssuer != ""
	}
	return l, err
}

// ValidIssuer: https, plain http only to the own machine (tests).
func ValidIssuer(v string) bool {
	u, err := url.Parse(v)
	return err == nil && u.Host != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http" && isLoopback(u.Hostname()))
}

// OIDCCallbackPath is the redirect URI below TT_BASE_URL.
const OIDCCallbackPath = "/api/v1/auth/oidc/callback"

// OIDCBackchannelPath receives logout tokens from the provider.
const OIDCBackchannelPath = "/api/v1/auth/oidc/backchannel-logout"

func (s *Service) callbackURL() string {
	return strings.TrimRight(s.BaseURL.String(), "/") + OIDCCallbackPath
}

// logoutReturnURL is where the provider sends the browser after logging out.
func (s *Service) logoutReturnURL() string {
	return strings.TrimRight(s.BaseURL.String(), "/") + "/"
}

// GetLoginSettings returns the settings of the login page (admin).
func (s *Service) GetLoginSettings(ctx context.Context, p *Principal) (LoginSettings, error) {
	if err := needAdmin(p); err != nil {
		return LoginSettings{}, err
	}
	l, err := scanLogin(s.Pool.QueryRow(ctx, `SELECT `+loginCols+` FROM login_settings`)) // as saved, also while the login is off
	l.OIDCSecretEnv = s.OIDCSecret != ""
	l.OIDCIssuerEnv, l.OIDCIssuerLack = l.OIDCSecretEnv && s.OIDCIssuer != "", l.OIDCSecretEnv && s.OIDCIssuer == ""
	if l.OIDCIssuerEnv {
		l.OIDCIssuer = s.OIDCIssuer
	}
	l.OIDCSecretSet, l.OIDCClientSecret = l.OIDCClientSecret != "" || l.OIDCSecretEnv, ""
	l.OIDCRedirectURI = s.callbackURL()
	l.OIDCLogoutURI = s.logoutReturnURL()
	l.OIDCBackchannel = strings.TrimRight(s.BaseURL.String(), "/") + OIDCBackchannelPath
	return l, err
}

func validNew(v string) bool { return v == "none" || v == "guest" || v == "user" }

// validLabel: a short text in one line.
func validLabel(v string, max int) bool {
	return utf8.RuneCountInString(v) <= max && !strings.ContainsAny(v, "\r\n\t")
}

// ParseTrusted reads the addresses and networks of the proxy (comma or
// space separated, e.g. "127.0.0.1, 172.17.0.0/16").
func ParseTrusted(v string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if strings.Contains(f, "/") {
			p, err := netip.ParsePrefix(f)
			if err != nil {
				return nil, err
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, err
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

func domains(v string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(strings.ToLower(v), func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		out = append(out, strings.TrimPrefix(f, "@"))
	}
	return out
}

// SaveLoginSettings changes the settings of the login page (admin).
func (s *Service) SaveLoginSettings(ctx context.Context, p *Principal, in LoginSettings) error {
	if err := needAdmin(p); err != nil {
		return err
	}
	for _, v := range []string{in.PasskeyLabelDE, in.PasskeyLabelEN, in.OIDCLabelDE, in.OIDCLabelEN} {
		if !validLabel(v, 60) {
			return apperr.BadRequest("err.login_label")
		}
	}
	in.OIDCIssuer, in.OIDCClientID = strings.TrimSpace(in.OIDCIssuer), strings.TrimSpace(in.OIDCClientID)
	in.OIDCScopes = strings.Join(strings.Fields(in.OIDCScopes), " ")
	if in.OIDCScopes == "" {
		in.OIDCScopes = "openid profile email"
	}
	if in.OIDCClaimEmail = strings.TrimSpace(in.OIDCClaimEmail); in.OIDCClaimEmail == "" {
		in.OIDCClaimEmail = "email"
	}
	if in.OIDCClaimName = strings.TrimSpace(in.OIDCClaimName); in.OIDCClaimName == "" {
		in.OIDCClaimName = "name"
	}
	if in.OIDCClaimUser = strings.TrimSpace(in.OIDCClaimUser); in.OIDCClaimUser == "" {
		in.OIDCClaimUser = "preferred_username"
	}
	validMatch := func(v string) bool { return v == "email" || v == "username" }
	if !validMatch(in.OIDCMatch) || !validMatch(in.ProxyMatch) || !validLabel(in.OIDCClaimUser, 100) {
		return apperr.BadRequest("err.bad_request")
	}
	if !validNew(in.OIDCNewAccounts) || !validNew(in.ProxyNewAccounts) {
		return apperr.BadRequest("err.bad_request")
	}
	if s.OIDCSecret != "" && s.OIDCIssuer != "" {
		in.OIDCIssuer = s.OIDCIssuer // fixed on the server
	}
	if in.OIDCIssuer != "" && !ValidIssuer(in.OIDCIssuer) {
		return apperr.BadRequest("err.oidc_issuer")
	}
	if in.OIDCEnabled && (in.OIDCIssuer == "" || in.OIDCClientID == "" || !strings.Contains(" "+in.OIDCScopes+" ", " openid ")) {
		return apperr.BadRequest("err.oidc_incomplete")
	}
	in.OIDCClaimGroups = strings.TrimSpace(in.OIDCClaimGroups)
	in.OIDCGroupsAllow = strings.Join(groupNames(in.OIDCGroupsAllow), ", ")
	if !validLabel(in.OIDCClaimGroups, 100) || utf8.RuneCountInString(in.OIDCGroupsAllow) > 5000 {
		return apperr.BadRequest("err.bad_request")
	}
	if !validLabel(in.OIDCScopes, 500) || !validLabel(in.OIDCClaimEmail, 100) || !validLabel(in.OIDCClaimName, 100) || len(in.OIDCClientID) > 500 ||
		len(in.OIDCClientSecret) > 2000 || !validLabel(in.OIDCDomains, 1000) || !validLabel(in.ProxyEmailDomain, 200) {
		return apperr.BadRequest("err.bad_request")
	}
	for _, h := range []*string{&in.ProxyHeader, &in.ProxyNameHeader, &in.ProxyEmailHeader} {
		*h = strings.TrimSpace(*h)
		if len(*h) > 100 || strings.ContainsAny(*h, " :\r\n\t") {
			return apperr.BadRequest("err.proxy_header")
		}
	}
	if in.ProxyHeader == "" {
		in.ProxyHeader = "Remote-User"
	}
	in.ProxyEmailDomain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(in.ProxyEmailDomain)), "@")
	nets, err := ParseTrusted(in.ProxyTrusted)
	if err != nil || len(in.ProxyTrusted) > 1000 {
		return apperr.BadRequest("err.proxy_trusted")
	}
	if in.ProxyEnabled && len(nets) == 0 {
		return apperr.BadRequest("err.proxy_trusted")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		before, err := scanLogin(tx.QueryRow(ctx, `SELECT `+loginCols+` FROM login_settings FOR UPDATE`))
		if err != nil {
			return err
		}
		plain := before.OIDCClientSecret
		if in.OIDCClientSecret != "" {
			plain = in.OIDCClientSecret
		} else if plain != "" && in.OIDCIssuer != "" && in.OIDCIssuer != before.OIDCIssuer {
			// the stored secret must not be sent to another provider
			if s.OIDCSecret == "" {
				return apperr.BadRequest("err.oidc_secret_again")
			}
			plain = "" // unused while TT_OIDC_CLIENT_SECRET is set; must not go to the new provider later
		}
		sealed, err := secret.OIDCClientSecret.Seal(plain)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE login_settings SET passkey_label_de=$1, passkey_label_en=$2, oidc_enabled=$3, oidc_label_de=$4,
			oidc_label_en=$5, oidc_issuer=$6, oidc_client_id=$7, oidc_client_secret=$8, oidc_scopes=$9, oidc_claim_email=$10,
			oidc_claim_name=$11, oidc_trust_email=$12, oidc_domains=$13, oidc_new_accounts=$14, proxy_enabled=$15, proxy_header=$16,
			proxy_name_header=$17, proxy_email_domain=$18, proxy_trusted=$19, proxy_new_accounts=$20, oidc_claim_groups=$21,
			oidc_groups_allowed=$22, oidc_single_logout=$23, oidc_match=$24, oidc_claim_username=$25, proxy_match=$26, proxy_email_header=$27`,
			strings.TrimSpace(in.PasskeyLabelDE), strings.TrimSpace(in.PasskeyLabelEN), in.OIDCEnabled, strings.TrimSpace(in.OIDCLabelDE),
			strings.TrimSpace(in.OIDCLabelEN), in.OIDCIssuer, in.OIDCClientID, sealed, in.OIDCScopes, in.OIDCClaimEmail,
			in.OIDCClaimName, in.OIDCTrustEmail, strings.Join(domains(in.OIDCDomains), ", "), in.OIDCNewAccounts, in.ProxyEnabled,
			in.ProxyHeader, in.ProxyNameHeader, in.ProxyEmailDomain, strings.TrimSpace(in.ProxyTrusted), in.ProxyNewAccounts,
			in.OIDCClaimGroups, in.OIDCGroupsAllow, in.OIDCSingleLogout, in.OIDCMatch, in.OIDCClaimUser, in.ProxyMatch, in.ProxyEmailHeader); err != nil {
			return err
		}
		s.oidcCache.reset()
		// the secret never goes into the audit log, only whether there is one
		before.OIDCSecretSet, in.OIDCSecretSet = before.OIDCClientSecret != "", plain != ""
		before.OIDCClientSecret, in.OIDCClientSecret = "", ""
		in.OIDCSecretEnv, in.OIDCIssuerEnv, in.OIDCIssuerLack = false, false, false // read only, not settings
		return audit.Log(ctx, tx, p.UserID, "login_settings.save", "login_settings", 0, before, in)
	})
}

// PublicLogin is what the login page needs (no secrets).
type PublicLogin struct {
	PasskeyLabel map[string]string `json:"passkey_label"`
	OIDC         bool              `json:"oidc"`
	OIDCLabel    map[string]string `json:"oidc_label"`
	Proxy        bool              `json:"proxy"`
}

// Public returns the settings shown on the login page.
func (s *Service) Public(ctx context.Context) (PublicLogin, error) {
	l, err := s.loginSettings(ctx, s.Pool)
	if err != nil {
		return PublicLogin{}, err
	}
	return PublicLogin{
		PasskeyLabel: map[string]string{"de": l.PasskeyLabelDE, "en": l.PasskeyLabelEN},
		OIDC:         l.OIDCEnabled && l.OIDCIssuer != "" && l.OIDCClientID != "",
		OIDCLabel:    map[string]string{"de": l.OIDCLabelDE, "en": l.OIDCLabelEN},
		Proxy:        l.ProxyEnabled,
	}, nil
}

// ------------------------------------------------------------ OpenID Connect

// oidcCache keeps the discovery document of the provider for an hour.
type oidcCache struct {
	mu     sync.Mutex
	issuer string
	prov   *oidc.Provider
	at     time.Time
}

func (c *oidcCache) reset() {
	c.mu.Lock()
	c.prov = nil
	c.mu.Unlock()
}

func (s *Service) httpClient() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (s *Service) oidcConfig(ctx context.Context, l LoginSettings) (*oidc.Provider, *oauth2.Config, error) {
	if !l.OIDCEnabled || l.OIDCIssuer == "" || l.OIDCClientID == "" {
		return nil, nil, apperr.NotFound("err.oidc_off")
	}
	c := &s.oidcCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.prov == nil || c.issuer != l.OIDCIssuer || time.Since(c.at) > time.Hour {
		dctx, cancel := context.WithTimeout(oidc.ClientContext(context.Background(), s.httpClient()), 15*time.Second)
		defer cancel()
		prov, err := oidc.NewProvider(dctx, l.OIDCIssuer)
		if err != nil {
			slog.Error("OIDC discovery failed", "issuer", l.OIDCIssuer, "err", err)
			return nil, nil, apperr.Unavailable("err.oidc_unavailable")
		}
		c.prov, c.issuer, c.at = prov, l.OIDCIssuer, time.Now()
	}
	return c.prov, &oauth2.Config{ClientID: l.OIDCClientID, ClientSecret: l.OIDCClientSecret, Endpoint: c.prov.Endpoint(),
		Scopes: strings.Fields(l.OIDCScopes), RedirectURL: s.callbackURL()}, nil
}

// OIDCStateTTL is how long a started OIDC login stays valid.
const OIDCStateTTL = 10 * time.Minute

// OIDCStart begins a login at the provider. It returns the address to send
// the browser to and a token for a cookie that binds the login to this
// browser (against login CSRF: a callback with someone else's code fails).
func (s *Service) OIDCStart(ctx context.Context, next string) (redirect, browser string, err error) {
	l, err := s.loginSettings(ctx, s.Pool)
	if err != nil {
		return "", "", err
	}
	_, cfg, err := s.oidcConfig(ctx, l)
	if err != nil {
		return "", "", err
	}
	browser, _ = NewToken("")
	stateTok, _ := NewToken("")
	nonce, _ := NewToken("")
	verifier := oauth2.GenerateVerifier()
	sealed, err := secret.OIDCVerifier.Seal(verifier)
	if err != nil {
		return "", "", err
	}
	// the state row is found by the hash of state and browser token together
	if _, err := s.Pool.Exec(ctx, `INSERT INTO oidc_states (state_hash, nonce, verifier, next, expires_at) VALUES ($1,$2,$3,$4,$5)`,
		stateKey(stateTok, browser), nonce, sealed, SafeNext(next), time.Now().Add(OIDCStateTTL)); err != nil {
		return "", "", err
	}
	return cfg.AuthCodeURL(stateTok, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), browser, nil
}

func stateKey(state, browser string) string {
	return fmt.Sprintf("%x", Hash(state+"|"+browser))
}

// oauthErrors are the error codes of OAuth 2.0 (RFC 6749, 4.1.2.1) and
// OpenID Connect (Core 1.0, 3.1.2.6); only these reach the log as code.
var oauthErrors = map[string]bool{
	"invalid_request": true, "unauthorized_client": true, "access_denied": true, "unsupported_response_type": true,
	"invalid_scope": true, "server_error": true, "temporarily_unavailable": true, "interaction_required": true,
	"login_required": true, "account_selection_required": true, "consent_required": true,
}

// OIDCCallback finishes a login: the state must belong to this browser and
// be unused and fresh; the code is exchanged with PKCE; the ID token must be
// valid (signature, issuer, audience, expiry) and carry the nonce.
func (s *Service) OIDCCallback(ctx context.Context, browser, state, code, idpErr string) (session, next string, err error) {
	if browser == "" || state == "" {
		return "", "", apperr.BadRequest("err.oidc_failed")
	}
	var nonce, verifier string
	err = s.Pool.QueryRow(ctx, `DELETE FROM oidc_states WHERE state_hash=$1 AND expires_at > now() RETURNING nonce, verifier, next`,
		stateKey(state, browser)).Scan(&nonce, &verifier, &next)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", apperr.BadRequest("err.oidc_failed")
	}
	if err != nil {
		return "", "", err
	}
	if verifier, err = secret.OIDCVerifier.Open(verifier); err != nil {
		return "", "", err
	}
	if idpErr != "" {
		if !oauthErrors[idpErr] {
			idpErr = "unknown"
		}
		slog.Warn("OIDC login refused by the provider", "error", idpErr)
		return "", "", apperr.BadRequest("err.oidc_refused")
	}
	l, err := s.loginSettings(ctx, s.Pool)
	if err != nil {
		return "", "", err
	}
	prov, cfg, err := s.oidcConfig(ctx, l)
	if err != nil {
		return "", "", err
	}
	tctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, s.httpClient()), 20*time.Second)
	defer cancel()
	tok, err := cfg.Exchange(tctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		slog.Warn("OIDC code exchange failed", "err", err)
		return "", "", apperr.BadRequest("err.oidc_failed")
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		slog.Warn("OIDC token response without id_token")
		return "", "", apperr.BadRequest("err.oidc_failed")
	}
	idt, err := prov.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(tctx, raw)
	if err != nil || idt.Nonce != nonce || idt.Subject == "" {
		slog.Warn("OIDC ID token refused", "err", err, "nonce_ok", err == nil && idt.Nonce == nonce)
		return "", "", apperr.BadRequest("err.oidc_failed")
	}
	claims := map[string]any{}
	if err := idt.Claims(&claims); err != nil {
		return "", "", err
	}
	// some providers send the address or the groups only in userinfo
	_, hasEmail := claims[l.OIDCClaimEmail]
	_, hasGroups := claims[l.OIDCClaimGroups]
	if !hasEmail || l.OIDCClaimGroups != "" && !hasGroups {
		if ui, err := prov.UserInfo(tctx, oauth2.StaticTokenSource(tok)); err == nil && ui.Subject == idt.Subject {
			extra := map[string]any{}
			if ui.Claims(&extra) == nil {
				for k, v := range extra {
					if _, exists := claims[k]; !exists {
						claims[k] = v
					}
				}
			}
		}
	}
	email, _ := claims[l.OIDCClaimEmail].(string)
	name, _ := claims[l.OIDCClaimName].(string)
	username, _ := claims[l.OIDCClaimUser].(string)
	verified := l.OIDCTrustEmail
	switch v := claims["email_verified"].(type) {
	case bool:
		verified = verified || v
	case string:
		verified = verified || v == "true"
	}
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		uid, e := s.externalUser(ctx, tx, external{provider: "oidc:" + idt.Issuer, subject: idt.Subject, email: email, name: name,
			username: username, match: l.OIDCMatch, verified: verified, domains: domains(l.OIDCDomains), newAccounts: l.OIDCNewAccounts, via: "oidc"})
		if e != nil {
			return e
		}
		if l.OIDCClaimGroups != "" {
			if e := s.oidcGroups(ctx, tx, uid, claims[l.OIDCClaimGroups], l.OIDCGroupsAllow); e != nil {
				return e
			}
		}
		if session, e = s.newSession(ctx, tx, uid, false); e != nil {
			return e
		}
		sid, _ := claims["sid"].(string)
		sealed, e := secret.OIDCIDToken.Seal(raw)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE sessions SET oidc_issuer=$2, oidc_subject=$3, oidc_sid=nullif($4,''), oidc_id_token=$5 WHERE token_hash=$1`,
			Hash(session), idt.Issuer, idt.Subject, sid, sealed)
		return e
	})
	return session, next, err
}

// ------------------------------------------------------------ reverse proxy

// ProxyLogin logs in the person the reverse proxy names in its header. Only
// a direct connection from a trusted proxy address counts (never
// X-Forwarded-For): the proxy must set the header itself and remove one the
// browser sends.
func (s *Service) ProxyLogin(ctx context.Context, remoteAddr string, header http.Header) (string, error) {
	l, err := s.loginSettings(ctx, s.Pool)
	if err != nil {
		return "", err
	}
	if !l.ProxyEnabled {
		return "", apperr.NotFound("err.proxy_off")
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	addr, err := netip.ParseAddr(host)
	nets, perr := ParseTrusted(l.ProxyTrusted)
	if err != nil || perr != nil || !trusted(addr.Unmap(), nets) {
		slog.Warn("proxy login from an untrusted address", "addr", host)
		return "", apperr.Forbidden("err.proxy_untrusted")
	}
	user := strings.TrimSpace(header.Get(l.ProxyHeader))
	if user == "" || len(user) > 254 {
		return "", apperr.Unauthorized("err.proxy_no_user")
	}
	x := external{provider: "proxy", verified: true, newAccounts: l.ProxyNewAccounts, via: "proxy", match: l.ProxyMatch}
	if l.ProxyEmailHeader != "" {
		x.email = strings.ToLower(strings.TrimSpace(header.Get(l.ProxyEmailHeader)))
	}
	if l.ProxyMatch == "username" {
		// the header names a user name; the address comes from its own header or the domain
		x.username, x.subject = user, "user:"+strings.ToLower(user)
		if x.email == "" && l.ProxyEmailDomain != "" && !strings.Contains(user, "@") {
			x.email = strings.ToLower(user) + "@" + l.ProxyEmailDomain
		}
	} else {
		email := strings.ToLower(user)
		if !strings.Contains(email, "@") {
			if l.ProxyEmailDomain == "" {
				return "", apperr.Unauthorized("err.proxy_no_user")
			}
			x.username = user // a user name in the header: kept as the account's user name
			email += "@" + l.ProxyEmailDomain
		}
		x.email, x.subject = email, email
	}
	name := ""
	if l.ProxyNameHeader != "" {
		name = strings.TrimSpace(header.Get(l.ProxyNameHeader))
	}
	var session string
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		x.name = name
		uid, e := s.externalUser(ctx, tx, x)
		if e != nil {
			return e
		}
		session, e = s.newSession(ctx, tx, uid, false)
		return e
	})
	return session, err
}

func trusted(a netip.Addr, nets []netip.Prefix) bool {
	for _, n := range nets {
		if n.Contains(a) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------ accounts

type external struct {
	provider, subject, email, name string
	username                       string   // optional user name of the provider
	match                          string   // email (default) | username: how an unlinked account is found
	verified                       bool     // the provider confirms the address
	domains                        []string // allowed mail domains (empty: all)
	newAccounts                    string   // none | guest | user
	via                            string
}

// externalUser finds or creates the account of an external login: first by
// the stored link to the provider, then by the confirmed mail address or,
// with match "username", by the user name (the link is stored then), else a
// new account if the settings allow it. Disabled and deleted accounts are
// refused. A user name of the provider is kept if the account has none yet.
func (s *Service) externalUser(ctx context.Context, tx pgx.Tx, x external) (int64, error) {
	uname, okName := ValidUsername(x.username)
	if !okName {
		uname = ""
	}
	if x.match == "username" && uname == "" {
		slog.Warn("external login without a user name", "via", x.via)
		return 0, apperr.Forbidden("err.external_username")
	}
	uid, err := s.externalAccount(ctx, tx, x, uname)
	if err != nil || uname == "" {
		return uid, err
	}
	return uid, keepUsername(ctx, tx, uid, uname)
}

func (s *Service) externalAccount(ctx context.Context, tx pgx.Tx, x external, uname string) (int64, error) {
	var uid int64
	var disabled bool
	err := tx.QueryRow(ctx, `SELECT u.id, u.disabled_at IS NOT NULL OR u.kind='deleted' FROM user_identities i JOIN users u ON u.id=i.user_id
		WHERE i.provider=$1 AND i.subject=$2`, x.provider, x.subject).Scan(&uid, &disabled)
	if err == nil {
		if disabled {
			return 0, apperr.Forbidden("err.disabled")
		}
		_, err = tx.Exec(ctx, `UPDATE user_identities SET last_login=now() WHERE provider=$1 AND subject=$2`, x.provider, x.subject)
		return uid, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	if x.match == "username" {
		err = tx.QueryRow(ctx, `SELECT id, disabled_at IS NOT NULL FROM users WHERE lower(username)=lower($1) AND kind<>'deleted'`, uname).Scan(&uid, &disabled)
		switch {
		case err == nil && disabled:
			return 0, apperr.Forbidden("err.disabled")
		case err == nil:
			return uid, s.linkIdentity(ctx, tx, x, uid)
		case !errors.Is(err, pgx.ErrNoRows):
			return 0, err
		}
		// no account with this user name: on with the address (an account made by hand
		// without user name, or a new one); without an address there is nothing more
		if strings.TrimSpace(x.email) == "" {
			if x.newAccounts == "user" || x.newAccounts == "guest" {
				return 0, apperr.Forbidden("err.external_new_email")
			}
			return 0, apperr.Forbidden("err.external_no_account")
		}
	}
	email, err := NormEmail(x.email)
	if err != nil || !x.verified {
		slog.Warn("external login without a confirmed mail address", "via", x.via)
		return 0, apperr.Forbidden("err.external_email")
	}
	if len(x.domains) > 0 {
		_, dom, _ := strings.Cut(email, "@")
		ok := false
		for _, d := range x.domains {
			ok = ok || dom == d
		}
		if !ok {
			return 0, apperr.Forbidden("err.external_domain")
		}
	}
	err = tx.QueryRow(ctx, `SELECT id, disabled_at IS NOT NULL FROM users WHERE email=$1 AND kind<>'deleted'`, email).Scan(&uid, &disabled)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if x.newAccounts != "user" && x.newAccounts != "guest" {
			return 0, apperr.Forbidden("err.external_no_account")
		}
		name := x.name
		if utf8.RuneCountInString(name) > 100 || strings.ContainsAny(name, "\r\n\t") {
			name = ""
		}
		if err = tx.QueryRow(ctx, `INSERT INTO users (email, name, kind) VALUES ($1,$2,$3) RETURNING id`, email, name, x.newAccounts).Scan(&uid); err != nil {
			return 0, err
		}
		if err = audit.Log(ctx, tx, uid, "user.create", "user", uid, nil, map[string]any{"email": email, "kind": x.newAccounts, "via": x.via}); err != nil {
			return 0, err
		}
	case err != nil:
		return 0, err
	case disabled:
		return 0, apperr.Forbidden("err.disabled")
	}
	return uid, s.linkIdentity(ctx, tx, x, uid)
}

func (s *Service) linkIdentity(ctx context.Context, tx pgx.Tx, x external, uid int64) error {
	if _, err := tx.Exec(ctx, `INSERT INTO user_identities (provider, subject, user_id) VALUES ($1,$2,$3)`, x.provider, x.subject, uid); err != nil {
		return err
	}
	return audit.Log(ctx, tx, uid, "user.identity_link", "user", uid, nil, map[string]any{"provider": x.provider, "via": x.via})
}

func isLoopback(h string) bool { return h == "localhost" || h == "127.0.0.1" || h == "::1" }
