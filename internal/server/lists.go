package server

// Lists: overview, settings, invitation, roles, templates, reminders, calendar files.

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/lists"
)

func (s *Server) listOverview(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	q := r.URL.Query()
	f := lists.OverviewFilter{Part: q.Get("part"), Text: q.Get("q"), State: q.Get("state"), Todo: q.Get("todo") == "true"}
	for name, to := range map[string]*int{"page": &f.Page, "size": &f.Size} {
		if v := q.Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 1_000_000 {
				return apperr.BadRequest("err.list_filter")
			}
			*to = n
		}
	}
	l, total, err := s.Lists.Overview(r.Context(), p, f)
	if err != nil {
		return err
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	return writeJSON(w, 200, l)
}

func (s *Server) createList(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in lists.Input
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := s.Lists.Create(r.Context(), p, in)
	if err != nil {
		return err
	}
	return writeJSON(w, 201, map[string]string{"id": id})
}

func (s *Server) getList(w http.ResponseWriter, r *http.Request) error {
	l, err := s.Lists.Get(r.Context(), principal(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, 200, l)
}

func (s *Server) updateList(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in lists.Input
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.Update(r.Context(), p, r.PathValue("id"), in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) deleteList(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if err := s.Lists.Delete(r.Context(), p, r.PathValue("id")); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	q := r.URL.Query()
	var cols []string
	if c := q.Get("columns"); c != "" {
		cols = strings.Split(c, ",")
	}
	sep := ','
	if q.Get("sep") == "semicolon" {
		sep = ';'
	}
	lang := "de"
	if q.Get("lang") == "en" {
		lang = "en"
	}
	var buf strings.Builder
	if _, err := s.Lists.ExportCSV(r.Context(), p, r.PathValue("id"), cols, q.Get("meta") == "1", q.Get("part") == "answers", sep, lang, &buf); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="tickytally-`+r.PathValue("id")+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_, err := io.WriteString(w, buf.String())
	return err
}

func (s *Server) templates(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	out, err := s.Lists.Templates(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, out)
}

func (s *Server) template(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "tid")
	if err != nil {
		return err
	}
	t, err := s.Lists.GetTemplate(r.Context(), p, id)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, t)
}

func (s *Server) saveTemplate(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		Name string          `json:"name"`
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := s.Lists.SaveTemplate(r.Context(), p, in.Name, in.Type, in.Data)
	if err != nil {
		return err
	}
	return writeJSON(w, 201, map[string]int64{"id": id})
}

func (s *Server) deleteTemplate(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "tid")
	if err != nil {
		return err
	}
	if err := s.Lists.DeleteTemplate(r.Context(), p, id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	v, err := s.Lists.Roles(r.Context(), p, r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, 200, v)
}

func (s *Server) saveListRole(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := optID(r, "rid")
	if err != nil {
		return err
	}
	var in auth.RoleInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if id, err = s.Lists.SaveRole(r.Context(), p, r.PathValue("id"), id, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]int64{"id": id})
}

func (s *Server) deleteListRole(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	if err := s.Lists.DeleteRole(r.Context(), p, r.PathValue("id"), id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) addMember(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in lists.MemberInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	// e-mail lookups are limited per account, so nobody can probe addresses
	if in.Email != "" && !s.lookups.allow(strconv.FormatInt(p.UserID, 10)) {
		w.Header().Set("Retry-After", "60")
		return apperr.RateLimited("err.rate_limited")
	}
	id, err := s.Lists.AddMember(r.Context(), p, r.PathValue("id"), in)
	if err != nil {
		return err
	}
	return writeJSON(w, 201, map[string]int64{"id": id})
}

func (s *Server) deleteMember(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "mid")
	if err != nil {
		return err
	}
	if err := s.Lists.DeleteMember(r.Context(), p, r.PathValue("id"), id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) eventICS(w http.ResponseWriter, r *http.Request) error {
	ics, err := s.Lists.EventICS(r.Context(), principal(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeICS(w, ics, "termin.ics")
}

// listICS is the calendar file of a list (closing time, fixed date).
func (s *Server) listICS(w http.ResponseWriter, r *http.Request) error {
	ics, err := s.Lists.ListICS(r.Context(), principal(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeICS(w, ics, "liste.ics")
}

func writeICS(w http.ResponseWriter, ics, name string) error {
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	if name != "" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	_, err := w.Write([]byte(ics)) // #nosec G705 -- text/calendar as attachment (nosniff), values escaped by the calendar writer
	return err
}

// setInvite creates or renews (POST) or removes (DELETE) the invitation link of a list.
func (s *Server) setInvite(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	tok, err := s.Lists.SetInvite(r.Context(), p, r.PathValue("id"), r.Method == http.MethodPost)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]string{"invite": tok})
}

// inviteInfo shows the title of a list for a valid invitation link (also without login).
func (s *Server) inviteInfo(w http.ResponseWriter, r *http.Request) error {
	var in struct{ List, Token string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	info, err := s.Lists.Invite(r.Context(), in.List, in.Token)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, info)
}

// joinList records that a logged-in person came through the invitation link.
func (s *Server) joinList(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct{ Token string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.Join(r.Context(), p, r.PathValue("id"), in.Token); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

// remindNow mails everyone who belongs to the list and has not reacted yet.
func (s *Server) remindNow(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	n, err := s.Lists.RemindNow(r.Context(), p, r.PathValue("id"))
	if err != nil {
		return err
	}
	s.Wake()
	return writeJSON(w, 200, map[string]int{"sent": n})
}
