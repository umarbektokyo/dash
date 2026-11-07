// Package machine reads what the machine is doing from /proc and /sys.
package machine

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

// Machine is what the machine is doing, read from /proc: inside a
// container /proc still shows the host's cpu, memory, load and uptime.
type Machine struct {
	Uptime    int64      `json:"uptime"` // seconds since boot
	Load      [3]float64 `json:"load"`
	CPU       float64    `json:"cpu"`   // percent of all cores
	Cores     []float64  `json:"cores"` // percent per core
	MemTotal  uint64     `json:"memTotal"`
	MemUsed   uint64     `json:"memUsed"`
	SwapTotal uint64     `json:"swapTotal"`
	SwapUsed  uint64     `json:"swapUsed"`
	DiskTotal uint64     `json:"diskTotal"`
	DiskUsed  uint64     `json:"diskUsed"`
	Temp      float64    `json:"temp"` // °C, 0 when the machine doesn't say
}

// Sample is one point on a graph.
type Sample struct {
	T   int64   `json:"t"`
	CPU float64 `json:"cpu"`
	Mem float64 `json:"mem"` // bytes
}

// cpu time counters; usage is the difference between two reads
type ticks struct{ busy, total uint64 }

// Probe reads the machine; cpu usage needs the previous read to compare with
type Probe struct {
	Disk string // a folder on the disk to measure
	last []ticks
}

// Read takes a reading; cpu usage compares it with the one before.
func (p *Probe) Read() Machine {
	var m Machine
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		f, _ := strconv.ParseFloat(strings.Fields(string(b))[0], 64)
		m.Uptime = int64(f)
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		for i, s := range strings.Fields(string(b))[:3] {
			m.Load[i], _ = strconv.ParseFloat(s, 64)
		}
	}

	// cpu lines: "cpu" for all cores, then "cpu0", "cpu1", ...
	now := cpuTicks()
	if len(now) == len(p.last) && len(now) > 0 {
		usage := make([]float64, len(now))
		for i := range now {
			if dt := now[i].total - p.last[i].total; dt > 0 {
				usage[i] = float64(now[i].busy-p.last[i].busy) / float64(dt) * 100
			}
		}
		m.CPU, m.Cores = usage[0], usage[1:]
	}
	p.last = now

	mem := meminfo()
	m.MemTotal, m.MemUsed = mem["MemTotal"], mem["MemTotal"]-mem["MemAvailable"]
	m.SwapTotal, m.SwapUsed = mem["SwapTotal"], mem["SwapTotal"]-mem["SwapFree"]

	m.DiskTotal, m.DiskUsed = diskSize(p.Disk)

	// the raspberry pi reports its soc temperature here, in millidegrees
	if b, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		t, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		m.Temp = float64(t) / 1000
	}
	return m
}

func cpuTicks() []ticks {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []ticks
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 6 || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}
		var t ticks
		for i, s := range fields[1:] {
			n, _ := strconv.ParseUint(s, 10, 64)
			if i >= 8 {
				break // guest time is already counted in user
			}
			t.total += n
			if i != 3 && i != 4 { // idle and iowait
				t.busy += n
			}
		}
		out = append(out, t)
	}
	return out
}

func meminfo() map[string]uint64 {
	out := map[string]uint64{}
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return out
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
		out[k] = n << 10
	}
	return out
}

// History keeps the latest samples for a graph.
type History struct {
	Samples []Sample
	Max     int
}

// Add keeps s, dropping the oldest sample past Max.
func (h *History) Add(s Sample) {
	h.Samples = append(h.Samples, s)
	if len(h.Samples) > h.Max {
		h.Samples = h.Samples[len(h.Samples)-h.Max:]
	}
}

// NewSample is a sample taken now.
func NewSample(cpu float64, mem uint64) Sample {
	return Sample{time.Now().Unix(), cpu, float64(mem)}
}
