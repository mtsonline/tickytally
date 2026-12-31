package server

// Logging in and out: mail link, passkey, OpenID Connect, proxy.

import (
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
)

func (s *Server) requestLink(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email, Next, Lang string
		List              string `json:"list"`
		Invite            string `json:"invite"` // token of the list's invitation link
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	guestOK := false
	var inviteList int64
	if in.List != "" && in.Invite != "" {
		id, err := s.Lists.InviteListID(r.Context(), in.List, in.Invite)
		if err != nil {
			return err
		}
		guestOK, inviteList = true, id
	} else if in.List != "" {
		if l, err := s.Lists.Get(r.Context(), nil, in.List); err == nil && l.AllowGuests && !l.Closed {
			guestOK = true
		}
	}
	if err := s.Auth.RequestLink(r.Context(), in.Email, in.Next, in.Lang, guestOK, inviteList); err != nil {
		return err
	}
	s.Wake()
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

// maxCookieAge is the longest cookie life browsers accept (400 days); for
// longer sessions the cookie is renewed when the app loads (GET /me).
const maxCookieAge = 400 * 24 * time.Hour

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, token string) {
	exp, err := s.Auth.SessionExpiry(r.Context(), token)
	if err != nil {
		return
	}
	age := min(time.Until(exp), maxCookieAge)
	if age <= 0 {
		return
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure with https (TT_BASE_URL); plain http only for local development
		Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: s.Auth.BaseURL.Scheme == "https", MaxAge: int(age.Seconds()),
	})
}

func (s *Server) logoutAll(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	if err := s.Auth.LogoutAll(r.Context(), p); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.Auth.BaseURL.Scheme == "https"}) // #nosec G124 -- Secure with https (TT_BASE_URL); plain http only for local development
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

// oidcCookie binds a started OIDC login to the browser. SameSite=Lax: the
// provider sends the browser back with a top-level GET from its own site.
const oidcCookie = "tt_oidc"

func (s *Server) oidcStart(w http.ResponseWriter, r *http.Request) error {
	to, browser, err := s.Auth.OIDCStart(r.Context(), r.URL.Query().Get("next"))
	if err != nil {
		s.loginErrorRedirect(w, r, err)
		return nil
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure with https (TT_BASE_URL); plain http only for local development
		Name: oidcCookie, Value: browser, Path: "/api/v1/auth/oidc/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.Auth.BaseURL.Scheme == "https", MaxAge: int(auth.OIDCStateTTL.Seconds()),
	})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, to, http.StatusSeeOther) // #nosec G710 -- the authorization endpoint of the configured provider, not from the request
	return nil
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) error {
	browser := ""
	if c, err := r.Cookie(oidcCookie); err == nil {
		browser = c.Value
	}
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: "", Path: "/api/v1/auth/oidc/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.Auth.BaseURL.Scheme == "https"}) // #nosec G124 -- Secure with https (TT_BASE_URL); plain http only for local development
	q := r.URL.Query()
	token, next, err := s.Auth.OIDCCallback(r.Context(), browser, q.Get("state"), q.Get("code"), q.Get("error"))
	if err != nil {
		s.loginErrorRedirect(w, r, err)
		return nil
	}
	s.setSession(w, r, token)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/#"+next, http.StatusSeeOther) // #nosec G710 -- next went through auth.SafeNext (local paths only)
	return nil
}

// loginErrorRedirect sends the browser back to the login page with the
// error key (the page shows it as text; only keys of err.*).
func (s *Server) loginErrorRedirect(w http.ResponseWriter, r *http.Request, err error) {
	e := apperr.As(err)
	if e.Status >= 500 {
		slog.Error("external login", "err", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/?login_error="+url.QueryEscape(e.Message)+"#/", http.StatusSeeOther)
}

func (s *Server) proxyLogin(w http.ResponseWriter, r *http.Request) error {
	token, err := s.Auth.ProxyLogin(r.Context(), r.RemoteAddr, r.Header)
	if err != nil {
		return err
	}
	s.setSession(w, r, token)
	return writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) consumeLink(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Token string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	token, next, err := s.Auth.ConsumeLink(r.Context(), in.Token)
	if err != nil {
		return err
	}
	s.setSession(w, r, token)
	return writeJSON(w, 200, map[string]string{"next": next})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	out := map[string]any{"ok": true}
	if c, err := r.Cookie(cookieName); err == nil {
		// single logout: the browser goes on to the provider (only after the session is gone here)
		if to := s.Auth.LogoutRedirect(r.Context(), c.Value); to != "" {
			out["redirect"] = to
		}
		if err := s.Auth.Logout(r.Context(), c.Value); err != nil {
			return err
		}
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.Auth.BaseURL.Scheme == "https"}) // #nosec G124 -- Secure with https (TT_BASE_URL); plain http only for local development
	return writeJSON(w, 200, out)
}

// oidcBackchannel: the provider ends sessions (OpenID Connect Back-Channel
// Logout 1.0, form field logout_token). No login, no CSRF header.
func (s *Server) oidcBackchannel(w http.ResponseWriter, r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return apperr.BadRequest("err.bad_request")
	}
	if _, err := s.Auth.OIDCBackchannel(r.Context(), r.PostForm.Get("logout_token")); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	return nil
}

func (s *Server) passkeyLoginBegin(w http.ResponseWriter, r *http.Request) error {
	opts, ch, err := s.Auth.PasskeyLoginBegin(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, 200, map[string]any{"options": opts, "challenge": ch})
}

func (s *Server) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) error {
	token, err := s.Auth.PasskeyLoginFinish(r.Context(), r.Header.Get("X-Challenge"), r)
	if err != nil {
		return err
	}
	s.setSession(w, r, token)
	return writeJSON(w, 200, map[string]bool{"ok": true})
}
