package server

import (
	"encoding/json"
	"net/http"
)

// Handler serves the page and the api
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(s.page))

	// for everyone
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/containers/{name}/history", s.containerHistory)
	mux.HandleFunc("GET /api/usage", s.usageReport)
	mux.HandleFunc("POST /api/login/begin", s.guard(false, s.loginBegin))
	mux.HandleFunc("POST /api/login/finish", s.guard(false, s.loginFinish))
	mux.HandleFunc("POST /api/register/begin", s.guard(false, s.registerBegin))
	mux.HandleFunc("POST /api/register/finish", s.guard(false, s.registerFinish))

	// with a passkey
	mux.HandleFunc("POST /api/logout", s.guard(true, s.logout))
	mux.HandleFunc("POST /api/logout/everywhere", s.guard(true, s.logoutEverywhere))
	mux.HandleFunc("GET /api/passkeys", s.guard(true, s.passkeys))
	mux.HandleFunc("POST /api/passkeys/remove", s.guard(true, s.removePasskey))
	mux.HandleFunc("POST /api/containers/{name}/{action}", s.guard(true, s.action))
	mux.HandleFunc("GET /api/containers/{name}/logs", s.guard(true, s.logs))
	mux.HandleFunc("GET /api/jobs/{id}", s.guard(true, s.job))
	mux.HandleFunc("POST /api/prune", s.guard(true, s.prune))
	mux.HandleFunc("POST /api/alerts/test", s.guard(true, s.testAlert))
	mux.HandleFunc("POST /api/updates/check", s.guard(true, s.checkUpdatesNow))
	return headers(mux)
}

// guard lets a request through only from dash's own page, and only when
// logged in if admin is set
func (s *Server) guard(admin bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.Header.Get("Origin") != s.origin {
			fail(w, http.StatusForbidden, "wrong origin")
			return
		}
		if admin && !s.admin(r) {
			fail(w, http.StatusUnauthorized, "log in first")
			return
		}
		next(w, r)
	}
}

func (s *Server) admin(r *http.Request) bool {
	c, err := r.Cookie("session")
	return err == nil && s.auth.Valid(c.Value)
}

// headers: only dash's own scripts, no framing, nothing cached
func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}
