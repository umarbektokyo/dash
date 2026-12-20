#!/usr/bin/env python3
"""One sample per running container, appended to data/YYYY-MM-DD.csv. Run by cron every minute."""
import csv, datetime, glob, os, subprocess, time

DATA = os.path.join(os.path.dirname(os.path.abspath(__file__)), "data")
KEEP_DAYS = 90

def read(path):
    with open(path) as f:
        return f.read()

now = datetime.datetime.now(datetime.timezone.utc)
ids = subprocess.check_output(["docker", "ps", "-q", "--no-trunc"], text=True).split()
out = subprocess.check_output(["docker", "inspect", "-f", "{{.Id}} {{.Name}} {{.State.Pid}}", *ids], text=True) if ids else ""
rows = []
for line in out.splitlines():
    cid, name, pid = line.split()
    base = f"/sys/fs/cgroup/system.slice/docker-{cid}.scope"
    try:
        cpu = int(dict(l.split() for l in read(base + "/cpu.stat").splitlines())["usage_usec"])
        mem = int(read(base + "/memory.current"))
        stat = dict(l.split() for l in read(base + "/memory.stat").splitlines())
        rx = tx = 0
        for l in read(f"/proc/{pid}/net/dev").splitlines()[2:]:
            iface, v = l.split(":", 1)
            if iface.strip() != "lo":
                rx += int(v.split()[0]); tx += int(v.split()[8])
    except OSError:
        continue  # container stopped while being read
    rows.append([int(time.time()), name.lstrip("/"), cpu, mem - int(stat.get("inactive_file", 0)), rx, tx])

path = os.path.join(DATA, now.strftime("%Y-%m-%d") + ".csv")
new = not os.path.exists(path)
with open(path, "a", newline="") as f:
    w = csv.writer(f)
    if new:
        w.writerow(["time", "name", "cpu_usec_total", "mem_bytes", "rx_bytes_total", "tx_bytes_total"])
    w.writerows(rows)

cutoff = (now - datetime.timedelta(days=KEEP_DAYS)).strftime("%Y-%m-%d")
for old in glob.glob(os.path.join(DATA, "????-??-??.csv")):
    if os.path.basename(old)[:10] < cutoff:
        os.remove(old)
