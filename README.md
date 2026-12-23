# dash

A dashboard for the Docker containers on my Raspberry Pi, at [dash.umarbek.dev](https://dash.umarbek.dev).

Anyone can look. With the password I can start, stop, restart, rebuild and pull containers, mark them for auto-update, read their logs and free disk space. Go standard library only; the page is plain HTML, CSS and JavaScript.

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

Send `dash.example.com` to `http://dash:8080`, over HTTPS so the password isn't sent in the clear.

To try it here: `docker compose up -d --build`, then open [localhost:8080](http://localhost:8080).

## Log in

Set `DASH_PASSWORD` to a long password and press **Log in**. Without one, dash is read only. A login lasts until 90 days pass without a visit; changing the password ends them all, as does **System → Log out everywhere**. Ten wrong passwords from one address lock it out for 15 minutes.

## Auto-update

Tick **Auto-update** on a container. Every 5 minutes dash then:

- rebuilds it when the branch in its `build:` git url has a new commit (`https`, or `ssh` with the key named in `build.ssh`; mount that key and `known_hosts` into dash, read-only),
- or, for a ready image, pulls it when the registry has a newer one.

Ticking it rebuilds a git-built container once, to bring it up to date. Stopped containers are left alone, and dash can't update itself. A failed build keeps the old container running and waits for the next commit. Whatever is pushed to a watched branch goes live without review.

## Settings

| Environment | |
| --- | --- |
| `DASH_PASSWORD` | the password for logging in |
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
auth/       the password and sessions
gitref/     which commit a branch is on
docker/     the Docker API, rebuilds and pulls
machine/    cpu, memory, disk and temperature
timeline/   what happened to each container
usage/      what each container used over days
record.py   takes the usage samples, on the host
static/     the page
```

`go test ./...` runs the tests.

The Docker socket is root on the machine, so: the public sees only what `docker ps` shows, every change needs the password and a request from dash's own page, and there's no `exec` and no free-form commands.
