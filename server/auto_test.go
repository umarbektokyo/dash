package server

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"umarbek.dev/dash/docker"
)

func TestUpdate(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	commit, image, builds, pulls := "aaa", docker.UpToDate, 0, 0
	var fails error
	source := "https://github.com/x/y.git#main"
	u := updater{
		source:  func(docker.Container) (string, string, error) { return source, "", nil },
		head:    func(string, string) (string, error) { return commit, nil },
		newer:   func(string) (string, error) { return image, nil },
		rebuild: func(docker.Container) error { builds++; return fails },
		pull:    func(docker.Container) error { pulls++; return fails },
	}
	var st autoState
	run := func() { st, _, _ = update(docker.Container{}, st, u, now) }

	run()
	run()
	if builds != 1 || st.Tried != "aaa" {
		t.Fatalf("one build per commit: %d %+v", builds, st)
	}
	commit, fails = "bbb", errors.New("broke")
	run()
	run()
	if builds != 2 || st.Note == "" {
		t.Fatalf("a failed commit isn't rebuilt: %d %+v", builds, st)
	}

	commit, fails = "ccc", errBusy
	run()
	if st.Tried != "bbb" {
		t.Fatalf("a busy container is tried again: %+v", st)
	}

	source = "/srv/app"
	run()
	if builds != 3 || st.Note != cantGitDir {
		t.Fatalf("a folder: %+v", st)
	}

	source, st, fails = "", autoState{}, errors.New("broke")
	run()
	image = docker.UpdateAvailable
	run()
	run()
	if pulls != 1 {
		t.Fatalf("a failed pull waits: %d", pulls)
	}
	now, fails = now.Add(pullRetry+time.Second), nil
	run()
	if pulls != 2 || st.Note != "" {
		t.Fatalf("then tries again: %d %+v", pulls, st)
	}
}

// a container that still runs the image its tag has left behind is
// updated, though the tag itself matches the registry
func TestUpdateStale(t *testing.T) {
	pulls := 0
	u := updater{
		source: func(docker.Container) (string, string, error) { return "", "", nil },
		newer:  func(string) (string, error) { return docker.UpToDate, nil },
		pull:   func(docker.Container) error { pulls++; return nil },
	}
	update(docker.Container{}, autoState{}, u, time.Unix(1, 0))
	if pulls != 0 {
		t.Fatalf("current image pulled: %d", pulls)
	}
	update(docker.Container{Stale: true}, autoState{}, u, time.Unix(1, 0))
	if pulls != 1 {
		t.Fatalf("stale container not updated: %d", pulls)
	}
}

func TestAutoSaved(t *testing.T) {
	file := filepath.Join(t.TempDir(), "auto.json")
	a := newAuto(file)
	a.set("web", true)
	a.keep("web", autoState{Tried: "abc"})
	a.keep("gone", autoState{}) // never marked
	b := newAuto(file)
	if st, on := b.get("web"); !on || st.Tried != "abc" {
		t.Fatalf("%v %+v", on, st)
	}
	if _, on := b.get("gone"); on {
		t.Fatal("keep marked a container")
	}
}
