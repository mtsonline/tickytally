package server

// The site itself: settings for the start, name, colours and logo.

import (
	"io"
	"net/http"

	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/branding"
	"github.com/mtsonline/tickytally/internal/plugin"
)

func (s *Server) site(w http.ResponseWriter, r *http.Request) error {
	types := []plugin.ListTypeDef{}
	for _, p := range plugin.All() {
		types = append(types, p.Manifest.ListTypes...)
	}
	b, err := s.brand().Get(r.Context())
	if err != nil {
		return err
	}
	login, err := s.Auth.Public(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{
		"version": s.Version, "registration": s.Auth.Registration,
		"list_types": types, "permissions": plugin.Permissions(),
		"brand": b, "brand_name": b.DisplayName(), "theme_color": b.ThemeColor(), "login": login,
	})
}

func (s *Server) brand() *branding.Service { return &branding.Service{Pool: s.Lists.Pool} }

// themeCSS serves the accent colours set by admins (after app.css).
func (s *Server) themeCSS(w http.ResponseWriter, r *http.Request) {
	b, err := s.brand().Get(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, b.CSS())
}

// logo serves the uploaded logo (always a PNG made by the server).
func (s *Server) logo(w http.ResponseWriter, r *http.Request) {
	img, err := s.brand().Logo(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if img == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(img)
}

func (s *Server) saveBranding(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in branding.Branding
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.brand().Save(r.Context(), p, in); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) saveLogo(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	var in struct {
		Data string `json:"data"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.brand().SetLogo(r.Context(), p, in.Data); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) deleteLogo(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if err := s.brand().DeleteLogo(r.Context(), p); err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]bool{"ok": true})
}
