package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"umarbek.dev/dash/docker"
)

// Tunnel is the cloudflared container in front of everything.
type Tunnel struct {
	container string // its name; empty leaves the tunnel out
	metrics   string // like http://tunnel:2000, for its connections to cloudflare
	config    string // its config.yml, for links to each site
}

// TunnelStatus is what the page shows about the tunnel.
type TunnelStatus struct {
	Name        string `json:"name"`
	State       string `json:"state"` // running, exited, missing
	Health      string `json:"health"`
	Connections int    `json:"connections"` // -1 when unknown
}

var metricsClient = &http.Client{Timeout: 3 * time.Second}

func (t *Tunnel) status(containers []docker.Container) *TunnelStatus {
	if t.container == "" {
		return nil
	}
	st := &TunnelStatus{Name: t.container, State: "missing", Connections: -1}
	for _, c := range containers {
		if c.Name == t.container {
			st.State, st.Health = c.State, c.Health
		}
	}
	if t.metrics == "" || st.State != "running" {
		return st
	}
	resp, err := metricsClient.Get(strings.TrimRight(t.metrics, "/") + "/ready")
	if err != nil {
		return st
	}
	defer resp.Body.Close()
	var ready struct{ ReadyConnections int }
	if json.NewDecoder(resp.Body).Decode(&ready) == nil {
		st.Connections = ready.ReadyConnections
	}
	return st
}

// links reads which public address reaches which container from the
// tunnel's ingress rules:
//
//   - hostname: vault.umarbek.dev
//     service: http://vault:8080
func (t *Tunnel) links() map[string][]string {
	return readLinks(t.config)
}

func readLinks(path string) map[string][]string {
	links := map[string][]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return links
	}
	hostname := ""
	for line := range strings.SplitSeq(string(b), "\n") {
		key, value, ok := strings.Cut(strings.TrimLeft(strings.TrimSpace(line), "- "), ":")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch key {
		case "hostname":
			hostname = value
		case "service":
			if u, err := url.Parse(value); err == nil && hostname != "" && u.Hostname() != "" {
				links[u.Hostname()] = append(links[u.Hostname()], "https://"+hostname)
			}
			hostname = ""
		}
	}
	return links
}
