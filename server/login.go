package server

// logging in with the password, and staying logged in

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strings"
)

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct{ Password string }
	if !s.auth.Enabled() {
		fail(w, http.StatusForbidden, "no password is set (DASH_PASSWORD)")
		return
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
		fail(w, http.StatusBadRequest, "no password sent")
		return
	}
	ok, locked := s.auth.Login(body.Password, address(r))
	switch {
	case locked:
		fail(w, http.StatusTooManyRequests, "too many wrong passwords, try again in 15 minutes")
	case !ok:
		log.Println("wrong password from", address(r))
		fail(w, http.StatusUnauthorized, "wrong password")
	default:
		s.startSession(w)
		reply(w, 200, map[string]bool{"ok": true})
	}
}

// address is who is asking: cloudflare's word for it behind the tunnel
func address(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func (s *Server) startSession(w http.ResponseWriter) {
	token, expires := s.auth.NewSession()
	http.SetCookie(w, &http.Cookie{
		Name: "session", Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: strings.HasPrefix(s.origin, "https://"), SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "session", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	reply(w, 200, map[string]bool{"ok": true})
}

func (s *Server) logoutEverywhere(w http.ResponseWriter, r *http.Request) {
	if err := s.auth.LogoutEverywhere(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.logout(w, r)
}
