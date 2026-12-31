package server

// Points of checklists, proposed dates, questions and polls.

import (
	"net/http"
	"strconv"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/lists"
)

func (s *Server) ballot(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		Values map[string]int `json:"values"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.Ballot(r.Context(), p, r.PathValue("id"), in.Values); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) items(w http.ResponseWriter, r *http.Request) error {
	v, err := s.Lists.Items(r.Context(), principal(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, 200, v)
}

func (s *Server) saveItem(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := optID(r, "iid")
	if err != nil {
		return err
	}
	var in lists.ItemInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	// e-mail lookups are limited per account, so nobody can probe addresses
	for range in.Assignees {
		if !s.lookups.allow(strconv.FormatInt(p.UserID, 10)) {
			w.Header().Set("Retry-After", "60")
			return apperr.RateLimited("err.rate_limited")
		}
	}
	created := id == 0
	if id, err = s.Lists.SaveItem(r.Context(), p, r.PathValue("id"), id, in); err != nil {
		return err
	}
	s.Wake() // mails to newly assigned people
	if created {
		return writeJSON(w, 201, map[string]int64{"id": id})
	}
	return writeJSON(w, 200, map[string]int64{"id": id})
}

func (s *Server) deleteItem(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "iid")
	if err != nil {
		return err
	}
	if err := s.Lists.DeleteItem(r.Context(), p, r.PathValue("id"), id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) orderItems(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.OrderItems(r.Context(), p, r.PathValue("id"), in.IDs); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) checkItem(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "iid")
	if err != nil {
		return err
	}
	var in struct {
		Checked bool `json:"checked"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.Check(r.Context(), p, r.PathValue("id"), id, in.Checked); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) addComment(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "iid")
	if err != nil {
		return err
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	cid, err := s.Lists.AddComment(r.Context(), p, r.PathValue("id"), id, in.Body)
	if err != nil {
		return err
	}
	return writeJSON(w, 201, map[string]int64{"id": cid})
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "cid")
	if err != nil {
		return err
	}
	if err := s.Lists.DeleteComment(r.Context(), p, r.PathValue("id"), id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) answerItem(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "iid")
	if err != nil {
		return err
	}
	var in struct {
		Answer  string `json:"answer"`
		Checked *bool  `json:"checked"` // multiple answers: add (true) or take back (false)
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.Answer(r.Context(), p, r.PathValue("id"), id, in.Answer, in.Checked); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) respondItem(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "iid")
	if err != nil {
		return err
	}
	var in struct {
		Value string `json:"value"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.Respond(r.Context(), p, r.PathValue("id"), id, in.Value); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) chooseDate(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		Item int64 `json:"item"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.Choose(r.Context(), p, r.PathValue("id"), in.Item); err != nil {
		return err
	}
	s.Wake()
	return writeJSON(w, 200, map[string]bool{"ok": true})
}
