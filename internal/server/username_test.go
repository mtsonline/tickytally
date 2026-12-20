package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mtsonline/tickytally/internal/directory"
)

// TestUsername: the optional user name, set by an admin, found by the proxy
// login and OpenID Connect, and mapped from the directory.
func TestUsername(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	ctx := t.Context()
	username := func(email string) string {
		t.Helper()
		var u *string
		if err := e.pool.QueryRow(ctx, `SELECT username FROM users WHERE email=$1`, email).Scan(&u); err != nil {
			t.Fatal(err)
		}
		if u == nil {
			return "<none>"
		}
		return *u
	}
	// admin: optional, checked, unique without regard to case; missing keeps it, empty removes it
	var anna, bert struct{ ID int64 }
	a.must("POST", "/users", map[string]any{"email": "anna@example.com", "name": "Anna", "username": "anna.a"}, &anna, 200)
	a.must("POST", "/users", map[string]any{"email": "bert@example.com", "name": "Bert"}, &bert, 200)
	if username("bert@example.com") != "<none>" || username("anna@example.com") != "anna.a" {
		t.Fatal("user names after creating")
	}
	a.must("PUT", fmt.Sprintf("/users/%d", bert.ID), map[string]any{"name": "Bert", "username": "ANNA.A"}, nil, 409)
	a.must("PUT", fmt.Sprintf("/users/%d", bert.ID), map[string]any{"name": "Bert", "username": "bert berger"}, nil, 400)
	a.must("PUT", fmt.Sprintf("/users/%d", bert.ID), map[string]any{"name": "Bert", "username": `FIRMA\bert`}, nil, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", bert.ID), map[string]any{"name": "Bert B."}, nil, 200) // kept
	if username("bert@example.com") != `FIRMA\bert` {
		t.Fatalf("kept: %s", username("bert@example.com"))
	}
	var users []struct {
		Email, Username string
	}
	a.must("GET", "/users", nil, &users, 200)
	found := false
	for _, u := range users {
		found = found || u.Email == "bert@example.com" && u.Username == `FIRMA\bert`
	}
	if !found {
		t.Fatalf("users: %+v", users)
	}
	a.must("PUT", fmt.Sprintf("/users/%d", bert.ID), map[string]any{"name": "Bert B.", "username": ""}, nil, 200)
	if username("bert@example.com") != "<none>" {
		t.Fatal("not removed")
	}
	an := e.client()
	an.login("anna@example.com")
	var me struct{ User struct{ Username string } }
	an.must("GET", "/me", nil, &me, 200)
	if me.User.Username != "anna.a" {
		t.Fatalf("me: %+v", me)
	}

	// proxy with user names: the account is found by its user name
	var l map[string]any
	a.must("GET", "/login-settings", nil, &l, 200)
	set := func(change map[string]any) {
		t.Helper()
		for k, v := range change {
			l[k] = v
		}
		a.must("PUT", "/login-settings", l, nil, 200)
	}
	proxy := func(user, mail string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/auth/proxy", nil)
		req.Header.Set("X-Requested-With", "tickytally")
		req.Header.Set("Remote-User", user)
		if mail != "" {
			req.Header.Set("Remote-Email", mail)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		for _, c := range res.Cookies() {
			if c.Value != "" {
				me := e.client()
				me.hc.Jar.SetCookies(req.URL, []*http.Cookie{c})
				var who struct{ User struct{ Email string } }
				me.must("GET", "/me", nil, &who, 200)
				return res.StatusCode, who.User.Email
			}
		}
		return res.StatusCode, ""
	}
	set(map[string]any{"proxy_enabled": true, "proxy_trusted": "127.0.0.1, ::1", "proxy_match": "username", "proxy_email_header": "Remote-Email"})
	if c, who := proxy("Anna.A", ""); c != 200 || who != "anna@example.com" {
		t.Fatalf("by user name: %d %s", c, who)
	}
	if c, _ := proxy("otto", ""); c != 403 {
		t.Fatalf("unknown without new accounts: %d", c)
	}
	set(map[string]any{"proxy_new_accounts": "guest"})
	if c, _ := proxy("otto", ""); c != 403 {
		t.Fatalf("new account without address: %d", c)
	}
	if c, who := proxy("otto", "Otto@Example.com"); c != 200 || who != "otto@example.com" || username("otto@example.com") != "otto" {
		t.Fatalf("new account: %d %s %s", c, who, username("otto@example.com"))
	}
	// an account made by hand without user name: found by the address, gets the user name
	if c, who := proxy("bert.b", "bert@example.com"); c != 200 || who != "bert@example.com" || username("bert@example.com") != "bert.b" {
		t.Fatalf("by address: %d %s %s", c, who, username("bert@example.com"))
	}
	// a user name another account has is not taken over
	a.must("POST", "/users", map[string]any{"email": "cora@example.com", "name": "Cora"}, nil, 200)
	if c, _ := proxy("ANNA.A", "cora@example.com"); c != 200 || username("cora@example.com") != "<none>" {
		t.Fatalf("taken user name: %d %s", c, username("cora@example.com"))
	}
	// mode e-mail: a name without @ gets the domain and becomes the user name
	set(map[string]any{"proxy_match": "email", "proxy_email_domain": "example.com", "proxy_new_accounts": "user"})
	if c, who := proxy("dora", ""); c != 200 || who != "dora@example.com" || username("dora@example.com") != "dora" {
		t.Fatalf("email mode: %d %s", c, who)
	}
	// a user name the account already has (set by the admin) is kept
	if c, who := proxy("anna", ""); c != 200 || who != "anna@example.com" || username("anna@example.com") != "anna.a" {
		t.Fatalf("kept user name: %d %s %s", c, who, username("anna@example.com"))
	}

	// OpenID Connect by user name: preferred_username finds the account, the address may differ
	idp := newIdP(t)
	set(map[string]any{"oidc_enabled": true, "oidc_issuer": idp.srv.URL, "oidc_client_id": "tickytally", "oidc_client_secret": "geheim",
		"oidc_match": "username", "oidc_new_accounts": "none"})
	person := func(sub, email, user string) func(string) map[string]any {
		return func(nonce string) map[string]any {
			c := idp.person(sub, email, true)(nonce)
			if user != "" {
				c["preferred_username"] = user
			}
			return c
		}
	}
	c1 := e.client()
	idp.claims = person("s-anna", "anna@firma.example.com", "ANNA.a")
	if to := idp.login(c1, "/"); to != "/#/" {
		t.Fatalf("OIDC by user name: %s", to)
	}
	var who struct{ User struct{ Email string } }
	c1.must("GET", "/me", nil, &who, 200)
	if who.User.Email != "anna@example.com" {
		t.Fatalf("OIDC account: %+v", who)
	}
	idp.claims = person("s-x", "x@example.com", "")
	if to := idp.login(e.client(), "/"); !strings.Contains(to, "err.external_username") {
		t.Fatalf("OIDC without user name: %s", to)
	}

	// directory: the attribute gives the user name (not one another account has)
	var s map[string]any
	a.must("GET", "/directory", nil, &s, 200)
	s["url"], s["base_dn"], s["attr_username"], s["disable_missing"] = "ldaps://ldap.example.com", "dc=example,dc=com", "uid", false
	a.must("PUT", "/directory", s, nil, 200)
	e.dir.set([]directory.Entry{
		{Subject: "u-cora", Email: "cora@example.com", Name: "Cora", Username: "cora"},
		{Subject: "u-dora", Email: "dora@example.com", Name: "Dora", Username: "Anna.A"}, // taken
		{Subject: "u-eva", Email: "eva@example.com", Name: "Eva", Username: "eva x"},     // invalid
		{Subject: "u-otto", Email: "otto@example.com", Name: "Otto", Username: "Otto"},   // only the case differs
	})
	var r directory.Report
	a.must("POST", "/directory/run", map[string]any{}, &r, 200)
	if r.Status != "ok" || username("cora@example.com") != "cora" || username("dora@example.com") != "dora" || username("otto@example.com") != "Otto" ||
		!strings.Contains(strings.Join(r.Notes, " "), "username_taken:Anna.A") || !strings.Contains(strings.Join(r.Notes, " "), "username_invalid:u-eva") {
		t.Fatalf("directory: %+v cora=%s dora=%s otto=%s", r, username("cora@example.com"), username("dora@example.com"), username("otto@example.com"))
	}
	// a person of the directory without account is found by the user name
	a.must("POST", "/users", map[string]any{"email": "frieda.alt@example.com", "name": "Frieda", "username": "frieda"}, nil, 200)
	e.dir.set([]directory.Entry{{Subject: "u-frieda", Email: "frieda@example.com", Name: "Frieda F.", Username: "frieda"}})
	a.must("POST", "/directory/run", map[string]any{}, &r, 200)
	if count := func() (n int) {
		_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM user_identities i JOIN users u ON u.id=i.user_id WHERE i.subject='u-frieda' AND u.username='frieda'`).Scan(&n)
		return
	}(); count != 1 {
		t.Fatalf("directory by user name: %+v", r)
	}
}
