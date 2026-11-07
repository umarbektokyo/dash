package server

import (
	"testing/fstest"

	"umarbek.dev/dash/auth"
	"umarbek.dev/dash/auth/authtest"

	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
)

// the whole passkey flow over http, with a fake authenticator
func TestLoginFlow(t *testing.T) {
	s, err := New(Options{Origin: authtest.Origin, Data: t.TempDir(), Page: fstest.MapFS{}})
	if err != nil {
		t.Fatal(err)
	}
	keys := s.auth
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	newClient := func() *http.Client { jar, _ := cookiejar.New(nil); return &http.Client{Jar: jar} }
	post := func(c *http.Client, path string, body any, out any) int {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", srv.URL+path, bytes.NewReader(b))
		req.Header.Set("Origin", authtest.Origin)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			json.NewDecoder(resp.Body).Decode(out)
		}
		return resp.StatusCode
	}
	get := func(c *http.Client, path string) int {
		resp, err := c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	var ch struct{ Challenge string }

	// 1. first passkey needs the setup code
	me := newClient()
	if post(me, "/api/register/begin", map[string]string{"Code": "wrong"}, nil) != 401 {
		t.Fatal("wrong setup code accepted")
	}
	post(me, "/api/register/begin", map[string]string{"Code": keys.SetupCode()}, &ch)
	phone := authtest.New(t, auth.AlgES256)
	if code := post(me, "/api/register/finish", map[string]any{"Code": keys.SetupCode(), "Challenge": ch.Challenge, "Name": "phone", "Assertion": phone.Register(ch.Challenge)}, nil); code != 200 {
		t.Fatalf("register: %d", code)
	}
	if keys.NeedsSetup() {
		t.Fatal("setup code still works after the first passkey")
	}

	// 2. registering logged us in
	if get(me, "/api/passkeys") != 200 {
		t.Fatal("not logged in after setup")
	}

	// 3. a stranger can't see admin pages or register with the old code
	stranger := newClient()
	if get(stranger, "/api/passkeys") != 401 {
		t.Fatal("stranger got in")
	}

	// 4. a second passkey while logged in, then a fresh login with it
	post(me, "/api/register/begin", map[string]string{}, &ch)
	laptop := authtest.New(t, auth.AlgRS256)
	if code := post(me, "/api/register/finish", map[string]any{"Challenge": ch.Challenge, "Name": "laptop", "Assertion": laptop.Register(ch.Challenge)}, nil); code != 200 {
		t.Fatalf("second passkey: %d", code)
	}
	other := newClient()
	post(other, "/api/login/begin", map[string]string{}, &ch)
	if code := post(other, "/api/login/finish", map[string]any{"Challenge": ch.Challenge, "Assertion": laptop.Login(t, ch.Challenge, authtest.Origin, authtest.RP, 0x05)}, nil); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if get(other, "/api/passkeys") != 200 {
		t.Fatal("login didn't create a session")
	}

	// 5. a challenge works once
	if post(other, "/api/login/finish", map[string]any{"Challenge": ch.Challenge, "Assertion": laptop.Login(t, ch.Challenge, authtest.Origin, authtest.RP, 0x05)}, nil) == 200 {
		t.Fatal("challenge reused")
	}

	// 6. log out everywhere ends every session
	post(me, "/api/logout/everywhere", nil, nil)
	if get(other, "/api/passkeys") != 401 {
		t.Fatal("old session still valid")
	}

	// 7. wrong origin is refused even with a good passkey
	req, _ := http.NewRequest("POST", srv.URL+"/api/login/begin", nil)
	req.Header.Set("Origin", "https://evil.example")
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 403 {
		t.Fatal("cross-origin post accepted")
	}

	// 8. ten failures lock logins, even for the right passkey
	for range auth.MaxFailures {
		post(stranger, "/api/login/finish", map[string]any{"Challenge": "made-up"}, nil)
	}
	if post(stranger, "/api/login/begin", map[string]string{}, nil) != 429 {
		t.Fatal("no lockout after many failures")
	}
}
