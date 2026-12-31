package server

// Entries of a sign-up list and their review by mail link.

import (
	"net/http"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
)

func (s *Server) entries(w http.ResponseWriter, r *http.Request) error {
	l, es, err := s.Lists.Entries(r.Context(), principal(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"list": l, "entries": es, "missing": s.Lists.Missing(l, es)})
}

func (s *Server) addEntry(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		Values map[string]any `json:"values"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, wait, err := s.Lists.AddEntry(r.Context(), p, r.PathValue("id"), in.Values)
	if err != nil {
		return err
	}
	if wait > 0 { // the list is full: the entry is on the waiting list, at this place
		return writeJSON(w, 201, map[string]any{"id": id, "waiting": wait})
	}
	return writeJSON(w, 201, map[string]int64{"id": id})
}

func (s *Server) updateEntry(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	eid, err := pathID(r, "eid")
	if err != nil {
		return err
	}
	var in struct {
		Values map[string]any `json:"values"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.UpdateEntry(r.Context(), p, r.PathValue("id"), eid, in.Values); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) deleteEntry(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	eid, err := pathID(r, "eid")
	if err != nil {
		return err
	}
	if err := s.Lists.DeleteEntry(r.Context(), p, r.PathValue("id"), eid); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

// moveEntry moves an entry one place up or down in the order of the managers.
func (s *Server) moveEntry(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	eid, err := pathID(r, "eid")
	if err != nil {
		return err
	}
	var in struct {
		Dir int `json:"dir"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.MoveEntry(r.Context(), p, r.PathValue("id"), eid, in.Dir); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) listReviews(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	l, err := s.Lists.Get(r.Context(), p, r.PathValue("id"))
	if err != nil {
		return err
	}
	if !l.CanRead {
		return apperr.Forbidden("err.forbidden")
	}
	rs, err := s.Lists.Reviews(r.Context(), l)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, rs)
}

func (s *Server) requestReview(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		UserID int64 `json:"user_id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	n, err := s.Lists.RequestReview(r.Context(), p, r.PathValue("id"), in.UserID)
	if err != nil {
		return err
	}
	s.Wake()
	return writeJSON(w, 200, map[string]int{"requested": n})
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) error {
	v, err := s.Lists.Review(r.Context(), r.PathValue("token"))
	if err != nil {
		return err
	}
	return writeJSON(w, 200, v)
}

func (s *Server) reviewUpdate(w http.ResponseWriter, r *http.Request) error {
	eid, err := pathID(r, "eid")
	if err != nil {
		return err
	}
	var in struct {
		Values map[string]any `json:"values"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.ReviewUpdate(r.Context(), r.PathValue("token"), eid, in.Values); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) reviewConfirm(w http.ResponseWriter, r *http.Request) error {
	if err := s.Lists.ReviewConfirm(r.Context(), r.PathValue("token")); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}
