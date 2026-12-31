package server

// The own account: data, devices, passkeys, API keys, groups, calendar link.

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/push"
)

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	if p == nil {
		return writeJSON(w, 200, map[string]any{"user": nil})
	}
	if c, err := r.Cookie(cookieName); err == nil && c.Value != "" && r.Header.Get("Authorization") == "" {
		s.setSession(w, r, c.Value) // keeps long sessions alive in the browser
	}
	can, err := s.Auth.CanSuggest(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"user": p, "perms": p.Perms(), "admin": p.Admin(), "can_suggest": can})
}

// pushKey is the server key the browser needs to allow notifications.
func (s *Server) pushKey(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	k, err := s.Push.PublicKey(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]string{"key": k})
}

// pushSubscribe stores this device for notifications (rate limited like lookups).
func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if !s.lookups.allow(strconv.FormatInt(p.UserID, 10)) {
		w.Header().Set("Retry-After", "60")
		return apperr.RateLimited("err.rate_limited")
	}
	var in push.Subscription
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Push.Subscribe(r.Context(), p.UserID, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

// pushStatus tells how many devices get notifications and whether this one does.
func (s *Server) pushStatus(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct{ Endpoint string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	n, this, urgency, def, err := s.Push.Devices(r.Context(), p.UserID, in.Endpoint)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"devices": n, "this": this, "urgency": urgency, "default_urgency": def})
}

// pushSetUrgency sets how urgent notifications to this device are ("" = the default).
func (s *Server) pushSetUrgency(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct{ Endpoint, Urgency string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Push.SetUrgency(r.Context(), p.UserID, in.Endpoint, in.Urgency); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

// pushUnsubscribe removes this device (the endpoint is sent in the body, not the address).
func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct{ Endpoint string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Push.Unsubscribe(r.Context(), p.UserID, in.Endpoint); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) pushAsked(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if err := s.Auth.PushAsked(r.Context(), p); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

// people suggests names and addresses while typing (managers only, limited).
func (s *Server) people(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if !s.suggests.allow(strconv.FormatInt(p.UserID, 10)) {
		w.Header().Set("Retry-After", "60")
		return apperr.RateLimited("err.rate_limited")
	}
	l, err := s.Auth.Suggest(r.Context(), p, r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	return writeJSON(w, 200, l)
}

func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	var in struct { // missing booleans stay unchanged
		Name, Lang string
		Suggest    *bool   `json:"suggest"`
		NotifyMail *bool   `json:"notify_mail"`
		NotifyPush *bool   `json:"notify_push"`
		TimeZone   *string `json:"time_zone"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Auth.UpdateProfile(r.Context(), p, auth.Profile{Name: in.Name, Lang: in.Lang, Suggest: in.Suggest, NotifyMail: in.NotifyMail, NotifyPush: in.NotifyPush, TimeZone: in.TimeZone}); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) passkeys(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	l, err := s.Auth.Passkeys(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, l)
}

func (s *Server) passkeyRegisterBegin(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	opts, ch, err := s.Auth.PasskeyRegisterBegin(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"options": opts, "challenge": ch})
}

func (s *Server) passkeyRegisterFinish(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	name, _ := url.QueryUnescape(r.Header.Get("X-Passkey-Name"))
	if err := s.Auth.PasskeyRegisterFinish(r.Context(), p, r.Header.Get("X-Challenge"), name, r); err != nil {
		return err
	}
	return writeJSON(w, 201, map[string]bool{"ok": true})
}

func (s *Server) deletePasskey(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if err := s.Auth.DeletePasskey(r.Context(), p, r.PathValue("id")); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) apiKeys(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	l, err := s.Auth.APIKeys(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, l)
}

func (s *Server) newAPIKey(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in auth.KeyInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, token, err := s.Auth.NewAPIKey(r.Context(), p, in)
	if err != nil {
		return err
	}
	return writeJSON(w, 201, map[string]any{"id": id, "token": token})
}

func (s *Server) deleteAPIKey(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.Auth.DeleteAPIKey(r.Context(), p, id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) myGroups(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	mem, err := s.Auth.Memberships(r.Context(), p)
	if err != nil {
		return err
	}
	own := []auth.MyGroup{}
	if !p.Guest() {
		if own, err = s.Auth.MyGroups(r.Context(), p); err != nil {
			return err
		}
	}
	return writeJSON(w, 200, map[string]any{"groups": own, "memberships": mem})
}

func (s *Server) saveMyGroup(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		Name    string             `json:"name"`
		Members []auth.GroupMember `json:"members"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	var id int64
	if g := r.PathValue("gid"); g != "" {
		var err error
		if id, err = strconv.ParseInt(g, 10, 64); err != nil || id <= 0 {
			return apperr.NotFound("err.not_found")
		}
	}
	// adding addresses is limited per account, so nobody can mass-mail or probe
	if !s.lookups.allow(strconv.FormatInt(p.UserID, 10)) {
		w.Header().Set("Retry-After", "60")
		return apperr.RateLimited("err.rate_limited")
	}
	id, err := s.Auth.SaveMyGroup(r.Context(), p, id, in.Name, in.Members)
	if err != nil {
		return err
	}
	s.Wake()
	code := 200
	if r.Method == http.MethodPost {
		code = 201
	}
	return writeJSON(w, code, map[string]int64{"id": id})
}

func (s *Server) deleteMyGroup(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := strconv.ParseInt(r.PathValue("gid"), 10, 64)
	if err != nil {
		return apperr.NotFound("err.not_found")
	}
	if err := s.Auth.DeleteMyGroup(r.Context(), p, id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) leaveGroup(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := strconv.ParseInt(r.PathValue("gid"), 10, 64)
	if err != nil {
		return apperr.NotFound("err.not_found")
	}
	if err := s.Auth.LeaveGroup(r.Context(), p, id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) exportMine(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	d, err := s.Lists.ExportMine(r.Context(), p)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", `attachment; filename="tickytally-meine-daten.json"`)
	return writeJSON(w, 200, d)
}

func (s *Server) deleteMe(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Auth.DeleteSelf(r.Context(), p, in.Confirm); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.Auth.BaseURL.Scheme == "https"}) // #nosec G124 -- Secure with https (TT_BASE_URL); plain http only for local development
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) calendarState(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	st, err := s.Auth.Calendar(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, st)
}

func (s *Server) newCalendar(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	u, err := s.Auth.NewCalendar(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]string{"url": u})
}

func (s *Server) deleteCalendar(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if err := s.Auth.DeleteCalendar(r.Context(), p); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

// calendarFeed serves a personal calendar to calendar apps (no session:
// the secret link is the key).
func (s *Server) calendarFeed(w http.ResponseWriter, r *http.Request) error {
	p, err := s.Auth.FromCalendar(r.Context(), r.PathValue("file"))
	if err != nil {
		return err
	}
	ics, err := s.Lists.Calendar(r.Context(), p)
	if err != nil {
		return err
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	return writeICS(w, ics, "")
}
