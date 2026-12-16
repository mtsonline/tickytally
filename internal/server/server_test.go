package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/lists"
	"github.com/mtsonline/tickytally/internal/mail"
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
	sender *mail.Sender
	mails  string
}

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
	s := &server.Server{Auth: e.auth, Lists: &lists.Service{Pool: pool}, Web: web.Public(), OpenAPI: web.OpenAPI, Version: "test", Wake: func() {}}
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
	a.must("PUT", fmt.Sprintf("/users/%d", uid), map[string]any{"perms": []string{"nope.perm"}}, nil, 400)
	// the last admin cannot remove the own admin right
	var me struct{ User auth.Principal }
	a.must("GET", "/me", nil, &me, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", me.User.UserID), map[string]any{"perms": []string{}}, nil, 409)
	// disabled accounts lose their session
	a.must("PUT", fmt.Sprintf("/users/%d", uid), map[string]any{"disabled": true}, nil, 200)
	u.must("GET", "/lists", nil, nil, 401)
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
	a.must("DELETE", fmt.Sprintf("/me/apikeys/%d", k.ID), nil, nil, 200)
	tool.bearer = k.Token
	tool.must("GET", "/lists", nil, nil, 401)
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
