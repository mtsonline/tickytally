package server_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/directory"
	"github.com/mtsonline/tickytally/internal/lists"
	"github.com/mtsonline/tickytally/internal/mail"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/push"
	"github.com/mtsonline/tickytally/internal/secret"
	"github.com/mtsonline/tickytally/internal/server"
	_ "github.com/mtsonline/tickytally/plugins/all"
	"github.com/mtsonline/tickytally/web"
)

// env is a running server on a fresh database.
type env struct {
	t      *testing.T
	srv    *httptest.Server
	pool   *pgxpool.Pool
	auth   *auth.Service
	lists  *lists.Service
	sender *mail.Sender
	push   *push.Service
	mails  string
	dir    *fakeDir // the directory the sync reads (TestDirectorySync)
}

// testKey encrypts the secrets in the test databases.
var testKey = bytes.Repeat([]byte{7}, secret.KeySize)

// newEnv needs TT_TEST_DATABASE_URL (a PostgreSQL user that may create databases).
func newEnv(t *testing.T, registration bool) *env {
	t.Helper()
	admin := os.Getenv("TT_TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("TT_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("tt_test_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(admin)
	u.Path = "/" + name
	pool, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = conn.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		_ = conn.Close(context.Background())
	})
	if err := db.Migrate(ctx, pool, []db.Source{db.CoreSource()}); err != nil {
		t.Fatal(err)
	}
	if err := secret.Use(testKey); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, mails: t.TempDir()}
	e.srv = httptest.NewUnstartedServer(nil)
	_, port, _ := strings.Cut(e.srv.Listener.Addr().String(), ":")
	base, _ := url.Parse("http://localhost:" + port)
	if e.sender, err = mail.NewSender(pool, "file://"+e.mails, "Tickytally <noreply@example.com>", "example.com"); err != nil {
		t.Fatal(err)
	}
	if e.auth, err = auth.New(pool, e.sender, base, registration); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.EnsureRoles(ctx); err != nil {
		t.Fatal(err)
	}
	e.lists = &lists.Service{Pool: pool, BaseURL: base.String()}
	e.push = push.New(pool, base.String())
	e.dir = &fakeDir{}
	s := &server.Server{Auth: e.auth, Lists: e.lists, Web: web.Public(), OpenAPI: web.OpenAPI, Version: "test", Wake: func() {}, Push: e.push,
		Directory: &directory.Service{Pool: pool, Reader: e.dir}}
	e.srv.Config.Handler = s.Handler()
	e.srv.Start()
	t.Cleanup(e.srv.Close)
	return e
}

// client is one browser (own cookie jar).
type client struct {
	e      *env
	hc     *http.Client
	bearer string
	header http.Header // of the last answer
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, hc: &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, body any, out any) int {
	c.e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+"/api/v1"+path, r)
	req.Header.Set("Content-Type", "application/json")
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	} else {
		req.Header.Set("X-Requested-With", "tickytally")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	c.header = res.Header
	data, _ := io.ReadAll(res.Body)
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.e.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, data)
		}
	}
	return res.StatusCode
}

func (c *client) must(method, path string, body any, out any, want int) {
	c.e.t.Helper()
	var raw json.RawMessage
	got := c.do(method, path, body, &raw)
	if got != want {
		c.e.t.Fatalf("%s %s: status %d, want %d: %s", method, path, got, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.e.t.Fatal(err)
		}
	}
}

var linkRe = regexp.MustCompile(`#/login/([\w-]+)`)

// lastLink sends the outbox and returns the newest login token for an address.
func (e *env) lastLink(email string) string {
	e.t.Helper()
	if _, err := e.sender.SendDue(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(e.mails, "*.eml"))
	token := ""
	for _, f := range files {
		b, _ := os.ReadFile(f)
		head, body, _ := strings.Cut(string(b), "\r\n\r\n")
		if !strings.Contains(head, "To: <"+email+">") {
			continue
		}
		dec, _ := io.ReadAll(quotedprintable.NewReader(strings.NewReader(body)))
		if m := linkRe.FindStringSubmatch(string(dec)); m != nil {
			token = m[1]
		}
	}
	return token
}

// mailsTo sends the outbox and returns the decoded bodies of all mails to an address.
func (e *env) mailsTo(email string) []string {
	e.t.Helper()
	if _, err := e.sender.SendDue(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(e.mails, "*.eml"))
	var out []string
	for _, f := range files {
		b, _ := os.ReadFile(f)
		head, body, _ := strings.Cut(string(b), "\r\n\r\n")
		if strings.Contains(head, "To: <"+email+">") {
			dec, _ := io.ReadAll(quotedprintable.NewReader(strings.NewReader(body)))
			out = append(out, string(dec))
		}
	}
	return out
}

// login logs a client in by e-mail link.
func (c *client) login(email string) {
	c.e.t.Helper()
	c.must("POST", "/auth/link", map[string]string{"email": email}, nil, 200)
	tok := c.e.lastLink(email)
	if tok == "" {
		c.e.t.Fatalf("no link mailed to %s", email)
	}
	c.must("POST", "/auth/link/consume", map[string]string{"token": tok}, nil, 200)
}

func (e *env) admin() *client {
	if _, err := e.auth.Bootstrap(context.Background(), "admin@example.com", "Admin"); err != nil {
		e.t.Fatal(err)
	}
	c := e.client()
	c.login("admin@example.com")
	return c
}

func signupList(extra map[string]any) map[string]any {
	l := map[string]any{"type": "signup", "title": "Ausflug", "visibility": "authenticated",
		"columns":  []map[string]any{{"label": "Name", "type": "text", "required": true}, {"label": "Essen", "type": "select", "options": []string{"Fleisch", "Vegetarisch"}}},
		"settings": map[string]any{"per_user_max": 2}}
	for k, v := range extra {
		l[k] = v
	}
	return l
}

func TestLoginLink(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var me struct {
		User  *auth.Principal `json:"user"`
		Admin bool            `json:"admin"`
	}
	a.must("GET", "/me", nil, &me, 200)
	if me.User == nil || me.User.Email != "admin@example.com" || !me.Admin {
		t.Fatalf("me: %+v", me)
	}
	// unknown address without open registration: same answer, but no mail
	c := e.client()
	c.must("POST", "/auth/link", map[string]string{"email": "nobody@example.com"}, nil, 200)
	if e.lastLink("nobody@example.com") != "" {
		t.Fatal("link mailed to unknown address")
	}
	// a link works only once
	c.must("POST", "/auth/link", map[string]string{"email": "admin@example.com"}, nil, 200)
	tok := e.lastLink("admin@example.com")
	c.must("POST", "/auth/link/consume", map[string]string{"token": tok}, nil, 200)
	c.must("POST", "/auth/link/consume", map[string]string{"token": tok}, nil, 400)
	// sent mails keep no body (the link must not stay in the database)
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM mail_outbox WHERE sent_at IS NOT NULL AND body <> ''`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("mail bodies kept: %d %v", n, err)
	}
	// logout ends the session
	c.must("POST", "/auth/logout", nil, nil, 200)
	c.must("GET", "/lists", nil, nil, 401)
	// at most 5 links an hour per address, with the same answer
	for range 7 {
		c.must("POST", "/auth/link", map[string]string{"email": "admin@example.com"}, nil, 200)
	}
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM login_links WHERE email='admin@example.com' AND created_at > now() - interval '1 hour'`).Scan(&n); err != nil || n != 5 {
		t.Fatalf("links in the last hour: %d %v", n, err)
	}
}

func TestCSRF(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/lists", strings.NewReader(`{}`))
	res, err := a.hc.Do(req) // cookie, but no CSRF header
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("without header: %d", res.StatusCode)
	}
	req, _ = http.NewRequest("POST", e.srv.URL+"/api/v1/lists", strings.NewReader(`{}`))
	req.Header.Set("X-Requested-With", "tickytally")
	req.Header.Set("Origin", "https://evil.example.com")
	res, err = a.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("foreign origin: %d", res.StatusCode)
	}
}

func TestSignupFlow(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(nil), &created, 201)

	u := e.client()
	u.login("anna@example.com") // open registration creates the account
	var l lists.List
	u.must("GET", "/lists/"+created.ID, nil, &l, 200)
	if l.CanManage || !l.CanEnter {
		t.Fatalf("rights: %+v", l)
	}
	name, food := l.Columns[0].ID, l.Columns[1].ID
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{food: "Fleisch"}}, nil, 400) // required missing
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{name: "Anna", food: "Fisch"}}, nil, 400)
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{name: "Anna", "x": 1}}, nil, 400)
	var entry struct{ ID int64 }
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{name: "Anna", food: "Fleisch"}}, &entry, 201)
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{name: "=HYPERLINK(1)"}}, nil, 201)
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{name: "Drei"}}, nil, 409) // per_user_max 2

	// another person sees only own entries and may not change Anna's
	b := e.client()
	b.login("bert@example.com")
	var got struct{ Entries []lists.Entry }
	b.must("GET", "/lists/"+created.ID+"/entries", nil, &got, 200)
	if len(got.Entries) != 0 {
		t.Fatalf("bert sees %d entries", len(got.Entries))
	}
	b.must("PUT", fmt.Sprintf("/lists/%s/entries/%d", created.ID, entry.ID), map[string]any{"values": map[string]any{name: "Bert"}}, nil, 403)
	b.must("DELETE", fmt.Sprintf("/lists/%s/entries/%d", created.ID, entry.ID), nil, nil, 403)
	b.must("PUT", "/lists/"+created.ID, signupList(nil), nil, 403)

	// the manager sees all with e-mail; removing a column keeps the values
	a.must("GET", "/lists/"+created.ID+"/entries", nil, &got, 200)
	if len(got.Entries) != 2 || got.Entries[0].Email != "anna@example.com" {
		t.Fatalf("manager view: %+v", got.Entries)
	}
	upd := signupList(map[string]any{"columns": []map[string]any{{"id": food, "label": "Essen", "type": "select", "options": []string{"Fleisch", "Vegetarisch"}}}})
	a.must("PUT", "/lists/"+created.ID, upd, nil, 200)
	var raw []byte
	if err := e.pool.QueryRow(context.Background(), `SELECT "values" FROM entries WHERE id=$1`, entry.ID).Scan(&raw); err != nil || !strings.Contains(string(raw), "Anna") {
		t.Fatalf("value of removed column lost: %s %v", raw, err)
	}
	var edited lists.List
	a.must("GET", "/lists/"+created.ID, nil, &edited, 200)
	if len(edited.Removed) != 1 || edited.Removed[0].ID != name || edited.Removed[0].Label != "Name" {
		t.Fatalf("removed columns: %+v", edited.Removed)
	}
	var seen lists.List
	u.must("GET", "/lists/"+created.ID, nil, &seen, 200)
	if len(seen.Removed) != 0 {
		t.Fatal("participants see removed columns")
	}

	// CSV: formulas are neutralised
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/lists/"+created.ID+"/export.csv?meta=1&sep=semicolon", nil)
	a.must("PUT", "/lists/"+created.ID, signupList(map[string]any{"columns": []map[string]any{
		{"id": name, "label": "Name", "type": "text"}, {"id": food, "label": "Essen", "type": "select", "options": []string{"Fleisch", "Vegetarisch"}}}}), nil, 200)
	res, err := a.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	csv, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(csv), "'=HYPERLINK(1)") || !strings.HasPrefix(string(csv), "\xef\xbb\xbf") {
		t.Fatalf("csv: %d %q", res.StatusCode, csv)
	}
	u.must("GET", "/lists/"+created.ID+"/export.csv", nil, nil, 403)
	a.must("GET", "/lists/"+created.ID, nil, &edited, 200)
	if len(edited.Removed) != 0 {
		t.Fatalf("restored column still removed: %+v", edited.Removed)
	}

	// closed list: no changes by participants
	a.must("PUT", "/lists/"+created.ID, signupList(map[string]any{"closed": true, "columns": []map[string]any{{"id": name, "label": "Name", "type": "text"}}}), nil, 200)
	u.must("DELETE", fmt.Sprintf("/lists/%s/entries/%d", created.ID, entry.ID), nil, nil, 409)

	// delete = trash: list gone for everyone, entries stay stored
	a.must("DELETE", "/lists/"+created.ID, nil, nil, 200)
	u.must("GET", "/lists/"+created.ID, nil, nil, 404)
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM entries`).Scan(&n)
	if n != 2 {
		t.Fatalf("entries after list delete: %d", n)
	}
}

func TestCapacityUnderLoad(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"settings": map[string]any{"capacity": 5, "per_user_max": 1}}), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	clients := make([]*client, 12)
	for i := range clients {
		clients[i] = e.client()
		clients[i].login(fmt.Sprintf("p%d@example.com", i))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for _, c := range clients {
		wg.Add(1)
		go func(c *client) {
			defer wg.Done()
			if c.do("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "x"}}, nil) == 201 {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(c)
	}
	wg.Wait()
	if ok != 5 {
		t.Fatalf("%d entries accepted, capacity 5", ok)
	}
}

func TestVisibilityAndGroups(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var g struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Chor"}, &g, 200)
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{g.ID}}), &created, 201)
	a.must("POST", "/lists", signupList(map[string]any{"visibility": "groups"}), nil, 400)
	a.must("POST", "/lists", signupList(map[string]any{"allow_guests": true}), nil, 400)

	u := e.client()
	u.login("chor@example.com")
	u.must("GET", "/lists/"+created.ID, nil, nil, 404)
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	var uid int64
	for _, x := range users {
		if x.Email == "chor@example.com" {
			uid = x.ID
		}
	}
	a.must("PUT", fmt.Sprintf("/users/%d", uid), map[string]any{"name": "Chor", "groups": []int64{g.ID}}, nil, 200)
	u.must("GET", "/lists/"+created.ID, nil, nil, 200)
	u.must("GET", "/users", nil, nil, 403)
	u.must("POST", "/groups", map[string]any{"name": "x"}, nil, 403)
	a.must("PUT", fmt.Sprintf("/users/%d", uid), map[string]any{"roles": []int64{99999}}, nil, 400)
	// the last admin cannot remove the own admin right
	var me struct{ User auth.Principal }
	a.must("GET", "/me", nil, &me, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", me.User.UserID), map[string]any{"roles": []int64{}}, nil, 409)
	// disabled accounts lose their session, and a link sent before no longer works
	linker := e.client()
	linker.must("POST", "/auth/link", map[string]string{"email": "chor@example.com"}, nil, 200)
	tok := e.lastLink("chor@example.com")
	a.must("PUT", fmt.Sprintf("/users/%d", uid), map[string]any{"disabled": true}, nil, 200)
	u.must("GET", "/lists", nil, nil, 401)
	linker.must("POST", "/auth/link/consume", map[string]string{"token": tok}, nil, 403)
}

func TestGuestSignup(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var pub, closed struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"visibility": "public", "allow_guests": true}), &pub, 201)
	a.must("POST", "/lists", signupList(map[string]any{"visibility": "public"}), &closed, 201)

	anon := e.client()
	var l lists.List
	anon.must("GET", "/lists/"+pub.ID, nil, &l, 200)
	if l.CanEnter {
		t.Fatal("anonymous may enter")
	}
	// no guest link for a list without guest sign-up
	anon.must("POST", "/auth/link", map[string]string{"email": "gast@example.com", "list": closed.ID}, nil, 200)
	if e.lastLink("gast@example.com") != "" {
		t.Fatal("guest link for list without guests")
	}
	anon.must("POST", "/auth/link", map[string]string{"email": "gast@example.com", "list": pub.ID}, nil, 200)
	tok := e.lastLink("gast@example.com")
	anon.must("POST", "/auth/link/consume", map[string]string{"token": tok}, nil, 200)
	anon.must("POST", "/lists/"+pub.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Gast"}}, nil, 201)
	var other lists.List
	anon.must("GET", "/lists/"+closed.ID, nil, &other, 200)
	if other.CanEnter {
		t.Fatal("guest may enter list without guest sign-up")
	}
	// with entries_public, other participants see names, never addresses
	a.must("PUT", "/lists/"+pub.ID, signupList(map[string]any{"visibility": "public", "allow_guests": true, "entries_public": true,
		"columns": []map[string]any{{"id": l.Columns[0].ID, "label": "Name", "type": "text", "required": true}}}), nil, 200)
	other2 := e.client()
	other2.login("admin@example.com")
	other2.must("POST", "/lists/"+pub.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Admin"}}, nil, 201)
	var seen struct{ Entries []lists.Entry }
	anon.must("GET", "/lists/"+pub.ID+"/entries", nil, &seen, 200)
	for _, x := range seen.Entries {
		if x.Email != "" || strings.Contains(x.Name, "admin") || strings.Contains(x.Name, "gast") {
			t.Fatalf("address visible to participant: %+v", x)
		}
	}
	if len(seen.Entries) != 2 {
		t.Fatalf("entries_public: %d entries", len(seen.Entries))
	}
	anon.must("POST", "/lists", signupList(nil), nil, 403)
	anon.must("POST", "/me/apikeys", map[string]string{"name": "x"}, nil, 403)
	var ov []lists.Summary
	anon.must("GET", "/lists", nil, &ov, 200)
	if len(ov) != 1 || ov[0].ID != pub.ID {
		t.Fatalf("guest overview: %+v", ov)
	}
}

func TestAPIKey(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var k struct {
		ID    int64
		Token string
	}
	a.must("POST", "/me/apikeys", map[string]string{"name": "Wiki"}, &k, 201)
	tool := e.client()
	tool.bearer = k.Token
	tool.must("POST", "/lists", signupList(nil), nil, 201) // no CSRF header needed with a key
	tool.bearer = "tt_wrong"
	tool.must("GET", "/lists", nil, nil, 401)
	tool.must("GET", "/site", nil, nil, 401) // refused, not treated as no login
	a.must("DELETE", fmt.Sprintf("/me/apikeys/%d", k.ID), nil, nil, 200)
	tool.bearer = k.Token
	tool.must("GET", "/lists", nil, nil, 401)
	// the change log says what was deleted
	var action, entity string
	if err := e.pool.QueryRow(t.Context(), `SELECT action, entity FROM audit_log WHERE entity_id=$1 AND action LIKE '%.delete'`, k.ID).Scan(&action, &entity); err != nil || action != "apikey.delete" || entity != "api_key" {
		t.Fatalf("log: %s %s %v", action, entity, err)
	}
}

// TestAPIKeyLimits: a key with an end stops working then and cannot create access
// that lasts longer; a key for reading only changes nothing, whatever the route.
func TestAPIKeyLimits(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	type key struct {
		ID    int64
		Token string
	}
	var reads, ends key
	soon := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	a.must("POST", "/me/apikeys", map[string]any{"name": "Alt", "expires_at": time.Now().Add(-time.Minute)}, nil, 400)
	a.must("POST", "/me/apikeys", map[string]any{"name": strings.Repeat("ä", 101)}, nil, 400)
	a.must("POST", "/me/apikeys", map[string]any{"name": strings.Repeat("ä", 100), "read_only": true}, &reads, 201)
	a.must("POST", "/me/apikeys", map[string]any{"name": "Wiki", "expires_at": soon}, &ends, 201)

	tool := e.client()
	tool.bearer = reads.Token
	var l struct{ ID string }
	a.must("POST", "/lists", signupList(nil), &l, 201)
	tool.must("GET", "/lists/"+l.ID, nil, nil, 200)
	tool.must("GET", "/users", nil, nil, 200) // reads with all rights of the person
	doc := map[string]any{}
	if err := json.Unmarshal(web.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, item := range doc["paths"].(map[string]any) {
		for method := range item.(map[string]any) {
			if method == "get" || method == "parameters" {
				continue
			}
			var res struct{ Error struct{ Message string } }
			tool.must(strings.ToUpper(method), regexp.MustCompile(`\{\w+\}`).ReplaceAllString(path, "1"), map[string]any{}, &res, 403)
			if res.Error.Message != "err.api_key_read_only" {
				t.Fatalf("%s %s: %+v", method, path, res)
			}
			n++
		}
	}
	if n < 60 {
		t.Fatalf("only %d writing routes checked", n)
	}

	tool.bearer = ends.Token
	tool.must("DELETE", "/lists/"+l.ID, nil, nil, 200) // writes while it is valid
	for _, path := range []string{"/me/apikeys", "/me/passkeys/begin", "/me/passkeys/finish", "/calendar", "/me/push"} {
		tool.must("POST", path, map[string]any{"name": "ewig"}, nil, 403)
	}
	// nor invitations, accounts, or settings that decide who gets an account
	var open struct{ ID string }
	var gid struct{ ID int64 }
	a.must("POST", "/lists", signupList(nil), &open, 201)
	a.must("POST", "/my-groups", map[string]any{"name": "Chor", "members": []map[string]any{{"email": "bea@example.com"}}}, &gid, 201)
	refused := func(method, path string, body map[string]any) {
		t.Helper()
		var res struct{ Error struct{ Message string } }
		tool.must(method, path, body, &res, 403)
		if res.Error.Message != "err.api_key_lasting" {
			t.Fatalf("%s %s: %+v", method, path, res)
		}
	}
	refused("POST", "/lists/"+open.ID+"/invite", nil)
	refused("POST", "/users", map[string]any{"email": "neu@example.com", "name": "Neu"})
	refused("PUT", "/login-settings", map[string]any{})
	refused("PUT", "/directory", map[string]any{})
	refused("POST", "/my-groups", map[string]any{"name": "Neu", "members": []map[string]any{{"email": "neu@example.com"}}})
	both := map[string]any{"name": "Chor", "members": []map[string]any{{"email": "bea@example.com"}, {"email": "admin@example.com"}}}
	refused("PUT", fmt.Sprintf("/my-groups/%d", gid.ID), both) // the same for an address with an account
	var n2 int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM users WHERE email='neu@example.com'`).Scan(&n2); err != nil || n2 != 0 {
		t.Fatalf("account created: %d %v", n2, err)
	}
	// what gives no access still works: switch off an invitation, rename a group
	a.must("POST", "/lists/"+open.ID+"/invite", nil, nil, 200)
	tool.must("DELETE", "/lists/"+open.ID+"/invite", nil, nil, 200)
	tool.must("PUT", fmt.Sprintf("/my-groups/%d", gid.ID), map[string]any{"name": "Chor 2", "members": []map[string]any{{"email": "bea@example.com"}}}, nil, 200)
	tool.must("POST", "/my-groups", map[string]any{"name": "Leer", "members": []map[string]any{}}, nil, 201)
	var infos []auth.KeyInfo
	a.must("GET", "/me/apikeys", nil, &infos, 200)
	if len(infos) != 2 || !infos[0].ReadOnly || infos[0].Expires != nil || infos[1].ReadOnly || infos[1].Expires == nil || !infos[1].Expires.Equal(soon) || infos[1].Expired || infos[1].LastUsed == nil {
		t.Fatalf("keys: %+v", infos)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE api_keys SET expires_at=now() WHERE id=$1`, ends.ID); err != nil {
		t.Fatal(err)
	}
	var res struct{ Error struct{ Message string } }
	tool.must("GET", "/lists", nil, &res, 401)
	if res.Error.Message != "err.api_key_expired" {
		t.Fatalf("expired: %+v", res)
	}
	a.must("GET", "/me/apikeys", nil, &infos, 200)
	if !infos[1].Expired {
		t.Fatalf("not shown as expired: %+v", infos[1])
	}
}

// TestLastAdminGroup: an administrator only through a group: this group
// cannot be deleted, but any other can.
func TestLastAdminGroup(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var me struct{ User struct{ ID int64 } }
	a.must("GET", "/me", nil, &me, 200)
	var role int64
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM roles WHERE builtin='admin'`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	var admins, other struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Administration", "roles": []int64{role}}, &admins, 200)
	a.must("POST", "/groups", map[string]any{"name": "Chor"}, &other, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", me.User.ID), map[string]any{"name": "Admin", "lang": "de", "groups": []int64{admins.ID, other.ID}, "roles": []int64{}}, nil, 200)
	a.must("DELETE", fmt.Sprintf("/groups/%d", other.ID), nil, nil, 200)
	var refused struct{ Error struct{ Message string } }
	if code := a.do("DELETE", fmt.Sprintf("/groups/%d", admins.ID), nil, &refused); code != 409 || refused.Error.Message != "err.last_admin" {
		t.Fatalf("group of the last admin: %d %+v", code, refused)
	}
	a.must("GET", "/users", nil, nil, 200) // still an administrator
	// a second administrator: now the group can go
	a.must("POST", "/users", map[string]any{"email": "bea@example.com", "name": "Bea", "roles": []int64{role}}, nil, 200)
	a.must("DELETE", fmt.Sprintf("/groups/%d", admins.ID), nil, nil, 200)
}

func TestSecurityHeadersAndStatic(t *testing.T) {
	e := newEnv(t, false)
	res, err := http.Get(e.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Security-Policy"), "script-src 'self'") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers: %d %v", res.StatusCode, res.Header)
	}
	res, err = http.Get(e.srv.URL + "/api/v1/unknown")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("unknown api: %d", res.StatusCode)
	}
}

// TestOpenAPICoversRoutes: every route is described in openapi.json and
// every described operation exists (the description is the contract).
func TestOpenAPICoversRoutes(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, m := range regexp.MustCompile(`"(GET|POST|PUT|DELETE) /api/v1(/[^"]*)"`).FindAllStringSubmatch(string(src), -1) {
		routes[m[1]+" "+m[2]] = true
	}
	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(web.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	described := map[string]bool{}
	for p, ops := range doc.Paths {
		for m := range ops {
			described[strings.ToUpper(m)+" "+p] = true
		}
	}
	for r := range routes {
		if !described[r] {
			t.Errorf("route %s missing in openapi.json", r)
		}
	}
	for r := range described {
		if !routes[r] {
			t.Errorf("openapi.json describes %s, which does not exist", r)
		}
	}
	if len(routes) < 30 {
		t.Fatalf("only %d routes found", len(routes))
	}
}

func TestSchedule(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	future := time.Now().Add(48 * time.Hour).UTC()
	past := time.Now().Add(-time.Minute).UTC()
	var later, expired struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"publish_at": future}), &later, 201)
	a.must("POST", "/lists", signupList(map[string]any{"closes_at": future, "publish_at": future}), nil, 400) // publish must be before close
	a.must("POST", "/lists", signupList(map[string]any{"reminders": []int{60}}), nil, 400)                    // reminders need closes_at
	a.must("POST", "/lists", signupList(map[string]any{"closes_at": future, "reminders": []int{60, 60}}), nil, 400)
	a.must("POST", "/lists", signupList(map[string]any{"closes_at": past}), &expired, 201)
	u := e.client()
	u.login("u@example.com")
	u.must("GET", "/lists/"+later.ID, nil, nil, 404) // not yet published
	var l lists.List
	a.must("GET", "/lists/"+later.ID, nil, &l, 200)
	if l.Published {
		t.Fatal("published too early")
	}
	u.must("GET", "/lists/"+expired.ID, nil, &l, 200)
	if !l.Expired || l.CanEnter {
		t.Fatalf("expired list: %+v", l)
	}
	u.must("POST", "/lists/"+expired.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "x"}}, nil, 409)
}

func TestReminders(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var g struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Team"}, &g, 200)
	closes := time.Now().Add(3 * time.Hour).UTC()
	var created struct{ ID string }
	// 24 h before: already passed when saving -> never sent; 2 h and 30 min: still ahead
	a.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{g.ID}, "closes_at": closes, "reminders": []int{1440, 120, 30}}), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)

	member, entered := e.client(), e.client()
	member.login("member@example.com")
	entered.login("entered@example.com")
	outsider := e.client()
	outsider.login("outsider@example.com")
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	for _, x := range users {
		if x.Email == "member@example.com" || x.Email == "entered@example.com" {
			a.must("PUT", fmt.Sprintf("/users/%d", x.ID), map[string]any{"groups": []int64{g.ID}}, nil, 200)
		}
	}
	entered.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "E"}}, nil, 201)

	// the 24 h reminder was already past when the list was saved: it is never sent
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM list_reminders_sent WHERE minutes=1440`).Scan(&n)
	if n != 1 {
		t.Fatalf("past reminder not marked: %d", n)
	}
	if sent, _ := e.lists.SendReminders(context.Background()); sent != 0 {
		t.Fatalf("reminder sent too early: %d", sent)
	}
	// time passes: the 2 h reminder becomes due, the 30 min one not yet
	if _, err := e.pool.Exec(context.Background(), `UPDATE lists SET closes_at = now() + interval '90 minutes'`); err != nil {
		t.Fatal(err)
	}
	sent, err := e.lists.SendReminders(context.Background())
	if err != nil || sent != 2 {
		t.Fatalf("reminders: %d %v", sent, err)
	}
	if again, _ := e.lists.SendReminders(context.Background()); again != 0 {
		t.Fatalf("reminder sent twice: %d", again)
	}
	reminders := func(to string) (out []string) {
		for _, m := range e.mailsTo(to) {
			if strings.Contains(m, "schließt am") {
				out = append(out, m)
			}
		}
		return out
	}
	m := reminders("member@example.com")
	if len(m) != 1 || !strings.Contains(m[0], "noch nicht") || !strings.Contains(m[0], "/#/l/"+created.ID) {
		t.Fatalf("member mail: %q", m)
	}
	if m := reminders("entered@example.com"); len(m) != 1 || !strings.Contains(m[0], "prüfen und ändern") {
		t.Fatalf("entered mail: %q", m)
	}
	if m := reminders("outsider@example.com"); len(m) != 0 {
		t.Fatalf("outsider got %d mails", len(m))
	}
}

var reviewRe = regexp.MustCompile(`#/review/([\w-]+)`)

func TestReview(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(nil), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	var ae, be struct{ ID int64 }
	anna.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Anna"}}, &ae, 201)
	bert.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Bert"}}, &be, 201)

	anna.must("POST", "/lists/"+created.ID+"/reviews", map[string]any{}, nil, 403)
	var req struct{ Requested int }
	a.must("POST", "/lists/"+created.ID+"/reviews", map[string]any{}, &req, 200)
	if req.Requested != 2 {
		t.Fatalf("requested %d", req.Requested)
	}
	token := func(email string) string {
		ms := e.mailsTo(email)
		m := reviewRe.FindStringSubmatch(ms[len(ms)-1])
		if m == nil {
			t.Fatalf("no review link for %s", email)
		}
		return m[1]
	}
	at := token("anna@example.com")
	anon := e.client() // the link works without login
	var v lists.ReviewView
	anon.must("GET", "/reviews/"+at, nil, &v, 200)
	if len(v.Entries) != 1 || v.Entries[0].Values[l.Columns[0].ID] != "Anna" || v.ConfirmedAt != nil {
		t.Fatalf("review view: %+v", v)
	}
	// Anna's link cannot touch Bert's entry
	anon.must("PUT", fmt.Sprintf("/reviews/%s/entries/%d", at, be.ID), map[string]any{"values": map[string]any{l.Columns[0].ID: "x"}}, nil, 404)
	anon.must("PUT", fmt.Sprintf("/reviews/%s/entries/%d", at, ae.ID), map[string]any{"values": map[string]any{l.Columns[0].ID: "Anna M."}}, nil, 200)
	anon.must("POST", "/reviews/"+at+"/confirm", nil, nil, 200)
	anon.must("GET", "/reviews/wrong-token", nil, nil, 404)

	var rs []lists.ReviewStatus
	a.must("GET", "/lists/"+created.ID+"/reviews", nil, &rs, 200)
	confirmed := 0
	for _, r := range rs {
		if r.ConfirmedAt != nil {
			confirmed++
		}
	}
	if len(rs) != 2 || confirmed != 1 {
		t.Fatalf("review status: %+v", rs)
	}
	anon.must("POST", "/reviews/"+token("bert@example.com")+"/confirm", nil, nil, 200)
	var ov []lists.Summary
	a.must("GET", "/lists", nil, &ov, 200)
	if len(ov) != 1 || !ov[0].Confirmed {
		t.Fatalf("list not shown as confirmed: %+v", ov)
	}
	// a later change by the person needs a new confirmation
	anna.must("PUT", fmt.Sprintf("/lists/%s/entries/%d", created.ID, ae.ID), map[string]any{"values": map[string]any{l.Columns[0].ID: "Anna"}}, nil, 200)
	a.must("GET", "/lists", nil, &ov, 200)
	if ov[0].Confirmed {
		t.Fatal("still confirmed after a change")
	}
	// a new request replaces the old link
	a.must("POST", "/lists/"+created.ID+"/reviews", map[string]any{"user_id": 0}, nil, 200)
	anon.must("GET", "/reviews/"+at, nil, nil, 404)
}

func TestListRoles(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var lead, cash, team struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Leitung"}, &lead, 200)
	a.must("POST", "/groups", map[string]any{"name": "Kasse"}, &cash, 200)
	a.must("POST", "/groups", map[string]any{"name": "Team"}, &team, 200)
	owner, mgr, reader, member := e.client(), e.client(), e.client(), e.client()
	owner.login("owner@example.com")
	mgr.login("mgr@example.com")
	reader.login("reader@example.com")
	member.login("member@example.com")
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	groupsOf := map[string][]int64{"mgr@example.com": {lead.ID}, "reader@example.com": {cash.ID}, "member@example.com": {team.ID}}
	for _, x := range users {
		if g, ok := groupsOf[x.Email]; ok {
			a.must("PUT", fmt.Sprintf("/users/%d", x.ID), map[string]any{"groups": g}, nil, 200)
		}
	}
	var roles []auth.Role
	a.must("GET", "/roles", nil, &roles, 200)
	ids := map[string]int64{}
	for _, r := range roles {
		ids[r.Builtin] = r.ID
	}
	if ids["admin"] == 0 || ids["everyone"] == 0 || ids["co_manage"] == 0 || ids["view"] == 0 {
		t.Fatalf("built-in roles: %+v", roles)
	}
	member.must("GET", "/roles", nil, nil, 403)

	var created struct{ ID string }
	owner.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{team.ID}}), &created, 201)
	path := "/lists/" + created.ID
	var l lists.List
	member.must("GET", path, nil, &l, 200)
	if l.CanManage || l.CanRead || len(l.Perms) != 0 || len(l.GroupIDs) != 0 {
		t.Fatalf("member sees too much: %+v", l)
	}
	member.must("GET", path+"/roles", nil, nil, 403)
	member.must("POST", path+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "M"}}, nil, 201)

	// the owner hands out roles: to a group and to a person by e-mail
	var view lists.RolesView
	owner.must("GET", path+"/roles", nil, &view, 200)
	if len(view.Perms) != 6 || len(view.Roles) != 2 {
		t.Fatalf("owner roles view: %+v", view)
	}
	owner.must("POST", path+"/members", map[string]any{"role_id": ids["co_manage"], "group_id": lead.ID}, nil, 201)
	owner.must("POST", path+"/members", map[string]any{"role_id": ids["co_manage"], "group_id": lead.ID}, nil, 409)
	owner.must("POST", path+"/members", map[string]any{"role_id": ids["view"], "email": "Reader@Example.com"}, nil, 201)
	owner.must("POST", path+"/members", map[string]any{"role_id": ids["view"], "email": "nobody@example.com"}, nil, 400)
	owner.must("POST", path+"/members", map[string]any{"role_id": ids["view"], "email": "member@example.com", "group_id": team.ID}, nil, 400)
	owner.must("POST", path+"/members", map[string]any{"role_id": ids["admin"], "group_id": team.ID}, nil, 400) // global role

	// readers see all entries with e-mail, may export, but change nothing
	var ents struct{ Entries []lists.Entry }
	reader.must("GET", path+"/entries", nil, &ents, 200)
	if len(ents.Entries) != 1 || ents.Entries[0].Email != "member@example.com" {
		t.Fatalf("reader entries: %+v", ents.Entries)
	}
	if code := reader.do("GET", path+"/export.csv", nil, nil); code != 200 {
		t.Fatalf("reader export: %d", code)
	}
	reader.must("GET", path+"/reviews", nil, nil, 200)
	reader.must("POST", path+"/reviews", map[string]any{}, nil, 403)
	reader.must("PUT", path, signupList(nil), nil, 403)
	reader.must("GET", path+"/roles", nil, nil, 403)
	reader.must("DELETE", fmt.Sprintf("%s/entries/%d", path, ents.Entries[0].ID), nil, nil, 403)

	// co-managers change the list and entries, but neither roles nor deletion
	var ml lists.List
	mgr.must("GET", path, nil, &ml, 200)
	if !ml.CanManage || !ml.CanEditAll || ml.CanDelete || ml.CanRoles || len(ml.MyRoles) != 1 || ml.MyRoles[0].Builtin != "co_manage" {
		t.Fatalf("manager rights: %+v", ml)
	}
	mgr.must("PUT", path, signupList(map[string]any{"title": "Neu", "visibility": "groups", "group_ids": []int64{team.ID}}), nil, 200)
	mgr.must("DELETE", path, nil, nil, 403)
	mgr.must("GET", path+"/roles", nil, nil, 403)
	var ov []lists.Summary
	mgr.must("GET", "/lists", nil, &ov, 200)
	if len(ov) != 1 || ov[0].Title != "Neu" || len(ov[0].MyRoles) != 1 {
		t.Fatalf("manager overview: %+v", ov)
	}

	// an own role of the list; nobody hands out more than they have
	var own struct{ ID int64 }
	owner.must("POST", path+"/roles", map[string]any{"name": "Kasse prüfen", "perms": []string{"core.admin"}}, nil, 400)
	owner.must("POST", path+"/roles", map[string]any{"name": "Kasse prüfen", "perms": []string{"core.entries.read", "core.list.roles"}}, &own, 200)
	owner.must("POST", path+"/members", map[string]any{"role_id": own.ID, "group_id": cash.ID}, nil, 201)
	reader.must("GET", path+"/roles", nil, &view, 200)
	if len(view.Roles) != 3 {
		t.Fatalf("reader roles view: %+v", view)
	}
	reader.must("POST", path+"/members", map[string]any{"role_id": ids["co_manage"], "email": "member@example.com"}, nil, 403)
	reader.must("POST", path+"/roles", map[string]any{"name": "Mehr", "perms": []string{"core.list.edit"}}, nil, 403)
	for _, m := range view.Members {
		if m.RoleID == ids["co_manage"] {
			if m.Assignable {
				t.Fatal("reader may remove a stronger role")
			}
			reader.must("DELETE", fmt.Sprintf("%s/members/%d", path, m.ID), nil, nil, 403)
		}
	}
	reader.must("POST", path+"/members", map[string]any{"role_id": ids["view"], "email": "member@example.com"}, nil, 201)
	owner.must("DELETE", fmt.Sprintf("%s/roles/%d", path, own.ID), nil, nil, 200)
	reader.must("GET", path+"/roles", nil, nil, 403)

	// global roles: who may create lists is a role too
	a.must("PUT", fmt.Sprintf("/roles/%d", ids["everyone"]), map[string]any{"perms": []string{}}, nil, 200)
	member.must("POST", "/lists", signupList(nil), nil, 403)
	var creator struct{ ID int64 }
	a.must("POST", "/roles", map[string]any{"name": "Listen anlegen", "scope": "global", "perms": []string{"core.list.edit"}}, nil, 400)
	a.must("POST", "/roles", map[string]any{"name": "Listen anlegen", "scope": "global", "perms": []string{"signup.create"}}, &creator, 200)
	a.must("PUT", fmt.Sprintf("/groups/%d", team.ID), map[string]any{"name": "Team", "roles": []int64{creator.ID}}, nil, 200)
	member.must("POST", "/lists", signupList(nil), nil, 201)
	a.must("PUT", fmt.Sprintf("/groups/%d", team.ID), map[string]any{"name": "Team", "roles": []int64{ids["everyone"]}}, nil, 400)

	// the administration can never lock itself out
	a.must("PUT", fmt.Sprintf("/roles/%d", ids["admin"]), map[string]any{"perms": []string{}}, nil, 409)
	a.must("DELETE", fmt.Sprintf("/roles/%d", ids["admin"]), nil, nil, 409)
	a.must("DELETE", fmt.Sprintf("/roles/%d", creator.ID), nil, nil, 200)
	member.must("POST", "/lists", signupList(nil), nil, 403)
	// e-mail lookups are limited per account
	limited := false
	for i := 0; i < 25 && !limited; i++ {
		limited = owner.do("POST", path+"/members", map[string]any{"role_id": ids["view"], "email": fmt.Sprintf("probe%d@example.com", i)}, nil) == 429
	}
	if !limited {
		t.Fatal("no limit on e-mail lookups")
	}
	owner.must("DELETE", path, nil, nil, 200)
}

func TestExportMine(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(nil), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	u := e.client()
	u.login("anna@example.com")
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Anna A."}}, nil, 201)
	a.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Ada"}}, nil, 201)
	var d lists.MyData
	u.must("GET", "/me/export", nil, &d, 200)
	if d.Account["email"] != "anna@example.com" || len(d.Entries) != 1 || len(d.OwnLists) != 0 || len(d.Sessions) != 1 {
		t.Fatalf("export: %+v", d)
	}
	if v, _ := d.Entries[0]["values"].(map[string]any); v["Name"] != "Anna A." {
		t.Fatalf("entry values: %+v", d.Entries[0])
	}
	raw, _ := json.Marshal(d)
	for _, secret := range []string{"Ada", "token", "credential", "admin@example.com"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("export contains %q: %s", secret, raw)
		}
	}
	var ad lists.MyData
	a.must("GET", "/me/export", nil, &ad, 200)
	if len(ad.OwnLists) != 1 || len(ad.Roles) != 1 || ad.Roles[0]["role"] != "admin" {
		t.Fatalf("admin export: %+v", ad)
	}
	anon := e.client()
	anon.must("GET", "/me/export", nil, nil, 401)
}

func TestDeleteSelf(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	a.must("DELETE", "/me", map[string]string{"confirm": "admin@example.com"}, nil, 409) // last admin
	cols := []map[string]any{{"label": "Name", "type": "text"}, {"label": "Mail", "type": "email"}, {"label": "Essen", "type": "select", "options": []string{"Fleisch", "Fisch"}}}
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"columns": cols, "settings": map[string]any{"per_user_max": 10}}), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	u := e.client()
	u.login("anna@example.com")
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET username='anna' WHERE email='anna@example.com'`); err != nil {
		t.Fatal(err)
	}
	u.must("PUT", "/me", map[string]any{"name": "Anna", "lang": "de", "time_zone": "Europe/Berlin"}, nil, 200)
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Anna A.", l.Columns[1].ID: "anna@example.com", l.Columns[2].ID: "Fisch"}}, nil, 201)
	var own struct{ ID string }
	u.must("POST", "/lists", signupList(nil), &own, 201)
	u.must("DELETE", "/me", map[string]string{"confirm": "bert@example.com"}, nil, 400)
	u.must("DELETE", "/me", map[string]string{"confirm": "anna@example.com"}, nil, 409) // owns a list
	u.must("DELETE", "/lists/"+own.ID, nil, nil, 200)
	u.must("DELETE", "/me", map[string]string{"confirm": " Anna@Example.com "}, nil, 200)
	var after struct{ User *auth.Principal }
	u.must("GET", "/me", nil, &after, 200)
	if after.User != nil {
		t.Fatalf("still logged in: %+v", after.User)
	}

	var got struct{ Entries []lists.Entry }
	a.must("GET", "/lists/"+created.ID+"/entries", nil, &got, 200)
	if len(got.Entries) != 1 {
		t.Fatalf("entries: %+v", got.Entries)
	}
	en := got.Entries[0]
	if !en.Deleted || en.Name != "" || en.Email != "" || len(en.Values) != 1 || en.Values[l.Columns[2].ID] != "Fisch" {
		t.Fatalf("not anonymised: %+v", en)
	}
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM users WHERE email='anna@example.com' OR (kind='deleted' AND (name<>'' OR time_zone<>'' OR username IS NOT NULL))`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("user data left: %d %v", n, err)
	}
	// the address is free again: a new login creates a new, empty account
	u2 := e.client()
	u2.login("anna@example.com")
	var d lists.MyData
	u2.must("GET", "/me/export", nil, &d, 200)
	if len(d.Entries) != 0 {
		t.Fatalf("new account sees old entries: %+v", d.Entries)
	}
	// migration 0029 cleans up accounts deleted earlier, and only those
	fix, err := os.ReadFile("../db/migrations/0029_deleted_username.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET username = CASE kind WHEN 'deleted' THEN 'alt' ELSE 'anna' END WHERE kind='deleted' OR email='anna@example.com'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), string(fix)); err != nil {
		t.Fatal(err)
	}
	var names []string
	if err := e.pool.QueryRow(t.Context(), `SELECT array_agg(username) FROM users WHERE username IS NOT NULL`).Scan(&names); err != nil || len(names) != 1 || names[0] != "anna" {
		t.Fatalf("user names after the migration: %v %v", names, err)
	}
}

func TestListQR(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(nil), &created, 201)
	get := func(c *client) (int, string, string) {
		res, err := c.hc.Get(e.srv.URL + "/api/v1/lists/" + created.ID + "/qr.svg?download=1")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Type"), string(b)
	}
	st, ct, body := get(a)
	if st != 200 || ct != "image/svg+xml" || !strings.HasPrefix(body, "<svg ") || !strings.Contains(body, `<path fill="#000" d="M`) || strings.Contains(body, "<script") {
		t.Fatalf("qr: %d %s %.200s", st, ct, body)
	}
	u := e.client()
	u.login("anna@example.com")
	if st, _, _ := get(u); st != 403 {
		t.Fatalf("not a manager: %d", st)
	}
	if st, _, _ := get(e.client()); st == 200 {
		t.Fatal("anonymous gets the QR code")
	}
}

func TestRetentionAndTrash(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	a := e.admin()
	u := e.client()
	u.login("anna@example.com")
	u.must("GET", "/retention", nil, nil, 403)
	u.must("GET", "/trash", nil, nil, 403)
	var ret lists.Retention
	a.must("GET", "/retention", nil, &ret, 200)
	if ret != (lists.Retention{TrashDays: 30, AuditDays: 365, MailDays: 90}) {
		t.Fatalf("defaults: %+v", ret)
	}
	a.must("PUT", "/retention", map[string]int{"trash_days": 7, "audit_days": 10, "mail_days": 30}, nil, 400)
	a.must("PUT", "/retention", map[string]int{"trash_days": 7, "audit_days": 30, "mail_days": 30}, nil, 200)

	// anna deletes her list and then her account; the admin restores the list and owns it
	var own struct{ ID string }
	u.must("POST", "/lists", signupList(nil), &own, 201)
	var ol lists.List
	u.must("GET", "/lists/"+own.ID, nil, &ol, 200)
	u.must("POST", "/lists/"+own.ID+"/entries", map[string]any{"values": map[string]any{ol.Columns[0].ID: "Anna"}}, nil, 201)
	u.must("DELETE", "/lists/"+own.ID, nil, nil, 200)
	u.must("DELETE", "/me", map[string]string{"confirm": "anna@example.com"}, nil, 200)
	var trash []lists.Trashed
	a.must("GET", "/trash", nil, &trash, 200)
	if len(trash) != 1 || trash[0].ID != own.ID || trash[0].Entries != 1 || trash[0].Owner != "" || trash[0].PurgeAt.Sub(trash[0].DeletedAt) != 7*24*time.Hour {
		t.Fatalf("trash: %+v", trash)
	}
	a.must("POST", "/trash/"+own.ID+"/restore", nil, nil, 200)
	a.must("POST", "/trash/"+own.ID+"/restore", nil, nil, 404)
	var back lists.List
	a.must("GET", "/lists/"+own.ID, nil, &back, 200)
	if !back.IsOwner {
		t.Fatalf("admin is not the owner: %+v", back)
	}

	// purge: old trash with entries, old log, old mails, unused deleted accounts
	a.must("DELETE", "/lists/"+own.ID, nil, nil, 200)
	var keep struct{ ID string }
	a.must("POST", "/lists", signupList(nil), &keep, 201)
	a.must("DELETE", "/lists/"+keep.ID, nil, nil, 200)
	for _, q := range []string{
		`UPDATE lists SET deleted_at = now() - interval '8 days' WHERE public_id='` + own.ID + `'`,
		`INSERT INTO audit_log (at, action, entity) VALUES (now() - interval '31 days', 'old', 'x'), (now(), 'new', 'x')`,
		`INSERT INTO mail_outbox (to_addr, subject, body, sent_at) VALUES ('old@example.com', 's', '', now() - interval '31 days'), ('new@example.com', 's', '', now())`,
		`INSERT INTO mail_outbox (to_addr, subject, body, created_at, attempts) VALUES ('gaveup@example.com', 's', '', now() - interval '31 days', 10), ('waiting@example.com', 's', 'b', now() - interval '31 days', 0)`,
	} {
		if _, err := e.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.lists.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	count := func(q string) int {
		var n int
		if err := e.pool.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM lists WHERE public_id='` + own.ID + `'`); n != 0 {
		t.Fatal("old trash not purged")
	}
	if n := count(`SELECT count(*) FROM lists WHERE public_id='` + keep.ID + `'`); n != 1 {
		t.Fatal("recent trash purged")
	}
	if n := count(`SELECT count(*) FROM audit_log WHERE action IN ('old', 'new')`); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
	if n := count(`SELECT count(*) FROM mail_outbox WHERE to_addr IN ('old@example.com', 'gaveup@example.com')`); n != 0 {
		t.Fatalf("old mails left: %d", n)
	}
	if n := count(`SELECT count(*) FROM mail_outbox WHERE to_addr IN ('new@example.com', 'waiting@example.com')`); n != 2 {
		t.Fatalf("recent or pending mails purged: %d", n)
	}
	if n := count(`SELECT count(*) FROM users WHERE kind='deleted'`); n != 0 {
		t.Fatalf("deleted accounts left: %d", n)
	}
}

func TestBootstrapFirst(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	if made, err := e.auth.BootstrapFirst(ctx, " First@Example.com "); err != nil || !made {
		t.Fatalf("first: %v %v", made, err)
	}
	if made, err := e.auth.BootstrapFirst(ctx, "second@example.com"); err != nil || made {
		t.Fatalf("second: %v %v", made, err)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email IN ('first@example.com', 'second@example.com')`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("users: %d %v", n, err)
	}
	if _, err := e.auth.BootstrapFirst(ctx, "kein-mail"); err != nil {
		t.Fatalf("invalid address must not matter once an admin exists: %v", err)
	}
}

func TestChecklist(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	people := map[string]*client{}
	for _, n := range []string{"anna", "bea", "bert", "carla"} {
		c := e.client()
		c.login(n + "@example.com")
		people[n] = c
	}
	anna, bea, bert, carla := people["anna"], people["bea"], people["bert"], people["carla"]
	newList := func(needed int) string {
		var created struct{ ID string }
		a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Sommerfest", "visibility": "authenticated",
			"columns": []any{}, "settings": map[string]any{"checks_needed": needed}}, &created, 201)
		return created.ID
	}
	id := newList(2)
	var it1, it2 struct{ ID int64 }
	anna.must("POST", "/lists/"+id+"/items", map[string]any{"title": "Saal"}, nil, 403)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"title": "Saal buchen", "assignees": []string{"bea@example.com"}}, &it1, 201)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"title": "  "}, nil, 400)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"title": "x", "assignees": []string{"nobody@example.com"}}, nil, 400)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"title": "Getränke", "description": "=1+1"}, &it2, 201)
	view := func(c *client, lid string) lists.ItemsView {
		var v lists.ItemsView
		c.must("GET", "/lists/"+lid+"/items", nil, &v, 200)
		return v
	}
	item := func(c *client, n int64) lists.Item {
		for _, x := range view(c, id).Items {
			if x.ID == n {
				return x
			}
		}
		t.Fatalf("item %d missing", n)
		return lists.Item{}
	}
	check := func(c *client, lid string, n int64, on bool, want int) {
		c.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", lid, n), map[string]bool{"checked": on}, nil, want)
	}
	// assigned point: only the assignee; one assignee is enough although 2 are needed
	check(anna, id, it1.ID, true, 403)
	check(bea, id, it1.ID, true, 200)
	if x := item(anna, it1.ID); !x.Done || x.Marks != 1 || x.MayCheck || x.ForMe || len(x.Checkers) != 0 || len(x.Assignees) != 1 || x.Assignees[0].Email != "" {
		t.Fatalf("assigned item for anna: %+v", x)
	}
	// two people needed; a third one cannot check a done point, the first may take it back
	check(anna, id, it2.ID, true, 200)
	if x := item(anna, it2.ID); x.Done || !x.Mine || !x.MayCheck {
		t.Fatalf("one of two: %+v", x)
	}
	check(bert, id, it2.ID, true, 200)
	check(carla, id, it2.ID, true, 409)
	if x := item(a, it2.ID); !x.Done || x.Marks != 2 || len(x.Checkers) != 2 || x.Checkers[0].Email != "anna@example.com" {
		t.Fatalf("manager view: %+v", x)
	}
	check(anna, id, it2.ID, false, 200)
	if v := view(carla, id); v.Done != 1 || v.Total != 2 || v.Needed != 2 {
		t.Fatalf("progress: %d/%d", v.Done, v.Total)
	}
	// entries are refused, comments, order
	anna.must("POST", "/lists/"+id+"/entries", map[string]any{"values": map[string]any{}}, nil, 409)
	var cm struct{ ID int64 }
	anna.must("POST", fmt.Sprintf("/lists/%s/items/%d/comments", id, it2.ID), map[string]string{"body": "Ich bringe Saft."}, &cm, 201)
	anna.must("POST", fmt.Sprintf("/lists/%s/items/%d/comments", id, it2.ID), map[string]string{"body": " "}, nil, 400)
	bert.must("DELETE", fmt.Sprintf("/lists/%s/comments/%d", id, cm.ID), nil, nil, 403)
	if x := item(bert, it2.ID); len(x.Comments) != 1 || x.Comments[0].CanDelete || x.Comments[0].Author.Name != "" && x.Comments[0].Author.Email != "" {
		t.Fatalf("comment for bert: %+v", x.Comments)
	}
	a.must("PUT", fmt.Sprintf("/lists/%s/items/order", id), map[string]any{"ids": []int64{it2.ID}}, nil, 200) // left out: keeps its order after
	if v := view(a, id); v.Items[0].ID != it2.ID {
		t.Fatalf("order: %+v", v.Items)
	}
	a.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, it1.ID), map[string]any{"title": "Saal buchen", "assignees": []string{}}, nil, 200)
	if x := item(anna, it1.ID); !x.ForMe || len(x.Assignees) != 0 {
		t.Fatalf("unassigned: %+v", x)
	}
	// overview and export
	var ov []lists.Summary
	carla.must("GET", "/lists", nil, &ov, 200)
	if len(ov) != 1 || ov[0].Progress == nil || ov[0].Progress.Total != 2 {
		t.Fatalf("overview: %+v", ov)
	}
	res, err := a.hc.Get(e.srv.URL + "/api/v1/lists/" + id + "/export.csv")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(raw), "Getränke") || !strings.Contains(string(raw), "'=1+1") || !strings.Contains(string(raw), "bea@example.com") {
		t.Fatalf("csv: %s", raw)
	}

	// each person for themselves: assigned points count only for the assignees
	own := newList(0)
	var p1, p2 struct{ ID int64 }
	a.must("POST", "/lists/"+own+"/items", map[string]any{"title": "Unterlagen abgeben"}, &p1, 201)
	a.must("POST", "/lists/"+own+"/items", map[string]any{"title": "Schlüssel", "assignees": []string{"bea@example.com"}}, &p2, 201)
	check(anna, own, p1.ID, true, 200)
	check(bert, own, p1.ID, true, 200)
	if v := view(anna, own); v.Done != 1 || v.Total != 1 {
		t.Fatalf("anna personal: %+v", v)
	}
	if v := view(bea, own); v.Done != 0 || v.Total != 2 {
		t.Fatalf("bea personal: %+v", v)
	}

	// data export and account deletion: comments go, checks stay anonymous
	var d lists.MyData
	anna.must("GET", "/me/export", nil, &d, 200)
	if len(d.Checks) != 1 || len(d.Comments) != 1 {
		t.Fatalf("export: %+v %+v", d.Checks, d.Comments)
	}
	anna.must("DELETE", "/me", map[string]string{"confirm": "anna@example.com"}, nil, 200)
	if x := item(a, it2.ID); len(x.Comments) != 0 {
		t.Fatalf("comment of deleted account: %+v", x.Comments)
	}
	var marks []lists.Item
	for _, x := range view(a, own).Items {
		marks = append(marks, x)
	}
	if marks[0].Marks != 2 || !marks[0].Checkers[0].Deleted || marks[0].Checkers[0].Name != "" || marks[0].Checkers[0].Email != "" {
		t.Fatalf("anonymous check: %+v", marks[0].Checkers)
	}
	a.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", own, p1.ID), nil, nil, 200)
	a.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", own, p1.ID), nil, nil, 404)
}

func TestDateFinding(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	var created struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "dates", "title": "Probe, Frühling", "description": "Bitte\nantworten",
		"visibility": "authenticated", "columns": []any{}}, &created, 201)
	id := created.ID
	t1 := time.Date(2030, 5, 6, 17, 0, 0, 0, time.UTC)
	var d1, d2 struct{ ID int64 }
	a.must("POST", "/lists/"+id+"/items", map[string]any{"title": ""}, nil, 400)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"starts_at": t1, "ends_at": t1.Add(-time.Hour)}, nil, 400)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"starts_at": t1.Add(24 * time.Hour), "title": "Saal 2"}, &d2, 201)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"starts_at": t1, "ends_at": t1.Add(2 * time.Hour)}, &d1, 201)
	ans := func(c *client, n int64, v string, want int) {
		c.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", id, n), map[string]string{"answer": v}, nil, want)
	}
	ans(anna, d1.ID, "yes", 200)
	ans(anna, d2.ID, "maybe", 200)
	ans(bert, d1.ID, "yes", 200)
	ans(bert, d2.ID, "no", 200)
	ans(bert, d2.ID, "later", 400)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", id, d1.ID), map[string]bool{"checked": true}, nil, 400)
	var v lists.ItemsView
	anna.must("GET", "/lists/"+id+"/items", nil, &v, 200)
	if v.Model != "dates" || len(v.Items) != 2 || v.Items[0].ID != d1.ID || !v.Items[0].Best || v.Items[1].Best ||
		v.Items[0].Yes != 2 || v.Items[1].Maybe != 1 || v.Items[1].No != 1 || v.Items[1].MyAnswer != "maybe" || len(v.Items[0].Checkers) != 1 {
		t.Fatalf("view: %+v", v)
	}
	anna.must("POST", "/lists/"+id+"/choose", map[string]int64{"item": d1.ID}, nil, 403)
	a.must("POST", "/lists/"+id+"/choose", map[string]int64{"item": d1.ID}, nil, 200)
	ans(anna, d2.ID, "yes", 409)
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE subject LIKE 'Termin festgelegt%' AND ics LIKE '%DTSTART:20300506T170000Z%' AND ics LIKE '%DTEND:20300506T190000Z%'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("mails with calendar file: %d %v", n, err)
	}
	res, err := anna.hc.Get(e.srv.URL + "/api/v1/lists/" + id + "/event.ics")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(raw), `SUMMARY:Probe\, Frühling`) || !strings.Contains(string(raw), `DESCRIPTION:Bitte\nantworten`) || strings.Contains(string(raw), "\r\n\r\n") {
		t.Fatalf("ics: %d %s", res.StatusCode, raw)
	}
	a.must("POST", "/lists/"+id+"/choose", map[string]int64{"item": 0}, nil, 200)
	ans(anna, d2.ID, "", 200)
	anna.must("GET", "/lists/"+id+"/event.ics", nil, nil, 404)
}

func TestPoll(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	mk := func(set map[string]any) string {
		var c struct{ ID string }
		a.must("POST", "/lists", map[string]any{"type": "poll", "title": "Ausflug", "visibility": "authenticated",
			"entries_public": true, "columns": []any{}, "settings": set}, &c, 201)
		return c.ID
	}
	add := func(id, title string) int64 {
		var it struct{ ID int64 }
		a.must("POST", "/lists/"+id+"/items", map[string]any{"title": title}, &it, 201)
		return it.ID
	}
	vote := func(c *client, id string, n int64, on bool, want int) {
		c.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", id, n), map[string]bool{"checked": on}, nil, want)
	}
	view := func(c *client, id string) lists.ItemsView {
		var v lists.ItemsView
		c.must("GET", "/lists/"+id+"/items", nil, &v, 200)
		return v
	}
	// one answer, results after the end, anonymous
	id := mk(map[string]any{"multiple": false, "results_after_close": true, "anonymous": true})
	o1, o2 := add(id, "Berg"), add(id, "See")
	anna.must("POST", "/lists/"+id+"/entries", map[string]any{"values": map[string]any{}}, nil, 409)
	vote(anna, id, o1, true, 200)
	vote(anna, id, o2, true, 200) // replaces Berg
	vote(bert, id, o2, true, 200)
	anna.must("POST", fmt.Sprintf("/lists/%s/items/%d/comments", id, o2), map[string]string{"body": "hi"}, nil, 400)
	v := view(anna, id)
	if v.Model != "poll" || !v.ResultsHidden || !v.Anonymous || v.Multiple || v.Voters != 0 || v.Items[0].Yes != 0 || v.Items[1].Yes != 0 ||
		len(v.Items[0].Checkers) != 0 || len(v.Items[1].Checkers) != 1 || v.Items[1].Best {
		t.Fatalf("hidden view: %+v", v)
	}
	v = view(a, id)
	if v.ResultsHidden || v.Voters != 2 || v.Items[0].Yes != 0 || v.Items[1].Yes != 2 || !v.Items[1].Best || len(v.Items[1].Checkers) != 2 || v.Items[1].Checkers[0].Email == "" {
		t.Fatalf("manager view: %+v", v)
	}
	a.must("PUT", "/lists/"+id, map[string]any{"type": "poll", "title": "Ausflug", "visibility": "authenticated", "entries_public": true,
		"columns": []any{}, "closed": true, "settings": map[string]any{"multiple": false, "results_after_close": true, "anonymous": true}}, nil, 200)
	vote(bert, id, o1, true, 403)
	v = view(anna, id)
	if v.ResultsHidden || v.Voters != 2 || v.Items[1].Yes != 2 || !v.Items[1].Best {
		t.Fatalf("closed view: %+v", v)
	}
	if len(v.Items[1].Checkers) != 1 { // anonymous: only the own vote has a name
		t.Fatalf("anonymous poll shows other names: %+v", v.Items[1].Checkers)
	}
	// several answers, results right away, with names
	id = mk(map[string]any{"multiple": true})
	o1, o2 = add(id, "Berg"), add(id, "See")
	vote(anna, id, o1, true, 200)
	vote(anna, id, o2, true, 200)
	vote(bert, id, o2, true, 200)
	v = view(bert, id)
	if v.ResultsHidden || !v.Multiple || v.Voters != 2 || v.Items[0].Yes != 1 || v.Items[1].Yes != 2 || len(v.Items[1].Checkers) != 2 || !v.Items[1].Best || v.Items[0].Best {
		t.Fatalf("multiple view: %+v", v)
	}
	vote(anna, id, o2, false, 200)
	if v = view(bert, id); v.Items[1].Yes != 1 || v.Voters != 2 {
		t.Fatalf("after unvote: %+v", v)
	}
}

func TestInvite(t *testing.T) {
	e := newEnv(t, false) // registration closed
	a := e.admin()
	var inv, other struct{ ID string }
	var g struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Chor"}, &g, 200)
	a.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{g.ID}}), &inv, 201)
	a.must("POST", "/lists", signupList(nil), &other, 201) // all logged-in (full) accounts
	var l lists.List
	a.must("GET", "/lists/"+inv.ID, nil, &l, 200)
	if l.Invite != "" {
		t.Fatal("invitation link without asking")
	}
	var res struct{ Invite string }
	a.must("POST", "/lists/"+inv.ID+"/invite", nil, &res, 200)
	if len(res.Invite) < 20 {
		t.Fatalf("token: %q", res.Invite)
	}
	tok := res.Invite

	// someone without account: info, then registration through the link
	anon := e.client()
	var info lists.InviteInfo
	anon.must("POST", "/invite", map[string]string{"list": inv.ID, "token": tok}, &info, 200)
	if info.Title != "Ausflug" {
		t.Fatalf("info: %+v", info)
	}
	anon.must("POST", "/invite", map[string]string{"list": inv.ID, "token": tok + "x"}, nil, 404)
	anon.must("POST", "/invite", map[string]string{"list": other.ID, "token": tok}, nil, 404)
	anon.must("POST", "/auth/link", map[string]string{"email": "neu@example.com", "list": inv.ID, "invite": "falsch-falsch-falsch-falsch"}, nil, 404)
	anon.must("POST", "/auth/link", map[string]string{"email": "neu@example.com"}, nil, 200)
	if e.lastLink("neu@example.com") != "" {
		t.Fatal("registration without invitation")
	}
	anon.must("POST", "/auth/link", map[string]string{"email": "neu@example.com", "list": inv.ID, "invite": tok}, nil, 200)
	anon.must("POST", "/auth/link/consume", map[string]string{"token": e.lastLink("neu@example.com")}, nil, 200)
	var me struct{ User struct{ Kind string } }
	anon.must("GET", "/me", nil, &me, 200)
	if me.User.Kind != "guest" {
		t.Fatalf("kind %q", me.User.Kind)
	}
	anon.must("GET", "/lists/"+inv.ID, nil, &l, 200)
	if !l.Invited || !l.CanEnter || l.Invite != "" {
		t.Fatalf("invited list: %+v", l)
	}
	anon.must("POST", "/lists/"+inv.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Neu"}}, nil, 201)
	// only the own lists, not the lists of all logged-in accounts
	anon.must("GET", "/lists/"+other.ID, nil, nil, 404)
	var ov []lists.Summary
	anon.must("GET", "/lists", nil, &ov, 200)
	if len(ov) != 1 || ov[0].ID != inv.ID {
		t.Fatalf("overview: %+v", ov)
	}

	// a full account joins a group list through the link
	a.must("POST", "/users", map[string]any{"email": "bert@example.com", "name": "Bert"}, nil, 200)
	bert := e.client()
	bert.login("bert@example.com")
	bert.must("GET", "/lists/"+inv.ID, nil, nil, 404)
	bert.must("POST", "/lists/"+inv.ID+"/join", map[string]string{"token": tok}, nil, 200)
	bert.must("GET", "/lists/"+inv.ID, nil, &l, 200)
	if !l.CanEnter {
		t.Fatal("joined account may not enter")
	}

	// renewing makes the old link invalid; existing invitations stay
	a.must("POST", "/lists/"+inv.ID+"/invite", nil, &res, 200)
	if res.Invite == tok {
		t.Fatal("token not renewed")
	}
	anon.must("POST", "/invite", map[string]string{"list": inv.ID, "token": tok}, nil, 404)
	anon.must("GET", "/lists/"+inv.ID, nil, nil, 200)
	bert.must("POST", "/lists/"+inv.ID+"/invite", nil, nil, 403)
	a.must("DELETE", "/lists/"+inv.ID+"/invite", nil, nil, 200)
	anon.must("POST", "/invite", map[string]string{"list": inv.ID, "token": res.Invite}, nil, 404)
	var mine lists.MyData
	anon.must("GET", "/me/export", nil, &mine, 200)
	if len(mine.Invited) != 1 {
		t.Fatalf("export: %+v", mine.Invited)
	}
}

func TestRemindNow(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var g struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Chor"}, &g, 200)
	for _, m := range []string{"anna", "bert"} {
		a.must("POST", "/users", map[string]any{"email": m + "@example.com", "name": m, "groups": []int64{g.ID}}, nil, 200)
	}
	for _, m := range []string{"carl", "dora"} {
		a.must("POST", "/users", map[string]any{"email": m + "@example.com", "name": m}, nil, 200)
	}
	var roles []auth.Role
	a.must("GET", "/roles", nil, &roles, 200)
	ids := map[string]int64{}
	for _, r := range roles {
		ids[r.Builtin] = r.ID
	}
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{g.ID}}), &created, 201)
	path := "/lists/" + created.ID
	a.must("POST", path+"/members", map[string]any{"role_id": ids["view"], "email": "carl@example.com"}, nil, 201)
	a.must("POST", path+"/members", map[string]any{"role_id": ids["co_manage"], "email": "dora@example.com"}, nil, 201)
	var inv struct{ Invite string }
	a.must("POST", path+"/invite", nil, &inv, 200)
	gast := e.client()
	gast.must("POST", "/auth/link", map[string]string{"email": "gast@example.com", "list": created.ID, "invite": inv.Invite}, nil, 200)
	gast.must("POST", "/auth/link/consume", map[string]string{"token": e.lastLink("gast@example.com")}, nil, 200)
	bert := e.client()
	bert.login("bert@example.com")
	var l lists.List
	bert.must("GET", path, nil, &l, 200)
	bert.must("POST", path+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Bert"}}, nil, 201)
	bert.must("POST", path+"/remind", nil, nil, 403)

	var res struct{ Sent int }
	a.must("POST", path+"/remind", nil, &res, 200)
	if res.Sent != 3 {
		rows, _ := e.pool.Query(context.Background(), `SELECT to_addr FROM mail_outbox WHERE subject=$1`, "Erinnerung: Ausflug")
		to, _ := pgx.CollectRows(rows, pgx.RowTo[string])
		t.Fatalf("sent %d, want 3 (anna, carl, gast): %v", res.Sent, to)
	}
	rows, err := e.pool.Query(context.Background(), `SELECT to_addr FROM mail_outbox WHERE subject='Erinnerung: Ausflug' ORDER BY to_addr`)
	if err != nil {
		t.Fatal(err)
	}
	to, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || strings.Join(to, ",") != "anna@example.com,carl@example.com,gast@example.com" {
		t.Fatalf("recipients %v %v", to, err)
	}
	a.must("POST", path+"/remind", nil, nil, 409) // once per hour

	var cl struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Aufgaben", "visibility": "authenticated", "columns": []any{}}, &cl, 201)
	a.must("POST", "/lists/"+cl.ID+"/remind", nil, nil, 400)
}

func TestNotifications(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	count := func(subject, to string) int {
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE subject=$1 AND to_addr=$2`, subject, to).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// assignment in a checklist: mail once to the newly assigned person, not to oneself
	var cl struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Aufgaben", "visibility": "authenticated", "columns": []any{}}, &cl, 201)
	var it struct{ ID int64 }
	a.must("POST", "/lists/"+cl.ID+"/items", map[string]any{"title": "Beamer", "assignees": []string{"anna@example.com", "admin@example.com"}}, &it, 201)
	a.must("PUT", fmt.Sprintf("/lists/%s/items/%d", cl.ID, it.ID), map[string]any{"title": "Beamer", "assignees": []string{"anna@example.com"}}, nil, 200)
	if n := count("Dir zugewiesen: Beamer", "anna@example.com"); n != 1 {
		t.Fatalf("assignment mails to anna: %d", n)
	}
	if n := count("Dir zugewiesen: Beamer", "admin@example.com"); n != 0 {
		t.Fatalf("assignment mail to oneself: %d", n)
	}
	// poll end: everyone who voted hears about it once
	var poll struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "poll", "title": "Ausflug", "visibility": "authenticated", "columns": []any{}, "settings": map[string]any{}}, &poll, 201)
	var o struct{ ID int64 }
	a.must("POST", "/lists/"+poll.ID+"/items", map[string]any{"title": "Berg"}, &o, 201)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", poll.ID, o.ID), map[string]bool{"checked": true}, nil, 200)
	if _, err := e.lists.SendReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count("Abstimmung beendet: Ausflug", "anna@example.com"); n != 0 {
		t.Fatal("poll result mail before the end")
	}
	a.must("PUT", "/lists/"+poll.ID, map[string]any{"type": "poll", "title": "Ausflug", "visibility": "authenticated", "columns": []any{}, "settings": map[string]any{}, "closed": true}, nil, 200)
	for range 2 {
		if _, err := e.lists.SendReminders(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := count("Abstimmung beendet: Ausflug", "anna@example.com"); n != 1 {
		t.Fatalf("poll result mails: %d", n)
	}
	if n := count("Abstimmung beendet: Ausflug", "admin@example.com"); n != 0 {
		t.Fatal("poll result mail to someone who did not vote")
	}
}

func TestMailTemplates(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	anna.must("GET", "/mail-templates", nil, nil, 403)
	anna.must("PUT", "/mail-templates/login/de", map[string]string{"subject": "S", "body": "{{link}}"}, nil, 403)
	var all []lists.MailTemplate
	a.must("GET", "/mail-templates", nil, &all, 200)
	if len(all) != 2*len(mailtpl.Kinds) || all[0].Key != "login" || all[0].Custom || all[0].Text != all[0].Default {
		t.Fatalf("templates: %+v", all)
	}
	a.must("PUT", "/mail-templates/login/de", map[string]string{"subject": "S", "body": "ohne Link"}, nil, 400)
	a.must("PUT", "/mail-templates/login/de", map[string]string{"subject": "S", "body": "{{title}} {{link}}"}, nil, 400)
	a.must("PUT", "/mail-templates/nope/de", map[string]string{"subject": "S", "body": "{{link}}"}, nil, 404)
	a.must("PUT", "/mail-templates/login/fr", map[string]string{"subject": "S", "body": "{{link}}"}, nil, 404)
	a.must("PUT", "/mail-templates/login/de", map[string]string{"subject": "Willkommen bei {{nope}}", "body": "{{link}}"}, nil, 400)
	a.must("PUT", "/mail-templates/login/de", map[string]string{"subject": "Dein Zugang zum Verein", "body": "Servus,\n\n{{link}}\n\nDein Verein\n"}, nil, 200)
	a.must("PUT", "/mail-templates/review/de", map[string]string{"subject": "Prüfen: {{title}}", "body": "{{title}}: {{link}}"}, nil, 200)

	// the changed text is used, and logging in still works with it
	bea := e.client()
	bea.login("bea@example.com")
	var subj string
	if err := e.pool.QueryRow(ctx, `SELECT subject FROM mail_outbox WHERE to_addr='bea@example.com' ORDER BY id DESC LIMIT 1`).Scan(&subj); err != nil {
		t.Fatal(err)
	}
	if subj != "Dein Zugang zum Verein" {
		t.Fatalf("login mail: %q", subj)
	}
	subj, body, err := mailtpl.Render(ctx, e.pool, "review", "de", "anna@example.com", map[string]string{"title": "{{link}} Fest\r\n", "link": "L"})
	if err != nil || subj != "Prüfen: {{link}} Fest" || body != "{{link}} Fest\r\n: L" {
		t.Fatalf("review: %q %q %v", subj, body, err)
	}
	// English still uses the default; lines of empty values are dropped
	_, body, err = mailtpl.Render(ctx, e.pool, "remind_now", "en", "anna@example.com", map[string]string{"owner": "Ann", "title": "T", "status": "You have not voted yet.", "link": "L"})
	if err != nil || body != "Hello,\n\nAnn reminds you of the list \"T\": You have not voted yet.\n\nL\n" {
		t.Fatalf("remind_now: %q %v", body, err)
	}
	// common placeholders: name and address of the recipient, name of the app
	a.must("PUT", "/mail-templates/poll_ended/en", map[string]string{"subject": "{{site}}: {{title}}", "body": "Hi {{name}} ({{email}}), {{link}}"}, nil, 200)
	a.must("PUT", "/me", map[string]any{"name": "Ada Admin"}, nil, 200)
	subj, body, err = mailtpl.Render(ctx, e.pool, "poll_ended", "en", "admin@example.com", map[string]string{"title": "T", "link": "L"})
	if err != nil || subj != "Tickytally: T" || body != "Hi Ada Admin (admin@example.com), L" {
		t.Fatalf("common vars: %q %q %v", subj, body, err)
	}
	a.must("PUT", "/mail-templates/login/en", map[string]string{"subject": "Login", "body": "{{link}} {{expires}}"}, nil, 200)
	a.must("PUT", "/mail-templates/login/en", map[string]string{"subject": "Login", "body": "{{link}} {{owner}}"}, nil, 400)
	a.must("DELETE", "/mail-templates/login/en", nil, nil, 200)
	a.must("DELETE", "/mail-templates/poll_ended/en", nil, nil, 200)
	a.must("GET", "/mail-templates", nil, &all, 200)
	if !all[0].Custom || all[0].Text.Subject != "Dein Zugang zum Verein" || all[1].Custom {
		t.Fatalf("after save: %+v", all[:2])
	}

	// reset brings back the default; both changes are in the change log
	a.must("DELETE", "/mail-templates/login/de", nil, nil, 200)
	a.must("GET", "/mail-templates", nil, &all, 200)
	if all[0].Custom || all[0].Text != all[0].Default {
		t.Fatalf("after reset: %+v", all[0])
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('mailtpl.save','mailtpl.reset')`).Scan(&n); err != nil || n != 7 { // 3 + 2 saves and 2 resets of the placeholder check
		t.Fatalf("audit: %d %v", n, err)
	}
}

func TestBranding(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	anna.must("PUT", "/branding", map[string]string{"name": "X"}, nil, 403)
	anna.must("PUT", "/branding/logo", map[string]string{"data": ""}, nil, 403)
	a.must("PUT", "/branding", map[string]string{"accent": "blue"}, nil, 400)
	a.must("PUT", "/branding", map[string]string{"accent": "#ffff00"}, nil, 400)      // too light on white
	a.must("PUT", "/branding", map[string]string{"accent_dark": "#202020"}, nil, 400) // too dark on dark
	a.must("PUT", "/branding", map[string]string{"name": strings.Repeat("x", 61)}, nil, 400)
	a.must("PUT", "/branding", map[string]string{"name": "  Musikverein   Dorf ", "accent": "#005A32", "accent_dark": "#9be7b4"}, nil, 200)
	var site struct {
		Brand      map[string]any `json:"brand"`
		BrandName  string         `json:"brand_name"`
		ThemeColor string         `json:"theme_color"`
	}
	anna.must("GET", "/site", nil, &site, 200)
	if site.BrandName != "Musikverein Dorf" || site.ThemeColor != "#005a32" || site.Brand["logo"] != float64(0) {
		t.Fatalf("site: %+v", site)
	}
	get := func(path string) (int, string, []byte) {
		res, err := http.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Type"), b
	}
	if code, ct, css := get("/theme.css"); code != 200 || !strings.HasPrefix(ct, "text/css") || !strings.Contains(string(css), "--accent: #005a32;") {
		t.Fatalf("theme.css: %d %s %s", code, ct, css)
	}
	if code, _, _ := get("/logo.png"); code != 404 {
		t.Fatalf("logo without upload: %d", code)
	}

	// logo: only real PNG/JPEG within the limits; it is stored again as PNG
	pngOf := func(w, h int) string {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(buf.Bytes())
	}
	a.must("PUT", "/branding/logo", map[string]string{"data": base64.StdEncoding.EncodeToString([]byte("<svg onload=alert(1)>"))}, nil, 400)
	a.must("PUT", "/branding/logo", map[string]string{"data": "kein base64"}, nil, 400)
	a.must("PUT", "/branding/logo", map[string]string{"data": pngOf(2000, 20)}, nil, 400)
	a.must("PUT", "/branding/logo", map[string]string{"data": pngOf(64, 32)}, nil, 200)
	code, ct, img := get("/logo.png")
	if code != 200 || ct != "image/png" {
		t.Fatalf("logo: %d %s", code, ct)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(img)); err != nil || cfg.Width != 64 || cfg.Height != 32 {
		t.Fatalf("logo image: %+v %v", cfg, err)
	}
	anna.must("GET", "/site", nil, &site, 200)
	if site.Brand["logo"] != float64(1) {
		t.Fatalf("logo version: %+v", site.Brand)
	}
	a.must("DELETE", "/branding/logo", nil, nil, 200)
	if code, _, _ := get("/logo.png"); code != 404 {
		t.Fatalf("logo after delete: %d", code)
	}
	// back to the defaults
	a.must("PUT", "/branding", map[string]string{"name": "", "accent": "", "accent_dark": ""}, nil, 200)
	anna.must("GET", "/site", nil, &site, 200)
	if site.BrandName != "Tickytally" || site.ThemeColor != "#2f2a8f" {
		t.Fatalf("defaults: %+v", site)
	}
}

func TestPrivateGroups(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	uid := map[string]int64{}
	for _, u := range users {
		uid[u.Email] = u.ID
	}
	var role struct{ ID int64 }
	a.must("POST", "/roles", map[string]any{"name": "Eigene Gruppen", "scope": "global", "perms": []string{"core.groups.own", "signup.create"}}, &role, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", uid["anna@example.com"]), map[string]any{"name": "Anna", "lang": "de", "groups": []int64{}, "roles": []int64{role.ID}}, nil, 200)
	anna.login("anna@example.com") // new permissions

	bert.must("POST", "/my-groups", map[string]any{"name": "Meins", "members": []any{}}, nil, 403)
	anna.must("POST", "/my-groups", map[string]any{"name": "Chor", "members": []map[string]string{{"email": "kein mail"}}}, nil, 400)
	var chor struct{ ID int64 }
	anna.must("POST", "/my-groups", map[string]any{"name": "Chor", "members": []map[string]string{
		{"email": "Carl@Example.com", "name": "Carl"}, {"email": "bert@example.com"}, {"email": "anna@example.com"}}}, &chor, 201)
	anna.must("POST", "/my-groups", map[string]any{"name": "chor", "members": []any{}}, nil, 409)
	mails := func(to string) int {
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE to_addr=$1 AND subject='Du bist in der Gruppe „Chor“'`, to).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if mails("carl@example.com") != 1 || mails("bert@example.com") != 1 || mails("anna@example.com") != 0 {
		t.Fatal("group mails")
	}
	var kind string
	if err := e.pool.QueryRow(ctx, `SELECT kind FROM users WHERE email='carl@example.com'`).Scan(&kind); err != nil || kind != "guest" {
		t.Fatalf("new member account: %q %v", kind, err)
	}

	// only the owner (and admins) see and use the private group
	var gs []auth.Group
	bert.must("GET", "/groups", nil, &gs, 200)
	for _, g := range gs {
		if g.ID == chor.ID {
			t.Fatal("bert sees anna's private group")
		}
	}
	anna.must("GET", "/groups", nil, &gs, 200)
	if len(gs) != 1 || !gs[0].Private || gs[0].Owner != "" {
		t.Fatalf("anna's groups: %+v", gs)
	}
	bert.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{chor.ID}}), nil, 400)
	a.must("PUT", fmt.Sprintf("/groups/%d", chor.ID), map[string]any{"name": "Chor", "roles": []int64{role.ID}}, nil, 400)

	// members belong to the list, also with a restricted account
	var l struct{ ID string }
	anna.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{chor.ID}}), &l, 201)
	carl := e.client()
	carl.login("carl@example.com")
	var cl lists.List
	carl.must("GET", "/lists/"+l.ID, nil, &cl, 200)
	carl.must("POST", "/lists/"+l.ID+"/entries", map[string]any{"values": map[string]any{cl.Columns[0].ID: "Carl"}}, nil, 201)
	carl.must("POST", "/my-groups", map[string]any{"name": "X", "members": []any{}}, nil, 403)

	// the admin's user dialog does not touch private memberships
	a.must("PUT", fmt.Sprintf("/users/%d", uid["bert@example.com"]), map[string]any{"name": "", "lang": "de", "groups": []int64{chor.ID}, "roles": []int64{}}, nil, 400)
	a.must("PUT", fmt.Sprintf("/users/%d", uid["bert@example.com"]), map[string]any{"name": "", "lang": "de", "groups": []int64{}, "roles": []int64{}}, nil, 200)
	var mine struct {
		Groups      []auth.MyGroup    `json:"groups"`
		Memberships []auth.Membership `json:"memberships"`
	}
	bert.login("bert@example.com")
	bert.must("GET", "/my-groups", nil, &mine, 200)
	if len(mine.Groups) != 0 || len(mine.Memberships) != 1 || mine.Memberships[0].Name != "Chor" || mine.Memberships[0].Owner != "Anna" {
		t.Fatalf("bert: %+v", mine)
	}
	bert.must("GET", "/lists/"+l.ID, nil, nil, 200)
	bert.must("DELETE", fmt.Sprintf("/memberships/%d", chor.ID), nil, nil, 200)
	bert.must("DELETE", fmt.Sprintf("/memberships/%d", chor.ID), nil, nil, 404)
	bert.login("bert@example.com")
	bert.must("GET", "/lists/"+l.ID, nil, nil, 404)

	// the owner changes the members: no second mail to those who stay
	anna.must("PUT", fmt.Sprintf("/my-groups/%d", chor.ID), map[string]any{"name": "Chor Dorf", "members": []map[string]string{{"email": "carl@example.com"}, {"email": "dora@example.com", "name": "Dora"}}}, nil, 200)
	anna.must("GET", "/my-groups", nil, &mine, 200)
	if len(mine.Groups) != 1 || mine.Groups[0].Name != "Chor Dorf" || len(mine.Groups[0].Members) != 2 || mine.Groups[0].Members[0].Email != "carl@example.com" {
		t.Fatalf("anna: %+v", mine)
	}
	if mails("carl@example.com") != 1 {
		t.Fatal("second mail to carl")
	}
	bert.must("PUT", fmt.Sprintf("/my-groups/%d", chor.ID), map[string]any{"name": "Weg", "members": []any{}}, nil, 403)
	a.must("PUT", fmt.Sprintf("/my-groups/%d", chor.ID), map[string]any{"name": "Weg", "members": []any{}}, nil, 404) // only the owner
	bert.must("DELETE", fmt.Sprintf("/my-groups/%d", chor.ID), nil, nil, 404)
	anna.must("DELETE", fmt.Sprintf("/my-groups/%d", chor.ID), nil, nil, 200)
	carl.login("carl@example.com")
	carl.must("GET", "/lists/"+l.ID, nil, nil, 404)
}

func TestSessionDays(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	anna.must("GET", "/session-days", nil, nil, 403)
	var d auth.SessionDays
	a.must("GET", "/session-days", nil, &d, 200)
	if d != (auth.SessionDays{Passkey: 0, Link: 7}) {
		t.Fatalf("defaults: %+v", d)
	}
	a.must("PUT", "/session-days", map[string]int{"passkey_days": -1, "link_days": 7}, nil, 400)
	a.must("PUT", "/session-days", map[string]int{"passkey_days": 0, "link_days": 0}, nil, 200)
	bert := e.client()
	bert.login("bert@example.com")
	var exp time.Time
	if err := e.pool.QueryRow(ctx, `SELECT max(s.expires_at) FROM sessions s JOIN users u ON u.id=s.user_id WHERE u.email='bert@example.com'`).Scan(&exp); err != nil || time.Until(exp) < 50*365*24*time.Hour {
		t.Fatalf("unlimited session: %v %v", exp, err)
	}
	if err := e.pool.QueryRow(ctx, `SELECT max(s.expires_at) FROM sessions s JOIN users u ON u.id=s.user_id WHERE u.email='anna@example.com'`).Scan(&exp); err != nil || time.Until(exp) > 7*24*time.Hour+time.Minute {
		t.Fatalf("7-day session: %v %v", exp, err)
	}
	// log out everywhere: all sessions of anna end, others stay
	anna2 := e.client()
	anna2.login("anna@example.com")
	anna.must("POST", "/auth/logout-all", nil, nil, 200)
	anna2.must("GET", "/me/passkeys", nil, nil, 401)
	bert.must("GET", "/me/passkeys", nil, nil, 200)
	// an expired session no longer logs in
	if _, err := e.pool.Exec(ctx, `UPDATE sessions SET expires_at = now() - interval '1 second' WHERE user_id=(SELECT id FROM users WHERE email='bert@example.com')`); err != nil {
		t.Fatal(err)
	}
	bert.must("GET", "/me/passkeys", nil, nil, 401)
}

func TestDurationColumn(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	cols := []map[string]any{{"label": "Name", "type": "text"}, {"label": "Stunden", "type": "duration"}}
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"columns": cols, "settings": map[string]any{"per_user_max": 5, "summary": true}}), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	if l.Settings["summary"] != true || l.Columns[1].Type != "duration" {
		t.Fatalf("list: %+v", l)
	}
	d := l.Columns[1].ID
	path := "/lists/" + created.ID + "/entries"
	a.must("POST", path, map[string]any{"values": map[string]any{d: 5400}}, nil, 201)
	a.must("POST", path, map[string]any{"values": map[string]any{d: float64(lists.MaxDuration)}}, nil, 201)
	for _, bad := range []any{"1:30", 1.5, -60, lists.MaxDuration + 1, true} {
		a.must("POST", path, map[string]any{"values": map[string]any{d: bad}}, nil, 400)
	}
	res, err := a.hc.Get(e.srv.URL + "/api/v1" + "/lists/" + created.ID + "/export.csv")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(raw), "1:30:00") || !strings.Contains(string(raw), "99999:59:59") {
		t.Fatalf("csv: %s", raw)
	}
}

func TestSuggestPeople(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert, carl := e.client(), e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	carl.login("carl@example.com")
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	uid := map[string]int64{}
	for _, u := range users {
		uid[u.Email] = u.ID
	}
	var role struct{ ID int64 }
	a.must("POST", "/roles", map[string]any{"name": "Eigene Gruppen", "scope": "global", "perms": []string{"core.groups.own", "signup.create"}}, &role, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", uid["anna@example.com"]), map[string]any{"name": "Anna", "lang": "de", "groups": []int64{}, "roles": []int64{role.ID}}, nil, 200)
	anna.login("anna@example.com")
	find := func(c *client, q string) []string {
		t.Helper()
		var got []auth.Person
		c.must("GET", "/people?q="+url.QueryEscape(q), nil, &got, 200)
		out := []string{}
		for _, p := range got {
			out = append(out, p.Email)
		}
		return out
	}
	// admins search everyone; under 3 characters there is nothing
	if got := find(a, "ber"); !slices.Equal(got, []string{"bert@example.com"}) {
		t.Fatalf("admin: %v", got)
	}
	if got := find(a, "be"); len(got) != 0 {
		t.Fatalf("short: %v", got)
	}
	if got := find(a, "%%%"); len(got) != 0 { // wildcards are plain text
		t.Fatalf("wildcards: %v", got)
	}
	// others only find people they share a list or group with
	if got := find(anna, "ber"); len(got) != 0 {
		t.Fatalf("anna before sharing: %v", got)
	}
	var created struct{ ID string }
	anna.must("POST", "/lists", signupList(nil), &created, 201)
	var l lists.List
	anna.must("GET", "/lists/"+created.ID, nil, &l, 200)
	bert.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Bert"}}, nil, 201)
	if got := find(anna, "ber"); !slices.Equal(got, []string{"bert@example.com"}) {
		t.Fatalf("anna after entry: %v", got)
	}
	// members of someone else's private group do not see each other
	anna.must("POST", "/my-groups", map[string]any{"name": "Chor", "members": []map[string]string{{"email": "carl@example.com"}, {"email": "bert@example.com"}}}, nil, 201)
	if got := find(anna, "carl"); !slices.Equal(got, []string{"carl@example.com"}) {
		t.Fatalf("anna own group: %v", got)
	}
	if got := find(bert, "carl"); len(got) != 0 {
		t.Fatalf("bert sees a member of a private group: %v", got)
	}
	// switched off in the profile: never suggested
	bert.must("PUT", "/me", map[string]any{"name": "Bert", "lang": "de", "suggest": false}, nil, 200)
	if got := find(anna, "ber"); len(got) != 0 {
		t.Fatalf("switched off: %v", got)
	}
	var me struct {
		User       auth.Principal
		CanSuggest bool `json:"can_suggest"`
	}
	bert.must("PUT", "/me", map[string]any{"name": "Bert", "lang": "en"}, nil, 200) // without suggest: unchanged
	bert.must("GET", "/me", nil, &me, 200)
	if me.User.Suggest || !me.CanSuggest {
		t.Fatalf("me: %+v", me)
	}
	// guests get no suggestions
	if _, err := e.pool.Exec(context.Background(), `UPDATE users SET kind='guest' WHERE email='carl@example.com'`); err != nil {
		t.Fatal(err)
	}
	carl.login("carl@example.com")
	carl.must("GET", "/people?q=ann", nil, nil, 403)
}

func TestPushNotifications(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	anna := e.client()
	anna.login("anna@example.com")

	// fake push service: answers with the next status and keeps what it got
	var mu sync.Mutex
	status := http.StatusCreated
	var got []*http.Request
	var bodies [][]byte
	ps := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got, bodies = append(got, r), append(bodies, b)
		w.WriteHeader(status)
	}))
	defer ps.Close()
	e.push.Client = ps.Client()
	e.push.AllowEndpoint = func(u string) bool { return strings.HasPrefix(u, ps.URL+"/") }

	var key struct{ Key string }
	anna.must("GET", "/push/key", nil, &key, 200)
	if k, err := base64.RawURLEncoding.DecodeString(key.Key); err != nil || len(k) != 65 {
		t.Fatalf("key: %q %v", key.Key, err)
	}
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	secret := make([]byte, 16)
	_, _ = rand.Read(secret)
	sub := func(endpoint string) map[string]any { // as PushSubscription.toJSON() sends it
		return map[string]any{"endpoint": endpoint, "expirationTime": nil, "keys": map[string]string{
			"p256dh": base64.RawURLEncoding.EncodeToString(ua.PublicKey().Bytes()), "auth": base64.RawURLEncoding.EncodeToString(secret)}}
	}
	anna.must("POST", "/me/push", sub("https://example.com/push/1"), nil, 400) // not a push service
	anna.must("POST", "/me/push", sub(ps.URL+"/push/1"), nil, 200)
	var st struct {
		Devices int
		This    bool
	}
	anna.must("POST", "/me/push/status", map[string]string{"endpoint": ps.URL + "/push/1"}, &st, 200)
	if st.Devices != 1 || !st.This {
		t.Fatalf("status: %+v", st)
	}

	mails := func(subject string) int {
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE to_addr='anna@example.com' AND subject=$1`, subject).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	notify := func(subject string) {
		t.Helper()
		if err := push.Notify(ctx, e.pool, "anna@example.com", subject, "Text "+subject, "https://listen.example.com/#/l/x", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := e.push.SendDue(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// default: mail and device
	notify("Eins")
	if mails("Eins") != 1 || len(got) != 1 {
		t.Fatalf("both: mails %d, pushes %d", mails("Eins"), len(got))
	}
	r := got[0]
	if !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
		t.Fatalf("headers: %v", r.Header)
	}
	if r.Header.Get("Urgency") != "high" { // the default: at once, also in power saving
		t.Fatalf("urgency: %q", r.Header.Get("Urgency"))
	}
	var msg struct{ Title, Body, URL string }
	if err := json.Unmarshal(decryptPush(t, ua, secret, bodies[0]), &msg); err != nil || msg.Title != "Eins" || msg.Body != "" || msg.URL != "https://listen.example.com/#/l/x" {
		t.Fatalf("message: %+v %v", msg, err)
	}

	// only to devices
	anna.must("PUT", "/me", map[string]any{"name": "Anna", "lang": "de", "notify_mail": false}, nil, 200)
	notify("Zwei")
	if mails("Zwei") != 0 || len(got) != 2 {
		t.Fatalf("push only: mails %d, pushes %d", mails("Zwei"), len(got))
	}

	// urgency: the admin sets the default, each device may choose its own
	var ust struct {
		Urgency        string
		DefaultUrgency string `json:"default_urgency"`
	}
	anna.must("POST", "/me/push/status", map[string]string{"endpoint": ps.URL + "/push/1"}, &ust, 200)
	if ust.Urgency != "" || ust.DefaultUrgency != "high" {
		t.Fatalf("urgency status: %+v", ust)
	}
	a := e.admin()
	anna.must("GET", "/push-urgency", nil, nil, 403)
	anna.must("PUT", "/push-urgency", map[string]string{"urgency": "normal"}, nil, 403)
	a.must("PUT", "/push-urgency", map[string]string{"urgency": "sofort"}, nil, 400)
	a.must("PUT", "/push-urgency", map[string]string{"urgency": "normal"}, nil, 200)
	var pu auth.PushUrgency
	a.must("GET", "/push-urgency", nil, &pu, 200)
	if pu.Urgency != "normal" {
		t.Fatalf("default urgency: %+v", pu)
	}
	urgency := func() string { t.Helper(); mu.Lock(); defer mu.Unlock(); return got[len(got)-1].Header.Get("Urgency") }
	notify("Zwei b")
	if u := urgency(); u != "normal" {
		t.Fatalf("default normal: %q", u)
	}
	anna.must("POST", "/me/push/urgency", map[string]string{"endpoint": ps.URL + "/push/1", "urgency": "sofort"}, nil, 400)
	anna.must("POST", "/me/push/urgency", map[string]string{"endpoint": ps.URL + "/push/9", "urgency": "high"}, nil, 404)
	anna.must("POST", "/me/push/urgency", map[string]string{"endpoint": ps.URL + "/push/1", "urgency": "high"}, nil, 200)
	anna.must("POST", "/me/push/status", map[string]string{"endpoint": ps.URL + "/push/1"}, &ust, 200)
	if ust.Urgency != "high" || ust.DefaultUrgency != "normal" {
		t.Fatalf("own urgency: %+v", ust)
	}
	notify("Zwei c")
	if u := urgency(); u != "high" {
		t.Fatalf("own high: %q", u)
	}
	anna.must("POST", "/me/push/urgency", map[string]string{"endpoint": ps.URL + "/push/1", "urgency": ""}, nil, 200) // back to the default
	notify("Zwei d")
	if u := urgency(); u != "normal" {
		t.Fatalf("back to default: %q", u)
	}
	a.must("PUT", "/push-urgency", map[string]string{"urgency": "high"}, nil, 200)
	// the device is gone: it is removed and the mail goes instead
	status = http.StatusGone
	notify("Drei")
	if mails("Drei") != 1 {
		t.Fatal("no mail after the device was gone")
	}
	anna.must("POST", "/me/push/status", map[string]string{"endpoint": ps.URL + "/push/1"}, &st, 200)
	if st.Devices != 0 {
		t.Fatalf("device not removed: %+v", st)
	}
	// without devices the mail always goes
	notify("Vier")
	if mails("Vier") != 1 || len(got) != 6 {
		t.Fatalf("no device: mails %d, pushes %d", mails("Vier"), len(got))
	}
	// the push service is busy: try again later; nothing waits with a token after giving up
	status = http.StatusCreated
	anna.must("POST", "/me/push", sub(ps.URL+"/push/2"), nil, 200)
	status = http.StatusServiceUnavailable
	notify("Fünf")
	var waiting int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM push_outbox WHERE attempts=1`).Scan(&waiting); err != nil || waiting != 1 {
		t.Fatalf("retry: %d %v", waiting, err)
	}
	// remove the device; the one offer is noted; the data export lists devices
	anna.must("POST", "/me/push/remove", map[string]string{"endpoint": ps.URL + "/push/2"}, nil, 200)
	anna.must("POST", "/me/push-asked", nil, nil, 200)
	var me struct{ User auth.Principal }
	anna.must("GET", "/me", nil, &me, 200)
	if !me.User.PushAsked || me.User.NotifyMail || !me.User.NotifyPush {
		t.Fatalf("me: %+v", me.User)
	}
}

// decryptPush reads an aes128gcm message as a browser does (RFC 8291).
func decryptPush(t *testing.T, ua *ecdh.PrivateKey, secret, msg []byte) []byte {
	t.Helper()
	salt, idlen := msg[:16], int(msg[20])
	asPub := msg[21 : 21+idlen]
	as, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := ua.ECDH(as)
	info := append(append([]byte("WebPush: info\x00"), ua.PublicKey().Bytes()...), asPub...)
	ikm, _ := hkdf.Key(sha256.New, shared, secret, string(info), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, msg[21+idlen:], nil)
	if err != nil || plain[len(plain)-1] != 2 {
		t.Fatalf("decrypt: %v", err)
	}
	return plain[:len(plain)-1]
}

func TestTodos(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	bea, carl := e.client(), e.client()
	bea.login("bea@example.com")
	carl.login("carl@example.com")
	var team struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Team"}, &team, 200)
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	for _, x := range users {
		if x.Email == "bea@example.com" {
			a.must("PUT", fmt.Sprintf("/users/%d", x.ID), map[string]any{"groups": []int64{team.ID}}, nil, 200)
		}
	}
	var signup, poll, check struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"title": "Ausflug", "visibility": "groups", "group_ids": []int64{team.ID}}), &signup, 201)
	a.must("POST", "/lists", map[string]any{"type": "poll", "title": "Wohin", "visibility": "groups", "group_ids": []int64{team.ID},
		"columns": []any{}, "settings": map[string]any{}}, &poll, 201)
	a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Aufgaben", "visibility": "authenticated",
		"columns": []any{}, "settings": map[string]any{"checks_needed": 1}}, &check, 201)
	var opt, task, other struct{ ID int64 }
	a.must("POST", "/lists/"+poll.ID+"/items", map[string]any{"title": "See"}, &opt, 201)
	a.must("POST", "/lists/"+check.ID+"/items", map[string]any{"title": "Saal", "assignees": []string{"bea@example.com"}}, &task, 201)
	a.must("POST", "/lists/"+check.ID+"/items", map[string]any{"title": "Essen"}, &other, 201)
	todos := func(c *client) map[string]string {
		var ov []lists.Summary
		c.must("GET", "/lists", nil, &ov, 200)
		out := map[string]string{}
		for _, s := range ov {
			if s.Todo != nil {
				out[s.Title] = fmt.Sprintf("%s:%d", s.Todo.Kind, s.Todo.N)
			}
		}
		return out
	}
	if got := todos(bea); len(got) != 3 || got["Ausflug"] != "signup:0" || got["Wohin"] != "vote:0" || got["Aufgaben"] != "items:1" {
		t.Fatalf("bea todos: %v", got)
	}
	if got := todos(carl); len(got) != 0 { // not addressed, nothing assigned
		t.Fatalf("carl todos: %v", got)
	}
	if got := todos(a); len(got) != 0 { // the owner
		t.Fatalf("owner todos: %v", got)
	}
	var l lists.List
	bea.must("GET", "/lists/"+signup.ID, nil, &l, 200)
	bea.must("POST", "/lists/"+signup.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "Bea"}}, nil, 201)
	bea.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", poll.ID, opt.ID), map[string]bool{"checked": true}, nil, 200)
	carl.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", check.ID, task.ID), map[string]bool{"checked": true}, nil, 403) // assigned to bea
	bea.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", check.ID, task.ID), map[string]bool{"checked": true}, nil, 200)
	if got := todos(bea); len(got) != 0 {
		t.Fatalf("bea todos after: %v", got)
	}
}

// TestOverviewPages: the overview goes beyond 500 lists, in pages and with a
// search over all of them; numbers never tell about lists the caller may not see.
func TestOverviewPages(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	a.must("POST", "/users", map[string]any{"email": "bea@example.com", "name": "Bea"}, nil, 200)
	bea := e.client()
	bea.login("bea@example.com")
	var first, hidden, old, task struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"title": "ÄLTESTE Liste"}), &first, 201)
	a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Aufgaben", "visibility": "authenticated",
		"columns": []any{}, "settings": map[string]any{"checks_needed": 1}}, &task, 201)
	a.must("POST", "/lists/"+task.ID+"/items", map[string]any{"title": "Saal", "assignees": []string{"bea@example.com"}}, nil, 201)
	a.must("POST", "/lists", signupList(map[string]any{"title": "Zu", "closes_at": time.Now().Add(-time.Hour)}), &old, 201)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO lists (public_id, type, owner_id, title, description, columns, settings, visibility, updated_at)
		SELECT 'copy' || n, type, owner_id, 'Kopie ' || n, description, columns, settings, visibility, now() + n * interval '1 second'
		FROM lists, generate_series(1, 700) n WHERE public_id=$1`, first.ID); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/lists", signupList(map[string]any{"title": "Geheime Kopie", "publish_at": time.Now().Add(time.Hour)}), &hidden, 201)
	get := func(c *client, q string) ([]lists.Summary, int) {
		t.Helper()
		var ov []lists.Summary
		c.must("GET", "/lists"+q, nil, &ov, 200)
		n, err := strconv.Atoi(c.header.Get("X-Total-Count"))
		if err != nil {
			t.Fatal(err)
		}
		return ov, n
	}
	seen := map[string]bool{}
	for page, want := range []int{300, 300, 103, 0} {
		ov, n := get(bea, fmt.Sprintf("?size=300&page=%d", page+1))
		if len(ov) != want || n != 703 {
			t.Fatalf("page %d: %d of %d", page+1, len(ov), n)
		}
		for _, l := range ov {
			seen[l.ID] = true
		}
	}
	if len(seen) != 703 || !seen[first.ID] || seen[hidden.ID] {
		t.Fatalf("%d lists on the pages", len(seen))
	}
	if ov, n := get(bea, ""); len(ov) != 500 || n != 703 || ov[0].Title != "Kopie 700" {
		t.Fatalf("without a page: %d of %d", len(ov), n)
	}
	for q, want := range map[string]int{"?q=%C3%A4lteste": 1, "?q=geheime": 0, "?q=kopie": 700, "?state=scheduled": 0, "?state=closed": 1, "?state=open": 702,
		"?state=confirmed": 0, "?part=mine": 0, "?part=other": 703, "?todo=true": 1, "?todo=true&q=kopie": 0} {
		if ov, n := get(bea, q); n != want || len(ov) != min(want, 500) {
			t.Errorf("bea %s: %d of %d, want %d", q, len(ov), n, want)
		}
	}
	for q, want := range map[string]int{"?q=geheime": 1, "?state=scheduled": 1, "?part=mine": 704, "?part=other": 0, "?todo=true": 0} {
		if _, n := get(a, q); n != want {
			t.Errorf("admin %s: %d, want %d", q, n, want)
		}
	}
	if ov, _ := get(a, "?state=scheduled"); ov[0].PublishAt == nil {
		t.Error("no time of publishing")
	}
	for _, q := range []string{"?page=0", "?page=x", "?size=501", "?part=all", "?state=x"} {
		bea.must("GET", "/lists"+q, nil, nil, 400)
	}
}

// TestOverviewPoints: progress and open points of the overview are those of the
// checklist itself, for every number of checks needed.
func TestOverviewPoints(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	who := map[string]*client{"admin@example.com": a}
	for _, m := range []string{"anna", "bert", "carla"} {
		a.must("POST", "/users", map[string]any{"email": m + "@example.com", "name": m}, nil, 200)
		who[m+"@example.com"] = e.client()
		who[m+"@example.com"].login(m + "@example.com")
	}
	for needed := range 3 {
		var l struct{ ID string }
		a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Aufgaben", "visibility": "authenticated",
			"columns": []any{}, "settings": map[string]any{"checks_needed": needed}}, &l, 201)
		for _, to := range [][]string{{}, {"anna@example.com"}, {"anna@example.com", "bert@example.com"}, {"anna@example.com", "bert@example.com", "carla@example.com"}} {
			var it struct{ ID int64 }
			a.must("POST", "/lists/"+l.ID+"/items", map[string]any{"title": "Punkt", "assignees": to}, &it, 201)
		}
		for step := range 5 {
			for m, c := range who {
				var v lists.ItemsView
				c.must("GET", "/lists/"+l.ID+"/items", nil, &v, 200)
				open := 0
				for _, it := range v.Items {
					if len(it.Assignees) > 0 && it.ForMe && !it.Done && !it.Mine {
						open++
					}
				}
				var ov []lists.Summary
				c.must("GET", "/lists", nil, &ov, 200)
				i := slices.IndexFunc(ov, func(x lists.Summary) bool { return x.ID == l.ID })
				got := 0
				if ov[i].Todo != nil {
					got = ov[i].Todo.N
				}
				if *ov[i].Progress != (lists.Progress{Done: v.Done, Total: v.Total}) || got != open {
					t.Errorf("needed %d, step %d, %s: overview %+v and %d open, checklist %d/%d and %d open", needed, step, m, *ov[i].Progress, got, v.Done, v.Total, open)
				}
				var todo []lists.Summary
				c.must("GET", "/lists?todo=true", nil, &todo, 200)
				if slices.ContainsFunc(todo, func(x lists.Summary) bool { return x.ID == l.ID }) != (open > 0) {
					t.Errorf("needed %d, step %d, %s: wrong in what is to do", needed, step, m)
				}
			}
			// one more person checks everything the checklist lets them check
			if step < 4 {
				c := who[[]string{"anna@example.com", "admin@example.com", "bert@example.com", "carla@example.com"}[step]]
				var v lists.ItemsView
				c.must("GET", "/lists/"+l.ID+"/items", nil, &v, 200)
				for _, it := range v.Items {
					if it.MayCheck && !it.Mine {
						c.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", l.ID, it.ID), map[string]bool{"checked": true}, nil, 200)
					}
				}
			}
		}
	}
}

func TestOthersProposeDates(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	var created struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "dates", "title": "Probe", "visibility": "authenticated", "columns": []any{}}, &created, 201)
	id := created.ID
	t1 := time.Date(2030, 5, 6, 17, 0, 0, 0, time.UTC)
	date := map[string]any{"starts_at": t1}
	view := func(c *client) lists.ItemsView {
		var v lists.ItemsView
		c.must("GET", "/lists/"+id+"/items", nil, &v, 200)
		return v
	}
	// off by default: only managers add dates
	anna.must("POST", "/lists/"+id+"/items", date, nil, 403)
	if v := view(anna); v.MayPropose {
		t.Fatal("may propose without setting")
	}
	if v := view(a); !v.MayPropose {
		t.Fatal("manager may propose")
	}
	a.must("PUT", "/lists/"+id, map[string]any{"type": "dates", "title": "Probe", "visibility": "authenticated", "columns": []any{},
		"settings": map[string]any{"others_propose": true}}, nil, 200)
	var own, mgr struct{ ID int64 }
	anna.must("POST", "/lists/"+id+"/items", date, &own, 201)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"starts_at": t1.Add(24 * time.Hour)}, &mgr, 201)
	v := view(anna)
	if !v.MayPropose || len(v.Items) != 2 || !v.Items[0].Own || v.Items[1].Own {
		t.Fatalf("anna view: %+v", v)
	}
	if v := view(bert); v.Items[0].Own {
		t.Fatal("bert sees anna's date as own")
	}
	// own proposals may be changed and deleted, others' not
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), map[string]any{"starts_at": t1, "title": "Abends"}, nil, 200)
	bert.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), map[string]any{"starts_at": t1}, nil, 403)
	bert.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), nil, nil, 403)
	anna.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", id, mgr.ID), nil, nil, 403)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/order", id), map[string]any{"ids": []int64{own.ID}}, nil, 403)
	// my data names the proposal; once the date is fixed, proposals are closed
	var mine struct{ Proposed []map[string]any }
	anna.must("GET", "/me/export", nil, &mine, 200)
	if len(mine.Proposed) != 1 || mine.Proposed[0]["item"] != "Abends" {
		t.Fatalf("my data: %+v", mine.Proposed)
	}
	a.must("POST", "/lists/"+id+"/choose", map[string]int64{"item": mgr.ID}, nil, 200)
	anna.must("POST", "/lists/"+id+"/items", date, nil, 409)
	anna.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), nil, nil, 409)
	if v := view(anna); v.MayPropose || v.Items[0].Own {
		t.Fatalf("after fixing: %+v", v)
	}
	a.must("POST", "/lists/"+id+"/choose", map[string]int64{"item": 0}, nil, 200)
	anna.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), nil, nil, 200)
}

func TestDateOptions(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	base := func(extra map[string]any) map[string]any {
		l := map[string]any{"type": "dates", "title": "Sprechstunde", "visibility": "authenticated", "entries_public": true, "columns": []any{}}
		for k, v := range extra {
			l[k] = v
		}
		return l
	}
	// answer options are checked
	for _, bad := range [][]map[string]any{
		{},
		{{"label": "Gern"}}, // nothing counts as a promise
		{{"label": "Ja", "counts": true}, {"label": "ja"}},
		{{"label": "", "counts": true}},
		{{"label": "1", "counts": true}, {"label": "2"}, {"label": "3"}, {"label": "4"}, {"label": "5"}, {"label": "6"}, {"label": "7"}},
	} {
		a.must("POST", "/lists", base(map[string]any{"answers": bad}), nil, 400)
	}
	var created struct{ ID string }
	a.must("POST", "/lists", base(map[string]any{"answers": []map[string]any{{"label": "Buchen", "counts": true}},
		"settings": map[string]any{"default_view": "table"}}), &created, 201)
	id := created.ID
	var l lists.List
	a.must("GET", "/lists/"+id, nil, &l, 200)
	if len(l.Answers) != 1 || l.Answers[0].Label != "Buchen" || !l.Answers[0].Counts || l.Answers[0].ID == "" {
		t.Fatalf("answers: %+v", l.Answers)
	}
	book := l.Answers[0].ID
	t1 := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"starts_at": t1, "capacity": -1}, nil, 400)
	var slot struct{ ID int64 }
	a.must("POST", "/lists/"+id+"/items", map[string]any{"starts_at": t1, "capacity": 1}, &slot, 201)
	ans := func(c *client, v string, want int) {
		c.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", id, slot.ID), map[string]string{"answer": v}, nil, want)
	}
	view := func(c *client) lists.ItemsView {
		var v lists.ItemsView
		c.must("GET", "/lists/"+id+"/items", nil, &v, 200)
		return v
	}
	ans(anna, "yes", 400) // not an option of this list
	ans(anna, book, 200)
	ans(bert, book, 409) // the only place is taken
	v := view(bert)
	if v.DefaultView != "table" || !v.Items[0].Full || v.Items[0].Capacity != 1 || v.Items[0].Counts[book] != 1 || len(v.Answers) != 1 {
		t.Fatalf("full slot: %+v", v)
	}
	ans(anna, book, 200) // the own place stays bookable
	ans(anna, "", 200)
	ans(bert, book, 200) // free again
	if v := view(bert); len(v.Items[0].Checkers) != 1 || !v.Items[0].Checkers[0].Me || v.Items[0].Checkers[0].Ref == 0 {
		t.Fatalf("own mark: %+v", v.Items[0].Checkers)
	}
	// renaming keeps the id; removing a given answer is refused
	upd := func(answers []map[string]any, settings map[string]any, want int) {
		a.must("PUT", "/lists/"+id, base(map[string]any{"answers": answers, "settings": settings}), nil, want)
	}
	upd([]map[string]any{{"id": book, "label": "Reservieren", "counts": true}, {"label": "Lieber nicht"}}, nil, 200)
	upd([]map[string]any{{"label": "Neu", "counts": true}}, nil, 409)
	a.must("PUT", "/lists/"+id, base(nil), nil, 200) // without answers: unchanged
	a.must("GET", "/lists/"+id, nil, &l, 200)
	if len(l.Answers) != 2 || l.Answers[0].ID != book || l.Answers[0].Label != "Reservieren" {
		t.Fatalf("renamed: %+v", l.Answers)
	}
	// others' answers only after the end
	upd([]map[string]any{{"id": book, "label": "Reservieren", "counts": true}, {"id": l.Answers[1].ID, "label": "Lieber nicht"}},
		map[string]any{"results_after_close": true}, 200)
	if v := view(anna); !v.ResultsHidden || len(v.Items[0].Checkers) != 0 || v.Items[0].Counts != nil || !v.Items[0].Full {
		t.Fatalf("hidden for anna: %+v", v.Items[0])
	}
	if v := view(a); v.ResultsHidden || v.Items[0].Counts[book] != 1 {
		t.Fatalf("manager: %+v", v.Items[0])
	}
	// the default options are stored as none
	var plain struct{ ID string }
	a.must("POST", "/lists", base(map[string]any{"answers": []map[string]any{{"id": "yes", "counts": true}, {"id": "maybe"}, {"id": "no"}}}), &plain, 201)
	a.must("GET", "/lists/"+plain.ID, nil, &l, 200)
	if l.Answers != nil {
		t.Fatalf("default answers stored: %+v", l.Answers)
	}
}

func TestOthersAddPoints(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	list := func(add bool) map[string]any {
		return map[string]any{"type": "checklist", "title": "Packliste", "visibility": "authenticated", "columns": []any{},
			"settings": map[string]any{"others_add": add}}
	}
	var created struct{ ID string }
	a.must("POST", "/lists", list(false), &created, 201)
	id := created.ID
	point := map[string]any{"title": "Zelt", "assignees": []string{"bert@example.com"}}
	anna.must("POST", "/lists/"+id+"/items", point, nil, 403)
	a.must("PUT", "/lists/"+id, list(true), nil, 200)
	var own, mgr struct{ ID int64 }
	anna.must("POST", "/lists/"+id+"/items", point, &own, 201)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"title": "Kocher", "assignees": []string{"anna@example.com"}}, &mgr, 201)
	var v lists.ItemsView
	anna.must("GET", "/lists/"+id+"/items", nil, &v, 200)
	if !v.MayPropose || !v.Items[0].Own || v.Items[1].Own || len(v.Items[0].Assignees) != 0 { // only managers assign
		t.Fatalf("anna view: %+v", v)
	}
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), map[string]any{"title": "Zelt und Heringe"}, nil, 200)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, mgr.ID), map[string]any{"title": "X"}, nil, 403)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/order", id), map[string]any{"ids": []int64{own.ID}}, nil, 403)
	bert.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), nil, nil, 403)
	// a manager's assignment stays when the author changes the point
	a.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), map[string]any{"title": "Zelt und Heringe", "assignees": []string{"bert@example.com"}}, nil, 200)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), map[string]any{"title": "Zelt", "assignees": []string{}}, nil, 200)
	anna.must("GET", "/lists/"+id+"/items", nil, &v, 200)
	if v.Items[0].Title != "Zelt" || len(v.Items[0].Assignees) != 1 {
		t.Fatalf("after change: %+v", v.Items[0])
	}
	anna.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", id, own.ID), nil, nil, 200)
}

func TestMultipleAnswers(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	var created struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "dates", "title": "Workshop", "visibility": "authenticated", "entries_public": true, "columns": []any{},
		"answers":  []map[string]any{{"label": "Vormittag", "counts": true}, {"label": "Nachmittag", "counts": true}, {"label": "Mit Essen"}},
		"settings": map[string]any{"multiple_answers": true, "default_view": "grid"}}, &created, 201)
	id := created.ID
	a.must("POST", "/lists", map[string]any{"type": "dates", "title": "X", "visibility": "authenticated", "columns": []any{},
		"settings": map[string]any{"default_view": "kalender"}}, nil, 400)
	var l lists.List
	a.must("GET", "/lists/"+id, nil, &l, 200)
	am, pm, food := l.Answers[0].ID, l.Answers[1].ID, l.Answers[2].ID
	var slot struct{ ID int64 }
	a.must("POST", "/lists/"+id+"/items", map[string]any{"starts_at": time.Date(2030, 7, 1, 9, 0, 0, 0, time.UTC), "capacity": 1}, &slot, 201)
	ans := func(c *client, v string, on *bool, want int) {
		body := map[string]any{"answer": v}
		if on != nil {
			body["checked"] = *on
		}
		c.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", id, slot.ID), body, nil, want)
	}
	yes, no := true, false
	ans(anna, am, nil, 400) // checked is needed
	ans(anna, am, &yes, 200)
	ans(anna, pm, &yes, 200)   // a second promise takes no second place
	ans(anna, food, &yes, 200) //
	ans(bert, am, &yes, 409)   // the place is taken
	ans(bert, food, &yes, 200) // not a promise
	var v lists.ItemsView
	anna.must("GET", "/lists/"+id+"/items", nil, &v, 200)
	it := v.Items[0]
	if !v.Multiple || v.DefaultView != "grid" || len(it.MyAnswers) != 3 || it.Marks != 1 || it.Yes != 1 || !it.Full || it.Counts[food] != 2 || len(it.Checkers) != 2 {
		t.Fatalf("multiple view: %+v", v)
	}
	for _, c := range it.Checkers {
		if c.Me && len(c.Answers) != 3 {
			t.Fatalf("own answers: %+v", c)
		}
	}
	ans(anna, am, &no, 200)
	ans(bert, am, &yes, 409) // anna still holds the place with "Nachmittag"
	ans(anna, pm, &no, 200)
	ans(bert, am, &yes, 200)
	ans(anna, "", nil, 200) // remove all own answers
	anna.must("GET", "/lists/"+id+"/items", nil, &v, 200)
	if len(v.Items[0].MyAnswers) != 0 || v.Items[0].Counts[food] != 1 {
		t.Fatalf("after removing: %+v", v.Items[0])
	}
}

func TestSurvey(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	// simple survey: points with the same answers, in the order of the list
	var simple struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "survey", "title": "Sommerfest", "visibility": "authenticated", "columns": []any{},
		"answers": []map[string]any{{"label": "Gerne", "counts": true}, {"label": "Lieber nicht"}}}, &simple, 201)
	sid := simple.ID
	a.must("POST", "/lists/"+sid+"/items", map[string]any{"title": ""}, nil, 400) // a point needs a title
	var p1, p2 struct{ ID int64 }
	a.must("POST", "/lists/"+sid+"/items", map[string]any{"title": "Grillen", "starts_at": time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}, &p1, 201)
	a.must("POST", "/lists/"+sid+"/items", map[string]any{"title": "Tanzen"}, &p2, 201)
	var l lists.List
	a.must("GET", "/lists/"+sid, nil, &l, 200)
	gerne := l.Answers[0].ID
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", sid, p2.ID), map[string]any{"answer": gerne}, nil, 200)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", sid, p1.ID), map[string]any{"answer": "yes"}, nil, 400) // not an option here
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", sid, p1.ID), map[string]any{"checked": true}, nil, 400)
	anna.must("POST", "/lists/"+sid+"/choose", map[string]any{"item": p1.ID}, nil, 403)
	var v lists.ItemsView
	anna.must("GET", "/lists/"+sid+"/items", nil, &v, 200)
	if v.Model != "survey" || len(v.Items) != 2 || v.Items[0].Title != "Grillen" || v.Items[0].StartsAt != nil || !v.Items[1].Best || v.Items[1].MyAnswer != gerne || len(v.Answers) != 2 {
		t.Fatalf("simple survey: %+v", v)
	}
	var sum []lists.Summary
	anna.must("GET", "/lists", nil, &sum, 200)
	for _, s := range sum {
		if s.ID == sid && s.Todo != nil {
			t.Fatalf("answered survey still open: %+v", s.Todo)
		}
	}

	// complex survey: each point with its own answers; answers given must stay
	var complexL struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "survey_complex", "title": "Ausflug", "visibility": "authenticated", "columns": []any{}}, &complexL, 201)
	cid := complexL.ID
	var q1, q2 struct{ ID int64 }
	a.must("POST", "/lists/"+cid+"/items", map[string]any{"title": "Ziel", "answers": []map[string]any{{"label": "Berg", "counts": true}, {"label": "See", "counts": true}}}, &q1, 201)
	a.must("POST", "/lists/"+cid+"/items", map[string]any{"title": "Bus"}, &q2, 201) // default answers
	a.must("POST", "/lists/"+cid+"/items", map[string]any{"title": "Leer", "answers": []map[string]any{}}, nil, 400)
	v = lists.ItemsView{}
	a.must("GET", "/lists/"+cid+"/items", nil, &v, 200)
	if len(v.Items[0].Answers) != 2 || len(v.Items[1].Answers) != 3 || v.Items[1].Answers[0].ID != "yes" {
		t.Fatalf("complex survey answers: %+v", v.Items)
	}
	berg, see := v.Items[0].Answers[0].ID, v.Items[0].Answers[1].ID
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", cid, q1.ID), map[string]any{"answer": berg}, nil, 200)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", cid, q1.ID), map[string]any{"answer": "yes"}, nil, 400)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", cid, q2.ID), map[string]any{"answer": "yes"}, nil, 200)
	// "Berg" was answered: removing it is refused, renaming keeps it
	a.must("PUT", fmt.Sprintf("/lists/%s/items/%d", cid, q1.ID), map[string]any{"title": "Ziel", "answers": []map[string]any{{"id": see, "label": "See", "counts": true}}}, nil, 409)
	a.must("PUT", fmt.Sprintf("/lists/%s/items/%d", cid, q1.ID), map[string]any{"title": "Ziel", "answers": []map[string]any{{"id": berg, "label": "Alm", "counts": true}, {"id": see, "label": "See", "counts": true}}}, nil, 200)
	a.must("PUT", fmt.Sprintf("/lists/%s/items/%d", cid, q2.ID), map[string]any{"title": "Bus fahren"}, nil, 200) // answers stay
	v = lists.ItemsView{}
	anna.must("GET", "/lists/"+cid+"/items", nil, &v, 200)
	if v.Items[0].Answers[0].Label != "Alm" || v.Items[0].MyAnswer != berg || v.Items[0].Counts[berg] != 1 || len(v.Items[1].Answers) != 3 || v.Items[1].MyAnswer != "yes" || v.Items[0].Best || v.Items[1].Best {
		t.Fatalf("complex survey after edit: %+v", v.Items)
	}
}

func TestAnonymity(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")

	// sign-up list: participants see the entries of others without names
	var su struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"entries_public": true, "settings": map[string]any{"per_user_max": 2, "anonymous": true}}), &su, 201)
	var l lists.List
	a.must("GET", "/lists/"+su.ID, nil, &l, 200)
	name := l.Columns[0].ID
	anna.must("POST", "/lists/"+su.ID+"/entries", map[string]any{"values": map[string]any{name: "A"}}, nil, 201)
	bert.must("POST", "/lists/"+su.ID+"/entries", map[string]any{"values": map[string]any{name: "B"}}, nil, 201)
	var got struct{ Entries []lists.Entry }
	bert.must("GET", "/lists/"+su.ID+"/entries", nil, &got, 200)
	if len(got.Entries) != 2 || !got.Entries[0].Hidden || got.Entries[0].Name != "" || got.Entries[0].Email != "" || got.Entries[1].Hidden || !got.Entries[1].Mine {
		t.Fatalf("anonymous entries for a participant: %+v", got.Entries)
	}
	got.Entries = nil
	a.must("GET", "/lists/"+su.ID+"/entries", nil, &got, 200)
	if got.Entries[0].Hidden || got.Entries[0].Email != "anna@example.com" {
		t.Fatalf("managers see names: %+v", got.Entries)
	}
	// the promise holds: anonymity cannot be switched off once people took part
	a.must("PUT", "/lists/"+su.ID, signupList(map[string]any{"entries_public": true, "columns": l.Columns, "settings": map[string]any{"per_user_max": 2}}), nil, 409)

	// checklist: assignees and checkers of others stay hidden, no comments
	var cl struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Putzplan", "visibility": "authenticated", "entries_public": true, "columns": []any{},
		"settings": map[string]any{"anonymous": true, "checks_needed": 0}}, &cl, 201)
	var p1 struct{ ID int64 }
	a.must("POST", "/lists/"+cl.ID+"/items", map[string]any{"title": "Küche", "assignees": []string{"anna@example.com", "bert@example.com"}}, &p1, 201)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/check", cl.ID, p1.ID), map[string]any{"checked": true}, nil, 200)
	bert.must("POST", fmt.Sprintf("/lists/%s/items/%d/comments", cl.ID, p1.ID), map[string]string{"body": "Hallo"}, nil, 400)
	var v lists.ItemsView
	bert.must("GET", "/lists/"+cl.ID+"/items", nil, &v, 200)
	it := v.Items[0]
	if !v.Anonymous || v.Secret || len(it.Checkers) != 0 || len(it.Assignees) != 2 || !it.ForMe {
		t.Fatalf("anonymous checklist: %+v", v)
	}
	hidden, me := 0, 0
	for _, as := range it.Assignees {
		if as.Hidden && as.Name == "" && as.Email == "" {
			hidden++
		}
		if as.Me && !as.Hidden {
			me++
		}
	}
	if hidden != 1 || me != 1 {
		t.Fatalf("assignees: %+v", it.Assignees)
	}

	// secret survey: nobody sees names, not even managers; only numbers
	var sv struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "survey", "title": "Zufriedenheit", "visibility": "authenticated", "columns": []any{},
		"settings": map[string]any{"secret": true}}, &sv, 201)
	var q struct{ ID int64 }
	a.must("POST", "/lists/"+sv.ID+"/items", map[string]any{"title": "Essen"}, &q, 201)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", sv.ID, q.ID), map[string]any{"answer": "yes"}, nil, 200)
	v = lists.ItemsView{}
	a.must("GET", "/lists/"+sv.ID+"/items", nil, &v, 200)
	if !v.Secret || !v.Anonymous || len(v.Items[0].Checkers) != 0 || v.Items[0].Counts["yes"] != 1 {
		t.Fatalf("secret survey for the manager: %+v", v)
	}
	v = lists.ItemsView{}
	anna.must("GET", "/lists/"+sv.ID+"/items", nil, &v, 200)
	if len(v.Items[0].Checkers) != 1 || !v.Items[0].Checkers[0].Me || v.Items[0].MyAnswer != "yes" {
		t.Fatalf("own answer stays visible: %+v", v.Items[0])
	}
	a.must("PUT", "/lists/"+sv.ID, map[string]any{"type": "survey", "title": "Zufriedenheit", "visibility": "authenticated", "columns": []any{},
		"settings": map[string]any{"anonymous": true}}, nil, 409)
	a.must("PUT", "/lists/"+sv.ID, map[string]any{"type": "survey", "title": "Zufriedenheit 2", "visibility": "authenticated", "columns": []any{},
		"settings": map[string]any{"secret": true}}, nil, 200)
}

func TestPollOthersAdd(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	var created struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "poll", "title": "Ausflug", "visibility": "authenticated", "columns": []any{}}, &created, 201)
	id := created.ID
	var berg, see struct{ ID int64 }
	a.must("POST", "/lists/"+id+"/items", map[string]any{"title": "Berg"}, &berg, 201)
	anna.must("POST", "/lists/"+id+"/items", map[string]any{"title": "See"}, nil, 403) // not allowed yet
	a.must("PUT", "/lists/"+id, map[string]any{"type": "poll", "title": "Ausflug", "visibility": "authenticated", "columns": []any{},
		"settings": map[string]any{"others_add": true}}, nil, 200)
	anna.must("POST", "/lists/"+id+"/items", map[string]any{"title": "See"}, &see, 201)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, see.ID), map[string]any{"title": "Badesee"}, nil, 200)
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, berg.ID), map[string]any{"title": "Alm"}, nil, 403) // not her own
	anna.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", id, berg.ID), nil, nil, 403)
	var v lists.ItemsView
	anna.must("GET", "/lists/"+id+"/items", nil, &v, 200)
	if !v.MayPropose || len(v.Items) != 2 || v.Items[0].Own || !v.Items[1].Own || v.Items[1].Title != "Badesee" {
		t.Fatalf("poll with options from others: %+v", v)
	}
	anna.must("DELETE", fmt.Sprintf("/lists/%s/items/%d", id, see.ID), nil, nil, 200)
}

// TestItemsPrivacy: names of answers, comments and assignees in anonymous and
// secret lists; free answers of a secret questionnaire do not tell which
// belong together.
func TestItemsPrivacy(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	people := map[string]*client{}
	for _, n := range []string{"anna", "bert"} {
		people[n] = e.client()
		people[n].login(n + "@example.com")
	}
	list := func(title string, settings map[string]any) string {
		var l struct{ ID string }
		a.must("POST", "/lists", map[string]any{"type": "questionnaire", "title": title, "visibility": "authenticated", "entries_public": true, "columns": []any{}, "settings": settings}, &l, 201)
		for _, q := range []string{"Beruf", "Meinung"} {
			var it struct{ ID int64 }
			a.must("POST", "/lists/"+l.ID+"/items", map[string]any{"kind": "text", "title": q}, &it, 201)
			for _, n := range []string{"anna", "bert"} { // anna first, in both questions
				v := map[string]string{"annaBeruf": "Wirtin", "annaMeinung": "schlecht", "bertBeruf": "Lehrer", "bertMeinung": "sehr gut"}[n+q]
				people[n].must("PUT", fmt.Sprintf("/lists/%s/items/%d/response", l.ID, it.ID), map[string]any{"value": v}, nil, 200)
			}
		}
		return l.ID
	}
	see := func(c *client, id string) string {
		var v lists.ItemsView
		c.must("GET", "/lists/"+id+"/items", nil, &v, 200)
		var out []string
		for _, it := range v.Items {
			for _, r := range it.Values {
				who := cmp.Or(r.Who.Email, r.Who.Name, "?")
				if r.Who.Me {
					who = "ich"
				}
				if r.Who.Hidden && (r.Who.At != nil || r.Who.Ref != 0 || r.Who.Name+r.Who.Email != "") {
					t.Fatalf("hidden, but: %+v", r.Who)
				}
				out = append(out, who+"="+r.Value)
			}
		}
		return strings.Join(out, " ")
	}
	secret, anonymous := list("Geheim", map[string]any{"secret": true}), list("Anonym", map[string]any{"anonymous": true})
	for _, x := range []struct {
		who, id string
		c       *client
		want    string
	}{
		{"admin", secret, a, "?=Lehrer ?=Wirtin ?=schlecht ?=sehr gut"},
		{"anna", secret, people["anna"], "?=Lehrer ich=Wirtin ich=schlecht ?=sehr gut"},
		{"admin", anonymous, a, "anna@example.com=Wirtin bert@example.com=Lehrer anna@example.com=schlecht bert@example.com=sehr gut"},
		{"bert", anonymous, people["bert"], "ich=Lehrer ?=Wirtin ?=schlecht ich=sehr gut"},
	} {
		if got := see(x.c, x.id); got != x.want {
			t.Errorf("%s: %s, want %s", x.who, got, x.want)
		}
	}
}

// a select column with several options at once: a list of known, different options,
// kept in the order of the options; exported joined with "; ".
func TestMultipleChoice(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	cols := []map[string]any{{"label": "Essen", "type": "select", "multiple": true, "options": []string{"Fleisch", "Fisch", "Vegetarisch"}},
		{"label": "Name", "type": "text", "multiple": true}}
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"columns": cols, "settings": map[string]any{"per_user_max": 10}}), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	if !l.Columns[0].Multiple || l.Columns[1].Multiple {
		t.Fatalf("multiple only for select: %+v", l.Columns)
	}
	food := l.Columns[0].ID
	add := func(v any, code int) {
		a.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{food: v}}, nil, code)
	}
	add([]string{"Vegetarisch", "Fleisch"}, 201)
	add([]string{"Fleisch", "Fleisch"}, 400) // twice
	add([]string{"Fleisch", "Suppe"}, 400)   // unknown
	add([]any{"Fleisch", 3}, 400)
	add("Fisch", 201)    // one option as text
	add([]string{}, 201) // nothing chosen, not required
	var got struct{ Entries []lists.Entry }
	a.must("GET", "/lists/"+created.ID+"/entries", nil, &got, 200)
	if fmt.Sprint(got.Entries[0].Values[food]) != "[Fleisch Vegetarisch]" || fmt.Sprint(got.Entries[1].Values[food]) != "[Fisch]" {
		t.Fatalf("values: %v / %v", got.Entries[0].Values[food], got.Entries[1].Values[food])
	}
	if _, has := got.Entries[2].Values[food]; has {
		t.Fatalf("empty choice stored: %v", got.Entries[2].Values)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/lists/"+created.ID+"/export.csv", nil)
	res, err := a.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(body), "Fleisch; Vegetarisch") {
		t.Fatalf("export: %s", body)
	}
	// a required multiple choice needs at least one option
	cols[0]["required"] = true
	cols[0]["id"] = food
	a.must("PUT", "/lists/"+created.ID, signupList(map[string]any{"columns": cols, "settings": map[string]any{"per_user_max": 10}}), nil, 200)
	add([]string{}, 400)
}

func TestWelcomeMail(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	ctx := context.Background()
	var created struct{ ID int64 }
	a.must("POST", "/users", map[string]any{"email": "neu@example.com", "name": "Neu"}, &created, 200)
	first := e.lastLink("neu@example.com")
	mails := e.mailsTo("neu@example.com")
	if first == "" || len(mails) != 1 || !strings.Contains(mails[0], "Hallo Neu,") || !strings.Contains(mails[0], "neu@example.com") {
		t.Fatalf("welcome mail: %q", mails)
	}
	var exp time.Time
	if err := e.pool.QueryRow(ctx, `SELECT expires_at FROM login_links WHERE email='neu@example.com' AND welcome`).Scan(&exp); err != nil || time.Until(exp) < 6*24*time.Hour {
		t.Fatalf("welcome link expiry: %v %v", exp, err)
	}
	confirmed := func() bool {
		var users []auth.User
		a.must("GET", "/users", nil, &users, 200)
		for _, u := range users {
			if u.ID == created.ID {
				return u.Confirmed
			}
		}
		t.Fatal("user missing")
		return false
	}
	if confirmed() {
		t.Fatal("new account counts as confirmed")
	}
	// sending again replaces the link
	a.must("POST", fmt.Sprintf("/users/%d/welcome", created.ID), nil, nil, 200)
	second := e.lastLink("neu@example.com")
	if second == "" || second == first {
		t.Fatal("no new welcome link")
	}
	u := e.client()
	u.must("POST", "/auth/link/consume", map[string]string{"token": first}, nil, 400)
	u.must("POST", "/auth/link/consume", map[string]string{"token": second}, nil, 200)
	u.must("POST", "/auth/link/consume", map[string]string{"token": second}, nil, 400)
	if !confirmed() {
		t.Fatal("not confirmed after login")
	}
	a.must("POST", fmt.Sprintf("/users/%d/welcome", created.ID), nil, nil, 409)
	u.must("POST", fmt.Sprintf("/users/%d/welcome", created.ID), nil, nil, 403)
	a.must("POST", "/users/999999/welcome", nil, nil, 404)
	// at most 5 links an hour
	a.must("POST", "/users", map[string]any{"email": "viel@example.com"}, &created, 200)
	for range 4 {
		a.must("POST", fmt.Sprintf("/users/%d/welcome", created.ID), nil, nil, 200)
	}
	a.must("POST", fmt.Sprintf("/users/%d/welcome", created.ID), nil, nil, 429)
	// cleanup keeps welcome links until they expire
	if _, err := e.pool.Exec(ctx, `UPDATE login_links SET created_at = now() - interval '3 days' WHERE email='viel@example.com'`); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM login_links WHERE email='viel@example.com' AND expires_at > now()`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("valid welcome links after cleanup: %d %v", n, err)
	}
}

func TestListAddedNotice(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	ctx := context.Background()
	var team struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Team"}, &team, 200)
	owner, anna, bert := e.client(), e.client(), e.client()
	owner.login("owner@example.com")
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	for _, x := range users {
		if x.Email == "anna@example.com" || x.Email == "owner@example.com" {
			a.must("PUT", fmt.Sprintf("/users/%d", x.ID), map[string]any{"groups": []int64{team.ID}}, nil, 200)
		}
	}
	count := func(to string) (n int) {
		t.Helper()
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE to_addr=$1 AND subject='Neue Liste für dich: Ausflug'`, to).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	closes := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	var created struct{ ID string }
	owner.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{team.ID}, "closes_at": closes}), &created, 201)
	if count("anna@example.com") != 1 || count("owner@example.com") != 0 || count("bert@example.com") != 0 {
		t.Fatal("group members not told about the new list")
	}
	var ics string
	if err := e.pool.QueryRow(ctx, `SELECT ics FROM mail_outbox WHERE to_addr='anna@example.com' AND subject='Neue Liste für dich: Ausflug'`).Scan(&ics); err != nil ||
		!strings.Contains(ics, "DTSTART:"+closes.Format("20060102T150405Z")) || !strings.Contains(ics, "UID:"+created.ID+"-closes@") {
		t.Fatalf("deadline calendar file: %q %v", ics, err)
	}
	// saving again: the group is not new, nobody hears again
	owner.must("PUT", "/lists/"+created.ID, signupList(map[string]any{"visibility": "groups", "group_ids": []int64{team.ID}, "closes_at": closes}), nil, 200)
	if count("anna@example.com") != 1 {
		t.Fatal("told twice")
	}
	var roles []auth.Role
	a.must("GET", "/roles", nil, &roles, 200)
	var view int64
	for _, r := range roles {
		if r.Builtin == "view" {
			view = r.ID
		}
	}
	owner.must("POST", "/lists/"+created.ID+"/members", map[string]any{"role_id": view, "email": "bert@example.com", "notify": false}, nil, 201)
	if count("bert@example.com") != 0 {
		t.Fatal("notify false still sent")
	}
	cara := e.client()
	cara.login("cara@example.com")
	owner.must("POST", "/lists/"+created.ID+"/members", map[string]any{"role_id": view, "email": "cara@example.com"}, nil, 201)
	if count("cara@example.com") != 1 {
		t.Fatal("person not told")
	}
}

func TestCalendar(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	ctx := context.Background()
	var team struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Team"}, &team, 200)
	owner, anna := e.client(), e.client()
	owner.login("owner@example.com")
	anna.login("anna@example.com")
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	for _, x := range users {
		if x.Email == "anna@example.com" {
			a.must("PUT", fmt.Sprintf("/users/%d", x.ID), map[string]any{"groups": []int64{team.ID}}, nil, 200)
		}
	}
	closes := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	var shared, other, none struct{ ID string }
	owner.must("POST", "/lists", signupList(map[string]any{"title": "Probe", "visibility": "groups", "group_ids": []int64{team.ID}, "closes_at": closes}), &shared, 201)
	owner.must("POST", "/lists", signupList(map[string]any{"title": "Fremd", "closes_at": closes}), &other, 201)
	owner.must("POST", "/lists", signupList(map[string]any{"title": "Ohne"}), &none, 201)

	fetch := func(path string) (int, string) {
		t.Helper()
		res, err := http.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	var st auth.CalendarState
	anna.must("GET", "/calendar", nil, &st, 200)
	if st.Active {
		t.Fatal("calendar active from the start")
	}
	var link struct{ URL string }
	anna.must("POST", "/calendar", nil, &link, 200)
	_, file, ok := strings.Cut(link.URL, "/cal/")
	if !ok || !strings.HasSuffix(file, ".ics") {
		t.Fatalf("calendar url %q", link.URL)
	}
	code, ics := fetch("/cal/" + file)
	if code != 200 || !strings.Contains(ics, "SUMMARY:Schluss: Probe") || strings.Contains(ics, "Fremd") ||
		!strings.Contains(ics, "DTSTART:"+closes.Format("20060102T150405Z")) || !strings.Contains(ics, "UID:"+shared.ID+"-closes@") {
		t.Fatalf("feed: %d %q", code, ics)
	}
	anna.must("GET", "/calendar", nil, &st, 200)
	if !st.Active || st.Created == nil {
		t.Fatalf("state %+v", st)
	}
	// taking part makes a list appear
	var fremd lists.List
	anna.must("GET", "/lists/"+other.ID, nil, &fremd, 200)
	anna.must("POST", "/lists/"+other.ID+"/entries", map[string]any{"values": map[string]any{fremd.Columns[0].ID: "Anna"}}, nil, 201)
	if _, ics = fetch("/cal/" + file); !strings.Contains(ics, "SUMMARY:Schluss: Fremd") {
		t.Fatalf("list with own entry missing: %q", ics)
	}
	// a new link ends the old one; ending ends it
	var link2 struct{ URL string }
	anna.must("POST", "/calendar", nil, &link2, 200)
	_, file2, _ := strings.Cut(link2.URL, "/cal/")
	if code, _ = fetch("/cal/" + file); code != 404 {
		t.Fatalf("old link: %d", code)
	}
	if code, _ = fetch("/cal/" + file2); code != 200 {
		t.Fatalf("new link: %d", code)
	}
	anna.must("DELETE", "/calendar", nil, nil, 200)
	if code, _ = fetch("/cal/" + file2); code != 404 {
		t.Fatalf("ended link: %d", code)
	}
	if code, _ = fetch("/cal/cal_nichts.ics"); code != 404 {
		t.Fatalf("unknown link: %d", code)
	}
	e.client().must("POST", "/calendar", nil, nil, 401)

	// button: calendar file of one list
	code, ics = fetch("/api/v1/lists/" + shared.ID + "/calendar.ics")
	if code != 404 { // not public: needs login
		t.Fatalf("anonymous list ics: %d", code)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/lists/"+shared.ID+"/calendar.ics", nil)
	res, err := anna.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(b), "UID:"+shared.ID+"-closes@") || res.Header.Get("Content-Type") != "text/calendar; charset=utf-8" {
		t.Fatalf("list ics: %d %q", res.StatusCode, b)
	}
	owner.must("GET", "/lists/"+none.ID+"/calendar.ics", nil, nil, 404)

	// a new closing time: everyone involved hears it, with the moved event
	count := func() (n int) {
		t.Helper()
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE to_addr='anna@example.com' AND subject='Neue Schlusszeit: Probe' AND ics LIKE '%-closes@%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	later := closes.Add(24 * time.Hour)
	owner.must("PUT", "/lists/"+shared.ID, signupList(map[string]any{"title": "Probe", "visibility": "groups", "group_ids": []int64{team.ID}, "closes_at": later}), nil, 200)
	if count() != 1 {
		t.Fatal("new closing time not sent")
	}
	owner.must("PUT", "/lists/"+shared.ID, signupList(map[string]any{"title": "Probe", "visibility": "groups", "group_ids": []int64{team.ID}, "closes_at": later}), nil, 200)
	owner.must("PUT", "/lists/"+shared.ID, signupList(map[string]any{"title": "Probe", "visibility": "groups", "group_ids": []int64{team.ID}, "closes_at": closes, "notify": false}), nil, 200)
	if count() != 1 {
		t.Fatal("sent without a change or with notify false")
	}
}

func TestQuestionnaire(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	var created struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "questionnaire", "title": "Feedback", "visibility": "authenticated", "columns": []any{}}, &created, 201)
	path := "/lists/" + created.ID + "/items"
	// page breaks only in a questionnaire, not in a complex survey
	var cs struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "survey_complex", "title": "Ohne Seiten", "visibility": "authenticated", "columns": []any{}}, &cs, 201)
	a.must("POST", "/lists/"+cs.ID+"/items", map[string]any{"kind": "page"}, nil, 400)
	add := func(body map[string]any, want int) int64 {
		t.Helper()
		var x struct{ ID int64 }
		a.must("POST", path, body, &x, want)
		return x.ID
	}
	section := add(map[string]any{"kind": "section", "title": "Allgemein", "description": "Ein paar Fragen"}, 201)
	choices := add(map[string]any{"kind": "choices", "title": "Was hat gefallen?", "required": true, "answers": []map[string]any{{"label": "Essen", "counts": true}, {"label": "Musik"}}}, 201)
	yesno := add(map[string]any{"kind": "yesno", "title": "Wieder dabei?", "answers": []map[string]any{{"label": "ignoriert"}}}, 201)
	brk := add(map[string]any{"kind": "page", "title": "Teil 2", "description": "x"}, 201) // a page break: no title, no text
	scale := add(map[string]any{"kind": "scale", "title": "Note", "config": map[string]any{"min": 1, "max": 5, "low": "schlecht", "high": "super"}}, 201)
	number := add(map[string]any{"kind": "number", "title": "Wie viele Personen?", "config": map[string]any{"min": 0, "max": 20}}, 201)
	date := add(map[string]any{"kind": "date", "title": "Wunschtermin"}, 201)
	text := add(map[string]any{"kind": "text", "title": "Name des Lieblingslieds"}, 201)
	long := add(map[string]any{"kind": "textarea", "title": "Sonst noch etwas?"}, 201)
	add(map[string]any{"kind": "quiz", "title": "x"}, 400)
	add(map[string]any{"kind": "scale", "title": "x", "config": map[string]any{"min": 3, "max": 5}}, 400)
	slider := add(map[string]any{"kind": "slider", "title": "Zufriedenheit", "config": map[string]any{"min": 0, "max": 10, "step": 0.5, "low": "gar nicht", "high": "sehr"}}, 201)
	for _, bad := range []map[string]any{{"min": 5, "max": 5}, {"min": 0, "max": 10, "step": 3}, {"min": 0, "max": 100000, "step": 1}, {"min": 0, "max": 10, "step": -1}, {"low": "a\nb"}} {
		add(map[string]any{"kind": "slider", "title": "x", "config": bad}, 400)
	}
	add(map[string]any{"kind": "number", "title": "x", "config": map[string]any{"min": 5, "max": 1}}, 400)
	add(map[string]any{"kind": "section", "title": ""}, 400)

	ans := func(c *client, id int64, body map[string]any, want int) {
		t.Helper()
		c.must("PUT", fmt.Sprintf("%s/%d/answer", path, id), body, nil, want)
	}
	resp := func(c *client, id int64, v string, want int) {
		t.Helper()
		c.must("PUT", fmt.Sprintf("%s/%d/response", path, id), map[string]any{"value": v}, nil, want)
	}
	var v lists.ItemsView
	anna.must("GET", path, nil, &v, 200)
	byID := map[int64]lists.Item{}
	for _, it := range v.Items {
		byID[it.ID] = it
	}
	if byID[brk].Title != "" || byID[brk].Description != "" || byID[brk].MayCheck || byID[section].MayCheck || byID[yesno].Kind != "yesno" || len(byID[yesno].Answers) != 2 || !byID[choices].Required || byID[scale].Config == nil || *byID[scale].Config.Max != 5 {
		t.Fatalf("questions: %+v", v.Items)
	}
	essen, musik := byID[choices].Answers[0].ID, byID[choices].Answers[1].ID
	ans(anna, choices, map[string]any{"answer": essen, "checked": true}, 200) // several answers
	ans(anna, choices, map[string]any{"answer": musik, "checked": true}, 200)
	ans(anna, yesno, map[string]any{"answer": "yes"}, 200)
	ans(anna, yesno, map[string]any{"answer": "maybe"}, 400)
	ans(anna, scale, map[string]any{"answer": "yes"}, 400)   // a value question
	ans(anna, section, map[string]any{"answer": "yes"}, 400) // no answers
	resp(anna, scale, "4", 200)
	resp(anna, scale, "6", 400)
	resp(anna, scale, "2.5", 400)
	resp(anna, slider, "7.5", 200)
	resp(anna, slider, "7,5", 200)
	resp(anna, slider, "7.3", 400)  // not on a step
	resp(anna, slider, "10.5", 400) // above the maximum
	resp(anna, number, "3,5", 200)
	resp(anna, number, "21", 400)
	resp(anna, date, "2031-02-29", 400)
	resp(anna, date, "2031-03-01", 200)
	resp(anna, text, "eine\nzweite Zeile", 400)
	resp(anna, text, strings.Repeat("x", 501), 400)
	resp(anna, text, "  Bohemian Rhapsody ", 200)
	resp(anna, long, "Danke!\nAlles super.", 200)
	resp(anna, choices, "x", 400)
	resp(bert, scale, "2", 200)
	resp(bert, scale, "", 200) // removes the answer

	anna.must("GET", path, nil, &v, 200)
	for _, it := range v.Items {
		byID[it.ID] = it
	}
	if byID[slider].MyValue != "7.5" || *byID[slider].Config.Step != 0.5 || byID[slider].Config.High != "sehr" ||
		byID[scale].MyValue != "4" || byID[number].MyValue != "3.5" || byID[text].MyValue != "Bohemian Rhapsody" || byID[date].MyValue != "2031-03-01" ||
		len(byID[scale].Values) != 1 || len(byID[choices].MyAnswers) != 2 {
		t.Fatalf("answers: %+v", byID)
	}
	// the kind of a question with answers stays; choice and choices may switch
	a.must("PUT", fmt.Sprintf("%s/%d", path, scale), map[string]any{"kind": "number", "title": "Note"}, nil, 409)
	a.must("PUT", fmt.Sprintf("%s/%d", path, choices), map[string]any{"kind": "choice", "title": "Was hat gefallen?"}, nil, 200)
	a.must("PUT", fmt.Sprintf("%s/%d", path, section), map[string]any{"kind": "text", "title": "Allgemein"}, nil, 200)

	// export with the answers; the overview counts free answers as taking part
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/lists/"+created.ID+"/export.csv", nil)
	res, err := a.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	csv, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(csv), "Bohemian Rhapsody") || !strings.Contains(string(csv), "Essen: 1") {
		t.Fatalf("export: %s", csv)
	}
	var sum []lists.Summary
	bert.must("GET", "/lists", nil, &sum, 200)
	resp(bert, long, "Bert war da", 200)
	var mine struct {
		Responses []map[string]any `json:"responses"`
	}
	bert.must("GET", "/me/export", nil, &mine, 200)
	if len(mine.Responses) != 1 {
		t.Fatalf("data export: %+v", mine)
	}
	// deleting the account removes free text, other answers stay
	resp(bert, scale, "3", 200)
	bert.must("DELETE", "/me", map[string]any{"confirm": "bert@example.com"}, nil, 200)
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM item_responses r JOIN users u ON u.id=r.user_id WHERE u.kind='deleted'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("responses after deletion: %d %v", n, err)
	}
}

func TestTimeZone(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	ctx := context.Background()
	var team struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Team"}, &team, 200)
	owner, anna, bert := e.client(), e.client(), e.client()
	owner.login("owner@example.com")
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	for _, bad := range []string{"Mars/Olympus", "../etc/passwd", "/etc/localtime", "Local", strings.Repeat("A", 65)} {
		anna.must("PUT", "/me", map[string]any{"name": "Anna", "lang": "de", "time_zone": bad}, nil, 400)
	}
	anna.must("PUT", "/me", map[string]any{"name": "Anna", "lang": "de", "time_zone": "America/New_York"}, nil, 200)
	anna.must("PUT", "/me", map[string]any{"name": "Anna", "lang": "de"}, nil, 200) // missing = unchanged
	var me struct {
		User struct {
			TimeZone string `json:"time_zone"`
		}
	}
	anna.must("GET", "/me", nil, &me, 200)
	if me.User.TimeZone != "America/New_York" {
		t.Fatalf("time zone %q", me.User.TimeZone)
	}
	var users []auth.User
	a.must("GET", "/users", nil, &users, 200)
	for _, x := range users {
		if x.Email == "anna@example.com" || x.Email == "bert@example.com" {
			a.must("PUT", fmt.Sprintf("/users/%d", x.ID), map[string]any{"groups": []int64{team.ID}}, nil, 200)
		}
	}
	closes := time.Date(2099, 1, 15, 12, 0, 0, 0, time.UTC)
	owner.must("POST", "/lists", signupList(map[string]any{"visibility": "groups", "group_ids": []int64{team.ID}, "closes_at": closes}), nil, 201)
	body := func(to string) (b string) {
		t.Helper()
		if err := e.pool.QueryRow(ctx, `SELECT body FROM mail_outbox WHERE to_addr=$1 AND subject='Neue Liste für dich: Ausflug'`, to).Scan(&b); err != nil {
			t.Fatal(err)
		}
		b, err := secret.MailBody.Open(b)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if b := body("anna@example.com"); !strings.Contains(b, "15.01.2099, 07:00 Uhr (EST)") {
		t.Errorf("chosen zone not used:\n%s", b)
	}
	if b := body("bert@example.com"); !strings.Contains(b, "15.01.2099, 13:00 Uhr (CET)") {
		t.Errorf("default zone not used:\n%s", b)
	}
	// back to automatic
	anna.must("PUT", "/me", map[string]any{"name": "Anna", "lang": "de", "time_zone": ""}, nil, 200)
	anna.must("GET", "/me", nil, &me, 200)
	if me.User.TimeZone != "" {
		t.Fatalf("time zone %q", me.User.TimeZone)
	}
}

func TestWaitlist(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	ctx := context.Background()
	settings := map[string]any{"capacity": 3, "per_user_max": 1, "waitlist": true}
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"title": "Kurs", "settings": settings}), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	entry := map[string]any{"values": map[string]any{l.Columns[0].ID: "x"}}
	// many at the same moment: three get a place, the others a place on the waiting list each
	clients := make([]*client, 8)
	for i := range clients {
		clients[i] = e.client()
		clients[i].login(fmt.Sprintf("p%d@example.com", i))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	places := map[int]int{}
	for _, c := range clients {
		wg.Add(1)
		go func(c *client) {
			defer wg.Done()
			var r struct{ Waiting int }
			if c.do("POST", "/lists/"+created.ID+"/entries", entry, &r) == 201 {
				mu.Lock()
				places[r.Waiting]++
				mu.Unlock()
			}
		}(c)
	}
	wg.Wait()
	if places[0] != 3 || len(places) != 6 {
		t.Fatalf("places %v", places)
	}
	for w := 1; w <= 5; w++ {
		if places[w] != 1 {
			t.Fatalf("waiting places %v", places)
		}
	}
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	if l.EntryCount != 3 || l.Waiting != 5 {
		t.Fatalf("counts %d %d", l.EntryCount, l.Waiting)
	}
	type view struct {
		Entries []lists.Entry
	}
	who := func(c *client) lists.Entry {
		t.Helper()
		var v view
		c.must("GET", "/lists/"+created.ID+"/entries", nil, &v, 200)
		if len(v.Entries) != 1 {
			t.Fatalf("own entries %d", len(v.Entries))
		}
		return v.Entries[0]
	}
	var first, second *client
	var placed *client
	for _, c := range clients {
		switch who(c).Waiting {
		case 0:
			placed = c
		case 1:
			first = c
		case 2:
			second = c
		}
	}
	mails := func(subject string) (n int) {
		t.Helper()
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM mail_outbox WHERE subject=$1`, subject).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// a place becomes free: the first on the waiting list gets it and a message
	placed.must("DELETE", fmt.Sprintf("/lists/%s/entries/%d", created.ID, who(placed).ID), nil, nil, 200)
	if who(first).Waiting != 0 || who(second).Waiting != 1 || mails("Du hast einen Platz: Kurs") != 1 {
		t.Fatal("the first on the waiting list did not move up")
	}
	// fewer places: nobody loses a place; more places: the waiting move up
	settings["capacity"] = 1
	a.must("PUT", "/lists/"+created.ID, signupList(map[string]any{"title": "Kurs", "settings": settings}), nil, 200)
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	if l.EntryCount != 3 || l.Waiting != 4 {
		t.Fatalf("counts after fewer places %d %d", l.EntryCount, l.Waiting)
	}
	settings["capacity"] = 5
	a.must("PUT", "/lists/"+created.ID, signupList(map[string]any{"title": "Kurs", "settings": settings}), nil, 200)
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	if l.EntryCount != 5 || l.Waiting != 2 || mails("Du hast einen Platz: Kurs") != 3 || who(second).Waiting != 0 {
		t.Fatalf("counts after more places %d %d", l.EntryCount, l.Waiting)
	}
	// the export names the place on the waiting list in the last column
	res, err := a.hc.Get(e.srv.URL + "/api/v1/lists/" + created.ID + "/export.csv")
	if err != nil {
		t.Fatal(err)
	}
	csv, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(csv), "Warteliste") {
		t.Fatalf("export without waiting list:\n%s", csv)
	}
	// without a waiting list a full list refuses
	var full struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"settings": map[string]any{"capacity": 1}}), &full, 201)
	a.must("GET", "/lists/"+full.ID, nil, &l, 200)
	a.must("POST", "/lists/"+full.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "x"}}, nil, 201)
	clients[0].must("POST", "/lists/"+full.ID+"/entries", map[string]any{"values": map[string]any{l.Columns[0].ID: "y"}}, nil, 409)
}

func TestTemplates(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	ctx := context.Background()
	anna := e.client()
	anna.login("anna@example.com")
	data := map[string]any{"type": "signup", "title": "Sommerfest", "settings": map[string]any{"capacity": 3},
		"items": []any{}, "columns": []map[string]any{{"label": "Name", "type": "text"}}}
	var tpl struct{ ID int64 }
	a.must("POST", "/templates", map[string]any{"name": " Fest ", "type": "signup", "data": data}, &tpl, 201)
	for _, bad := range []map[string]any{
		{"name": "", "type": "signup", "data": data},
		{"name": "Zwei\nZeilen", "type": "signup", "data": data},
		{"name": "x", "type": "checklist", "data": data}, // data of another type
		{"name": "x", "type": "nope", "data": map[string]any{"type": "nope"}},
		{"name": "x", "type": "signup", "data": []int{1}},
		{"name": "x", "type": "signup", "data": map[string]any{"type": "signup", "big": strings.Repeat("x", 300<<10)}},
	} {
		code := a.do("POST", "/templates", bad, nil)
		if code != 400 {
			t.Errorf("accepted %v: %d", bad["name"], code)
		}
	}
	var list []lists.Template
	a.must("GET", "/templates", nil, &list, 200)
	if len(list) != 1 || list[0].Name != "Fest" || list[0].Type != "signup" || list[0].Data != nil {
		t.Fatalf("templates %+v", list)
	}
	var got lists.Template
	a.must("GET", fmt.Sprintf("/templates/%d", tpl.ID), nil, &got, 200)
	if !strings.Contains(string(got.Data), `"Sommerfest"`) {
		t.Fatalf("data %s", got.Data)
	}
	// only the owner sees and deletes it
	anna.must("GET", fmt.Sprintf("/templates/%d", tpl.ID), nil, nil, 404)
	anna.must("DELETE", fmt.Sprintf("/templates/%d", tpl.ID), nil, nil, 404)
	anna.must("GET", "/templates", nil, &list, 200)
	if len(list) != 0 {
		t.Fatalf("templates of others: %+v", list)
	}
	// in the data export, and gone with the account
	anna.must("POST", "/templates", map[string]any{"name": "Meins", "type": "signup", "data": data}, nil, 201)
	var d struct{ Templates []map[string]any }
	anna.must("GET", "/me/export", nil, &d, 200)
	if len(d.Templates) != 1 || d.Templates[0]["name"] != "Meins" {
		t.Fatalf("export %+v", d.Templates)
	}
	anna.must("DELETE", "/me", map[string]string{"confirm": "anna@example.com"}, nil, 200)
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM list_templates WHERE name='Meins'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("template kept after account deletion: %d %v", n, err)
	}
	a.must("DELETE", fmt.Sprintf("/templates/%d", tpl.ID), nil, nil, 200)
	a.must("DELETE", fmt.Sprintf("/templates/%d", tpl.ID), nil, nil, 404)
}

func TestExtraQuestions(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	var plain, created struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "dates", "title": "Ohne", "visibility": "authenticated"}, &plain, 201)
	a.must("POST", "/lists", map[string]any{"type": "dates", "title": "Probe", "visibility": "authenticated",
		"columns": []map[string]any{{"label": "Essen", "type": "select", "options": []string{"Fleisch", "Vegetarisch"}, "required": true}}}, &created, 201)
	a.must("POST", "/lists/"+created.ID+"/items", map[string]any{"starts_at": time.Date(2099, 5, 1, 18, 0, 0, 0, time.UTC)}, nil, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	if len(l.Columns) != 1 || l.Columns[0].ID == "" {
		t.Fatalf("columns %+v", l.Columns)
	}
	col := l.Columns[0].ID
	anna.must("POST", "/lists/"+plain.ID+"/entries", map[string]any{"values": map[string]any{}}, nil, 409)   // no extra questions
	anna.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{}}, nil, 400) // required
	anna.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{col: "Vegetarisch"}}, nil, 201)
	anna.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{col: "Fleisch"}}, nil, 409) // once per person
	var v struct{ Entries []lists.Entry }
	a.must("GET", "/lists/"+created.ID+"/entries", nil, &v, 200)
	if len(v.Entries) != 1 || v.Entries[0].Values[col] != "Vegetarisch" {
		t.Fatalf("answers %+v", v.Entries)
	}
	get := func(q string) string {
		t.Helper()
		res, err := a.hc.Get(e.srv.URL + "/api/v1/lists/" + created.ID + "/export.csv" + q)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("export %d: %s", res.StatusCode, b)
		}
		return string(b)
	}
	if csv := get("?part=answers&meta=1"); !strings.Contains(csv, "Essen") || !strings.Contains(csv, "Vegetarisch") || !strings.Contains(csv, "anna@example.com") {
		t.Fatalf("answers export:\n%s", csv)
	}
	if csv := get(""); strings.Contains(csv, "Vegetarisch") {
		t.Fatalf("dates export with answers:\n%s", csv)
	}
	// other list types still have no columns, sign-up lists still need one
	var cl struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Packen", "visibility": "authenticated",
		"columns": []map[string]any{{"label": "x", "type": "text"}}}, &cl, 201)
	a.must("GET", "/lists/"+cl.ID, nil, &l, 200)
	if len(l.Columns) != 0 {
		t.Fatalf("checklist with columns %+v", l.Columns)
	}
	a.must("POST", "/lists", signupList(map[string]any{"columns": []any{}}), nil, 400)
}

func TestPollMethods(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna, bert := e.client(), e.client()
	anna.login("anna@example.com")
	bert.login("bert@example.com")
	newPoll := func(set map[string]any) string {
		var c struct{ ID string }
		a.must("POST", "/lists", map[string]any{"type": "poll", "title": "Ziel", "visibility": "authenticated", "entries_public": true, "settings": set}, &c, 201)
		return c.ID
	}
	add := func(id, title string) string {
		var it struct{ ID int64 }
		a.must("POST", "/lists/"+id+"/items", map[string]any{"title": title}, &it, 201)
		return fmt.Sprint(it.ID)
	}
	view := func(c *client, id string) (map[string]lists.Item, lists.ItemsView) {
		t.Helper()
		var v lists.ItemsView
		c.must("GET", "/lists/"+id+"/items", nil, &v, 200)
		m := map[string]lists.Item{}
		for _, it := range v.Items {
			m[it.Title] = it
		}
		return m, v
	}
	// ranking: place 1 of 3 answers gets 3 points (Borda)
	rank := newPoll(map[string]any{"method": "rank"})
	A, B, C := add(rank, "Berg"), add(rank, "See"), add(rank, "Stadt")
	anna.must("PUT", "/lists/"+rank+"/items/"+A+"/check", map[string]any{"checked": true}, nil, 400)
	for _, bad := range []map[string]int{{A: 1, B: 1}, {A: 1, C: 3}, {A: 0}, {A: 4}, {"999999": 1}, {"x": 1}} {
		if code := anna.do("PUT", "/lists/"+rank+"/ballot", map[string]any{"values": bad}, nil); code != 400 {
			t.Errorf("ranking %v accepted: %d", bad, code)
		}
	}
	anna.must("PUT", "/lists/"+rank+"/ballot", map[string]any{"values": map[string]int{A: 1, B: 2}}, nil, 200)
	bert.must("PUT", "/lists/"+rank+"/ballot", map[string]any{"values": map[string]int{B: 1, C: 2, A: 3}}, nil, 200)
	m, v := view(anna, rank)
	if v.Method != "rank" || v.Voters != 2 || m["Berg"].Yes != 4 || m["See"].Yes != 5 || m["Stadt"].Yes != 2 || !m["See"].Best || m["Berg"].MyValue != "1" || m["Stadt"].MyValue != "" {
		t.Fatalf("ranking result %+v %+v", v, m)
	}
	// a deleted answer leaves no gap in the places
	a.must("DELETE", "/lists/"+rank+"/items/"+B, nil, nil, 200)
	m, _ = view(bert, rank)
	if m["Stadt"].MyValue != "1" || m["Berg"].MyValue != "2" || m["Stadt"].Yes != 2 || m["Berg"].Yes != 2+1 {
		t.Fatalf("after deleting %+v", m)
	}
	// the kind stays once someone voted
	a.must("PUT", "/lists/"+rank, map[string]any{"type": "poll", "title": "Ziel", "visibility": "authenticated", "settings": map[string]any{"method": "points"}}, nil, 409)
	// points: at most points_total in sum
	pts := newPoll(map[string]any{"method": "points", "points_total": 5})
	X, Y := add(pts, "Pizza"), add(pts, "Sushi")
	for _, bad := range []map[string]int{{X: 6}, {X: 3, Y: 3}, {X: -1}} {
		if code := anna.do("PUT", "/lists/"+pts+"/ballot", map[string]any{"values": bad}, nil); code != 400 {
			t.Errorf("points %v accepted: %d", bad, code)
		}
	}
	anna.must("PUT", "/lists/"+pts+"/ballot", map[string]any{"values": map[string]int{X: 3, Y: 2}}, nil, 200)
	bert.must("PUT", "/lists/"+pts+"/ballot", map[string]any{"values": map[string]int{X: 0, Y: 5}}, nil, 200)
	m, v = view(a, pts)
	if v.PointsTotal != 5 || m["Pizza"].Yes != 3 || m["Sushi"].Yes != 7 || m["Pizza"].Marks != 1 || !m["Sushi"].Best || len(m["Sushi"].Values) != 2 {
		t.Fatalf("points result %+v %+v", v, m)
	}
	anna.must("PUT", "/lists/"+pts+"/ballot", map[string]any{"values": map[string]int{}}, nil, 200) // no vote any more
	m, v = view(a, pts)
	if v.Voters != 1 || m["Pizza"].Yes != 0 {
		t.Fatalf("after taking back %+v %+v", v, m)
	}
	// choose polls do not take ballots
	ch := newPoll(nil)
	cid := add(ch, "Ja")
	anna.must("PUT", "/lists/"+ch+"/ballot", map[string]any{"values": map[string]int{cid: 1}}, nil, 400)
}

func TestOrderItems(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	var c struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Packen", "visibility": "authenticated"}, &c, 201)
	add := func(title string) int64 {
		var it struct{ ID int64 }
		a.must("POST", "/lists/"+c.ID+"/items", map[string]any{"title": title}, &it, 201)
		return it.ID
	}
	x, y, z := add("Zelt"), add("Kocher"), add("Lampe")
	titles := func() []string {
		var v lists.ItemsView
		a.must("GET", "/lists/"+c.ID+"/items", nil, &v, 200)
		var out []string
		for _, it := range v.Items {
			out = append(out, it.Title)
		}
		return out
	}
	// points not named (added meanwhile by others) stay behind in their order
	a.must("PUT", "/lists/"+c.ID+"/items/order", map[string]any{"ids": []int64{z, x}}, nil, 200)
	if got := fmt.Sprint(titles()); got != "[Lampe Zelt Kocher]" {
		t.Fatalf("order: %s", got)
	}
	a.must("PUT", "/lists/"+c.ID+"/items/order", map[string]any{"ids": []int64{y, z, x}}, nil, 200)
	if got := fmt.Sprint(titles()); got != "[Kocher Lampe Zelt]" {
		t.Fatalf("order: %s", got)
	}
	// twice the same point, a foreign point, a stranger
	a.must("PUT", "/lists/"+c.ID+"/items/order", map[string]any{"ids": []int64{y, y}}, nil, 400)
	a.must("PUT", "/lists/"+c.ID+"/items/order", map[string]any{"ids": []int64{999999}}, nil, 400)
	anna.must("PUT", "/lists/"+c.ID+"/items/order", map[string]any{"ids": []int64{x, y, z}}, nil, 403)
	if got := fmt.Sprint(titles()); got != "[Kocher Lampe Zelt]" {
		t.Fatalf("order changed: %s", got)
	}
}

func TestAllDayDates(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	a := e.admin()
	anna := e.client()
	anna.login("anna@example.com")
	var created struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "dates", "title": "Ausflug", "visibility": "authenticated", "columns": []any{}}, &created, 201)
	id := created.ID
	day := time.Date(2030, 7, 4, 0, 0, 0, 0, time.UTC)
	var one, two struct{ ID int64 }
	// a time of day is dropped; the same day as end means one day; an end before the start is refused
	a.must("POST", "/lists/"+id+"/items", map[string]any{"all_day": true, "starts_at": day.Add(13 * time.Hour), "ends_at": day.Add(15 * time.Hour)}, &one, 201)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"all_day": true, "starts_at": day.AddDate(0, 0, 7), "ends_at": day.AddDate(0, 0, 8), "title": "Wochenende"}, &two, 201)
	a.must("POST", "/lists/"+id+"/items", map[string]any{"all_day": true, "starts_at": day, "ends_at": day.AddDate(0, 0, -1)}, nil, 400)
	var v lists.ItemsView
	a.must("GET", "/lists/"+id+"/items", nil, &v, 200)
	if len(v.Items) != 2 || !v.Items[0].AllDay || !v.Items[0].StartsAt.Equal(day) || v.Items[0].EndsAt != nil || !v.Items[1].EndsAt.Equal(day.AddDate(0, 0, 8)) {
		t.Fatalf("items: %+v", v.Items)
	}
	anna.must("PUT", fmt.Sprintf("/lists/%s/items/%d/answer", id, two.ID), map[string]string{"answer": "yes"}, nil, 200)
	a.must("POST", "/lists/"+id+"/choose", map[string]int64{"item": two.ID}, nil, 200)
	// calendar: DATE values, the end the day after the last day; the mail names the days
	var sealed string
	if err := e.pool.QueryRow(ctx, `SELECT body FROM mail_outbox WHERE subject LIKE 'Termin festgelegt%' AND ics LIKE '%DTSTART;VALUE=DATE:20300711%'
		AND ics LIKE '%DTEND;VALUE=DATE:20300713%'`).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if body, err := secret.MailBody.Open(sealed); err != nil || !strings.Contains(body, "Donnerstag, 11.07.2030 – Freitag, 12.07.2030 (Wochenende)") {
		t.Fatalf("mail with calendar file: %v\n%s", err, body)
	}
	// changed back to a time of day
	a.must("PUT", fmt.Sprintf("/lists/%s/items/%d", id, one.ID), map[string]any{"starts_at": day.Add(9 * time.Hour)}, nil, 200)
	a.must("GET", "/lists/"+id+"/items", nil, &v, 200)
	if v.Items[0].AllDay || !v.Items[0].StartsAt.Equal(day.Add(9*time.Hour)) {
		t.Fatalf("item: %+v", v.Items[0])
	}
}

func TestEntryOrder(t *testing.T) {
	e := newEnv(t, true)
	a := e.admin()
	var created struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"settings": map[string]any{"per_user_max": 5, "numbered": true, "sort_fixed": true}}), &created, 201)
	var l lists.List
	a.must("GET", "/lists/"+created.ID, nil, &l, 200)
	name := l.Columns[0].ID
	u := e.client()
	u.login("anna@example.com")
	ids := map[string]int64{}
	for _, n := range []string{"Eins", "Zwei", "Drei"} {
		var entry struct{ ID int64 }
		u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{name: n}}, &entry, 201)
		ids[n] = entry.ID
	}
	order := func(c *client) string {
		t.Helper()
		var got struct{ Entries []lists.Entry }
		c.must("GET", "/lists/"+created.ID+"/entries", nil, &got, 200)
		byNr := map[int]string{}
		for _, x := range got.Entries {
			byNr[x.Nr] = x.Values[name].(string)
		}
		return fmt.Sprint(byNr[1], ",", byNr[2], ",", byNr[3])
	}
	if o := order(a); o != "Eins,Zwei,Drei" {
		t.Fatalf("start: %s", o)
	}
	move := func(c *client, n string, dir, status int) {
		t.Helper()
		c.must("POST", fmt.Sprintf("/lists/%s/entries/%d/move", created.ID, ids[n]), map[string]int{"dir": dir}, nil, status)
	}
	move(u, "Drei", -1, 403) // only managers
	move(a, "Drei", 2, 400)
	move(a, "Drei", -1, 200)
	move(a, "Drei", -1, 200)
	move(a, "Drei", -1, 200) // already first: nothing happens
	if o := order(a); o != "Drei,Eins,Zwei" {
		t.Fatalf("moved up: %s", o)
	}
	move(a, "Eins", 1, 200)
	if o := order(a); o != "Drei,Zwei,Eins" {
		t.Fatalf("moved down: %s", o)
	}
	// a new entry comes at the end; deleting one closes the gap
	var vier struct{ ID int64 }
	u.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{name: "Vier"}}, &vier, 201)
	u.must("DELETE", fmt.Sprintf("/lists/%s/entries/%d", created.ID, ids["Zwei"]), nil, nil, 200)
	if o := order(a); o != "Drei,Eins,Vier" {
		t.Fatalf("after new and deleted: %s", o)
	}
	// the export follows the order of the managers and starts with the number
	export := func(path string) string {
		t.Helper()
		req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/lists/"+path+"/export.csv", nil)
		res, err := a.hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("export %d", res.StatusCode)
		}
		return strings.TrimPrefix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\xef\xbb\xbf")
	}
	if got := export(created.ID); got != "Nr.,Name,Essen\n1,Drei,\n2,Eins,\n3,Vier,\n" {
		t.Fatalf("export: %q", got)
	}
	// a numbered checklist: the number of each point first
	var cl struct{ ID string }
	a.must("POST", "/lists", map[string]any{"type": "checklist", "title": "Packen", "visibility": "authenticated", "settings": map[string]any{"numbered": true}}, &cl, 201)
	for _, n := range []string{"Zelt", "Kocher"} {
		a.must("POST", "/lists/"+cl.ID+"/items", map[string]any{"title": n}, nil, 201)
	}
	if got := export(cl.ID); !strings.HasPrefix(got, "Nr.,Punkt,") || !strings.Contains(got, "\n1,Zelt,") || !strings.Contains(got, "\n2,Kocher,") {
		t.Fatalf("checklist export: %q", got)
	}
	// someone who sees only own entries gets no numbers
	b := e.client()
	b.login("bert@example.com")
	b.must("POST", "/lists/"+created.ID+"/entries", map[string]any{"values": map[string]any{name: "Bert"}}, nil, 201)
	var own struct{ Entries []lists.Entry }
	b.must("GET", "/lists/"+created.ID+"/entries", nil, &own, 200)
	if len(own.Entries) != 1 || own.Entries[0].Nr != 0 {
		t.Fatalf("own view: %+v", own.Entries)
	}
	a.must("POST", fmt.Sprintf("/lists/%s/entries/%d/move", created.ID, 999999), map[string]int{"dir": 1}, nil, 404)
}
