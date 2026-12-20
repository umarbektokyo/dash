// Package usage sums up what each container used over time, from the CSV
// files record.py writes once a minute.
package usage

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Ranges are the spans the page can ask for.
var Ranges = map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}

// points is how many steps a graph is cut into
const points = 120

// Sample is one point on a graph: average cpu (percent of one core) and memory in bytes.
type Sample struct {
	T   int64   `json:"t"`
	CPU float64 `json:"cpu"`
	Mem float64 `json:"mem"`
}

// Container is what one container used over the range.
type Container struct {
	Name    string   `json:"name"`
	CPU     float64  `json:"cpu"` // seconds of cpu time
	MemAvg  float64  `json:"memAvg"`
	MemMax  float64  `json:"memMax"`
	Rx      float64  `json:"rx"` // bytes
	Tx      float64  `json:"tx"`
	Samples []Sample `json:"samples"`
}

// Report is every container over one range.
type Report struct {
	From       int64       `json:"from"`
	To         int64       `json:"to"`
	First      int64       `json:"first"` // the oldest sample found, 0 for none
	Containers []Container `json:"containers"`
}

// Store reads the files in Dir. A report is kept for a minute, as long as a
// new sample takes, so visitors can't make it read the files over and over.
type Store struct {
	Dir string

	mu     sync.Mutex
	cached map[string]Report
}

// Report sums up the range ending at now; name is a key of Ranges.
func (s *Store) Report(name string, now time.Time) Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.cached[name]; ok && now.Unix()-r.To < 60 {
		return r
	}
	r := s.read(now.Add(-Ranges[name]).Unix(), now.Unix())
	if s.cached == nil {
		s.cached = map[string]Report{}
	}
	s.cached[name] = r
	return r
}

type bucket struct {
	cpu, secs, mem float64
	n              int
}

type total struct {
	t, cpu, rx, tx              int64 // the previous sample
	used, down, up, mem, memMax float64
	n                           int
	buckets                     [points]bucket
}

func (s *Store) read(from, to int64) Report {
	report := Report{From: from, To: to, Containers: []Container{}}
	if s.Dir == "" {
		return report
	}
	files, _ := filepath.Glob(filepath.Join(s.Dir, "????-??-??.csv"))
	slices.Sort(files)
	oldest := time.Unix(from, 0).UTC().Format("2006-01-02") + ".csv"
	totals := map[string]*total{}
	for _, path := range files {
		if filepath.Base(path) < oldest {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		r := csv.NewReader(f)
		r.ReuseRecord = true
		r.FieldsPerRecord = -1
		for {
			row, err := r.Read()
			if err != nil {
				break // the end, or a line still being written
			}
			t, name, v, ok := parse(row)
			if !ok || t < from || t > to {
				continue
			}
			if report.First == 0 || t < report.First {
				report.First = t
			}
			c := totals[name]
			if c == nil {
				c = &total{}
				totals[name] = c
			}
			b := &c.buckets[min(points-1, int((t-from)*points/(to-from)))]
			cpu, mem, rx, tx := v[0], float64(v[1]), v[2], v[3]
			if c.n > 0 && t > c.t {
				used := grown(c.cpu, cpu) / 1e6
				c.used += used
				c.down += grown(c.rx, rx)
				c.up += grown(c.tx, tx)
				b.cpu += used
				b.secs += float64(t - c.t)
			}
			c.t, c.cpu, c.rx, c.tx = t, cpu, rx, tx
			c.mem += mem
			c.memMax = max(c.memMax, mem)
			c.n++
			b.mem += mem
			b.n++
		}
		f.Close()
	}

	step := float64(to-from) / points
	for name, c := range totals {
		out := Container{Name: name, CPU: c.used, MemAvg: c.mem / float64(c.n), MemMax: c.memMax, Rx: c.down, Tx: c.up, Samples: []Sample{}}
		for i, b := range c.buckets {
			if b.secs == 0 {
				continue // no sample before it, so no cpu to tell
			}
			out.Samples = append(out.Samples, Sample{T: from + int64(float64(i+1)*step), CPU: 100 * b.cpu / b.secs, Mem: b.mem / float64(b.n)})
		}
		report.Containers = append(report.Containers, out)
	}
	slices.SortFunc(report.Containers, func(a, b Container) int {
		if a.CPU > b.CPU {
			return -1
		}
		if a.CPU < b.CPU {
			return 1
		}
		return 0
	})
	return report
}

// grown is how much a counter went up; it starts at 0 again when a container restarts
func grown(before, now int64) float64 {
	if now < before {
		return float64(now)
	}
	return float64(now - before)
}

// parse reads one row: time, name, cpu µs, memory, bytes received, bytes sent
func parse(row []string) (t int64, name string, v [4]int64, ok bool) {
	if len(row) != 6 {
		return
	}
	t, err := strconv.ParseInt(row[0], 10, 64)
	if err != nil {
		return // the header
	}
	for i := range v {
		if v[i], err = strconv.ParseInt(row[i+2], 10, 64); err != nil {
			return
		}
	}
	return t, row[1], v, true
}
