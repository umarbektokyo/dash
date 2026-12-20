package server

import (
	"testing/fstest"

	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"umarbek.dev/dash/auth"
)

// the login flow over http
func TestLoginFlow(t *testing.T) {
	const origin = "http://localhost:8080"
	s, err := New(Options{Origin: origin, Password: "correct horse", Data: t.TempDir(), Page: fstest.MapFS{}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	newClient := func() *http.Client { jar, _ := cookiejar.New(nil); return &http.Client{Jar: jar} }
	post := func(c *http.Client, path, from, origin string, body any) int {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", srv.URL+path, bytes.NewReader(b))
		req.Header.Set("Origin", origin)
		req.Header.Set("CF-Connecting-IP", from)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	admin := func(c *http.Client) bool {
		resp, err := c.Get(srv.URL + "/api/state")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var st struct{ Admin bool }
		json.NewDecoder(resp.Body).Decode(&st)
		return st.Admin
	}
	right, wrong := map[string]string{"Password": "correct horse"}, map[string]string{"Password": "guess"}

	me, other, stranger := newClient(), newClient(), newClient()
	if post(stranger, "/api/login", "1.1.1.1", origin, wrong) != 401 || admin(stranger) {
		t.Fatal("wrong password accepted")
	}
	if post(me, "/api/login", "2.2.2.2", "https://evil.example", right) != 403 {
		t.Fatal("cross-origin post accepted")
	}
	if post(me, "/api/login", "2.2.2.2", origin, right) != 200 || !admin(me) {
		t.Fatal("can't log in")
	}
	post(other, "/api/login", "2.2.2.2", origin, right)
	post(me, "/api/logout/everywhere", "2.2.2.2", origin, nil)
	if admin(other) {
		t.Fatal("old session still valid")
	}

	for range auth.MaxFailures {
		post(stranger, "/api/login", "1.1.1.1", origin, wrong)
	}
	if post(stranger, "/api/login", "1.1.1.1", origin, right) != 429 {
		t.Fatal("no lockout after many wrong passwords")
	}
	if post(me, "/api/login", "2.2.2.2", origin, right) != 200 {
		t.Fatal("one guesser locked everyone out")
	}
}
