// Package timeline keeps what happened to each container.
package timeline

import (
	"encoding/json"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"umarbek.dev/dash/docker"
)

// Event is one line on the timeline: something docker reported, or
// something done from the dashboard.
type Event struct {
	T      int64  `json:"t"`
	Name   string `json:"name"`
	Action string `json:"action"` // create, start, die, oom, unhealthy, healthy, rebuild, ...
	Detail string `json:"detail"` // "exit 137", "from the dashboard", ...
	Bad    bool   `json:"bad"`
}

// Timeline keeps the last few hundred events, saved to a file because
// docker only remembers a short while and every redeploy restarts dash.
type Timeline struct {
	file    string
	started time.Time

	mu       sync.Mutex
	events   []Event
	expected map[string]time.Time // containers told to stop: their exit isn't a crash
	health   map[string]string    // each container's last health, to report changes only
}

// KeepEvents is how many events the timeline keeps.
const KeepEvents = 300

// New loads the timeline saved in file; an empty file name keeps it in memory.
func New(file string) *Timeline {
	t := &Timeline{file: file, started: time.Now(), expected: map[string]time.Time{}, health: map[string]string{}}
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &t.events)
	}
	return t
}

// Resume is where docker's event stream should start: right after the
// saved timeline, or a day back
func (t *Timeline) Resume() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	from := time.Now().Add(-24 * time.Hour).Unix()
	if n := len(t.events); n > 0 {
		from = t.events[n-1].T + 1
	}
	return strconv.FormatInt(from, 10)
}

// Record turns a docker event into a timeline entry. news says whether it
// just happened and someone should hear about it: a crash, or a recovery.
func (t *Timeline) Record(e docker.Event) (ev Event, news bool) {
	name := e.Actor.Attributes["name"]
	action, health, _ := strings.Cut(e.Action, ": ")
	if action == "health_status" {
		action = health
	}
	if skip(name, action, e.Actor.Attributes) {
		return Event{}, false
	}
	at := time.Unix(0, e.TimeNano)
	ev = Event{T: at.Unix(), Name: name, Action: action}

	t.mu.Lock()
	defer t.mu.Unlock()
	switch action {
	case "kill":
		// every docker stop, compose down and recreate kills first,
		// so the exit that follows was asked for
		t.expected[name] = at.Add(time.Minute)
		return Event{}, false
	case "die":
		code := e.Actor.Attributes["exitCode"]
		ev.Detail = "exit " + code
		ev.Bad = code != "0" && at.After(t.expected[name])
	case "oom":
		ev.Detail, ev.Bad = "out of memory", true
	case "healthy", "unhealthy":
		previous := t.health[name]
		t.health[name] = action
		if action == previous || (action == "healthy" && previous != "unhealthy") {
			return Event{}, false // no change, or healthy after starting: not news
		}
		ev.Bad = action == "unhealthy"
	}
	t.add(ev)
	live := at.After(t.started) // events from before dash started don't page anyone
	return ev, live && (ev.Bad || action == "healthy")
}

var (
	// the actions worth showing; stop and restart are left out because
	// die and start already say them
	shown = map[string]bool{"create": true, "start": true, "die": true, "kill": true, "oom": true, "destroy": true,
		"pause": true, "unpause": true, "healthy": true, "unhealthy": true}
	madeUpName  = regexp.MustCompile(`^[a-z]+_[a-z]+$`) // docker's own names, like happy_wing
	composeTemp = regexp.MustCompile(`^[0-9a-f]{12}_`)  // compose's name while recreating a container
)

// skip leaves out what isn't about a service: build steps, one-off docker
// runs, and compose's temporary names
func skip(name, action string, labels map[string]string) bool {
	if name == "" || !shown[action] || composeTemp.MatchString(name) {
		return true
	}
	return labels["com.docker.compose.project"] == "" && madeUpName.MatchString(name)
}

// Note puts something done from the dashboard on the timeline
func (t *Timeline) Note(name, action, detail string, bad bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.add(Event{T: time.Now().Unix(), Name: name, Action: action, Detail: detail, Bad: bad})
}

// Recent is a copy of the last n events.
func (t *Timeline) Recent(n int) []Event {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Event{}, t.events[max(0, len(t.events)-n):]...) // a copy, never null
}

// add keeps the latest events and saves them; callers hold t.mu
func (t *Timeline) add(ev Event) {
	t.events = append(t.events, ev)
	if len(t.events) > KeepEvents {
		t.events = t.events[len(t.events)-KeepEvents:]
	}
	if t.file == "" {
		return
	}
	if err := t.save(); err != nil {
		log.Println("saving the timeline:", err)
	}
}

// save writes the file whole or not at all: a crash halfway keeps the old one
func (t *Timeline) save() error {
	data, err := json.Marshal(t.events)
	if err != nil {
		return err
	}
	if err := os.WriteFile(t.file+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(t.file+".tmp", t.file)
}
