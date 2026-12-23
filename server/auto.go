package server

// auto-update: containers marked for it are rebuilt when their git branch
// gets a new commit, or pulled when the registry has a newer image

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"umarbek.dev/dash/docker"
	"umarbek.dev/dash/gitref"
)

const (
	autoEvery  = 5 * time.Minute
	pullRetry  = 6 * time.Hour // after a pull fails
	cantGitDir = "built from a folder on the server, so there's nothing to watch"
)

// autoState is what's kept about one container marked for auto-update
type autoState struct {
	Tried   string `json:"tried"`   // the commit last built, well or not
	RetryAt int64  `json:"retryAt"` // no pulling before this
	Note    string `json:"note"`    // why it isn't updating, for the page
}

// Auto is the list of marked containers, saved in a file.
type Auto struct {
	file string

	mu     sync.Mutex
	marked map[string]autoState

	run sync.Mutex // one round of updates at a time
}

func newAuto(file string) *Auto {
	a := &Auto{file: file, marked: map[string]autoState{}}
	if b, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(b, &a.marked); err != nil {
			log.Println("reading", file, err)
		}
	}
	return a
}

func (a *Auto) get(name string) (autoState, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, on := a.marked[name]
	return st, on
}

// set marks or unmarks a container; marking starts it afresh
func (a *Auto) set(name string, on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if on {
		a.marked[name] = autoState{}
	} else {
		delete(a.marked, name)
	}
	return a.save()
}

// keep stores what happened, unless the container was unmarked meanwhile
func (a *Auto) keep(name string, st autoState) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, on := a.marked[name]; !on {
		return
	}
	a.marked[name] = st
	if err := a.save(); err != nil {
		log.Println("saving auto-update:", err)
	}
}

func (a *Auto) save() error {
	data, err := json.Marshal(a.marked)
	if err != nil {
		return err
	}
	if err := os.WriteFile(a.file+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(a.file+".tmp", a.file)
}

// errBusy: a job for this container is already running
var errBusy = errors.New("busy")

// updater is what a round needs from docker and git; tests stand in for it
type updater struct {
	source  func(docker.Container) (string, string, error) // the build context ("" for an image) and ssh key
	head    func(source, key string) (string, error)       // the commit a git context points at
	newer   func(image string) (string, error)
	rebuild func(docker.Container) error // returns when done
	pull    func(docker.Container) error
}

// update looks at one marked container and brings it up to date
func update(c docker.Container, st autoState, u updater, now time.Time) (next autoState, did string, err error) {
	next = st
	source, key, err := u.source(c)
	if err != nil {
		next.Note = "can't read its compose file"
		return next, "", err
	}
	if source == "" {
		state, err := u.newer(c.Image)
		if err != nil {
			next.Note = "can't ask the registry"
			return next, "", err
		}
		if state != docker.UpdateAvailable && !(c.Stale && state == docker.UpToDate) {
			next.Note = ""
			return next, "", nil
		}
		if now.Unix() < st.RetryAt {
			return next, "", nil
		}
		if err := u.pull(c); errors.Is(err, errBusy) {
			return st, "", nil
		} else if err != nil {
			next.Note, next.RetryAt = "the update failed, trying again later", now.Add(pullRetry).Unix()
			return next, "pull", err
		}
		next.Note, next.RetryAt = "", 0
		return next, "pull", nil
	}
	if !strings.Contains(source, "://") && !strings.HasPrefix(source, "git@") {
		next.Note = cantGitDir
		return next, "", nil
	}
	commit, err := u.head(source, key)
	if err != nil {
		next.Note = err.Error()
		return next, "", nil // said on the page; not worth an alert
	}
	if commit == st.Tried {
		return next, "", nil // built already, or failed: wait for the next commit
	}
	err = u.rebuild(c)
	if errors.Is(err, errBusy) {
		return st, "", nil // next round
	}
	next.Tried, next.Note = commit, ""
	if err != nil {
		next.Note = "the build failed; it tries again on the next commit"
	}
	return next, "rebuild", err
}

func (s *Server) updater() updater {
	wait := func(start func(docker.Container) (*docker.Job, error)) func(docker.Container) error {
		return func(c docker.Container) error {
			job, err := start(c)
			if err != nil {
				return errBusy // starting fails only when one is running
			}
			for !job.View().Done {
				time.Sleep(2 * time.Second)
			}
			if job.View().Failed {
				return errors.New("job failed")
			}
			return nil
		}
	}
	return updater{
		source:  docker.BuildContext,
		head:    gitref.Head,
		newer:   s.docker.ImageUpdate,
		rebuild: wait(s.jobs.Rebuild),
		pull:    wait(s.jobs.Pull),
	}
}

// autoUpdate is one round over the marked containers. Stopped ones are
// left alone, or updating would start them again.
func (s *Server) autoUpdate() {
	s.auto.run.Lock()
	defer s.auto.run.Unlock()

	s.mu.RLock()
	containers := append([]docker.Container{}, s.snap.Containers...)
	s.mu.RUnlock()

	for _, c := range containers {
		st, on := s.auto.get(c.Name)
		if !on || c.State != "running" || c.Service == "" || s.isSelf(c) {
			continue
		}
		next, did, err := update(c, st, s.updater(), time.Now())
		s.auto.keep(c.Name, next)
		if err != nil {
			log.Printf("auto-update %s: %v", c.Name, err)
		}
		if did == "" {
			continue
		}
		if err != nil {
			s.timeline.Note(c.Name, "auto-update", did+" failed", true)
			s.alerts.send(c.Name, "update-failed", c.Name+" failed to update", "see it in dash", "warning", "high")
		} else {
			s.timeline.Note(c.Name, "auto-update", did+" done", false)
			s.alerts.send(c.Name, "update", c.Name+" was updated", did+" done", "arrow_up", "default")
		}
		s.refresh()
	}
}

// isSelf: dash can't update itself, the rebuild would die with the old container
func (s *Server) isSelf(c docker.Container) bool {
	return s.self != "" && strings.HasPrefix(s.self, c.ID)
}

func (s *Server) setAuto(w http.ResponseWriter, r *http.Request) {
	c, ok := s.container(r.PathValue("name"))
	var body struct{ On bool }
	switch {
	case !ok:
		fail(w, http.StatusNotFound, "no such container")
	case json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body) != nil:
		fail(w, http.StatusBadRequest, "say on or off")
	case body.On && c.Service == "":
		fail(w, http.StatusBadRequest, c.Name+" isn't part of a compose project")
	case body.On && s.isSelf(c):
		fail(w, http.StatusBadRequest, "dash can't update itself")
	default:
		if err := s.auto.set(c.Name, body.On); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		log.Println("auto-update", c.Name, body.On)
		s.refresh()
		if body.On {
			go s.autoUpdate()
		}
		reply(w, 200, map[string]bool{"ok": true})
	}
}
