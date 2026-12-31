package server

// Administration: people, groups, roles, settings, directory, trash.

import (
	"net/http"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/directory"
	"github.com/mtsonline/tickytally/internal/lists"
	"github.com/mtsonline/tickytally/internal/mailtpl"
)

func (s *Server) dir() (*directory.Service, error) {
	if s.Directory == nil {
		return nil, apperr.NotFound("err.not_found")
	}
	return s.Directory, nil
}

func (s *Server) getDirectory(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	d, err := s.dir()
	if err != nil {
		return err
	}
	st, err := d.Get(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, st)
}

func (s *Server) saveDirectory(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	d, err := s.dir()
	if err != nil {
		return err
	}
	var in directory.Settings
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := d.Save(r.Context(), p, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) directoryRuns(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	d, err := s.dir()
	if err != nil {
		return err
	}
	runs, err := d.Runs(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, runs)
}

func (s *Server) directoryRun(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	d, err := s.dir()
	if err != nil {
		return err
	}
	var in struct {
		Preview bool `json:"preview"`
		Force   bool `json:"force"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	rep, err := d.RunNow(r.Context(), p, in.Preview, in.Force)
	if err != nil {
		return err
	}
	if rep.Status == "ok" {
		s.Wake()
	}
	return writeJSON(w, 200, rep)
}

func (s *Server) getLoginSettings(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	l, err := s.Auth.GetLoginSettings(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, l)
}

func (s *Server) saveLoginSettings(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in auth.LoginSettings
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Auth.SaveLoginSettings(r.Context(), p, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) getSessionDays(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	d, err := s.Auth.GetSessionDays(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, d)
}

func (s *Server) saveSessionDays(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in auth.SessionDays
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Auth.SaveSessionDays(r.Context(), p, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) getPushUrgency(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	d, err := s.Auth.GetPushUrgency(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, d)
}

func (s *Server) savePushUrgency(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in auth.PushUrgency
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Auth.SavePushUrgency(r.Context(), p, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) users(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	l, err := s.Auth.Users(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, l)
}

func (s *Server) saveUser(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var id int64
	if r.PathValue("uid") != "" {
		var err error
		if id, err = pathID(r, "uid"); err != nil {
			return err
		}
	}
	var in auth.UserInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := s.Auth.SaveUser(r.Context(), p, id, in)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]int64{"id": id})
}

func (s *Server) sendWelcome(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "uid")
	if err != nil {
		return err
	}
	if err := s.Auth.SendWelcome(r.Context(), p, id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) groups(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	l, err := s.Auth.Groups(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, l)
}

func (s *Server) saveGroup(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var id int64
	if r.PathValue("gid") != "" {
		var err error
		if id, err = pathID(r, "gid"); err != nil {
			return err
		}
	}
	var in struct {
		Name  string  `json:"name"`
		Roles []int64 `json:"roles"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := s.Auth.SaveGroup(r.Context(), p, id, in.Name, in.Roles)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]int64{"id": id})
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "gid")
	if err != nil {
		return err
	}
	if err := s.Auth.DeleteGroup(r.Context(), p, id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) roles(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	rs, err := s.Auth.Roles(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, rs)
}

func (s *Server) saveRole(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := optID(r, "rid")
	if err != nil {
		return err
	}
	var in auth.RoleInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if id, err = s.Auth.SaveRole(r.Context(), p, id, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]int64{"id": id})
}

func (s *Server) deleteRole(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	id, err := pathID(r, "rid")
	if err != nil {
		return err
	}
	if err := s.Auth.DeleteRole(r.Context(), p, id); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) getRetention(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	v, err := s.Lists.Retention(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, v)
}

func (s *Server) saveRetention(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in lists.Retention
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.SaveRetention(r.Context(), p, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) mailTemplates(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	v, err := s.Lists.MailTemplates(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, v)
}

func (s *Server) saveMailTemplate(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in mailtpl.Text
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Lists.SaveMailTemplate(r.Context(), p, r.PathValue("key"), r.PathValue("lang"), in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) resetMailTemplate(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if err := s.Lists.ResetMailTemplate(r.Context(), p, r.PathValue("key"), r.PathValue("lang")); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) trash(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	v, err := s.Lists.Trash(r.Context(), p)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, v)
}

func (s *Server) restoreList(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if err := s.Lists.Restore(r.Context(), p, r.PathValue("id")); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}
