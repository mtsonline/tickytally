// Command uicoverage (template: enterpriseWiki) checks that the browser test
// uses every API route that has a way in the interface. The browser test
// records the API requests the pages send (method, path, status); this
// command maps them to the routes registered in internal/server/server.go
// with the same patterns and compares.
//
// A route counts as covered when the interface got a successful answer
// (status below 400) at least once: a refusal does not show that the
// function works. Routes without a way in the interface (API only) are
// listed with a reason in tools/uicoverage/api-only.txt; routes not covered
// yet stay in tools/uicoverage/ui-missing.txt, which may only shrink.
//
//	TT_E2E_UI_REQUESTS=/tmp/ui-requests.json npx playwright test
//	go run ./tools/uicoverage -requests /tmp/ui-requests.json
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Request is one API request recorded by the browser test.
type Request struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
}

func main() {
	reqFile := flag.String("requests", "/tmp/ui-requests.json", "requests recorded by the browser test")
	server := flag.String("server", "internal/server/server.go", "file that registers the routes")
	apiOnly := flag.String("api-only", "tools/uicoverage/api-only.txt", "routes without a way in the interface, with reason")
	missingFile := flag.String("missing", "tools/uicoverage/ui-missing.txt", "routes not covered yet")
	write := flag.Bool("write", false, "write the missing list with the routes not covered (creates it, afterwards only shrinks it)")
	flag.Parse()
	if err := run(*reqFile, *server, *apiOnly, *missingFile, *write, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "uicoverage:", err)
		os.Exit(1)
	}
}

var routeRE = regexp.MustCompile(`"((?:GET|POST|PUT|DELETE) /api/v1/[^"]*)"`)

// Routes returns the API routes registered in the server source.
func Routes(src string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range routeRE.FindAllStringSubmatch(src, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

func run(reqFile, serverFile, apiOnlyFile, missingFile string, write bool, out io.Writer) error {
	src, err := os.ReadFile(serverFile) // #nosec G304 -- path given by the developer or the CI
	if err != nil {
		return err
	}
	routes := Routes(string(src))
	if len(routes) < 30 {
		return fmt.Errorf("only %d routes found in %s", len(routes), serverFile)
	}
	b, err := os.ReadFile(reqFile) // #nosec G304 -- path given by the developer or the CI
	if err != nil {
		return err
	}
	var reqs []Request
	if err := json.Unmarshal(b, &reqs); err != nil {
		return fmt.Errorf("%s: %w", reqFile, err)
	}
	if len(reqs) == 0 {
		return errors.New("no requests recorded: did the browser test run completely?")
	}
	covered, unknown, err := Cover(routes, reqs)
	if err != nil {
		return err
	}
	apiOnly, err := readList(apiOnlyFile, true)
	if err != nil {
		return err
	}
	missing, err := readList(missingFile, false)
	if err != nil {
		return err
	}
	var problems []string
	for _, u := range unknown {
		problems = append(problems, "the interface sent a request no route describes: "+u)
	}
	known := map[string]bool{}
	var notCovered []string
	need := 0
	for _, r := range routes {
		known[r] = true
		if apiOnly[r] {
			if covered[r] {
				problems = append(problems, r+" is used by the interface: remove it from "+apiOnlyFile)
			}
			if missing[r] {
				problems = append(problems, r+" is in "+apiOnlyFile+" and "+missingFile)
			}
			continue
		}
		need++
		switch {
		case covered[r] && missing[r]:
			problems = append(problems, r+" is covered now: remove it from "+missingFile)
		case !covered[r] && !missing[r]:
			problems = append(problems, r+" is never used successfully by the browser test (or add it with a reason to "+apiOnlyFile+")")
		}
		if !covered[r] {
			notCovered = append(notCovered, r)
		}
	}
	for _, list := range []struct {
		name string
		m    map[string]bool
	}{{apiOnlyFile, apiOnly}, {missingFile, missing}} {
		for r := range list.m {
			if !known[r] {
				problems = append(problems, r+" in "+list.name+" is no route of the server")
			}
		}
	}
	fmt.Fprintf(out, "interface coverage: %d of %d routes used successfully by the browser test (%d API only)\n", need-len(notCovered), need, len(apiOnly))
	if write {
		if _, err := os.Stat(missingFile); err == nil && len(notCovered) > len(missing) {
			return fmt.Errorf("-write only shrinks the list (%d now, %d not covered)", len(missing), len(notCovered))
		}
		return writeList(missingFile, notCovered)
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return errors.New(strings.Join(problems, "\n  "))
	}
	return nil
}

// Cover maps the requests to routes with the patterns the server registers.
// It returns the routes with a successful answer and the requests that match
// no route.
func Cover(routes []string, reqs []Request) (map[string]bool, []string, error) {
	mux := http.NewServeMux()
	for _, p := range routes {
		if err := register(mux, p); err != nil {
			return nil, nil, err
		}
	}
	covered := map[string]bool{}
	unknownSet := map[string]bool{}
	for _, r := range reqs {
		if !strings.HasPrefix(r.Path, "/api/v1/") {
			continue
		}
		hr := httptest.NewRequest(r.Method, r.Path, nil)
		_, pattern := mux.Handler(hr)
		if pattern == "" || !slices.Contains(routes, pattern) {
			unknownSet[r.Method+" "+r.Path] = true
			continue
		}
		if r.Status > 0 && r.Status < 400 {
			covered[pattern] = true
		}
	}
	unknown := make([]string, 0, len(unknownSet))
	for u := range unknownSet {
		unknown = append(unknown, u)
	}
	slices.Sort(unknown)
	return covered, unknown, nil
}

// register adds a pattern; ServeMux panics on conflicts, which become errors.
func register(mux *http.ServeMux, pattern string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("pattern %q: %v", pattern, r)
		}
	}()
	mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
	return nil
}

// readList reads one route per line; with reason, each line must say why
// after " -- ".
func readList(path string, reason bool) (map[string]bool, error) {
	f, err := os.Open(path) // #nosec G304 -- path given by the developer or the CI
	if errors.Is(err, os.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	out := map[string]bool{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		route, why, found := strings.Cut(line, " -- ")
		if reason && (!found || strings.TrimSpace(why) == "") {
			return nil, fmt.Errorf("%s: %q has no reason (route -- reason)", path, line)
		}
		out[strings.TrimSpace(route)] = true
	}
	return out, s.Err()
}

func writeList(path string, routes []string) error {
	slices.Sort(routes)
	var b strings.Builder
	b.WriteString("# API routes with a way in the interface that the browser test does not use\n")
	b.WriteString("# successfully yet. Checked by tools/uicoverage; this list may only shrink.\n")
	for _, r := range routes {
		b.WriteString(r + "\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}
