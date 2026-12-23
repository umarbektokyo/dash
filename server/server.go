// Package server is dash's web server: what it knows about the machine
// and its containers, and what a visitor can see and do.
package server

import (
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"umarbek.dev/dash/auth"
	"umarbek.dev/dash/docker"
	"umarbek.dev/dash/machine"
	"umarbek.dev/dash/timeline"
	"umarbek.dev/dash/usage"
)

// Options are dash's settings; main fills them from flags and the environment.
type Options struct {
	Origin        string // the address people open, like https://dash.umarbek.dev
	Password      string // for logging in; empty means nobody can
	Name          string // what the machine is called on the page; empty for its hostname
	Data          string // folder for the session secret, the timeline and auto-update marks
	Docker        string // the docker socket
	Usage         string // folder of usage csv files; empty for none
	Ntfy          string // ntfy topic url for alerts; empty for none
	NtfyToken     string
	Tunnel        string // the cloudflared container; empty to leave it out
	TunnelMetrics string // like http://tunnel:2000
	TunnelConfig  string // cloudflared's config.yml, for links
	Page          fs.FS  // the page's files
}

// New sets up dash; Run starts its background work.
func New(o Options) (*Server, error) {
	rp, err := url.Parse(o.Origin)
	if err != nil || rp.Host == "" {
		return nil, fmt.Errorf("bad origin %q", o.Origin)
	}
	if err := os.MkdirAll(o.Data, 0o700); err != nil {
		return nil, err
	}
	a, err := auth.New(o.Data, o.Password)
	if err != nil {
		return nil, err
	}
	if !a.Enabled() {
		log.Println("no DASH_PASSWORD: dash is read only")
	}
	self, _ := os.Hostname() // in docker, the start of the container's id
	return &Server{
		self:     self,
		auto:     newAuto(filepath.Join(o.Data, "auto.json")),
		docker:   docker.New(o.Docker),
		past:     &usage.Store{Dir: o.Usage},
		auth:     a,
		jobs:     docker.NewJobs(),
		timeline: timeline.New(filepath.Join(o.Data, "events.json")),
		alerts:   newAlerts(o.Ntfy, o.NtfyToken, o.Origin),
		tunnel:   &Tunnel{container: o.Tunnel, metrics: o.TunnelMetrics, config: o.TunnelConfig},
		updates:  &Updates{},
		probe:    &machine.Probe{Disk: o.Data},
		page:     o.Page,
		origin:   o.Origin,
		name:     o.Name,
		history:  machine.History{Max: 180},
		usage:    map[string]*machine.History{},
	}, nil
}

// Server is what dash knows, kept fresh in the background so visitors
// never wait on docker.
type Server struct {
	docker   *docker.Client
	auth     *auth.Auth
	jobs     *docker.Jobs
	timeline *timeline.Timeline
	past     *usage.Store // what containers used over days
	alerts   *Alerts
	tunnel   *Tunnel
	updates  *Updates
	probe    *machine.Probe
	page     fs.FS

	origin string // https://dash.umarbek.dev
	self   string // dash's own hostname, to know its own container
	auto   *Auto
	name   string // what the machine is called on the page; empty for its hostname

	mu           sync.RWMutex
	snap         docker.Snapshot // containers and the docker host
	err          string          // why the snapshot is old
	machine      machine.Machine
	tunnelStatus *TunnelStatus
	disk         docker.DiskUsage
	history      machine.History             // the machine's cpu and memory
	usage        map[string]*machine.History // each running container's
}

// Run keeps everything fresh; it never returns
func (s *Server) Run() {
	s.refresh() // first, so the checks below see the containers
	go s.watch()
	go every(5*time.Minute, s.checkDisk)
	go every(6*time.Hour, s.checkUpdates)
	go every(autoEvery, s.autoUpdate)
	for {
		time.Sleep(5 * time.Second)
		s.refresh()
	}
}

func every(d time.Duration, f func()) {
	for {
		f()
		time.Sleep(d)
	}
}

func (s *Server) refresh() {
	m := s.probe.Read()
	snap, err := s.docker.Snapshot()
	if err == nil {
		annotate(snap.Containers, s.tunnel.links(), s.updates)
		for i := range snap.Containers {
			c := &snap.Containers[i]
			st, on := s.auto.get(c.Name)
			c.Auto, c.AutoNote, c.Self = on, st.Note, s.isSelf(*c)
		}
	}
	tunnel := s.tunnel.status(snap.Containers)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.machine = m
	if m.MemTotal > 0 {
		s.history.Add(machine.NewSample(m.CPU, m.MemUsed))
	}
	if err != nil {
		log.Println("snapshot:", err)
		s.err = "can't reach docker"
		return
	}
	s.snap, s.err, s.tunnelStatus = snap, "", tunnel

	// each running container's graph grows; a stopped one's starts over
	running := map[string]bool{}
	for _, c := range snap.Containers {
		if c.State != "running" {
			continue
		}
		running[c.Name] = true
		if s.usage[c.Name] == nil {
			s.usage[c.Name] = &machine.History{Max: s.history.Max}
		}
		s.usage[c.Name].Add(machine.NewSample(c.CPU, c.Memory))
	}
	for name := range s.usage {
		if !running[name] {
			delete(s.usage, name)
		}
	}
}

// annotate adds what docker doesn't know: where each container can be
// reached, and whether its image is out of date
func annotate(containers []docker.Container, links map[string][]string, updates *Updates) {
	names := map[string]bool{}
	for _, c := range containers {
		names[c.Name] = true
	}
	for i := range containers {
		c := &containers[i]
		c.Update = updates.get(c.Image)
		// only for an image the registry knows: a local build can be stale too
		if c.Stale && c.Update == docker.UpToDate {
			c.Update = docker.UpdateAvailable // a newer image is pulled already; it needs recreating
		}
		switch {
		case c.Link != "":
			c.URLs = []string{c.Link}
		case links[c.Name] != nil:
			c.URLs = links[c.Name]
		case !names[c.Service]: // a service name counts only when no container is called that
			c.URLs = links[c.Service]
		}
	}
}

// watch follows docker's events for the timeline and alerts
func (s *Server) watch() {
	since := s.timeline.Resume()
	for {
		last, err := s.docker.Events(since, s.event)
		if err != nil {
			log.Println("events:", err)
		}
		if last != "" {
			since = last
		}
		time.Sleep(5 * time.Second)
	}
}

func (s *Server) event(e docker.Event) {
	if ev, news := s.timeline.Record(e); news {
		s.alert(ev)
	}
}

func (s *Server) checkDisk() {
	u, err := s.docker.DiskUsage()
	if err != nil {
		log.Println("disk usage:", err)
		return
	}
	s.mu.Lock()
	s.disk = u
	s.mu.Unlock()
}

func (s *Server) checkUpdates() {
	s.mu.RLock()
	images := map[string]bool{}
	for _, c := range s.snap.Containers {
		images[c.Image] = true
	}
	s.mu.RUnlock()
	s.updates.check(s.docker, slices.Collect(maps.Keys(images)))
}

func (s *Server) container(name string) (docker.Container, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.snap.Containers {
		if c.Name == name {
			return c, true
		}
	}
	return docker.Container{}, false
}

// machineName is the -name setting, or the host's own name; callers hold s.mu
func (s *Server) machineName() string {
	if s.name != "" {
		return s.name
	}
	return s.snap.Host.Name
}

// state is everything the page shows, in one request
func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	admin, stale := s.session(r)
	if stale {
		s.startSession(w) // staying logged in as long as you keep visiting
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	reply(w, 200, map[string]any{
		"name":       s.machineName(),
		"host":       s.snap.Host,
		"containers": append([]docker.Container{}, s.snap.Containers...), // never null
		"error":      s.err,
		"machine":    s.machine,
		"history":    s.history.Samples,
		"disk":       s.disk,
		"tunnel":     s.tunnelStatus,
		"events":     s.timeline.Recent(150),
		"updated":    s.updates.lastChecked(),
		"alerts":     s.alerts.enabled(),
		"admin":      admin,
		"login":      s.auth.Enabled(),
	})
}

// usageReport is what every container used over the past hour, day, week or month
func (s *Server) usageReport(w http.ResponseWriter, r *http.Request) {
	span := r.URL.Query().Get("range")
	if _, ok := usage.Ranges[span]; !ok {
		fail(w, http.StatusBadRequest, "range is 1h, 24h, 7d or 30d")
		return
	}
	reply(w, 200, s.past.Report(span, time.Now()))
}

// containerHistory is one running container's cpu and memory graph
func (s *Server) containerHistory(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	samples := []machine.Sample{}
	if h := s.usage[r.PathValue("name")]; h != nil {
		samples = h.Samples
	}
	reply(w, 200, samples)
}
