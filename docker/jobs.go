package docker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// rebuilds and pulls take minutes, longer than a proxy waits for a response,
// so they run in the background and the page polls their output

// Job is one rebuild or pull, running in the background.
type Job struct {
	ID      string
	Title   string
	Started time.Time

	mu     sync.Mutex
	Done   bool
	Failed bool
	output bytes.Buffer
}

// Write collects the job's output.
func (j *Job) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.output.Write(p)
}

// a consistent copy for the page, safe while the job is still running
type JobView struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Started time.Time `json:"started"`
	Done    bool      `json:"done"`
	Failed  bool      `json:"failed"`
	Output  string    `json:"output"`
}

// View is a copy of the job for the page, safe while it runs.
func (j *Job) View() JobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	return JobView{j.ID, j.Title, j.Started, j.Done, j.Failed, j.output.String()}
}

func (j *Job) finish(failed bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Done, j.Failed = true, failed
}

// Jobs runs rebuilds and pulls, one at a time per service.
type Jobs struct {
	mu   sync.Mutex
	jobs map[string]*Job
	busy map[string]bool // one job per service at a time
}

func NewJobs() *Jobs {
	return &Jobs{jobs: map[string]*Job{}, busy: map[string]bool{}}
}

// Get finds a job by its id.
func (js *Jobs) Get(id string) *Job {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.jobs[id]
}

// run starts the steps one after another; the first failing step stops the job
func (js *Jobs) run(key, title string, steps ...[]string) (*Job, error) {
	js.mu.Lock()
	if js.busy[key] {
		js.mu.Unlock()
		return nil, fmt.Errorf("%s is already busy", key)
	}
	js.busy[key] = true
	id := make([]byte, 8)
	rand.Read(id)
	job := &Job{ID: hex.EncodeToString(id), Title: title, Started: time.Now()}
	js.jobs[job.ID] = job
	js.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		failed := false
		for _, step := range steps {
			fmt.Fprintf(job, "$ %s\n", strings.Join(step, " "))
			cmd := exec.CommandContext(ctx, step[0], step[1:]...)
			cmd.Stdout, cmd.Stderr = job, job
			if err := cmd.Run(); err != nil {
				fmt.Fprintf(job, "\n%s\n", err)
				failed = true
				break
			}
		}
		job.finish(failed)
		js.mu.Lock()
		delete(js.busy, key)
		js.mu.Unlock()
	}()
	return job, nil
}

// docker compose for the project a container belongs to, read from its labels
func composeArgs(c compose, args ...string) []string {
	cmd := []string{"docker", "compose", "--project-name", c.project, "--project-directory", c.dir}
	for _, f := range strings.Split(c.files, ",") {
		cmd = append(cmd, "--file", f)
	}
	return append(cmd, args...)
}

// rebuild: build the service again (from its git url or folder) and recreate it
func (js *Jobs) Rebuild(c Container) (*Job, error) {
	return js.run(c.Name, "rebuild "+c.Name,
		composeArgs(c.compose, "build", "--pull", c.compose.service),
		composeArgs(c.compose, "up", "--detach", "--no-deps", c.compose.service))
}

// pull: fetch a newer image (for services that use one, like cloudflared) and recreate
func (js *Jobs) Pull(c Container) (*Job, error) {
	return js.run(c.Name, "pull "+c.Name,
		composeArgs(c.compose, "pull", c.compose.service),
		composeArgs(c.compose, "up", "--detach", "--no-deps", c.compose.service))
}
