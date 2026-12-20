// dash is a dashboard for the containers on one machine.
//
// Everyone can see what's running. With the password you can start, stop,
// restart, rebuild and pull containers, mark them for auto-update, read their
// logs and free disk space.
package main

import (
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"

	"umarbek.dev/dash/server"
)

//go:embed static
var static embed.FS

func main() {
	addr := flag.String("addr", ":8080", "address to listen on")
	check := flag.Bool("check", false, "exit 0 if the running dash answers, for docker healthchecks")
	var o server.Options
	flag.StringVar(&o.Origin, "origin", "https://dash.umarbek.dev", "the address people open")
	flag.StringVar(&o.Docker, "docker", "/var/run/docker.sock", "docker socket")
	flag.StringVar(&o.Data, "data", "data", "folder for the session secret, the timeline and auto-update marks")
	flag.StringVar(&o.Usage, "usage", os.Getenv("DASH_USAGE"), "folder with the usage recorder's csv files; empty for no history")
	o.Password = os.Getenv("DASH_PASSWORD") // not a flag: those show in process lists
	flag.StringVar(&o.Name, "name", os.Getenv("DASH_NAME"), "what to call this machine (default: its hostname)")
	flag.StringVar(&o.Ntfy, "ntfy", os.Getenv("DASH_NTFY"), "ntfy topic url for alerts, like https://ntfy.sh/some-secret-topic")
	flag.StringVar(&o.NtfyToken, "ntfy-token", os.Getenv("DASH_NTFY_TOKEN"), "token for a protected ntfy topic")
	flag.StringVar(&o.Tunnel, "tunnel", envOr("DASH_TUNNEL", "tunnel"), "the cloudflared container; empty to leave it out")
	flag.StringVar(&o.TunnelMetrics, "tunnel-metrics", os.Getenv("DASH_TUNNEL_METRICS"), "cloudflared's metrics, like http://tunnel:2000")
	flag.StringVar(&o.TunnelConfig, "tunnel-config", os.Getenv("DASH_TUNNEL_CONFIG"), "cloudflared's config.yml, for links to each site")
	flag.Parse()

	if *check {
		resp, err := http.Get("http://127.0.0.1" + *addr + "/api/state")
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		os.Exit(0)
	}

	o.Page, _ = fs.Sub(static, "static")
	s, err := server.New(o)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dash:", err)
		os.Exit(1)
	}
	go s.Run()

	fmt.Println("dash on", *addr, "for", o.Origin)
	if err := http.ListenAndServe(*addr, s.Handler()); err != nil {
		fmt.Fprintln(os.Stderr, "dash:", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}
