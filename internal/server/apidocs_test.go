package server_test

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// TestAPIDocs runs every sh block of docs/api.md, in order, as one bash
// script with curl and jq against a real server, so the guide cannot drift
// from the code. H and B (API key header and base URL) are replaced by the
// test's own; every curl call uses -f, so a refused request fails the test.
func TestAPIDocs(t *testing.T) {
	for _, bin := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(bin); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s is missing in the CI", bin)
			}
			t.Skipf("%s not installed", bin)
		}
	}
	src, err := os.ReadFile("../../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```sh\n(.*?)```").FindAllStringSubmatch(string(src), -1)
	if len(blocks) < 10 {
		t.Fatalf("only %d sh blocks in docs/api.md", len(blocks))
	}
	var script strings.Builder
	script.WriteString("set -euo pipefail\n")
	var sawH, sawB bool
	for _, b := range blocks {
		for line := range strings.Lines(b[1]) {
			switch {
			case strings.HasPrefix(line, "H="):
				sawH = true
				continue // set by the test
			case strings.HasPrefix(line, "B="):
				sawB = true
				continue
			}
			if strings.Contains(line, "curl ") && !strings.Contains(line, "curl -sf ") {
				t.Errorf("docs/api.md: curl without -sf (a failure would go unnoticed): %s", strings.TrimSpace(line))
			}
			script.WriteString(line)
		}
		// show the output of every block, so a failure can be followed
		script.WriteString("\necho '--- block done'\n")
	}
	if !sawH || !sawB {
		t.Fatal("docs/api.md must set H and B in its first block")
	}
	e := newEnv(t, true)
	a := e.admin()
	var key struct{ Token string }
	a.must("POST", "/me/apikeys", map[string]string{"name": "docs"}, &key, 201)
	cmd := exec.Command("bash", "-c", script.String()) // #nosec G204 -- the script is docs/api.md of this repository
	cmd.Dir = t.TempDir()                              // files the examples download (-o …) stay out of the repository
	cmd.Env = append(os.Environ(),
		"H=Authorization: Bearer "+key.Token,
		"B="+e.srv.URL+"/api/v1",
		"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("docs/api.md examples failed: %v\n%s", err, tail(out.String(), 4000))
	}
	if os.Getenv("TT_DOCS_VERBOSE") != "" {
		t.Log(out.String())
	}
	if n := strings.Count(out.String(), "--- block done"); n != len(blocks) {
		t.Fatalf("%d of %d blocks ran", n, len(blocks))
	}
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
