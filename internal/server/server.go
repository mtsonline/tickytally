// Package server is the HTTP API (/api/v1) and serves the frontend.
package server

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/directory"
	"github.com/mtsonline/tickytally/internal/lists"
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
	h("PUT /api/v1/directory", s.lasting(s.saveDirectory))
	h("GET /api/v1/directory/runs", s.user(s.directoryRuns))
	h("POST /api/v1/directory/run", s.user(s.directoryRun))
	h("GET /api/v1/login-settings", s.user(s.getLoginSettings))
	h("PUT /api/v1/login-settings", s.lasting(s.saveLoginSettings))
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
	h("POST /api/v1/lists/{id}/invite", s.lasting(s.setInvite))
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
	h("POST /api/v1/users", s.lasting(s.saveUser))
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
// an end must not make a key, passkey, calendar link or device without one,
// nor an invitation link or an account, or settle who gets accounts by
// logging in or from the directory. (Members of own groups: SaveMyGroup.)
func (s *Server) lasting(fn func(w http.ResponseWriter, r *http.Request, p *auth.Principal) error) func(http.ResponseWriter, *http.Request) error {
	return s.user(func(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
		if p.Expiring() {
			return apperr.Forbidden("err.api_key_lasting")
		}
		return fn(w, r, p)
	})
}
