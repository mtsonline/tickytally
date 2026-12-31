package server_test

import (
	"bytes"
	"encoding/base64"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/mail"
	"github.com/mtsonline/tickytally/internal/push"
	"github.com/mtsonline/tickytally/internal/secret"
)

// TestSecretsEncrypted: no secret can be read in a copy of the database,
// and a new key takes over the values of the previous one.
func TestSecretsEncrypted(t *testing.T) {
	e := newEnv(t, true)
	ctx := t.Context()
	a := e.admin()
	idp := newIdP(t)
	var l, d map[string]any
	a.must("GET", "/login-settings", nil, &l, 200)
	l["oidc_enabled"], l["oidc_issuer"], l["oidc_client_id"], l["oidc_client_secret"], l["oidc_new_accounts"] = true, idp.srv.URL, "tickytally", "geheim", "user"
	l["oidc_single_logout"] = true // keeps the ID token of a session
	a.must("PUT", "/login-settings", l, nil, 200)
	a.must("GET", "/directory", nil, &d, 200)
	d["url"], d["base_dn"], d["bind_password"] = "ldaps://ldap.example.com", "dc=example,dc=com", "GEHEIM-ldap"
	a.must("PUT", "/directory", d, nil, 200)
	idp.claims = idp.person("s-1", "olga@example.com", true)
	if to := idp.login(e.client(), "/"); to != "/#/" {
		t.Fatalf("login: %s", to)
	}
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Get(e.srv.URL + "/api/v1/auth/oidc/start") // a login that is not finished
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if _, err := e.push.PublicKey(ctx); err != nil {
		t.Fatal(err)
	}
	if err := mail.Enqueue(ctx, e.pool, "a@example.com", "x", "GEHEIM-mail"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth) SELECT id, 'https://example.com/x', '', '' FROM users WHERE email='admin@example.com'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE users SET notify_mail=false WHERE email='admin@example.com'`); err != nil {
		t.Fatal(err)
	}
	if err := push.Notify(ctx, e.pool, "admin@example.com", "x", "GEHEIM-push", "https://example.com/GEHEIM-link", ""); err != nil {
		t.Fatal(err)
	}
	check := func() { // every column has values, all encrypted with the current key
		t.Helper()
		sample, err := secret.MailBody.Seal("x")
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range secret.Columns {
			var n, bad int
			if err := e.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE NOT starts_with(`+c.Name+`, $1)) FROM `+c.Table+` WHERE `+c.Name+` <> ''`,
				sample[:12]).Scan(&n, &bad); err != nil || n == 0 || bad != 0 {
				t.Errorf("%s.%s: %d values, %d not encrypted with the key, %v", c.Table, c.Name, n, bad, err)
			}
		}
	}
	check()
	// nothing anywhere else: search every text of the whole database
	rows, err := e.pool.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema='public'`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) < 20 {
		t.Fatalf("tables: %d %v", len(tables), err)
	}
	for _, x := range tables {
		if n := e.count(t, `SELECT count(*) FROM `+pgx.Identifier{x}.Sanitize()+` x WHERE x::text ILIKE '%geheim%'`); n != 0 {
			t.Errorf("%s: %d rows with a readable secret", x, n)
		}
	}
	// a changed server address must not get the stored password
	l["oidc_client_secret"], l["oidc_issuer"] = "", "https://other.example.com"
	a.must("PUT", "/login-settings", l, nil, 400)
	d["bind_password"], d["url"] = "", "ldaps://other.example.com"
	a.must("PUT", "/directory", d, nil, 400)

	// a new key without the old one: refused, nothing changes
	oldKey, newKey := bytes.Repeat([]byte{7}, secret.KeySize), bytes.Repeat([]byte{8}, secret.KeySize)
	use := func(cur []byte, old ...[]byte) {
		t.Helper()
		if err := secret.Use(cur, old...); err != nil {
			t.Fatal(err)
		}
	}
	defer use(oldKey)
	use(newKey)
	if _, err := secret.Renew(ctx, e.pool); err == nil {
		t.Fatal("started with a wrong key")
	}
	use(oldKey)
	check()
	use(newKey, oldKey)
	if n, err := secret.Renew(ctx, e.pool); err != nil || n < len(secret.Columns) {
		t.Fatalf("renewed: %d %v", n, err)
	}
	check()
	use(newKey) // the old key is no longer needed
	if n, err := secret.Renew(ctx, e.pool); err != nil || n != 0 {
		t.Fatalf("second time: %d %v", n, err)
	}
	var stored string
	if err := e.pool.QueryRow(ctx, `SELECT bind_password FROM directory_settings`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if p, err := secret.LDAPBindPassword.Open(stored); err != nil || p != "GEHEIM-ldap" {
		t.Fatalf("after the change: %q %v", p, err)
	}
}

// TestSecretsMigrated: values from the time before encryption are encrypted
// at the first start and stay the same.
func TestSecretsMigrated(t *testing.T) {
	e := newEnv(t, true) // only for its database server; the old state goes into a schema of its own
	ctx := t.Context()
	cfg := e.pool.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = "old"
	if _, err := e.pool.Exec(ctx, `CREATE SCHEMA old`); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	all := db.CoreSource()
	before := fstest.MapFS{}
	files, err := fs.Glob(all.Files, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f < "0030" {
			b, err := fs.ReadFile(all.Files, f)
			if err != nil {
				t.Fatal(err)
			}
			before[f] = &fstest.MapFile{Data: b}
		}
	}
	if err := db.Migrate(ctx, pool, []db.Source{{Name: "core", Files: before}}); err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{0xfb, 0xff, 7, 1}, 8) // gives + and / in base64
	for _, q := range []string{
		`UPDATE login_settings SET oidc_client_secret='GEHEIM-oidc'`,
		`UPDATE directory_settings SET bind_password='plain:v1:GEHEIM-ldap'`,
		`INSERT INTO oidc_states (state_hash, nonce, verifier, next, expires_at) VALUES ('a', 'b', 'GEHEIM-pkce', '/', now())`,
		`INSERT INTO users (email) VALUES ('anna@example.com')`,
		`INSERT INTO sessions (token_hash, user_id, expires_at, oidc_id_token) SELECT 'x', id, now(), 'GEHEIM-token' FROM users`,
		`INSERT INTO mail_outbox (to_addr, subject, body) VALUES ('anna@example.com', 's', 'GEHEIM-mail'), ('anna@example.com', 'sent', '')`,
		`INSERT INTO push_outbox (user_id, to_addr, subject, url, mail_body) SELECT id, email, 's', 'GEHEIM-link', 'GEHEIM-push' FROM users`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO push_keys (private_key, public_key) VALUES ($1, 'p')`, key); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, pool, []db.Source{all}); err != nil {
		t.Fatal(err)
	}
	if n, err := secret.Renew(ctx, pool); err != nil || n != len(secret.Columns) {
		t.Fatalf("encrypted: %d %v", n, err)
	}
	for c, want := range map[secret.Column]string{
		secret.OIDCClientSecret: "GEHEIM-oidc", secret.LDAPBindPassword: "plain:v1:GEHEIM-ldap", secret.OIDCVerifier: "GEHEIM-pkce",
		secret.OIDCIDToken: "GEHEIM-token", secret.MailBody: "GEHEIM-mail", secret.PushMailBody: "GEHEIM-push", secret.PushURL: "GEHEIM-link",
		secret.PushPrivateKey: base64.RawURLEncoding.EncodeToString(key),
	} {
		var stored string
		if err := pool.QueryRow(ctx, `SELECT `+c.Name+` FROM `+c.Table+` WHERE `+c.Name+` <> ''`).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if got, err := c.Open(stored); err != nil || got != want {
			t.Errorf("%s.%s: %q %v", c.Table, c.Name, got, err)
		}
	}
}

// TestSecretsLost: with the statements from the README the program starts
// again after the key was lost.
func TestSecretsLost(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, sql, _ := strings.Cut(string(readme), "```sql\n")
	sql, _, ok := strings.Cut(sql, "```")
	if !ok {
		t.Fatal("no statements in the README")
	}
	e := newEnv(t, true)
	ctx := t.Context()
	for _, c := range secret.Columns {
		if !strings.Contains(sql, c.Table) {
			t.Errorf("README does not mention %s", c.Table)
		}
	}
	if err := mail.Enqueue(ctx, e.pool, "a@example.com", "x", "y"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.push.PublicKey(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`UPDATE mail_outbox SET body='v1:00000000:x'`, `UPDATE push_keys SET private_key='v1:00000000:x'`} {
		if _, err := e.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := secret.Renew(ctx, e.pool); err == nil {
		t.Fatal("started without the key")
	}
	if _, err := e.pool.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
	if _, err := secret.Renew(ctx, e.pool); err != nil {
		t.Fatal(err)
	}
}
