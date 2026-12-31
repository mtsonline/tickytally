// Package server is the HTTP API (/api/v1) and serves the frontend.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/branding"
	"github.com/mtsonline/tickytally/internal/directory"
	"github.com/mtsonline/tickytally/internal/lists"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/plugin"
	"github.com/mtsonline/tickytally/internal/push"
)

const (
	cookieName = "tt_session"
	csrfHeader = "X-Requested-With"
	csrfValue  = "tickytally"
	maxBody    = 1 << 20
)

type Server struct {
	Auth       *auth.Service
	Lists      *lists.Service
	Web        fs.FS
	OpenAPI    []byte
	Version    string
	TrustProxy bool
	Wake       func() // mail and push senders
	Push       *push.Service
	Directory  *directory.Service // sync with LDAP (nil: off)
	limiter    *limiter           // requests that send mails (login links)
	tokens     *limiter           // other requests without login that check a token
	lookups    *limiter           // e-mail lookups per account (role assignment)
	suggests   *limiter           // address suggestions per account (while typing)
}

type ctxKey struct{}

func principal(r *http.Request) *auth.Principal {
	p, _ := r.Context().Value(ctxKey{}).(*auth.Principal)
	return p
}

// Handler builds the routes.
func (s *Server) Handler() http.Handler {
	s.limiter = newLimiter(30, time.Minute)
	// Several people behind one address (e.g. a QR code at an event) must not block each other;
	// the tokens themselves are far too long to guess.
	s.tokens = newLimiter(300, time.Minute)
	s.lookups = newLimiter(20, time.Minute)
	s.suggests = newLimiter(60, time.Minute)
	m := http.NewServeMux()
	h := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) error) {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := fn(w, r); err != nil {
				writeErr(w, r, err)
			}
		})
	}
	h("GET /api/v1/site", s.site)
	h("GET /api/v1/me", s.me)
	h("PUT /api/v1/me", s.updateMe)
	h("GET /api/v1/people", s.user(s.people))
	h("GET /api/v1/push/key", s.user(s.pushKey))
	h("POST /api/v1/me/push", s.lasting(s.pushSubscribe))
	h("POST /api/v1/me/push/status", s.user(s.pushStatus))
	h("POST /api/v1/me/push/remove", s.user(s.pushUnsubscribe))
	h("POST /api/v1/me/push/urgency", s.user(s.pushSetUrgency))
	h("POST /api/v1/me/push-asked", s.user(s.pushAsked))
	h("DELETE /api/v1/me", s.user(s.deleteMe))
	h("POST /api/v1/auth/link", s.limited(s.requestLink))
	h("POST /api/v1/auth/link/consume", s.limitedTokens(s.consumeLink))
	h("POST /api/v1/auth/logout-all", s.user(s.logoutAll))
	h("GET /api/v1/session-days", s.user(s.getSessionDays))
	h("PUT /api/v1/session-days", s.user(s.saveSessionDays))
	h("GET /api/v1/push-urgency", s.user(s.getPushUrgency))
	h("PUT /api/v1/push-urgency", s.user(s.savePushUrgency))
	h("POST /api/v1/auth/logout", s.logout)
	h("GET /api/v1/directory", s.user(s.getDirectory))
	h("PUT /api/v1/directory", s.user(s.saveDirectory))
	h("GET /api/v1/directory/runs", s.user(s.directoryRuns))
	h("POST /api/v1/directory/run", s.user(s.directoryRun))
	h("GET /api/v1/login-settings", s.user(s.getLoginSettings))
	h("PUT /api/v1/login-settings", s.user(s.saveLoginSettings))
	h("GET /api/v1/auth/oidc/start", s.limited(s.oidcStart))
	h("GET /api/v1/auth/oidc/callback", s.limitedTokens(s.oidcCallback))
	h("POST /api/v1/auth/proxy", s.limited(s.proxyLogin))
	h("POST /api/v1/auth/oidc/backchannel-logout", s.limited(s.oidcBackchannel)) // = auth.OIDCBackchannelPath
	h("POST /api/v1/auth/passkey/begin", s.limitedTokens(s.passkeyLoginBegin))
	h("POST /api/v1/auth/passkey/finish", s.limitedTokens(s.passkeyLoginFinish))
	h("GET /api/v1/me/export", s.user(s.exportMine))
	h("GET /api/v1/me/passkeys", s.user(s.passkeys))
	h("POST /api/v1/me/passkeys/begin", s.lasting(s.passkeyRegisterBegin))
	h("POST /api/v1/me/passkeys/finish", s.lasting(s.passkeyRegisterFinish))
	h("DELETE /api/v1/me/passkeys/{id}", s.user(s.deletePasskey))
	h("GET /api/v1/me/apikeys", s.user(s.apiKeys))
	h("POST /api/v1/me/apikeys", s.lasting(s.newAPIKey))
	h("DELETE /api/v1/me/apikeys/{id}", s.user(s.deleteAPIKey))
	h("GET /api/v1/lists", s.user(s.listOverview))
	h("POST /api/v1/lists", s.user(s.createList))
	h("GET /api/v1/lists/{id}", s.getList)
	h("GET /api/v1/lists/{id}/qr.svg", s.listQR)
	h("POST /api/v1/lists/{id}/invite", s.user(s.setInvite))
	h("DELETE /api/v1/lists/{id}/invite", s.user(s.setInvite))
	h("POST /api/v1/lists/{id}/join", s.user(s.joinList))
	h("POST /api/v1/lists/{id}/remind", s.user(s.remindNow))
	h("POST /api/v1/invite", s.limitedTokens(s.inviteInfo))
	h("GET /api/v1/lists/{id}/items", s.items)
	h("POST /api/v1/lists/{id}/items", s.user(s.saveItem))
	h("PUT /api/v1/lists/{id}/items/{iid}", s.user(s.saveItem))
	h("DELETE /api/v1/lists/{id}/items/{iid}", s.user(s.deleteItem))
	h("PUT /api/v1/lists/{id}/items/order", s.user(s.orderItems))
	h("PUT /api/v1/lists/{id}/items/{iid}/check", s.user(s.checkItem))
	h("PUT /api/v1/lists/{id}/items/{iid}/answer", s.user(s.answerItem))
	h("PUT /api/v1/lists/{id}/items/{iid}/response", s.user(s.respondItem))
	h("POST /api/v1/lists/{id}/choose", s.user(s.chooseDate))
	h("GET /api/v1/lists/{id}/event.ics", s.eventICS)
	h("GET /api/v1/lists/{id}/calendar.ics", s.listICS)
	h("GET /api/v1/calendar", s.user(s.calendarState))
	h("POST /api/v1/calendar", s.lasting(s.newCalendar))
	h("DELETE /api/v1/calendar", s.user(s.deleteCalendar))
	h("GET /cal/{file}", s.limitedTokens(s.calendarFeed))
	h("POST /api/v1/lists/{id}/items/{iid}/comments", s.user(s.addComment))
	h("DELETE /api/v1/lists/{id}/comments/{cid}", s.user(s.deleteComment))
	h("GET /api/v1/retention", s.user(s.getRetention))
	h("PUT /api/v1/retention", s.user(s.saveRetention))
	h("PUT /api/v1/branding", s.user(s.saveBranding))
	h("PUT /api/v1/branding/logo", s.user(s.saveLogo))
	h("DELETE /api/v1/branding/logo", s.user(s.deleteLogo))
	h("GET /api/v1/mail-templates", s.user(s.mailTemplates))
	h("PUT /api/v1/mail-templates/{key}/{lang}", s.user(s.saveMailTemplate))
	h("DELETE /api/v1/mail-templates/{key}/{lang}", s.user(s.resetMailTemplate))
	h("GET /api/v1/audit", s.user(s.auditLog))
	h("GET /api/v1/audit/export.csv", s.user(s.auditExport))
	h("GET /api/v1/mail-log", s.user(s.mailLog))
	h("GET /api/v1/trash", s.user(s.trash))
	h("POST /api/v1/trash/{id}/restore", s.user(s.restoreList))
	h("PUT /api/v1/lists/{id}", s.user(s.updateList))
	h("DELETE /api/v1/lists/{id}", s.user(s.deleteList))
	h("GET /api/v1/lists/{id}/entries", s.entries)
	h("POST /api/v1/lists/{id}/entries", s.user(s.addEntry))
	h("PUT /api/v1/lists/{id}/entries/{eid}", s.user(s.updateEntry))
	h("DELETE /api/v1/lists/{id}/entries/{eid}", s.user(s.deleteEntry))
	h("POST /api/v1/lists/{id}/entries/{eid}/move", s.user(s.moveEntry))
	h("GET /api/v1/lists/{id}/export.csv", s.user(s.exportCSV))
	h("GET /api/v1/lists/{id}/reviews", s.user(s.listReviews))
	h("POST /api/v1/lists/{id}/reviews", s.user(s.requestReview))
	h("GET /api/v1/lists/{id}/roles", s.user(s.listRoles))
	h("POST /api/v1/lists/{id}/roles", s.user(s.saveListRole))
	h("PUT /api/v1/lists/{id}/roles/{rid}", s.user(s.saveListRole))
	h("DELETE /api/v1/lists/{id}/roles/{rid}", s.user(s.deleteListRole))
	h("POST /api/v1/lists/{id}/members", s.user(s.addMember))
	h("DELETE /api/v1/lists/{id}/members/{mid}", s.user(s.deleteMember))
	h("GET /api/v1/reviews/{token}", s.limitedTokens(s.review))
	h("PUT /api/v1/reviews/{token}/entries/{eid}", s.limitedTokens(s.reviewUpdate))
	h("POST /api/v1/reviews/{token}/confirm", s.limitedTokens(s.reviewConfirm))
	h("GET /api/v1/users", s.user(s.users))
	h("POST /api/v1/users", s.user(s.saveUser))
	h("PUT /api/v1/users/{uid}", s.user(s.saveUser))
	h("POST /api/v1/users/{uid}/welcome", s.user(s.sendWelcome))
	h("GET /api/v1/roles", s.user(s.roles))
	h("POST /api/v1/roles", s.user(s.saveRole))
	h("PUT /api/v1/roles/{rid}", s.user(s.saveRole))
	h("DELETE /api/v1/roles/{rid}", s.user(s.deleteRole))
	h("GET /api/v1/my-groups", s.user(s.myGroups))
	h("POST /api/v1/my-groups", s.user(s.saveMyGroup))
	h("PUT /api/v1/my-groups/{gid}", s.user(s.saveMyGroup))
	h("DELETE /api/v1/my-groups/{gid}", s.user(s.deleteMyGroup))
	h("DELETE /api/v1/memberships/{gid}", s.user(s.leaveGroup))
	h("GET /api/v1/groups", s.user(s.groups))
	h("POST /api/v1/groups", s.user(s.saveGroup))
	h("PUT /api/v1/groups/{gid}", s.user(s.saveGroup))
	h("DELETE /api/v1/groups/{gid}", s.user(s.deleteGroup))
	h("GET /api/v1/templates", s.user(s.templates))
	h("POST /api/v1/templates", s.user(s.saveTemplate))
	h("GET /api/v1/templates/{tid}", s.user(s.template))
	h("DELETE /api/v1/templates/{tid}", s.user(s.deleteTemplate))
	h("PUT /api/v1/lists/{id}/ballot", s.user(s.ballot))
	m.HandleFunc("GET /api/v1/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(s.OpenAPI)
	})
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeErr(w, r, apperr.NotFound("err.not_found")) })
	m.HandleFunc("GET /theme.css", s.themeCSS)
	m.HandleFunc("GET /logo.png", s.logo)
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ok") })
	m.Handle("/", s.static())
	return s.wrap(m)
}

// wrap sets security headers, limits the body, authenticates and checks CSRF.
func (s *Server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		hd.Set("Cross-Origin-Opener-Policy", "same-origin")
		hd.Set("Cross-Origin-Resource-Policy", "same-origin")
		if s.Auth.BaseURL.Scheme == "https" {
			hd.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead
		var p *auth.Principal
		if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			var err error
			if p, err = s.Auth.FromAPIKey(r.Context(), bearer); err != nil {
				writeErr(w, r, err)
				return
			}
			if !safe && p.ReadOnly() {
				writeErr(w, r, apperr.Forbidden("err.api_key_read_only"))
				return
			}
		} else {
			// Cookie or no login: writes need the CSRF header (a cross-site
			// form cannot set it) and, when sent, a matching Origin. The
			// provider posts logout tokens from its server: the token is
			// signed, the handler uses no login.
			if !safe && strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != auth.OIDCBackchannelPath {
				if r.Header.Get(csrfHeader) != csrfValue || !s.sameOrigin(r) {
					writeErr(w, r, apperr.Forbidden("err.csrf"))
					return
				}
			}
			if c, err := r.Cookie(cookieName); err == nil && c.Value != "" {
				p, _ = s.Auth.FromSession(r.Context(), c.Value)
			}
		}
		if p != nil {
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, p))
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Scheme == s.Auth.BaseURL.Scheme && u.Host == s.Auth.BaseURL.Host
}

func (s *Server) static() http.Handler {
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// Always ask the server (ETag makes it cheap): updates arrive at once.
		w.Header().Set("Cache-Control", "no-cache")
		if r.URL.Path == "/sw.js" {
			w.Header().Set("Cache-Control", "no-cache, no-store")
		}
		files.ServeHTTP(w, r)
	})
}

// user requires a login.
func (s *Server) user(fn func(w http.ResponseWriter, r *http.Request, p *auth.Principal) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		p := principal(r)
		if p == nil {
			return apperr.Unauthorized("err.login_needed")
		}
		return fn(w, r, p)
	}
}

// lasting requires a login that may create access that stays: an API key with
// an end must not make a key, passkey, calendar link or device without one.
func (s *Server) lasting(fn func(w http.ResponseWriter, r *http.Request, p *auth.Principal) error) func(http.ResponseWriter, *http.Request) error {
	return s.user(func(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
		if p.Expiring() {
			return apperr.Forbidden("err.api_key_lasting")
		}
		return fn(w, r, p)
	})
}

func (s *Server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limited applies the per-address limit for login requests.
// limitedTokens is limited like limited, with the larger budget for token checks.
func (s *Server) limitedTokens(fn func(w http.ResponseWriter, r *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if !s.tokens.allow(s.clientIP(r)) {
			w.Header().Set("Retry-After", "60")
			return apperr.RateLimited("err.rate_limited")
		}
		return fn(w, r)
	}
}

func (s *Server) limited(fn func(w http.ResponseWriter, r *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if !s.limiter.allow(s.clientIP(r)) {
			w.Header().Set("Retry-After", "60")
			return apperr.RateLimited("err.rate_limited")
		}
		return fn(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	e := apperr.As(err)
	if e.Code == "internal" {
		slog.Error("request failed", "method", r.Method, "route", r.Pattern, "err", err) // pattern: no tokens in the log
	}
	_ = writeJSON(w, e.Status, map[string]any{"error": map[string]string{"code": e.Code, "message": e.Message}})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return apperr.BadRequest("err.too_large")
		}
		return apperr.BadRequest("err.json")
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.NotFound("err.not_found")
	}
	return id, nil
}

// limiter is a fixed-window counter per key (in memory, per instance).
type limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	start  time.Time
	counts map[string]int
}

func newLimiter(n int, window time.Duration) *limiter {
	return &limiter{n: n, window: window, start: time.Now(), counts: map[string]int{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.start) > l.window {
		l.start, l.counts = time.Now(), map[string]int{}
	}
	l.counts[key]++
	return l.counts[key] <= l.n
}

// --- handlers ---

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

// optID reads an optional numeric path value (0 when the route has none).
func optID(r *http.Request, name string) (int64, error) {
	if r.PathValue(name) == "" {
		return 0, nil
	}
	return pathID(r, name)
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
