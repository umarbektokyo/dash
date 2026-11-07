package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"umarbek.dev/dash/docker"
	"umarbek.dev/dash/timeline"
)

// crashes page, asked-for stops and old events don't, and a crash loop is one alert
func TestAlerts(t *testing.T) {
	var mu sync.Mutex
	var titles []string
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		mu.Lock()
		titles = append(titles, r.Header.Get("Title"))
		mu.Unlock()
	}))
	defer ntfy.Close()

	start := time.Now()
	s := &Server{name: "delft", timeline: timeline.New(""), alerts: newAlerts(ntfy.URL, "", "https://dash.example")}
	ev := func(name, action string, at time.Time, attrs ...string) {
		e := docker.Event{Type: "container", Action: action, TimeNano: at.UnixNano()}
		e.Actor.Attributes = map[string]string{"name": name}
		for i := 0; i+1 < len(attrs); i += 2 {
			e.Actor.Attributes[attrs[i]] = attrs[i+1]
		}
		s.event(e)
	}
	later := func(n int) time.Time { return start.Add(time.Duration(n) * time.Second) }

	ev("old", "die", start.Add(-time.Hour), "exitCode", "1") // backfill: on the timeline, no alert
	ev("web", "kill", later(1), "signal", "15")              // docker stop
	ev("web", "die", later(2), "exitCode", "143")            // ...so this is fine
	ev("api", "die", later(3), "exitCode", "1")              // a crash
	ev("api", "die", later(4), "exitCode", "1")              // the same crash loop
	ev("db", "oom", later(5))
	ev("db", "health_status: unhealthy", later(6))
	ev("db", "health_status: unhealthy", later(7)) // repeated, ignored
	ev("db", "health_status: healthy", later(8))   // recovered
	ev("web", "exec_start: sh", later(9))
	ev("happy_wing", "die", later(10), "exitCode", "1") // a build step, not a service

	mu.Lock()
	defer mu.Unlock()
	want := []string{"api crashed with exit 1", "db ran out of memory", "db is healthy again"}
	// unhealthy right after the oom alert is the same container's bad news: rate limited
	if !reflect.DeepEqual(titles, want) {
		t.Fatalf("alerts: %q", titles)
	}
	bad := 0
	events := s.timeline.Recent(timeline.KeepEvents)
	for _, e := range events {
		if e.Bad {
			bad++
		}
	}
	if len(events) != 7 || bad != 5 {
		t.Fatalf("timeline has %d events, %d bad: %+v", len(events), bad, events)
	}
}
