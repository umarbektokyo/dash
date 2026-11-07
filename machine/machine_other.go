//go:build !linux

package machine

// the dashboard runs on linux; elsewhere (tests on a mac) there's no disk reading
func diskSize(string) (total, used uint64) { return 0, 0 }
