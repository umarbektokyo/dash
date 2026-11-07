package server

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"umarbek.dev/dash/timeline"
)

// Alerts go to an ntfy topic (ntfy.sh or a self-hosted one), which pushes
// them to a phone.
type Alerts struct {
	url, token string
	click      string // dash's address, so tapping an alert opens the container
	client     *http.Client

	mu   sync.Mutex
	last map[string]time.Time // per container and kind: a crash loop is one alert, not hundreds
}

const quietFor = 10 * time.Minute

func newAlerts(topic, token, click string) *Alerts {
	return &Alerts{url: topic, token: token, click: click, client: &http.Client{Timeout: 10 * time.Second}, last: map[string]time.Time{}}
}

func (a *Alerts) enabled() bool { return a.url != "" }

// alert tells the phone about a crash or a recovery
func (s *Server) alert(ev timeline.Event) {
	s.mu.RLock()
	where := "on " + s.machineName()
	s.mu.RUnlock()
	if ev.Bad {
		s.alerts.send(ev.Name, "bad", ev.Name+" "+describe(ev), where, "warning", "high")
	} else {
		s.alerts.send(ev.Name, "ok", ev.Name+" is healthy again", where, "white_check_mark", "default")
	}
}

func describe(ev timeline.Event) string {
	switch ev.Action {
	case "die":
		return "crashed with " + ev.Detail
	case "oom":
		return "ran out of memory"
	case "unhealthy":
		return "is unhealthy"
	}
	return ev.Action
}

// send posts one alert; name is the container it's about, kind keeps
// crash and recovery alerts apart
func (a *Alerts) send(name, kind, title, body, tags, priority string) error {
	if !a.enabled() {
		return nil
	}
	key := name + "|" + kind
	a.mu.Lock()
	if name != "" && time.Since(a.last[key]) < quietFor {
		a.mu.Unlock()
		return nil
	}
	a.last[key] = time.Now()
	a.mu.Unlock()

	req, err := http.NewRequest("POST", a.url, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Title", title)
	req.Header.Set("Tags", tags)
	req.Header.Set("Priority", priority)
	req.Header.Set("Click", a.click+"/#"+url.PathEscape(name))
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	resp, err := a.client.Do(req)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			err = fmt.Errorf("ntfy said %s", resp.Status)
		}
	}
	if err != nil {
		log.Println("alert:", err)
	}
	return err
}
