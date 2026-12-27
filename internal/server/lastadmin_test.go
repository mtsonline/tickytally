package server_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mtsonline/tickytally/internal/directory"
)

// adminIDs returns the id of the admin role and of an account.
func (e *env) adminRole(t *testing.T) int64 {
	t.Helper()
	var id int64
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM roles WHERE builtin='admin'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *env) userID(t *testing.T, email string) int64 {
	t.Helper()
	var id int64
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE email=$1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *env) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLastAdminAtOnce: two administrators take the role from each other at
// the same moment. Both requests are held before they can commit; only one
// may go through.
func TestLastAdminAtOnce(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	role := e.adminRole(t)
	a.must("POST", "/users", map[string]any{"email": "bea@example.com", "name": "Bea", "roles": []int64{role}}, nil, 200)
	b := e.client()
	b.login("bea@example.com")
	ids := []int64{e.userID(t, "bea@example.com"), e.userID(t, "admin@example.com")}

	hold, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.Background()) }()
	if _, err := hold.Exec(t.Context(), `LOCK TABLE audit_log IN SHARE MODE`); err != nil { // the log is written last
		t.Fatal(err)
	}
	codes := make(chan int, 2)
	for i, c := range []*client{a, b} {
		go func() {
			codes <- c.do("PUT", fmt.Sprintf("/users/%d", ids[i]), map[string]any{"name": "X", "roles": []int64{}}, nil)
		}()
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var waiting int
		if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%d requests waiting, want 2", waiting)
		}
	}
	if err := hold.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 409}) || e.count(t, `SELECT count(*) FROM role_members WHERE role_id=$1`, role) != 1 {
		t.Fatalf("answers %v, administrators left: %d", got, e.count(t, `SELECT count(*) FROM role_members WHERE role_id=$1`, role))
	}
}

// TestLastAdminDirectory: the sync neither disables the last administrator
// nor takes the group that makes them one; everything else is synced. With
// another administrator the next run catches up.
func TestLastAdminDirectory(t *testing.T) {
	e := newEnv(t, false)
	ctx := t.Context()
	a := e.admin()
	role := e.adminRole(t)
	me := e.userID(t, "admin@example.com")
	var s map[string]any
	a.must("GET", "/directory", nil, &s, 200)
	for k, v := range map[string]any{"enabled": true, "url": "ldaps://ldap.example.com", "base_dn": "dc=example,dc=com",
		"group_mode": "memberof", "create_users": true, "disable_missing": true, "max_disable_percent": 100} {
		s[k] = v
	}
	a.must("PUT", "/directory", s, nil, 200)
	it := directory.Group{DN: "cn=it,ou=groups,dc=example,dc=com", Name: "IT"}
	people := func(admin, bert []directory.Group) []directory.Entry {
		return []directory.Entry{{Subject: "u-admin", Email: "admin@example.com", Name: "Admin", Groups: admin},
			{Subject: "u-bert", Email: "bert@example.com", Name: "Bert", Groups: bert}}
	}
	run := func(preview bool) directory.Report {
		t.Helper()
		var r directory.Report
		a.must("POST", "/directory/run", map[string]any{"preview": preview}, &r, 200)
		return r
	}
	e.dir.set(people([]directory.Group{it, chor}, []directory.Group{chor}))
	run(false)
	var gid int64
	if err := e.pool.QueryRow(ctx, `SELECT id FROM groups WHERE name='IT'`).Scan(&gid); err != nil {
		t.Fatal(err)
	}
	a.must("PUT", fmt.Sprintf("/groups/%d", gid), map[string]any{"name": "IT", "roles": []int64{role}}, nil, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", me), map[string]any{"name": "Admin", "lang": "de", "roles": []int64{}}, nil, 200)
	member := func(group string) int {
		return e.count(t, `SELECT count(*) FROM user_groups ug JOIN groups g ON g.id=ug.group_id WHERE ug.user_id=$1 AND g.name=$2`, me, group)
	}
	kept := func(r directory.Report, status string) {
		t.Helper()
		if r.Status != status || r.Counts["admins_kept"] != 1 || !slices.Contains(r.Notes, "admin_kept:admin@example.com") {
			t.Fatalf("run: %+v", r)
		}
	}
	logged := `SELECT count(*) FROM audit_log WHERE action='user.admin_kept' AND entity_id=$1`

	// the directory takes the group away: the other groups change, this one stays
	e.dir.set(people(nil, nil))
	kept(run(true), "preview")
	if member("Chor") != 1 || e.count(t, logged, me) != 0 {
		t.Fatal("preview changed data")
	}
	kept(run(false), "ok")
	if member("IT") != 1 || member("Chor") != 0 || e.count(t, `SELECT count(*) FROM user_groups`) != 1 {
		t.Fatal("groups after the run")
	}
	a.must("GET", "/users", nil, nil, 200) // still an administrator, still logged in
	// ... the same if the group itself still has somebody else, who is no full account
	if _, err := e.pool.Exec(ctx, `UPDATE users SET kind='guest' WHERE email='bert@example.com'`); err != nil {
		t.Fatal(err)
	}
	e.dir.set(people(nil, []directory.Group{it}))
	kept(run(false), "ok")
	if member("IT") != 1 {
		t.Fatal("last administrator lost the group")
	}
	// disabled there, or gone: the account stays usable, others are disabled
	for _, gone := range []bool{false, true} {
		e.dir.set(people(nil, nil), "u-admin", "u-bert")
		if gone {
			e.dir.set(nil)
		}
		if _, err := e.pool.Exec(ctx, `UPDATE users SET disabled_at=NULL WHERE email='bert@example.com'`); err != nil {
			t.Fatal(err)
		}
		r := run(false)
		kept(r, "ok")
		if r.Counts["disabled"] != 1 || e.count(t, `SELECT count(*) FROM users WHERE disabled_at IS NOT NULL AND email='bert@example.com'`) != 1 {
			t.Fatalf("others not disabled: %+v", r)
		}
		a.must("GET", "/users", nil, nil, 200)
	}
	if e.count(t, logged, me) != 1 || e.count(t, `SELECT count(*) FROM audit_log WHERE action='user.disable' AND entity_id=$1`, me) != 0 {
		t.Fatal("change log: once a day, and never as disabled")
	}
	// a second administrator: the next run catches up
	a.must("POST", "/users", map[string]any{"email": "bea@example.com", "name": "Bea", "roles": []int64{role}}, nil, 200)
	if r := run(false); r.Status != "ok" || r.Counts["disabled"] != 1 || r.Counts["admins_kept"] != 0 || member("IT") != 0 {
		t.Fatalf("not caught up: %+v", r)
	}
	a.must("GET", "/me/passkeys", nil, nil, 401)
}

// TestLastAdminOIDC: the groups of the provider do not take the last
// administrator's rights away.
func TestLastAdminOIDC(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	role := e.adminRole(t)
	me := e.userID(t, "admin@example.com")
	idp := newIdP(t)
	var l map[string]any
	a.must("GET", "/login-settings", nil, &l, 200)
	for k, v := range map[string]any{"oidc_enabled": true, "oidc_issuer": idp.srv.URL, "oidc_client_id": "tickytally",
		"oidc_client_secret": "geheim", "oidc_claim_groups": "groups"} {
		l[k] = v
	}
	a.must("PUT", "/login-settings", l, nil, 200)
	login := func(groups ...string) *client {
		t.Helper()
		idp.claims = func(nonce string) map[string]any {
			c := idp.person("admin-1", "admin@example.com", true)(nonce)
			c["groups"] = groups
			return c
		}
		c := e.client()
		if to := idp.login(c, "/"); to != "/#/" {
			t.Fatalf("login: %s", to)
		}
		return c
	}
	groups := func() string {
		var g string
		if err := e.pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(g.name, ',' ORDER BY g.name), '') FROM user_groups ug JOIN groups g ON g.id=ug.group_id
			WHERE ug.user_id=$1`, me).Scan(&g); err != nil {
			t.Fatal(err)
		}
		return g
	}
	login("IT", "Chor")
	var gid int64
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM groups WHERE name='IT'`).Scan(&gid); err != nil {
		t.Fatal(err)
	}
	a.must("PUT", fmt.Sprintf("/groups/%d", gid), map[string]any{"name": "IT", "roles": []int64{role}}, nil, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", me), map[string]any{"name": "Admin", "lang": "de", "roles": []int64{}}, nil, 200)
	login("Vorstand").must("GET", "/users", nil, nil, 200)
	if g := groups(); g != "IT,Vorstand" {
		t.Fatalf("groups: %s", g)
	}
	login() // no groups at all
	if g := groups(); g != "IT" {
		t.Fatalf("groups: %s", g)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action='user.admin_kept' AND entity_id=$1 AND after->>'via'='oidc'`, me); n != 1 {
		t.Fatalf("change log: %d", n)
	}
	// a second administrator: the next login catches up
	a.must("POST", "/users", map[string]any{"email": "bea@example.com", "name": "Bea", "roles": []int64{role}}, nil, 200)
	login().must("GET", "/users", nil, nil, 403)
	if g := groups(); g != "" {
		t.Fatalf("not caught up: %s", strings.TrimSpace(g))
	}
}
