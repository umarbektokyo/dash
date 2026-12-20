# dash

A dashboard for the Docker containers on my Raspberry Pi, at [dash.umarbek.dev](https://dash.umarbek.dev).

Anyone can look. With a passkey I can start, stop, restart, rebuild and pull containers, read their logs and free disk space. Go standard library only; the page is plain HTML, CSS and JavaScript.

![Containers grouped by compose project, with the selected one's details](docs/containers.png)
![The same containers as a grid](docs/grid.png)
![The machine: CPU, memory, disk, temperature, the tunnel and a timeline](docs/system.png)

## Run

```yaml
services:
  dash:
    build: https://github.com/umarbektokyo/dash.git#main
    container_name: dash
    restart: unless-stopped
    command: ["-origin", "https://dash.example.com"]
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./data/dash:/data
      - /root/compose:/root/compose:ro # your compose folders, at the same path, so rebuilds work
```

Send `dash.example.com` to `http://dash:8080`. Passkeys need HTTPS, or `localhost`.

To try it here: `docker compose up -d --build`, then open [localhost:8080](http://localhost:8080).

## Log in

1. `docker logs dash | grep "setup code"`
2. Press **Log in**, enter the code, create a passkey.
3. On other devices: log in, then **Passkeys → Add**.

Lost every passkey? Delete `data/state.json` and restart for a new code.

## Settings

| Environment | |
| --- | --- |
| `DASH_NAME` | the machine's name in the top bar (default: its hostname) |
| `DASH_NTFY` | an [ntfy](https://ntfy.sh) topic url for crash and recovery alerts; keep it hard to guess |
| `DASH_NTFY_TOKEN` | token for a protected topic |
| `DASH_TUNNEL` | the cloudflared container, for its status (default: `tunnel`) |
| `DASH_TUNNEL_METRICS` | its metrics, like `http://tunnel:2000`, for the connection count |
| `DASH_TUNNEL_CONFIG` | its `config.yml`, to link each container to its site |
| `DASH_USAGE` | the usage recorder's `data` folder, for the Usage tab |

A container label `dash.url=https://…` sets its link by hand. `dash -h` lists the flags.

## Usage history

The **Usage** tab shows CPU, memory and traffic over the last hour, day, week or month. The samples come from `record.py`, which runs on the host once a minute and keeps 90 days (Linux with cgroup v2, Python 3):

```bash
mkdir -p /root/compose/stats/data && cp record.py /root/compose/stats/
echo "* * * * * root python3 /root/compose/stats/record.py" > /etc/cron.d/container-stats
```

Then set `DASH_USAGE=/root/compose/stats/data`. The folder has to be mounted in dash, which the compose folders above already are.

## Code

```
main.go     settings
server/     the web server: what it knows, what visitors can see and do
auth/       passkeys and sessions
docker/     the Docker API, rebuilds and pulls
machine/    cpu, memory, disk and temperature
timeline/   what happened to each container
usage/      what each container used over days
record.py   takes the usage samples, on the host
static/     the page
```

`go test ./...` runs the tests.

The Docker socket is root on the machine, so: the public sees only what `docker ps` shows, every change needs a passkey and a request from dash's own page, and there's no `exec` and no free-form commands.
