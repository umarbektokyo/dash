//go:build live

package server

// runs against a real dashboard and real containers:
//   DASH_URL=http://localhost:8080 DASH_PASSWORD=<password> go test -tags live -run Live -v ./server

import (
	"umarbek.dev/dash/docker"

	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLive(t *testing.T) {
	base, password := os.Getenv("DASH_URL"), os.Getenv("DASH_PASSWORD")
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 2 * time.Minute}
	call := func(method, path string, body any, out any) int {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
		req.Header.Set("Origin", base)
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

	if s := call("POST", "/api/login", map[string]string{"Password": password}, nil); s != 200 {
		t.Fatalf("login: %d", s)
	}

	var st struct{ Admin bool }
	call("GET", "/api/state", nil, &st)
	if !st.Admin {
		t.Fatal("not admin after logging in")
	}

	for _, a := range []string{"restart", "stop", "start"} {
		if s := call("POST", "/api/containers/test-nginx/"+a, nil, nil); s != 200 {
			t.Fatalf("%s: %d", a, s)
		}
		t.Log(a, "ok")
	}

	var logs struct{ Logs string }
	call("GET", "/api/containers/test-nginx/logs?lines=50", nil, &logs)
	if strings.TrimSpace(logs.Logs) == "" {
		t.Fatalf("logs look wrong: %q", logs.Logs)
	}
	t.Log("logs ok,", strings.Count(logs.Logs, "\n"), "lines")

	for _, job := range []struct{ name, action string }{{"test-nginx", "pull"}, {"test-build", "rebuild"}} {
		var started struct{ Job, Error string }
		if s := call("POST", "/api/containers/"+job.name+"/"+job.action, nil, &started); s != 200 {
			t.Fatalf("%s %s: %d %s", job.action, job.name, s, started.Error)
		}
		var view docker.JobView
		for !view.Done {
			time.Sleep(time.Second)
			call("GET", "/api/jobs/"+started.Job, nil, &view)
		}
		if view.Failed {
			t.Fatalf("%s %s failed:\n%s", job.action, job.name, view.Output)
		}
		t.Logf("%s %s ok after %s", job.action, job.name, time.Since(view.Started).Round(time.Second))
	}

	var pruned struct{ Message string }
	call("POST", "/api/prune", nil, &pruned)
	t.Log("prune:", pruned.Message)
}
