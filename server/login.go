package server

// passkeys over http: logging in, registering, and managing them

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"umarbek.dev/dash/auth"
)

// passkey login

func (s *Server) loginBegin(w http.ResponseWriter, r *http.Request) {
	if s.auth.LockedOut() {
		fail(w, http.StatusTooManyRequests, "too many failed logins, try again later")
		return
	}
	reply(w, 200, map[string]any{"challenge": s.auth.Challenge(), "rpId": s.rpID})
}

func (s *Server) loginFinish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Challenge string         `json:"challenge"`
		Assertion auth.Assertion `json:"assertion"`
	}
	if s.auth.LockedOut() {
		fail(w, http.StatusTooManyRequests, "too many failed logins, try again later")
		return
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body) != nil || !s.auth.UseChallenge(body.Challenge) {
		s.auth.Failed()
		fail(w, http.StatusBadRequest, "expired, try again")
		return
	}
	cred, ok := s.auth.Credential(body.Assertion.ID)
	if !ok {
		s.auth.Failed()
		fail(w, http.StatusUnauthorized, "unknown passkey")
		return
	}
	count, err := auth.FinishLogin(body.Assertion, cred, body.Challenge, s.origin, s.rpID)
	if err != nil {
		s.auth.Failed()
		log.Println("login refused:", err)
		fail(w, http.StatusUnauthorized, "passkey refused")
		return
	}
	s.auth.Used(cred.ID, count)
	s.startSession(w)
	reply(w, 200, map[string]bool{"ok": true})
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

// passkey registration: the first one with the setup code, later ones while logged in

func (s *Server) mayRegister(r *http.Request, code string) bool {
	return s.admin(r) || s.auth.CheckSetupCode(code)
}

func (s *Server) registerBegin(w http.ResponseWriter, r *http.Request) {
	var body struct{ Code string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body)
	if s.auth.LockedOut() {
		fail(w, http.StatusTooManyRequests, "too many failed attempts, try again later")
		return
	}
	if !s.mayRegister(r, body.Code) {
		s.auth.Failed()
		fail(w, http.StatusUnauthorized, "wrong setup code")
		return
	}
	var exclude []string
	for _, c := range s.auth.Credentials() {
		exclude = append(exclude, c.ID)
	}
	reply(w, 200, map[string]any{"challenge": s.auth.Challenge(), "rpId": s.rpID, "exclude": exclude})
}

func (s *Server) registerFinish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code, Challenge, Name string
		Assertion             auth.Assertion
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body) != nil || !s.mayRegister(r, body.Code) || !s.auth.UseChallenge(body.Challenge) {
		s.auth.Failed()
		fail(w, http.StatusUnauthorized, "not allowed, or expired")
		return
	}
	cred, err := auth.FinishRegister(body.Assertion, body.Challenge, s.origin, s.rpID)
	if err != nil {
		log.Println("register refused:", err)
		fail(w, http.StatusBadRequest, "passkey refused: "+err.Error())
		return
	}
	cred.Name = body.Name
	if len([]rune(cred.Name)) > 40 {
		cred.Name = string([]rune(cred.Name)[:40])
	}
	if err := s.auth.Add(cred); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	log.Printf("passkey added: %q", cred.Name)
	if !s.admin(r) {
		s.startSession(w) // right after setting up the first passkey you're logged in
	}
	reply(w, 200, map[string]bool{"ok": true})
}

func (s *Server) passkeys(w http.ResponseWriter, r *http.Request) {
	type view struct {
		ID, Name      string
		Created, Used int64
		Alg           int
	}
	var out []view
	for _, c := range s.auth.Credentials() {
		out = append(out, view{c.ID, c.Name, c.Created, c.Used, c.Alg})
	}
	reply(w, 200, out)
}

func (s *Server) removePasskey(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body)
	if err := s.auth.Remove(body.ID); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}
