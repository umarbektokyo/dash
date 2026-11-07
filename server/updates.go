package server

import (
	"log"
	"sync"
	"time"

	"umarbek.dev/dash/docker"
)

// Updates knows, per image, whether the registry has a newer one.
// Images built on the machine have nothing to compare with.
type Updates struct {
	mu      sync.Mutex
	found   map[string]string // image: docker.UpToDate, docker.UpdateAvailable or docker.BuiltHere
	checked int64
}

func (u *Updates) check(d *docker.Client, images []string) {
	found := map[string]string{}
	for _, image := range images {
		state, err := d.ImageUpdate(image)
		if err != nil {
			log.Printf("update check %s: %v", image, err)
		}
		found[image] = state
	}
	u.mu.Lock()
	u.found, u.checked = found, time.Now().Unix()
	u.mu.Unlock()
}

func (u *Updates) get(image string) string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.found[image]
}

func (u *Updates) lastChecked() int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.checked
}
