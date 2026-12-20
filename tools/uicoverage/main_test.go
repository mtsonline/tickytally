package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var testRoutes = []string{
	"GET /api/v1/lists/{id}",
	"GET /api/v1/lists/{id}/entries",
	"POST /api/v1/lists/{id}/entries",
	"DELETE /api/v1/lists/{id}/entries/{eid}",
}

func TestRoutesFromSource(t *testing.T) {
	src := `m.route("GET /api/v1/lists/{id}", x); m.route("GET /api/v1/lists/{id}", y); "GET /theme.css"`
	if got := Routes(src); len(got) != 1 || got[0] != "GET /api/v1/lists/{id}" {
		t.Fatalf("routes = %v", got)
	}
}

func TestCoverMapsLikeTheServer(t *testing.T) {
	covered, unknown, err := Cover(testRoutes, []Request{
		{Method: "GET", Path: "/api/v1/lists/ab12", Status: 200},
		{Method: "GET", Path: "/api/v1/lists/ab12/entries", Status: 403}, // a refusal does not count
		{Method: "DELETE", Path: "/api/v1/lists/ab12/entries/7", Status: 200},
		{Method: "PUT", Path: "/api/v1/lists/ab12", Status: 405}, // no route: reported
		{Method: "GET", Path: "/theme.css", Status: 200},         // no API: ignored
	})
	if err != nil {
		t.Fatal(err)
	}
	for r, want := range map[string]bool{testRoutes[0]: true, testRoutes[1]: false, testRoutes[2]: false, testRoutes[3]: true} {
		if covered[r] != want {
			t.Errorf("%s covered = %v, want %v", r, covered[r], want)
		}
	}
	if len(unknown) != 1 || unknown[0] != "PUT /api/v1/lists/ab12" {
		t.Errorf("unknown = %v", unknown)
	}
}

func TestRunChecksTheLists(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	var src strings.Builder
	for i := range 30 {
		src.WriteString(`"GET /api/v1/r` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `"` + "\n")
	}
	server := write("server.go", src.String())
	reqs := write("r.json", `[{"method":"GET","path":"/api/v1/raa","status":200}]`)
	apiOnly := write("api.txt", "GET /api/v1/rba -- for tools only\n")
	missing := filepath.Join(dir, "missing.txt")
	var sb strings.Builder
	// without a list nearly everything is reported
	if err := run(reqs, server, apiOnly, missing, false, &sb); err == nil || !strings.Contains(err.Error(), "never used successfully") {
		t.Fatalf("missing routes not reported: %v", err)
	}
	// -write creates the list; then the check passes
	if err := run(reqs, server, apiOnly, missing, true, &sb); err != nil {
		t.Fatal(err)
	}
	if err := run(reqs, server, apiOnly, missing, false, &sb); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(missing)
	if strings.Contains(string(b), "GET /api/v1/raa\n") || strings.Contains(string(b), "GET /api/v1/rba\n") {
		t.Fatalf("covered or API-only route in the missing list:\n%s", b)
	}
	// a route covered now must leave the list
	reqs2 := write("r2.json", `[{"method":"GET","path":"/api/v1/raa","status":200},{"method":"GET","path":"/api/v1/rca","status":204}]`)
	if err := run(reqs2, server, apiOnly, missing, false, &sb); err == nil || !strings.Contains(err.Error(), "covered now") {
		t.Fatalf("covered route kept in the list: %v", err)
	}
	// an API-only route the interface uses must leave that list
	reqs3 := write("r3.json", `[{"method":"GET","path":"/api/v1/raa","status":200},{"method":"GET","path":"/api/v1/rba","status":200}]`)
	if err := run(reqs3, server, apiOnly, missing, false, &sb); err == nil || !strings.Contains(err.Error(), "used by the interface") {
		t.Fatalf("API-only route used by the interface not reported: %v", err)
	}
	// API-only entries need a reason
	bad := write("bad.txt", "GET /api/v1/rba\n")
	if err := run(reqs, server, bad, missing, false, &sb); err == nil || !strings.Contains(err.Error(), "no reason") {
		t.Fatalf("entry without reason accepted: %v", err)
	}
	// the list only shrinks
	if err := os.WriteFile(missing, []byte("GET /api/v1/rca\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(reqs, server, apiOnly, missing, true, &sb); err == nil || !strings.Contains(err.Error(), "only shrinks") {
		t.Fatalf("list grew: %v", err)
	}
}
