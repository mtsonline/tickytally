package server_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/directory"
	"github.com/mtsonline/tickytally/internal/secret"
)

// fakeDir is the directory the sync reads in the tests.
type fakeDir struct {
	mu       sync.Mutex
	entries  []directory.Entry
	disabled []string
	err      error
}

func (f *fakeDir) set(entries []directory.Entry, disabled ...string) {
	f.mu.Lock()
	f.entries, f.disabled, f.err = entries, disabled, nil
	f.mu.Unlock()
}

func (f *fakeDir) Read(context.Context, directory.Settings) ([]directory.Entry, []string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.entries, f.disabled, f.err
}

// seenReader remembers with which settings the directory was read.
type seenReader struct{ last directory.Settings }

func (r *seenReader) Read(_ context.Context, s directory.Settings) ([]directory.Entry, []string, error) {
	r.last = s
	return nil, nil, nil
}

var chor = directory.Group{DN: "cn=chor,ou=groups,dc=example,dc=com", Name: "Chor"}

func TestDirectorySync(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	a := e.admin()
	var s map[string]any
	a.must("GET", "/directory", nil, &s, 200)
	with := func(change map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range s {
			out[k] = v
		}
		for k, v := range change {
			out[k] = v
		}
		return out
	}
	// settings: only admins, checked, the password never comes back
	var anna struct{ ID int64 }
	a.must("POST", "/users", map[string]any{"email": "anna@example.com", "name": "Anna"}, &anna, 200)
	u := e.client()
	u.login("anna@example.com")
	u.must("GET", "/directory", nil, nil, 403)
	u.must("POST", "/directory/run", map[string]any{}, nil, 403)
	a.must("PUT", "/directory", with(map[string]any{"enabled": true}), nil, 400)
	a.must("PUT", "/directory", with(map[string]any{"url": "ldap://ldap.example.com", "base_dn": "dc=example,dc=com"}), nil, 400) // unencrypted
	a.must("PUT", "/directory", with(map[string]any{"url": "ldaps://ldap.example.com", "base_dn": "dc=example,dc=com", "user_filter": "(mail=*"}), nil, 400)
	a.must("PUT", "/directory", with(map[string]any{"url": "ldaps://ldap.example.com", "base_dn": "dc=example,dc=com", "interval_minutes": 1}), nil, 400)
	a.must("PUT", "/directory", with(map[string]any{"url": "ldaps://ldap.example.com", "base_dn": "dc=example,dc=com", "attr_email": "mail)(x"}), nil, 400)
	a.must("PUT", "/directory", with(map[string]any{"enabled": true, "url": "ldaps://ldap.example.com", "base_dn": "dc=example,dc=com",
		"bind_dn": "cn=tickytally,dc=example,dc=com", "bind_password": "geheim-ldap"}), nil, 200)
	var got directory.Settings
	a.must("GET", "/directory", nil, &got, 200)
	if !got.PasswordSet || got.BindPassword != "" || !got.Enabled {
		t.Fatalf("settings: %+v", got)
	}
	a.must("GET", "/directory", nil, &s, 200)
	a.must("PUT", "/directory", with(nil), nil, 200) // without password: kept
	var leaked int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE before::text LIKE '%geheim-ldap%' OR after::text LIKE '%geheim-ldap%'`).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("password in audit log: %d %v", leaked, err)
	}
	var stored string
	if err := e.pool.QueryRow(ctx, `SELECT bind_password FROM directory_settings`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if pw, err := secret.LDAPBindPassword.Open(stored); err != nil || pw != "geheim-ldap" {
		t.Fatalf("password not kept: %v", err)
	}
	// another server: the stored password does not go along, it has to be entered again
	for _, change := range []map[string]any{{"url": "ldaps://evil.example.net"}, {"start_tls": true}} {
		var refused struct{ Error struct{ Message string } }
		if code := a.do("PUT", "/directory", with(change), &refused); code != 400 || refused.Error.Message != "err.ldap_password_again" {
			t.Fatalf("%v: %d %+v", change, code, refused)
		}
	}
	a.must("PUT", "/directory", with(map[string]any{"url": "ldaps://ldap2.example.com", "bind_password": "geheim-ldap2"}), nil, 200)
	a.must("PUT", "/directory", with(map[string]any{"bind_password": "geheim-ldap"}), nil, 200)
	// password from the environment: only for the address from the environment
	seen := &seenReader{}
	env := &directory.Service{Pool: e.pool, Password: "geheim-umgebung", URL: "ldaps://ldap2.example.com", Reader: seen}
	admin, err := e.auth.Load(ctx, e.userID(t, "admin@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := env.Get(ctx, admin)
	if err != nil || !st.PasswordEnv || !st.URLEnv || st.URLMissing || st.URL != "ldaps://ldap2.example.com" || st.BindPassword != "" {
		t.Fatalf("settings with the environment: %+v %v", st, err)
	}
	if _, err := env.RunNow(ctx, admin, true, false); err != nil || seen.last.URL != "ldaps://ldap2.example.com" || seen.last.BindPassword != "geheim-umgebung" {
		t.Fatalf("read with %q %q %v", seen.last.URL, seen.last.BindPassword, err)
	}
	st.URL = "ldaps://evil.example.net"
	if err := env.Save(ctx, admin, st); err != nil {
		t.Fatal(err)
	}
	if _, err := env.RunNow(ctx, admin, true, false); err != nil || seen.last.URL != "ldaps://ldap2.example.com" {
		t.Fatalf("password from the environment sent to %s (%v)", seen.last.URL, err)
	}
	// the unused stored one is dropped with the change of the address
	if err := e.pool.QueryRow(ctx, `SELECT bind_password FROM directory_settings`).Scan(&stored); err != nil || stored != "" {
		t.Fatalf("stored password would go to the new server: %v", err)
	}
	// no address in the environment: nothing is read, the run says why
	seen.last = directory.Settings{}
	env.URL = ""
	if st, err = env.Get(ctx, admin); err != nil || st.URLEnv || !st.URLMissing {
		t.Fatalf("settings without address: %+v %v", st, err)
	}
	if rep, err := env.RunNow(ctx, admin, false, false); err != nil || rep.Status != "failed" || rep.Message != "err.ldap_env_url" || seen.last.URL != "" {
		t.Fatalf("run without address: %+v %v", rep, err)
	}
	if _, err := e.pool.Exec(ctx, `DELETE FROM directory_runs; UPDATE directory_settings SET last_run_at=NULL`); err != nil {
		t.Fatal(err)
	}
	a.must("PUT", "/directory", with(map[string]any{"bind_password": "geheim-ldap"}), nil, 200)
	// a group of the administration with the name of a directory group stays as it is
	var vorstand struct{ ID int64 }
	a.must("POST", "/groups", map[string]any{"name": "Vorstand"}, &vorstand, 200)

	people := []directory.Entry{
		{Subject: "u-anna", Email: "Anna@example.com", Name: "Anna Aigner", Groups: []directory.Group{chor}},
		{Subject: "u-bert", Email: "bert@example.com", Name: "Bert", Groups: []directory.Group{chor, {DN: "cn=vorstand,dc=example,dc=com", Name: "Vorstand"}}},
		{Subject: "u-carla", Email: "carla@example.com", Name: "Carla"},
		{Subject: "u-none", Email: "keine adresse"},
	}
	e.dir.set(people, "u-carla")
	run := func(body map[string]any) directory.Report {
		t.Helper()
		var r directory.Report
		a.must("POST", "/directory/run", body, &r, 200)
		return r
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := e.pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// preview: counts, but nothing changes
	r := run(map[string]any{"preview": true})
	if r.Status != "preview" || r.Counts["created"] != 1 || r.Counts["linked"] != 1 || r.Counts["groups_created"] != 1 {
		t.Fatalf("preview: %+v", r)
	}
	if count(`SELECT count(*) FROM users WHERE email='bert@example.com'`) != 0 || count(`SELECT count(*) FROM user_identities`) != 0 {
		t.Fatal("preview changed data")
	}
	r = run(map[string]any{})
	if r.Status != "ok" || r.Counts["created"] != 1 || r.Counts["linked"] != 1 || r.Counts["skipped"] != 2 || r.Counts["groups_skipped"] != 1 {
		t.Fatalf("run: %+v", r)
	}
	if count(`SELECT count(*) FROM users WHERE email='bert@example.com' AND kind='user' AND name='Bert'`) != 1 ||
		count(`SELECT count(*) FROM users WHERE email='carla@example.com'`) != 0 ||
		count(`SELECT count(*) FROM users WHERE email='anna@example.com' AND name='Anna Aigner'`) != 1 {
		t.Fatal("accounts not as in the directory")
	}
	var groups []auth.Group
	a.must("GET", "/groups", nil, &groups, 200)
	var gid int64
	for _, g := range groups {
		if g.Name == "Chor" && g.Synced && g.Members == 2 {
			gid = g.ID
		}
		if g.Name == "Vorstand" && (g.Synced || g.Members != 0) {
			t.Fatalf("group of the administration changed: %+v", g)
		}
	}
	if gid == 0 {
		t.Fatalf("synced group: %+v", groups)
	}
	// a synced group keeps name and members; its roles can be given
	a.must("PUT", fmt.Sprintf("/groups/%d", gid), map[string]any{"name": "Anderer Name"}, nil, 409)
	a.must("DELETE", fmt.Sprintf("/groups/%d", gid), nil, nil, 409)
	var roles []struct {
		ID      int64
		Builtin string
		Scope   string
	}
	a.must("GET", "/roles", nil, &roles, 200)
	var creator int64
	for _, x := range roles {
		if x.Scope == "global" && x.Builtin == "admin" {
			creator = x.ID
		}
	}
	a.must("PUT", fmt.Sprintf("/groups/%d", gid), map[string]any{"name": "Chor", "roles": []int64{creator}}, nil, 200)
	a.must("PUT", fmt.Sprintf("/users/%d", anna.ID), map[string]any{"name": "Anna Aigner", "groups": []int64{vorstand.ID}}, nil, 200)
	if count(`SELECT count(*) FROM user_groups WHERE user_id=$1 AND group_id=$2`, anna.ID, gid) != 1 ||
		count(`SELECT count(*) FROM user_groups WHERE user_id=$1 AND group_id=$2`, anna.ID, vorstand.ID) != 1 {
		t.Fatal("editing a person changed the synced group")
	}

	// bert is no longer in the directory: 1 of 2 linked accounts would be disabled (more than 10 %): refused
	bert := e.client()
	bert.login("bert@example.com")
	e.dir.set(people[:1])
	r = run(map[string]any{})
	if r.Status != "refused" || r.Message != "err.ldap_too_many_disabled" {
		t.Fatalf("too many disabled: %+v", r)
	}
	bert.must("GET", "/me/passkeys", nil, nil, 200)
	r = run(map[string]any{"force": true})
	if r.Status != "ok" || r.Counts["disabled"] != 1 {
		t.Fatalf("forced: %+v", r)
	}
	bert.must("GET", "/me/passkeys", nil, nil, 401)
	if count(`SELECT count(*) FROM user_groups WHERE group_id=$1`, gid) != 1 {
		t.Fatal("disabled person still in the synced group")
	}
	// back in the directory: enabled again; a person the admin disabled stays disabled
	a.must("PUT", fmt.Sprintf("/users/%d", anna.ID), map[string]any{"name": "Anna Aigner", "disabled": true}, nil, 200)
	people[0].Email = "anna.neu@example.com"
	e.dir.set(people, "u-carla")
	r = run(map[string]any{})
	if r.Status != "ok" || r.Counts["enabled"] != 1 {
		t.Fatalf("back: %+v", r)
	}
	if count(`SELECT count(*) FROM users WHERE email='bert@example.com' AND disabled_at IS NULL`) != 1 ||
		count(`SELECT count(*) FROM users WHERE email='anna.neu@example.com' AND disabled_at IS NOT NULL`) != 1 {
		t.Fatal("enable/disable or new address wrong")
	}
	// the directory has disabled a linked person
	e.dir.set(people[:3], "u-bert")
	if r = run(map[string]any{"force": true}); r.Status != "ok" || count(`SELECT count(*) FROM users WHERE email='bert@example.com' AND disabled_at IS NOT NULL`) != 1 {
		t.Fatalf("disabled in the directory: %+v", r)
	}
	// a group nobody is in any more stays, without members
	people[0].Groups, people[1].Groups = nil, nil
	e.dir.set(people[:3])
	if r = run(map[string]any{}); r.Status != "ok" || count(`SELECT count(*) FROM groups WHERE id=$1`, gid) != 1 || count(`SELECT count(*) FROM user_groups WHERE group_id=$1`, gid) != 0 {
		t.Fatalf("empty group: %+v", r)
	}
	// the directory cannot be read: the run fails, nothing changes
	e.dir.mu.Lock()
	e.dir.err = errors.New("connection refused")
	e.dir.mu.Unlock()
	if r = run(map[string]any{}); r.Status != "failed" || r.Message != "err.ldap_unreachable" {
		t.Fatalf("unreadable: %+v", r)
	}
	var runs []directory.Run
	a.must("GET", "/directory/runs", nil, &runs, 200)
	if len(runs) < 6 || runs[0].Status != "failed" || runs[0].TriggeredBy == "" || !runs[0].Manual {
		t.Fatalf("runs: %+v", runs)
	}
	// the schedule: only when due; shown without a person
	sched := &directory.Service{Pool: e.pool, Reader: e.dir}
	if err := sched.RunDue(ctx); err != nil || count(`SELECT count(*) FROM directory_runs`) != len(runs) {
		t.Fatalf("ran before it was due: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE directory_settings SET last_run_at = now() - interval '1 day'`); err != nil {
		t.Fatal(err)
	}
	_ = sched.RunDue(ctx) // fails (directory unreadable), but is recorded
	a.must("GET", "/directory/runs", nil, &runs, 200)
	if runs[0].Manual || runs[0].TriggeredBy != "" || runs[0].Status != "failed" {
		t.Fatalf("scheduled run: %+v", runs[0])
	}
	// switched off: the groups become ordinary ones
	a.must("GET", "/directory", nil, &s, 200)
	a.must("PUT", "/directory", with(map[string]any{"enabled": false}), nil, 200)
	a.must("PUT", fmt.Sprintf("/groups/%d", gid), map[string]any{"name": "Chor alt", "roles": []int64{}}, nil, 200)
}

// TestDirectoryKeepsAdminLock: the sync only takes back a lock that it set
// itself; what an admin decided in the meantime counts.
func TestDirectoryKeepsAdminLock(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var s map[string]any
	a.must("GET", "/directory", nil, &s, 200)
	for k, v := range map[string]any{"enabled": true, "url": "ldaps://ldap.example.com", "base_dn": "dc=example,dc=com", "group_mode": "none", "max_disable_percent": 100} {
		s[k] = v
	}
	a.must("PUT", "/directory", s, nil, 200)
	sync := func(entries []directory.Entry, off ...string) directory.Report {
		t.Helper()
		e.dir.set(entries, off...)
		var r directory.Report
		a.must("POST", "/directory/run", map[string]any{}, &r, 200)
		if r.Status != "ok" {
			t.Fatalf("run: %+v", r)
		}
		return r
	}
	admin := func(id int64, name string, off bool) {
		t.Helper()
		a.must("PUT", fmt.Sprintf("/users/%d", id), map[string]any{"name": name, "disabled": off}, nil, 200)
	}
	locked := func(id int64) bool {
		t.Helper()
		return e.count(t, `SELECT count(*) FROM users WHERE id=$1 AND disabled_at IS NOT NULL`, id) == 1
	}
	bert := []directory.Entry{{Subject: "u-bert", Email: "bert@example.com", Name: "Bert"}}
	sync(bert)
	id := e.userID(t, "bert@example.com")

	// locked by the sync, unlocked by an admin, locked by an admin: stays locked
	if r := sync(bert, "u-bert"); r.Counts["disabled"] != 1 || !locked(id) {
		t.Fatalf("not locked by the sync: %+v", r)
	}
	admin(id, "Bert", false)
	admin(id, "Bert", true)
	if r := sync(bert); r.Counts["enabled"] != 0 || !locked(id) {
		t.Fatalf("the sync took back the lock of an admin: %+v", r)
	}
	// saved without a change of the lock: the sync still takes back its own
	admin(id, "Bert", false)
	sync(bert, "u-bert")
	admin(id, "Berti", true)
	if r := sync(bert); r.Counts["enabled"] != 1 || locked(id) {
		t.Fatalf("own lock not taken back: %+v", r)
	}

	// locked by an admin before the directory knows the person, and disabled there, too
	a.must("POST", "/users", map[string]any{"email": "carla@example.com", "name": "Carla"}, nil, 200)
	id = e.userID(t, "carla@example.com")
	admin(id, "Carla", true)
	both := append(bert, directory.Entry{Subject: "u-carla", Email: "carla@example.com", Name: "Carla"})
	if r := sync(both, "u-carla"); r.Counts["linked"] != 1 || r.Counts["disabled"] != 0 {
		t.Fatalf("linked: %+v", r)
	}
	if r := sync(both); r.Counts["enabled"] != 0 || !locked(id) {
		t.Fatalf("the sync took back an older lock of an admin: %+v", r)
	}
}

// TestDirectoryReplacedEntry: a person whose entry in the directory was replaced
// (old one gone, new one with the same address) has one stable state.
func TestDirectoryReplacedEntry(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var s map[string]any
	a.must("GET", "/directory", nil, &s, 200)
	for k, v := range map[string]any{"enabled": true, "url": "ldaps://ldap.example.com", "base_dn": "dc=example,dc=com", "group_mode": "none",
		"max_disable_percent": 50, "disable_missing": true} {
		s[k] = v
	}
	a.must("PUT", "/directory", s, nil, 200)
	entry := func(sub, name string) directory.Entry {
		return directory.Entry{Subject: sub, Email: name + "@example.com", Name: name}
	}
	stay := []directory.Entry{entry("u-1", "eins"), entry("u-2", "zwei"), entry("u-3", "drei")}
	sync := func(who []directory.Entry, off ...string) directory.Report {
		t.Helper()
		e.dir.set(append(slices.Clone(stay), who...), off...)
		var r directory.Report
		a.must("POST", "/directory/run", map[string]any{}, &r, 200)
		if r.Status != "ok" {
			t.Fatalf("run: %+v", r)
		}
		return r
	}
	locked := func(name string) bool {
		t.Helper()
		return e.count(t, `SELECT count(*) FROM users WHERE id=$1 AND disabled_at IS NOT NULL`, e.userID(t, name+"@example.com")) == 1
	}
	// several runs that must not change anything
	stable := func(name string, want bool, who []directory.Entry, off ...string) {
		t.Helper()
		for n := range 3 {
			if r := sync(who, off...); r.Counts["disabled"]+r.Counts["enabled"] != 0 || locked(name) != want {
				t.Fatalf("%s, run %d: locked %v, %+v", name, n, !want, r)
			}
		}
	}
	old, repl := []directory.Entry{entry("old", "bert")}, []directory.Entry{entry("new", "bert")}

	// control: one entry, gone and back
	sync(old)
	if r := sync(nil); r.Counts["disabled"] != 1 || !locked("bert") {
		t.Fatalf("gone: %+v", r)
	}
	stable("bert", true, nil)
	if r := sync(old); r.Counts["enabled"] != 1 || locked("bert") {
		t.Fatalf("back: %+v", r)
	}
	// replaced in one run: never locked
	if r := sync(repl); r.Counts["linked"] != 1 || r.Counts["disabled"] != 0 || locked("bert") {
		t.Fatalf("replaced: %+v", r)
	}
	stable("bert", false, repl)
	// both gone: locked once; one of them back: unlocked once
	if r := sync(nil); r.Counts["disabled"] != 1 || !locked("bert") {
		t.Fatalf("both gone: %+v", r)
	}
	stable("bert", true, nil)
	if r := sync(old); r.Counts["enabled"] != 1 || locked("bert") {
		t.Fatalf("the old one back: %+v", r)
	}
	stable("bert", false, old)

	// the new entry comes later, to a locked account
	carla, carla2 := []directory.Entry{entry("c-old", "carla"), old[0]}, []directory.Entry{entry("c-new", "carla"), old[0]}
	sync(carla)
	sync(old)
	if !locked("carla") {
		t.Fatal("carla is not locked")
	}
	// it may be somebody else with the address: the account stays locked and unlinked, by address and by user name
	byName := carla2[0]
	byName.Email, byName.Username = "other@example.com", "carla"
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET username='carla' WHERE email='carla@example.com'`); err != nil {
		t.Fatal(err)
	}
	for _, x := range []directory.Entry{carla2[0], byName} {
		who := []directory.Entry{x, old[0]}
		if r := sync(who); r.Counts["held"] != 1 || r.Counts["linked"]+r.Counts["created"] != 0 || !slices.Contains(r.Notes, "locked:carla@example.com") {
			t.Fatalf("a new entry at a locked account: %+v", r)
		}
		stable("carla", true, who)
	}
	if n := e.count(t, `SELECT count(*) FROM user_identities WHERE subject='c-new'`); n != 0 {
		t.Fatal("the locked account was linked to the new entry")
	}
	// the entry it was locked for still gets it back
	if r := sync(append(slices.Clone(carla2), carla[0])); r.Counts["enabled"] != 1 || locked("carla") {
		t.Fatalf("the old entry back: %+v", r)
	}
	sync(old)
	// an admin says that it is the same person: linked by the next run
	var id int64
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE email='carla@example.com'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	a.must("PUT", fmt.Sprintf("/users/%d", id), map[string]any{"name": "carla", "disabled": false}, nil, 200)
	sync(carla2)
	stable("carla", false, carla2)

	// disabled in the directory while a new entry comes in the same run: not handed over
	if r := sync([]directory.Entry{old[0], {Subject: "b-3", Email: "bert@example.com", Name: "bert"}, carla2[0]}, "old"); r.Counts["held"] != 1 || !locked("bert") {
		t.Fatalf("disabled and a new entry: %+v", r)
	}
	if r := sync(append([]directory.Entry{{Subject: "b-3", Email: "bert@example.com", Name: "bert"}}, carla2[0])); r.Counts["enabled"] != 0 || !locked("bert") {
		t.Fatalf("the disabled entry gone: %+v", r)
	}
	sync(carla2)

	// an entry disabled in the directory locks, also beside an enabled one
	both := append(slices.Clone(carla2), carla[0])
	if r := sync(both, "c-old"); r.Counts["disabled"] != 1 || !locked("carla") {
		t.Fatalf("disabled in the directory: %+v", r)
	}
	stable("carla", true, both, "c-old")
	if r := sync(both); r.Counts["enabled"] != 1 || locked("carla") {
		t.Fatalf("enabled in the directory: %+v", r)
	}
}

// TestDirectoryLimit: the limit on how many accounts a run may disable counts
// what is linked in the same run, and a refused run changes nothing.
func TestDirectoryLimit(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	var s map[string]any
	a.must("GET", "/directory", nil, &s, 200)
	for k, v := range map[string]any{"enabled": true, "url": "ldaps://ldap.example.com", "base_dn": "dc=example,dc=com", "group_mode": "none",
		"max_disable_percent": 10, "disable_missing": true} {
		s[k] = v
	}
	a.must("PUT", "/directory", s, nil, 200)
	entry := func(sub, name string) directory.Entry {
		return directory.Entry{Subject: sub, Email: name + "@example.com", Name: name}
	}
	run := func(status string, entries []directory.Entry, off ...string) directory.Report {
		t.Helper()
		e.dir.set(entries, off...)
		var r directory.Report
		a.must("POST", "/directory/run", map[string]any{}, &r, 200)
		if r.Status != status {
			t.Fatalf("want %s: %+v", status, r)
		}
		return r
	}
	disabled := func() int { return e.count(t, `SELECT count(*) FROM users WHERE disabled_at IS NOT NULL`) }
	run("ok", []directory.Entry{entry("u-1", "eins"), entry("u-2", "zwei"), entry("old", "bert")})

	// replaced: nobody would be locked, so the limit does not stop the run
	now := []directory.Entry{entry("u-1", "eins"), entry("u-2", "zwei"), entry("new", "bert")}
	if r := run("ok", now); r.Counts["linked"] != 1 || disabled() != 0 {
		t.Fatalf("replaced: %+v", r)
	}
	// a further entry of the same person, disabled there, and an account of the
	// administration that the run would link and lock: both count
	a.must("POST", "/users", map[string]any{"email": "carla@example.com", "name": "Carla"}, nil, 200)
	for _, x := range []directory.Entry{entry("third", "bert"), entry("c", "carla")} {
		r := run("refused", append(slices.Clone(now), x, entry("fresh", "neu")), x.Subject)
		if r.Counts["would_disable"] != 1 || r.Counts["linked"]+r.Counts["created"] != 0 || disabled() != 0 {
			t.Fatalf("%s: %+v", x.Subject, r)
		}
		if n := e.count(t, `SELECT count(*) FROM user_identities WHERE subject IN ('third', 'c', 'fresh')`); n != 0 {
			t.Fatalf("a refused run left %d links", n)
		}
	}
}
