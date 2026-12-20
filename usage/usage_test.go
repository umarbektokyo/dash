package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReport(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 2, 0, 1, 0, 0, time.UTC)
	u := now.Unix()
	write := func(day string, rows string) {
		if err := os.WriteFile(filepath.Join(dir, day+".csv"), []byte("time,name,cpu_usec_total,mem_bytes,rx_bytes_total,tx_bytes_total\n"+rows), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	row := func(at, cpu, mem, rx int64) string {
		return fmt.Sprintf("%d,web,%d,%d,%d,0\n", at, cpu, mem, rx)
	}
	write("2026-01-01", row(u-120, 10e6, 100, 1000))
	// the container restarts before the last sample, and a line is half written
	write("2026-01-02", row(u-60, 40e6, 300, 1500)+row(u, 6e6, 200, 200)+"17")

	s := &Store{Dir: dir}
	r := s.Report("1h", now)
	if len(r.Containers) != 1 || r.First != u-120 {
		t.Fatalf("%+v", r)
	}
	c := r.Containers[0]
	if c.CPU != 36 || c.Rx != 700 || c.MemAvg != 200 || c.MemMax != 300 {
		t.Fatalf("%+v", c)
	}
}

func TestNoFiles(t *testing.T) {
	if r := (&Store{}).Report("24h", time.Now()); r.Containers == nil || len(r.Containers) != 0 {
		t.Fatalf("want an empty list, not %#v", r.Containers)
	}
}
