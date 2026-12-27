package server_test

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestOIDCGroupsAndLogout: groups from the claim, logging out at the
// provider (RP-initiated) and by the provider (back-channel).
func TestOIDCGroupsAndLogout(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	idp := newIdP(t)
	ctx := t.Context()
	settings := func(change map[string]any) map[string]any {
		var l map[string]any
		a.must("GET", "/login-settings", nil, &l, 200)
		for k, v := range change {
			l[k] = v
		}
		return l
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := e.pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	member := func(email, group string) bool {
		return count(`SELECT count(*) FROM user_groups ug JOIN users u ON u.id=ug.user_id JOIN groups g ON g.id=ug.group_id
			WHERE u.email=$1 AND g.name=$2`, email, group) == 1
	}
	var technik struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Technik"}, &technik, 200) // made in Tickytally
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_enabled": true, "oidc_issuer": idp.srv.URL, "oidc_client_id": "tickytally",
		"oidc_client_secret": "geheim", "oidc_new_accounts": "user", "oidc_claim_groups": "groups",
		"oidc_groups_allowed": "Chor,\n vorstand, Technik", "oidc_single_logout": true}), nil, 200)
	var l map[string]any
	a.must("GET", "/login-settings", nil, &l, 200)
	if l["oidc_groups_allowed"] != "Chor, vorstand, Technik" || !strings.HasSuffix(l["oidc_backchannel_uri"].(string), "/api/v1/auth/oidc/backchannel-logout") ||
		!strings.HasSuffix(l["oidc_logout_uri"].(string), "/") {
		t.Fatalf("settings: %v", l)
	}

	// groups: only allowed ones, a group of the same name made here is not taken over
	gina := func(sid string, groups ...string) func(string) map[string]any {
		return func(nonce string) map[string]any {
			c := idp.person("gina-1", "gina@example.com", true)(nonce)
			c["groups"], c["sid"] = groups, sid
			return c
		}
	}
	g1 := e.client()
	idp.claims = gina("s-1", "Chor", "Vorstand", "Technik", "Fremd", "Chor")
	if to := idp.login(g1, "/"); to != "/#/" {
		t.Fatalf("login: %s", to)
	}
	if !member("gina@example.com", "Chor") || !member("gina@example.com", "Vorstand") || member("gina@example.com", "Technik") ||
		count(`SELECT count(*) FROM groups WHERE name='Fremd'`) != 0 || count(`SELECT count(*) FROM groups WHERE external_source='oidc'`) != 2 {
		t.Fatal("groups from the claim")
	}
	var chor int64
	if err := e.pool.QueryRow(ctx, `SELECT id FROM groups WHERE name='Chor'`).Scan(&chor); err != nil {
		t.Fatal(err)
	}
	a.must("PUT", fmt.Sprintf("/groups/%d", chor), map[string]any{"name": "Anders"}, nil, 409) // set by the provider
	var gid int64
	if err := e.pool.QueryRow(ctx, `SELECT id FROM users WHERE email='gina@example.com'`).Scan(&gid); err != nil {
		t.Fatal(err)
	}
	a.must("PUT", fmt.Sprintf("/users/%d", gid), map[string]any{"name": "Gina", "groups": []int64{technik.ID}}, nil, 200)
	if !member("gina@example.com", "Chor") || !member("gina@example.com", "Technik") {
		t.Fatal("editing the person changed the provider's groups")
	}
	// the next login brings the current groups; one taken away is left
	g2 := e.client()
	idp.claims = gina("s-2", "chor")
	idp.login(g2, "/")
	if !member("gina@example.com", "Chor") || member("gina@example.com", "Vorstand") || !member("gina@example.com", "Technik") {
		t.Fatal("second login: groups")
	}

	// back-channel logout: signed token for this client with the event, fresh, once
	post := func(tok string) int {
		t.Helper()
		res, err := http.PostForm(e.srv.URL+"/api/v1/auth/oidc/backchannel-logout", url.Values{"logout_token": {tok}}) // no CSRF header, no cookie
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	n := 0
	logoutToken := func(change map[string]any) string {
		n++
		c := map[string]any{"iss": idp.srv.URL, "aud": "tickytally", "sub": "gina-1", "sid": "s-1", "iat": time.Now().Unix(),
			"exp": time.Now().Add(2 * time.Minute).Unix(), "jti": fmt.Sprintf("j-%d", n),
			"events": map[string]any{"http://schemas.openid.net/event/backchannel-logout": map[string]any{}}}
		for k, v := range change {
			if v == nil {
				delete(c, k)
			} else {
				c[k] = v
			}
		}
		return idp.sign(c)
	}
	loggedIn := func(c *client) bool {
		var me struct{ User *struct{ Email string } }
		c.must("GET", "/me", nil, &me, 200)
		return me.User != nil
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	own := idp.key
	idp.key = other
	forged := idp.sign(map[string]any{"iss": idp.srv.URL, "aud": "tickytally", "sid": "s-1", "jti": "f", "iat": time.Now().Unix(),
		"exp": time.Now().Add(time.Minute).Unix(), "events": map[string]any{"http://schemas.openid.net/event/backchannel-logout": map[string]any{}}})
	idp.key = own
	for name, tok := range map[string]string{
		"other key":   forged,
		"no event":    logoutToken(map[string]any{"events": nil}),
		"nonce":       logoutToken(map[string]any{"nonce": "x"}),
		"no sub, sid": logoutToken(map[string]any{"sub": nil, "sid": nil}),
		"no jti":      logoutToken(map[string]any{"jti": nil}),
		"old":         logoutToken(map[string]any{"iat": time.Now().Add(-time.Hour).Unix()}),
		"other aud":   logoutToken(map[string]any{"aud": "someone-else"}),
		"an ID token": idp.sign(idp.person("gina-1", "gina@example.com", true)("n")),
		"empty":       "",
	} {
		if code := post(tok); code != 400 {
			t.Fatalf("%s: status %d", name, code)
		}
	}
	if !loggedIn(g1) || !loggedIn(g2) {
		t.Fatal("a refused token ended a session")
	}
	tok := logoutToken(nil)
	if code := post(tok); code != 200 || loggedIn(g1) || !loggedIn(g2) {
		t.Fatalf("sid logout: %d", code)
	}
	if code := post(tok); code != 400 {
		t.Fatalf("replayed token: %d", code)
	}
	// RP-initiated: logging out sends the browser to the provider with the ID token as hint
	var out struct{ Redirect string }
	g2.must("POST", "/auth/logout", nil, &out, 200)
	u, err := url.Parse(out.Redirect)
	if err != nil || !strings.HasPrefix(out.Redirect, idp.srv.URL+"/logout?") || u.Query().Get("tenant") != "t1" ||
		u.Query().Get("client_id") != "tickytally" || u.Query().Get("id_token_hint") == "" || !strings.HasSuffix(u.Query().Get("post_logout_redirect_uri"), "/") {
		t.Fatalf("logout redirect: %q", out.Redirect)
	}
	if loggedIn(g2) || count(`SELECT count(*) FROM sessions WHERE oidc_issuer IS NOT NULL`) != 0 {
		t.Fatal("session left after logout")
	}
	// sub alone ends every session of the person from this provider
	g3, g4 := e.client(), e.client()
	idp.claims = gina("s-3", "Chor")
	idp.login(g3, "/")
	idp.claims = gina("s-4", "Chor")
	idp.login(g4, "/")
	if code := post(logoutToken(map[string]any{"sid": nil})); code != 200 || loggedIn(g3) || loggedIn(g4) {
		t.Fatalf("sub logout: %d", code)
	}
	// a session from a mail link, or single logout off: no redirect
	out.Redirect = ""
	a.must("POST", "/auth/logout", nil, &out, 200)
	if out.Redirect != "" {
		t.Fatalf("mail-link session redirected: %s", out.Redirect)
	}
	a = e.admin()
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_single_logout": false}), nil, 200)
	g5 := e.client()
	idp.login(g5, "/")
	g5.must("POST", "/auth/logout", nil, &out, 200)
	if out.Redirect != "" {
		t.Fatalf("single logout off: %s", out.Redirect)
	}
	// no groups any more: all of the provider's are left, not those made here
	idp.claims = gina("s-3")
	idp.login(e.client(), "/")
	if member("gina@example.com", "Chor") || !member("gina@example.com", "Technik") {
		t.Fatal("login without groups: the old ones are kept")
	}
	// claim switched off: the groups become ordinary ones (name editable)
	a.must("PUT", "/login-settings", settings(map[string]any{"oidc_claim_groups": ""}), nil, 200)
	a.must("PUT", fmt.Sprintf("/groups/%d", chor), map[string]any{"name": "Chor alt", "roles": []int64{}}, nil, 200)
}
