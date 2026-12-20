package server

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
)

// auditFilter reads the filter of the change log from the query:
// from and to as RFC 3339 times, person, list and page as numbers, area as text.
func auditFilter(r *http.Request) (auth.AuditFilter, error) {
	q := r.URL.Query()
	var f auth.AuditFilter
	var err error
	if f.From, f.To, err = timeRange(q.Get("from"), q.Get("to")); err != nil {
		return f, err
	}
	for _, x := range []struct {
		key string
		to  *int64
	}{{"person", &f.Person}, {"list", &f.List}} {
		if v := q.Get(x.key); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n < 1 {
				return f, apperr.BadRequest("err.audit_filter")
			}
			*x.to = n
		}
	}
	f.Area = q.Get("area")
	f.Email, f.ListText = strings.TrimSpace(q.Get("email")), strings.TrimSpace(q.Get("list_title"))
	if len([]rune(f.Email)) > 320 || len([]rune(f.ListText)) > 200 {
		return f, apperr.BadRequest("err.audit_filter")
	}
	f.Page, err = pageParam(q.Get("page"))
	return f, err
}

func timeRange(from, to string) (time.Time, time.Time, error) {
	var a, b time.Time
	var err error
	if from != "" {
		if a, err = time.Parse(time.RFC3339, from); err != nil {
			return a, b, apperr.BadRequest("err.audit_filter")
		}
	}
	if to != "" {
		if b, err = time.Parse(time.RFC3339, to); err != nil {
			return a, b, apperr.BadRequest("err.audit_filter")
		}
	}
	if !a.IsZero() && !b.IsZero() && !b.After(a) {
		return a, b, apperr.BadRequest("err.audit_range")
	}
	return a, b, nil
}

func pageParam(v string) (int, error) {
	if v == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 100000 {
		return 0, apperr.BadRequest("err.audit_filter")
	}
	return n, nil
}

func (s *Server) auditLog(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	f, err := auditFilter(r)
	if err != nil {
		return err
	}
	page, err := s.Auth.AuditLog(r.Context(), p, f)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, page)
}

func (s *Server) auditExport(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	f, err := auditFilter(r)
	if err != nil {
		return err
	}
	sep := ','
	if r.URL.Query().Get("sep") == "semicolon" {
		sep = ';'
	}
	lang := "de"
	if r.URL.Query().Get("lang") == "en" {
		lang = "en"
	}
	var buf strings.Builder
	if err := s.Auth.AuditExport(r.Context(), p, f, sep, lang, s.auditLabel(lang), &buf); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tickytally-protokoll.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, err = io.WriteString(w, buf.String())
	return err
}

func (s *Server) mailLog(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	q := r.URL.Query()
	var f auth.MailLogFilter
	var err error
	if f.From, f.To, err = timeRange(q.Get("from"), q.Get("to")); err != nil {
		return err
	}
	if f.Page, err = pageParam(q.Get("page")); err != nil {
		return err
	}
	f.Search = q.Get("q")
	page, err := s.Auth.MailLog(r.Context(), p, f)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, page)
}

var (
	auditLabelsOnce sync.Once
	auditLabels     map[string]map[string]string // lang -> action -> text
)

// auditLabel turns an action key into the text the interface shows
// (audit.action.<key> in the translation files); unknown keys stay as they are.
func (s *Server) auditLabel(lang string) func(string) string {
	auditLabelsOnce.Do(func() {
		auditLabels = map[string]map[string]string{}
		for _, l := range []string{"de", "en"} {
			m := map[string]string{}
			if b, err := fs.ReadFile(s.Web, "i18n/"+l+".json"); err == nil {
				var all map[string]string
				if json.Unmarshal(b, &all) == nil {
					for k, v := range all {
						if a, ok := strings.CutPrefix(k, "audit.action."); ok {
							m[a] = v
						}
					}
				}
			}
			auditLabels[l] = m
		}
	})
	return func(action string) string {
		if v, ok := auditLabels[lang][action]; ok {
			return v
		}
		return action
	}
}
