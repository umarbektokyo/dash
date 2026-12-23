// Package docker talks to the docker engine: containers, events, images
// and the compose jobs that rebuild them.
package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Client talks to the docker engine api over its unix socket, in plain http.
type Client struct {
	http   *http.Client
	stream *http.Client // no timeout, for the event stream
}

// New talks to the engine at a unix socket.
func New(socket string) *Client {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	return &Client{http: &http.Client{Transport: transport, Timeout: 60 * time.Second}, stream: &http.Client{Transport: transport}}
}

func (d *Client) call(method, path string, out any) error {
	req, err := http.NewRequest(method, "http://docker"+path, nil)
	if err != nil {
		return err
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("docker %s %s: %s %s", method, path, resp.Status, bytes.TrimSpace(msg))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Container is what everyone may see about a container: no environment,
// mounts or ports.
type Container struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Image    string   `json:"image"`
	Stale    bool     `json:"-"`      // runs an older image than its tag points to now
	State    string   `json:"state"`  // running, exited, restarting, ...
	Health   string   `json:"health"` // healthy, unhealthy, starting, or ""
	Status   string   `json:"status"` // "Up 3 hours"
	Since    int64    `json:"since"`  // unix seconds the container started
	CPU      float64  `json:"cpu"`    // percent of one core
	Memory   uint64   `json:"memory"` // bytes
	Service  string   `json:"service"`
	Project  string   `json:"project"`
	Exited   int64    `json:"exited"`   // unix seconds it stopped, for stopped ones
	Code     int      `json:"code"`     // last exit code
	Restarts int      `json:"restarts"` // how often docker restarted it
	URLs     []string `json:"urls"`     // where it's reachable from outside
	Update   string   `json:"update"`   // "available" when the registry has a newer image
	Link     string   `json:"-"`        // a dash.url label
	Auto     bool     `json:"auto"`     // marked for auto-update
	AutoNote string   `json:"autoNote"` // why auto-update isn't working
	Self     bool     `json:"self"`     // dash itself

	compose compose
}

// where docker compose keeps a container's origin
type compose struct {
	dir, files, project, service string
}

// Host is the machine as docker describes it.
type Host struct {
	CPUs     int    `json:"cpus"`
	Memory   uint64 `json:"memory"`
	Version  string `json:"version"`
	Name     string `json:"name"`
	Arch     string `json:"arch"`
	Captured int64  `json:"captured"`
}

// Snapshot is every container and the host, read together.
type Snapshot struct {
	Host       Host        `json:"host"`
	Containers []Container `json:"containers"`
}

func (d *Client) containers() ([]Container, error) {
	var list []struct {
		ID, Image, ImageID, State, Status string
		Names                             []string
		Labels                            map[string]string
	}
	if err := d.call("GET", "/containers/json?all=1", &list); err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(list))
	for _, c := range list {
		l := c.Labels
		image, stale := d.named(c.ID, c.Image, c.ImageID)
		out = append(out, Container{
			ID:      c.ID[:12],
			Name:    strings.TrimPrefix(c.Names[0], "/"),
			Image:   image,
			Stale:   stale,
			State:   c.State,
			Status:  c.Status,
			Service: l["com.docker.compose.service"],
			Project: l["com.docker.compose.project"],
			Link:    l["dash.url"],
			compose: compose{
				dir:     l["com.docker.compose.project.working_dir"],
				files:   l["com.docker.compose.project.config_files"],
				project: l["com.docker.compose.project"],
				service: l["com.docker.compose.service"],
			},
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// health and start time come from inspect, cpu and memory from stats
func (d *Client) details(c *Container) {
	var inspect struct {
		RestartCount int
		State        struct {
			StartedAt, FinishedAt string
			ExitCode              int
			Health                *struct{ Status string }
		}
	}
	if d.call("GET", "/containers/"+c.ID+"/json", &inspect) != nil {
		return
	}
	c.Restarts, c.Code = inspect.RestartCount, inspect.State.ExitCode
	if c.State != "running" {
		// a stopped container's last health check is history, not status
		if t, err := time.Parse(time.RFC3339Nano, inspect.State.FinishedAt); err == nil && t.Year() > 1 {
			c.Exited = t.Unix()
		}
		return
	}
	if inspect.State.Health != nil {
		c.Health = inspect.State.Health.Status
	}
	if t, err := time.Parse(time.RFC3339Nano, inspect.State.StartedAt); err == nil {
		c.Since = t.Unix()
	}
	var stats struct {
		CPU    cpuStats `json:"cpu_stats"`
		PreCPU cpuStats `json:"precpu_stats"`
		Memory struct {
			Usage uint64
			Stats map[string]uint64
		} `json:"memory_stats"`
	}
	if d.call("GET", "/containers/"+c.ID+"/stats?stream=false", &stats) != nil {
		return
	}
	if cpu, sys := stats.CPU.Usage.Total-stats.PreCPU.Usage.Total, stats.CPU.System-stats.PreCPU.System; sys > 0 {
		cores := stats.CPU.Online
		if cores == 0 {
			cores = 1
		}
		c.CPU = float64(cpu) / float64(sys) * float64(cores) * 100
	}
	c.Memory = stats.Memory.Usage - stats.Memory.Stats["inactive_file"] // what `docker stats` shows
}

type cpuStats struct {
	Usage struct {
		Total uint64 `json:"total_usage"`
	} `json:"cpu_usage"`
	System uint64 `json:"system_cpu_usage"`
	Online int    `json:"online_cpus"`
}

func (d *Client) host() (Host, error) {
	var info struct {
		NCPU                int
		MemTotal            uint64
		ServerVersion, Name string
		Architecture        string
	}
	err := d.call("GET", "/info", &info)
	return Host{info.NCPU, info.MemTotal, info.ServerVersion, info.Name, info.Architecture, 0}, err
}

// Snapshot reads every container and the host, with stats for running ones.
func (d *Client) Snapshot() (Snapshot, error) {
	host, err := d.host()
	if err != nil {
		return Snapshot{}, err
	}
	list, err := d.containers()
	if err != nil {
		return Snapshot{}, err
	}
	var wg sync.WaitGroup
	for i := range list {
		wg.Add(1)
		go func() { defer wg.Done(); d.details(&list[i]) }()
	}
	wg.Wait()
	host.Captured = time.Now().Unix()
	return Snapshot{host, list}, nil
}

// DiskUsage is what docker's files take up, from /system/df.
type DiskUsage struct {
	Images     uint64 `json:"images"`
	Containers uint64 `json:"containers"`
	Volumes    uint64 `json:"volumes"`
	Cache      uint64 `json:"cache"`
	Checked    int64  `json:"checked"`
}

// what images, containers, volumes and build cache take up on disk;
// docker has to walk its files for this, so it's checked rarely
func (d *Client) DiskUsage() (DiskUsage, error) {
	var df struct {
		LayersSize int64
		Containers []struct{ SizeRw int64 }
		Volumes    []struct{ UsageData struct{ Size int64 } }
		BuildCache []struct {
			Size   int64
			Shared bool
		}
	}
	if err := d.call("GET", "/system/df", &df); err != nil {
		return DiskUsage{}, err
	}
	u := DiskUsage{Images: uint64(max(df.LayersSize, 0)), Checked: time.Now().Unix()}
	for _, c := range df.Containers {
		u.Containers += uint64(max(c.SizeRw, 0))
	}
	for _, v := range df.Volumes {
		u.Volumes += uint64(max(v.UsageData.Size, 0))
	}
	for _, b := range df.BuildCache {
		if !b.Shared {
			u.Cache += uint64(max(b.Size, 0))
		}
	}
	return u, nil
}

// container actions: start, stop, restart
func (d *Client) Act(id, action string) error {
	return d.call("POST", "/containers/"+url.PathEscape(id)+"/"+action, nil)
}

// the last lines of a container's output; without a tty docker interleaves
// stdout and stderr in frames with an 8 byte header
func (d *Client) Logs(id string, lines int) (string, error) {
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://docker/containers/%s/logs?stdout=1&stderr=1&timestamps=1&tail=%d", url.PathEscape(id), lines), nil)
	resp, err := d.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("docker logs: %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.Header.Get("Content-Type") != "application/vnd.docker.multiplexed-stream" {
		return string(raw), nil // tty containers send plain text
	}
	var out bytes.Buffer
	for len(raw) >= 8 {
		size := int(binary.BigEndian.Uint32(raw[4:8]))
		raw = raw[8:]
		if size > len(raw) {
			size = len(raw)
		}
		out.Write(raw[:size])
		raw = raw[size:]
	}
	return out.String(), nil
}

// frees disk: dangling images and build cache
func (d *Client) Prune() (string, error) {
	var images struct{ SpaceReclaimed uint64 }
	if err := d.call("POST", "/images/prune", &images); err != nil {
		return "", err
	}
	var cache struct{ SpaceReclaimed uint64 }
	if err := d.call("POST", "/build/prune", &cache); err != nil {
		return "", err
	}
	return fmt.Sprintf("freed %s of images and %s of build cache", bytesize(images.SpaceReclaimed), bytesize(cache.SpaceReclaimed)), nil
}

func bytesize(b uint64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	}
	return fmt.Sprintf("%d kB", b>>10)
}

// Event is one entry of docker's event stream.
type Event struct {
	Type     string
	Action   string
	TimeNano int64 `json:"timeNano"`
	Actor    struct{ Attributes map[string]string }
}

// streams container events until the connection drops; returns where to pick up
func (d *Client) Events(since string, each func(Event)) (string, error) {
	filters := url.QueryEscape(`{"type":["container"]}`)
	req, _ := http.NewRequest("GET", "http://docker/events?since="+since+"&filters="+filters, nil)
	resp, err := d.stream.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("docker events: %s", resp.Status)
	}
	dec := json.NewDecoder(resp.Body)
	last := ""
	for {
		var e Event
		if err := dec.Decode(&e); err != nil {
			return last, err
		}
		each(e)
		// resume just after this one: since takes seconds.nanoseconds
		next := e.TimeNano + 1
		last = fmt.Sprintf("%d.%09d", next/1e9, next%1e9)
	}
}

// named: when its tag has moved on, docker lists a container by image id.
// This finds the name it was started with, and whether the tag now points
// at a newer pulled image than the one the container runs.
func (d *Client) named(id, image, imageID string) (string, bool) {
	if !strings.HasPrefix(image, "sha256:") {
		return image, false
	}
	var ci struct{ Config struct{ Image string } }
	if err := d.call("GET", "/containers/"+id+"/json", &ci); err != nil || ci.Config.Image == "" ||
		strings.HasPrefix(ci.Config.Image, "sha256:") {
		return image, false
	}
	var img struct {
		ID          string `json:"Id"`
		RepoDigests []string
	}
	if err := d.call("GET", "/images/"+ci.Config.Image+"/json", &img); err != nil {
		return ci.Config.Image, false
	}
	// local builds can have digests too, so the caller also asks the registry
	return ci.Config.Image, len(img.RepoDigests) > 0 && img.ID != imageID
}

// what ImageUpdate finds
const (
	BuiltHere       = ""          // nothing to compare with
	UpToDate        = "current"   // same as the registry
	UpdateAvailable = "available" // the registry has a newer one
)

// ImageUpdate asks the registry whether image has a newer version,
// without downloading it
func (d *Client) ImageUpdate(image string) (string, error) {
	if strings.HasPrefix(image, "sha256:") {
		return BuiltHere, nil // its tag moved on, nothing to compare
	}
	var local struct{ RepoDigests []string }
	if err := d.call("GET", "/images/"+image+"/json", &local); err != nil {
		return BuiltHere, err
	}
	if len(local.RepoDigests) == 0 {
		return BuiltHere, nil // built here
	}
	// asks the registry for the tag's current digest, without pulling
	var remote struct{ Descriptor struct{ Digest string } }
	if err := d.call("GET", "/distribution/"+image+"/json", &remote); err != nil {
		if strings.Contains(err.Error(), " 40") {
			return BuiltHere, nil // no such image in any registry we can read: built here
		}
		return BuiltHere, err
	}
	for _, rd := range local.RepoDigests {
		if strings.HasSuffix(rd, "@"+remote.Descriptor.Digest) {
			return UpToDate, nil
		}
	}
	return UpdateAvailable, nil
}
