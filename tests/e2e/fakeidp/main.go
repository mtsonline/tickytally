// Command fakeidp is a minimal OpenID provider for the browser tests only:
// /authorize logs in the person given by login_hint (default
// oidc@example.com) at once and sends the browser back with a code; the
// token endpoint checks the code, the PKCE verifier and the client.
// It runs on 127.0.0.1, another site than the app on localhost, so the
// browser test also covers the cookies across sites.
package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	addr     = "127.0.0.1:8092"
	issuer   = "http://" + addr
	clientID = "tickytally"
	secret   = "e2e-secret"
)

type code struct{ challenge, nonce, email string }

func main() {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	var mu sync.Mutex
	codes := map[string]code{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
			"token_endpoint": issuer + "/token", "jwks_uri": issuer + "/jwks", "end_session_endpoint": issuer + "/logout", "id_token_signing_alg_values_supported": []string{"RS256"},
			"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		back, err := url.Parse(q.Get("redirect_uri"))
		if err != nil || q.Get("client_id") != clientID || q.Get("code_challenge_method") != "S256" || !strings.HasPrefix(back.String(), "http://localhost:8091/") {
			http.Error(w, "bad authorize request", http.StatusBadRequest)
			return
		}
		email := q.Get("login_hint")
		if email == "" {
			email = "oidc@example.com"
		}
		raw := make([]byte, 16)
		_, _ = rand.Read(raw)
		id := b64(raw)
		mu.Lock()
		codes[id] = code{challenge: q.Get("code_challenge"), nonce: q.Get("nonce"), email: email}
		mu.Unlock()
		v := back.Query()
		v.Set("code", id)
		v.Set("state", q.Get("state"))
		back.RawQuery = v.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound) // #nosec G710 -- only back to the app under test (checked above)
	})
	// single logout: back to the app (only to the app under test)
	mux.HandleFunc("GET /logout", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		back := q.Get("post_logout_redirect_uri")
		if q.Get("client_id") != clientID || q.Get("id_token_hint") == "" || !strings.HasPrefix(back, "http://localhost:8091/") {
			http.Error(w, "bad logout request", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, back, http.StatusFound) // #nosec G710 -- only back to the app under test (checked above)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		id, sec, _ := r.BasicAuth()
		if id == "" {
			id, sec = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
		}
		mu.Lock()
		c, ok := codes[r.PostForm.Get("code")]
		delete(codes, r.PostForm.Get("code"))
		mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || id != clientID || sec != secret || b64(sum[:]) != c.challenge {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
		body, _ := json.Marshal(map[string]any{"iss": issuer, "aud": clientID, "sub": "e2e-" + c.email, "nonce": c.nonce, "email": c.email,
			"email_verified": true, "name": "Olga OIDC", "groups": []string{"E2E-Gruppe"}, "sid": "e2e-session", "iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix()})
		in := b64(head) + "." + b64(body)
		h := sha256.Sum256([]byte(in))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 60, "id_token": in + "." + b64(sig)})
	})
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
