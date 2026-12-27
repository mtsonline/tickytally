package server_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mtsonline/tickytally/internal/auth"
)

// fakeIdP is a minimal OpenID provider: discovery, JWKS and a token
// endpoint that checks the code, the PKCE verifier and the client.
type fakeIdP struct {
	t      *testing.T
	srv    *httptest.Server
	key    *rsa.PrivateKey
	mu     sync.Mutex
	codes  map[string]idpCode
	claims func(nonce string) map[string]any // claims of the next ID token
}

type idpCode struct{ challenge, nonce string }

func newIdP(t *testing.T) *fakeIdP {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeIdP{t: t, key: key, codes: map[string]idpCode{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": p.srv.URL, "authorization_endpoint": p.srv.URL + "/authorize",
			"token_endpoint": p.srv.URL + "/token", "jwks_uri": p.srv.URL + "/jwks", "end_session_endpoint": p.srv.URL + "/logout?tenant=t1", "id_token_signing_alg_values_supported": []string{"RS256"},
			"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		b64 := base64.RawURLEncoding.EncodeToString
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		id, secret, _ := r.BasicAuth()
		if id == "" {
			id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
		}
		p.mu.Lock()
		c, ok := p.codes[r.PostForm.Get("code")]
		delete(p.codes, r.PostForm.Get("code"))
		p.mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || id != "tickytally" || secret != "geheim" || base64.RawURLEncoding.EncodeToString(sum[:]) != c.challenge {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 60, "id_token": p.sign(p.claims(c.nonce))})
	})
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

// sign makes an RS256 JWT.
func (p *fakeIdP) sign(claims map[string]any) string {
	b64 := base64.RawURLEncoding.EncodeToString
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	body, _ := json.Marshal(claims)
	in := b64(head) + "." + b64(body)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		p.t.Fatal(err)
	}
	return in + "." + b64(sig)
}

// standard claims for subject sub with a confirmed address
func (p *fakeIdP) person(sub, email string, verified bool) func(string) map[string]any {
	return func(nonce string) map[string]any {
		return map[string]any{"iss": p.srv.URL, "aud": "tickytally", "sub": sub, "nonce": nonce, "email": email, "email_verified": verified,
			"name": "Olga OIDC", "iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix()}
	}
}

// login runs the flow for the client c: start at Tickytally, "log in" at the
// provider, come back to the callback. It returns where Tickytally sends
// the browser at the end.
func (p *fakeIdP) login(c *client, next string) string {
	c.e.t.Helper()
	hc := *c.hc
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Get(c.e.srv.URL + "/api/v1/auth/oidc/start?next=" + url.QueryEscape(next))
	if err != nil {
		c.e.t.Fatal(err)
	}
	res.Body.Close()
	to, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != 303 || !strings.HasPrefix(to.String(), p.srv.URL+"/authorize") {
		return res.Header.Get("Location")
	}
	q := to.Query()
	if q.Get("code_challenge_method") != "S256" || !strings.HasSuffix(q.Get("redirect_uri"), "/api/v1/auth/oidc/callback") {
		c.e.t.Fatalf("authorize request: %v", q)
	}
	code := "code-" + q.Get("state")[:8]
	p.mu.Lock()
	p.codes[code] = idpCode{challenge: q.Get("code_challenge"), nonce: q.Get("nonce")}
	p.mu.Unlock()
	// the test server answers as 127.0.0.1, TT_BASE_URL says localhost: same server, the cookie belongs to 127.0.0.1
	res, err = hc.Get(c.e.srv.URL + "/api/v1/auth/oidc/callback?state=" + url.QueryEscape(q.Get("state")) + "&code=" + code)
	if err != nil {
		c.e.t.Fatal(err)
	}
	res.Body.Close()
	return res.Header.Get("Location")
}

func TestOIDCLogin(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	idp := newIdP(t)
	settings := func(change map[string]any) map[string]any {
		var l map[string]any
		a.must("GET", "/login-settings", nil, &l, 200)
		for k, v := range change {
			l[k] = v
		}
		return l
	}
	// off: no button, start goes back to the login page
	var site struct{ Login auth.PublicLogin }
	e.client().must("GET", "/site", nil, &site, 200)
	if site.Login.OIDC {
		t.Fatal("OIDC shown while off")
	}
	u := e.client()
	if to := idp.login(u, "/"); !strings.Contains(to, "login_error=err.oidc_off") {
		t.Fatalf("start while off: %s", to)
	}
	// only admins; incomplete settings and http issuers are refused
	a.must("POST", "/users", map[string]any{"email": "anna@example.com"}, nil, 200)
	u.login("anna@example.com")
	u.must("GET", "/login-settings", nil, nil, 403)
	u.must("PUT", "/login-settings", settings(nil), nil, 403)
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_enabled": true}), nil, 400)
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_issuer": "http://idp.example.com", "oidc_client_id": "x"}), nil, 400)
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_label_de": "Mit\nZeilenumbruch"}), nil, 400)
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_enabled": true, "oidc_issuer": idp.srv.URL, "oidc_client_id": "tickytally",
		"oidc_client_secret": "geheim", "oidc_label_de": "Mit Firmenkonto", "passkey_label_en": "Use a passkey"}), nil, 200)
	var l auth.LoginSettings
	a.must("GET", "/login-settings", nil, &l, 200)
	if !l.OIDCSecretSet || l.OIDCClientSecret != "" || !strings.HasSuffix(l.OIDCRedirectURI, "/api/v1/auth/oidc/callback") {
		t.Fatalf("settings: %+v", l)
	}
	e.client().must("GET", "/site", nil, &site, 200)
	if !site.Login.OIDC || site.Login.OIDCLabel["de"] != "Mit Firmenkonto" || site.Login.PasskeyLabel["en"] != "Use a passkey" {
		t.Fatalf("site: %+v", site.Login)
	}
	// saving without a secret keeps it; the audit log never has it
	a.must("PUT", "/login-settings", settings(nil), nil, 200)
	// another provider: the stored secret does not go along, it has to be entered again
	var refused struct{ Error struct{ Message string } }
	if code := a.do("PUT", "/login-settings", settings(map[string]any{"oidc_issuer": "https://evil.example.net"}), &refused); code != 400 || refused.Error.Message != "err.oidc_secret_again" {
		t.Fatalf("other provider: %d %+v", code, refused)
	}
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_issuer": "https://idp2.example.com", "oidc_client_secret": "geheim2"}), nil, 200)
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_issuer": idp.srv.URL, "oidc_client_secret": "geheim"}), nil, 200)
	var leaked int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE before::text LIKE '%geheim%' OR after::text LIKE '%geheim%'`).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("secret in audit log: %d %v", leaked, err)
	}

	// an unknown person: no account without the setting
	olga := e.client()
	idp.claims = idp.person("olga-1", "olga@example.com", true)
	if to := idp.login(olga, "/"); !strings.Contains(to, "err.external_no_account") {
		t.Fatalf("new person without setting: %s", to)
	}
	// with restricted new accounts: logged in as guest, the page after login is kept
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_new_accounts": "guest"}), nil, 200)
	if to := idp.login(olga, "/lists/x"); to != "/#/lists/x" {
		t.Fatalf("login: %s", to)
	}
	var me struct{ User auth.Principal }
	olga.must("GET", "/me", nil, &me, 200)
	if me.User.Email != "olga@example.com" || me.User.Kind != "guest" || me.User.Name != "Olga OIDC" {
		t.Fatalf("me: %+v", me.User)
	}
	// the same subject logs in again even with another address
	again := e.client()
	idp.claims = idp.person("olga-1", "neu@example.com", false)
	if to := idp.login(again, "/"); to != "/#/" {
		t.Fatalf("second login: %s", to)
	}
	again.must("GET", "/me", nil, &me, 200)
	if me.User.Email != "olga@example.com" {
		t.Fatalf("second login as %s", me.User.Email)
	}
	// an existing account is linked only by a confirmed address
	anna := e.client()
	idp.claims = idp.person("anna-9", "anna@example.com", false)
	if to := idp.login(anna, "/"); !strings.Contains(to, "err.external_email") {
		t.Fatalf("unconfirmed address linked: %s", to)
	}
	idp.claims = idp.person("anna-9", "anna@example.com", true)
	if to := idp.login(anna, "/"); to != "/#/" {
		t.Fatalf("link by address: %s", to)
	}
	anna.must("GET", "/me", nil, &me, 200)
	if me.User.Email != "anna@example.com" || me.User.Kind != "user" {
		t.Fatalf("anna: %+v", me.User)
	}
	// allowed domains
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_domains": "firma.example.com"}), nil, 200)
	idp.claims = idp.person("bert-2", "bert@example.com", true)
	if to := idp.login(e.client(), "/"); !strings.Contains(to, "err.external_domain") {
		t.Fatalf("foreign domain: %s", to)
	}
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_domains": ""}), nil, 200)
	// a wrong nonce, a reused or foreign state and a token for another client are refused
	idp.claims = func(string) map[string]any { return idp.person("olga-1", "olga@example.com", true)("falsch") }
	if to := idp.login(e.client(), "/"); !strings.Contains(to, "err.oidc_failed") {
		t.Fatalf("wrong nonce: %s", to)
	}
	idp.claims = func(n string) map[string]any {
		c := idp.person("olga-1", "olga@example.com", true)(n)
		c["aud"] = "anderer"
		return c
	}
	if to := idp.login(e.client(), "/"); !strings.Contains(to, "err.oidc_failed") {
		t.Fatalf("other audience: %s", to)
	}
	idp.claims = idp.person("olga-1", "olga@example.com", true)
	victim, attacker := e.client(), e.client()
	hc := *attacker.hc
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Get(e.srv.URL + "/api/v1/auth/oidc/start")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	to, _ := url.Parse(res.Header.Get("Location"))
	q := to.Query()
	idp.codes["c1"] = idpCode{challenge: q.Get("code_challenge"), nonce: q.Get("nonce")}
	vh := *victim.hc
	vh.CheckRedirect = hc.CheckRedirect
	res, err = vh.Get(e.srv.URL + "/api/v1/auth/oidc/start") // the victim has a login of its own running
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	res, err = vh.Get(e.srv.URL + "/api/v1/auth/oidc/callback?code=c1&state=" + url.QueryEscape(q.Get("state")))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "err.oidc_failed") {
		t.Fatalf("state of another browser accepted: %s", res.Header.Get("Location"))
	}
	victim.must("GET", "/me/passkeys", nil, nil, 401)
	// the provider's refusal is shown as such, its free text never
	res, err = hc.Get(e.srv.URL + "/api/v1/auth/oidc/start")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	to, _ = url.Parse(res.Header.Get("Location"))
	res, err = hc.Get(e.srv.URL + "/api/v1/auth/oidc/callback?error=access_denied&error_description=%3Cscript%3E&state=" + url.QueryEscape(to.Query().Get("state")))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if loc := res.Header.Get("Location"); !strings.Contains(loc, "err.oidc_refused") || strings.Contains(loc, "script") {
		t.Fatalf("refusal: %s", loc)
	}
	// disabled accounts cannot log in
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET disabled_at=now() WHERE email='olga@example.com'`); err != nil {
		t.Fatal(err)
	}
	if to := idp.login(e.client(), "/"); !strings.Contains(to, "err.disabled") {
		t.Fatalf("disabled account: %s", to)
	}
	// own data: the link to the provider is part of the export and goes with the account
	var data map[string]any
	anna.must("GET", "/me/export", nil, &data, 200)
	if ids, _ := data["identities"].([]any); len(ids) != 1 {
		t.Fatalf("export identities: %v", data["identities"])
	}
	anna.must("DELETE", "/me", map[string]string{"confirm": "anna@example.com"}, nil, 200)
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM user_identities i JOIN users u ON u.id=i.user_id WHERE u.kind='deleted'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("identities of a deleted account kept: %d %v", n, err)
	}
}

func TestProxyLogin(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var l map[string]any
	a.must("GET", "/login-settings", nil, &l, 200)
	proxy := func(user string) int {
		req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/auth/proxy", nil)
		req.Header.Set("X-Requested-With", "tickytally")
		if user != "" {
			req.Header.Set("Remote-User", user)
		}
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := proxy("admin@example.com"); c != 404 {
		t.Fatalf("proxy login while off: %d", c)
	}
	l["proxy_enabled"] = true
	a.must("PUT", "/login-settings", l, nil, 400) // without trusted addresses
	l["proxy_trusted"] = "192.0.2.10, 198.51.100.0/24"
	a.must("PUT", "/login-settings", l, nil, 200)
	// the test connects from 127.0.0.1: not trusted, also not through X-Forwarded-For
	if c := proxy("admin@example.com"); c != 403 {
		t.Fatalf("untrusted address: %d", c)
	}
	l["proxy_trusted"] = "127.0.0.1"
	l["proxy_email_domain"] = "example.com"
	a.must("PUT", "/login-settings", l, nil, 200)
	if c := proxy(""); c != 401 {
		t.Fatalf("without user: %d", c)
	}
	if c := proxy("admin"); c != 200 {
		t.Fatalf("user name + domain: %d", c)
	}
	if c := proxy("neu@example.com"); c != 403 {
		t.Fatalf("new person without setting: %d", c)
	}
	l["proxy_new_accounts"] = "user"
	a.must("PUT", "/login-settings", l, nil, 200)
	if c := proxy("neu@example.com"); c != 200 {
		t.Fatalf("new person: %d", c)
	}
	var kind string
	if err := e.pool.QueryRow(t.Context(), `SELECT kind FROM users WHERE email='neu@example.com'`).Scan(&kind); err != nil || kind != "user" {
		t.Fatalf("new account: %q %v", kind, err)
	}
}

// TestOIDCSecretFromEnv: the client secret from the environment is only
// used with the issuer from the environment.
func TestOIDCSecretFromEnv(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	idp, other := newIdP(t), newIdP(t)
	var l map[string]any
	a.must("GET", "/login-settings", nil, &l, 200)
	l["oidc_enabled"], l["oidc_issuer"], l["oidc_client_id"], l["oidc_client_secret"] = true, other.srv.URL, "tickytally", "gespeichert"
	a.must("PUT", "/login-settings", l, nil, 200)
	idp.claims = idp.person("admin-1", "admin@example.com", true)
	shown := func() bool {
		var site struct{ Login auth.PublicLogin }
		e.client().must("GET", "/site", nil, &site, 200)
		return site.Login.OIDC
	}
	// no issuer in the environment: the login is off, the settings say why
	e.auth.OIDCSecret = "geheim"
	var got auth.LoginSettings
	a.must("GET", "/login-settings", nil, &got, 200)
	if !got.OIDCEnabled || !got.OIDCSecretEnv || got.OIDCIssuerEnv || !got.OIDCIssuerLack || shown() {
		t.Fatalf("without issuer: %+v, shown %v", got, shown())
	}
	if to := idp.login(e.client(), "/"); !strings.Contains(to, "login_error=err.oidc_off") {
		t.Fatalf("login without issuer: %s", to)
	}
	// with it: this one counts, whatever is saved
	e.auth.OIDCIssuer = idp.srv.URL
	for range 2 {
		got = auth.LoginSettings{}
		a.must("GET", "/login-settings", nil, &got, 200)
		if got.OIDCIssuer != idp.srv.URL || !got.OIDCIssuerEnv || got.OIDCIssuerLack || got.OIDCClientSecret != "" || !shown() {
			t.Fatalf("with issuer: %+v", got)
		}
		if to := idp.login(e.client(), "/"); to != "/#/" {
			t.Fatalf("login: %s", to)
		}
		l["oidc_client_secret"] = ""
		a.must("PUT", "/login-settings", l, nil, 200) // names the other provider
	}
	var stored string
	if err := e.pool.QueryRow(t.Context(), `SELECT oidc_client_secret FROM login_settings WHERE oidc_issuer=$1`, idp.srv.URL).Scan(&stored); err != nil || stored != "" {
		t.Fatalf("stored secret kept for another provider: %v", err)
	}
}
