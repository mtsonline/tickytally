package server_test

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestAuditLog: the change log and the mail log can be read only with
// core.audit.read (admins always), filtered, paged and exported; looking is logged.
func TestAuditLog(t *testing.T) {
	e := newEnv(t, false)
	a := e.admin()
	ctx := t.Context()

	var role struct{ ID int64 }
	a.must("POST", "/roles", map[string]any{"name": "Revision", "scope": "global", "perms": []string{"core.audit.read"}}, &role, 200)
	var rita, bert struct{ ID int64 }
	a.must("POST", "/users", map[string]any{"email": "rita@example.com", "name": "Rita", "roles": []int64{role.ID}}, &rita, 200)
	a.must("POST", "/users", map[string]any{"email": "bert@example.com", "name": "Bert"}, &bert, 200)
	var list struct{ ID string }
	a.must("POST", "/lists", signupList(map[string]any{"title": "=Ausflug"}), &list, 201)
	var listID int64
	if err := e.pool.QueryRow(ctx, `SELECT id FROM lists WHERE public_id=$1`, list.ID).Scan(&listID); err != nil {
		t.Fatal(err)
	}
	var cols struct {
		Columns []struct{ ID string }
	}
	a.must("GET", "/lists/"+list.ID, nil, &cols, 200)
	var entry struct{ ID int64 }
	a.must("POST", "/lists/"+list.ID+"/entries", map[string]any{"values": map[string]any{cols.Columns[0].ID: "Anna"}}, &entry, 201)
	a.must("DELETE", fmt.Sprintf("/lists/%s/entries/%d", list.ID, entry.ID), nil, nil, 200)

	type page struct {
		Entries []struct {
			ActorID        *int64 `json:"actor_id"`
			ActorEmail     string `json:"actor_email"`
			Action, Entity string
			ListID         *int64 `json:"list_id"`
			ListTitle      string `json:"list_title"`
			TargetEmail    string `json:"target_email"`
			Before, After  any
		}
		More bool
	}
	actions := func(p page) string {
		l := []string{}
		for _, x := range p.Entries {
			l = append(l, x.Action)
		}
		return strings.Join(l, " ")
	}

	// without the permission: refused
	b := e.client()
	b.login("bert@example.com")
	b.must("GET", "/audit", nil, nil, 403)
	b.must("GET", "/audit/export.csv", nil, nil, 403)
	b.must("GET", "/mail-log", nil, nil, 403)

	// admin: newest first, with the account concerned and the list
	var all page
	a.must("GET", "/audit", nil, &all, 200)
	if len(all.Entries) == 0 || all.Entries[0].Action != "audit.view" || all.More {
		t.Fatalf("admin page: %s", actions(all))
	}
	found := false
	for _, x := range all.Entries {
		found = found || x.Action == "user.save" && x.TargetEmail == "rita@example.com" && x.ActorEmail == "admin@example.com"
	}
	if !found {
		t.Fatalf("user.save of rita missing: %+v", all.Entries)
	}

	// the role: may read, and looking is logged with the filter
	r := e.client()
	r.login("rita@example.com")
	var lp page
	r.must("GET", fmt.Sprintf("/audit?list=%d", listID), nil, &lp, 200)
	if got := actions(lp); got != "entry.delete entry.create list.create" {
		t.Fatalf("list filter: %s", got)
	}
	if lp.Entries[2].ListTitle != "=Ausflug" || lp.Entries[0].Before == nil {
		t.Fatalf("list entry: %+v", lp.Entries)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='audit.view' AND actor_id=$1 AND (after->>'list')::bigint=$2`, rita.ID, listID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("view not logged: %d %v", n, err)
	}
	var up page
	r.must("GET", "/audit?area=user", nil, &up, 200)
	for _, x := range up.Entries {
		if !strings.HasPrefix(x.Action, "user.") {
			t.Fatalf("area filter: %s", actions(up))
		}
	}
	var pp page
	r.must("GET", fmt.Sprintf("/audit?person=%d", bert.ID), nil, &pp, 200)
	if got := actions(pp); got != "user.save" {
		t.Fatalf("person filter: %s", got)
	}
	var ep, tp page
	r.must("GET", "/audit?email=BERT@example.com", nil, &ep, 200)
	r.must("GET", "/audit?list_title=ausfl", nil, &tp, 200)
	if actions(ep) != "user.save" || actions(tp) != "entry.delete entry.create list.create" {
		t.Fatalf("email / list title filter: %s / %s", actions(ep), actions(tp))
	}
	// time range: nothing in the future; wrong values refused
	future := url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339))
	var none page
	r.must("GET", "/audit?from="+future, nil, &none, 200)
	if len(none.Entries) != 0 {
		t.Fatalf("future: %s", actions(none))
	}
	past := url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339))
	r.must("GET", "/audit?from="+future+"&to="+past, nil, nil, 400)
	r.must("GET", "/audit?from=gestern", nil, nil, 400)
	r.must("GET", "/audit?area=user'--", nil, nil, 400)
	r.must("GET", "/audit?page=0", nil, nil, 400)

	// paging: 50 per page, only page 1 is logged
	if _, err := e.pool.Exec(ctx, `INSERT INTO audit_log (action, entity, entity_id) SELECT 'retention.save', 'retention', 0 FROM generate_series(1, 60)`); err != nil {
		t.Fatal(err)
	}
	var p1, p2 page
	r.must("GET", "/audit?area=retention", nil, &p1, 200)
	r.must("GET", "/audit?area=retention&page=2", nil, &p2, 200)
	if len(p1.Entries) != 50 || !p1.More || len(p2.Entries) != 10 || p2.More {
		t.Fatalf("paging: %d %v %d %v", len(p1.Entries), p1.More, len(p2.Entries), p2.More)
	}
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='audit.view' AND actor_id=$1`, rita.ID).Scan(&n); err != nil || n != 7 { // list, area, person, email, list title, future, page 1 (not page 2, not refused filters)
		t.Fatalf("views logged: %d %v", n, err)
	}

	// CSV: readable actions, formulas neutralised, the export is logged
	req, _ := http.NewRequest("GET", e.srv.URL+fmt.Sprintf("/api/v1/audit/export.csv?list=%d&sep=semicolon", listID), nil)
	res, err := r.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	csv, _ := io.ReadAll(res.Body)
	res.Body.Close()
	s := string(csv)
	if res.StatusCode != 200 || !strings.HasPrefix(s, "\ufeffZeit (UTC);Person") || !strings.Contains(s, "Eintrag gelöscht;entry.delete") ||
		!strings.Contains(s, ";'=Ausflug;") {
		t.Fatalf("csv: %d %s", res.StatusCode, s)
	}
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='audit.export' AND actor_id=$1`, rita.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("export not logged: %d %v", n, err)
	}

	// mail log: recipient and subject, never the text
	e.lastLink("bert@example.com")
	var ml struct {
		Mails []map[string]any
		More  bool
	}
	r.must("GET", "/mail-log?q=BERT@", nil, &ml, 200)
	if len(ml.Mails) == 0 {
		t.Fatal("mail log empty")
	}
	for _, m := range ml.Mails {
		if !strings.Contains(m["to"].(string), "bert@example.com") || m["body"] != nil || m["status"] != "sent" || m["sent_at"] == nil {
			t.Fatalf("mail: %v", m)
		}
	}
	r.must("GET", "/mail-log?q="+strings.Repeat("x", 201), nil, nil, 400)
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='mail_log.view' AND actor_id=$1`, rita.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("mail log view not logged: %d %v", n, err)
	}
}

// TestAuditLabels: every action the code writes to the change log has a
// readable text in both languages (and every area of the filter has one).
func TestAuditLabels(t *testing.T) {
	re := regexp.MustCompile(`audit\.Log(?:List)?\([^"\n]*"([a-z_]+\.[a-z_]+)"`)
	actions := map[string]bool{
		// set through variables
		"item.create": true, "item.update": true, "list.invite_on": true, "list.invite_off": true, "mygroup.member_add": true,
	}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			actions[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(actions) < 60 {
		t.Fatalf("only %d actions found: the pattern no longer matches", len(actions))
	}
	app, err := os.ReadFile("../../web/public/js/audit.js")
	if err != nil {
		t.Fatal(err)
	}
	areas := regexp.MustCompile(`const AUDIT_AREAS = \[([^\]]*)\]`).FindSubmatch(app)
	if areas == nil {
		t.Fatal("AUDIT_AREAS not found in audit.js")
	}
	for a := range actions {
		if area, _, _ := strings.Cut(a, "."); !strings.Contains(string(areas[1]), "'"+area+"'") {
			t.Errorf("area %s is missing in AUDIT_AREAS (audit.js)", area)
		}
	}
	for _, lang := range []string{"de", "en"} {
		b, err := os.ReadFile("../../web/public/i18n/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var tr map[string]string
		if err := json.Unmarshal(b, &tr); err != nil {
			t.Fatal(err)
		}
		for a := range actions {
			if tr["audit.action."+a] == "" {
				t.Errorf("%s: no text for audit.action.%s", lang, a)
			}
			if area, _, _ := strings.Cut(a, "."); tr["audit.area."+area] == "" {
				t.Errorf("%s: no text for audit.area.%s", lang, area)
			}
		}
	}
}

// TestErrorTexts: every error the server can send has a text in both languages.
func TestErrorTexts(t *testing.T) {
	re := regexp.MustCompile(`"(err\.[a-z_]+)"`)
	keys := map[string]bool{}
	for _, dir := range []string{"../../internal", "../../plugins", "../../cmd"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			for _, m := range re.FindAllStringSubmatch(string(b), -1) {
				keys[m[1]] = true
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(keys) < 100 {
		t.Fatalf("only %d errors found: the pattern no longer matches", len(keys))
	}
	for _, lang := range []string{"de", "en"} {
		b, err := os.ReadFile("../../web/public/i18n/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var tr map[string]string
		if err := json.Unmarshal(b, &tr); err != nil {
			t.Fatal(err)
		}
		for k := range keys {
			if tr[k] == "" {
				t.Errorf("%s: no text for %s", lang, k)
			}
		}
	}
}
