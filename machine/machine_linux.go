package machine

import "syscall"

// diskSize is the total and used bytes of the disk a folder is on;
// blocks count in fragment size units, not the block size
func diskSize(dir string) (total, used uint64) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0, 0
	}
	return st.Blocks * uint64(st.Frsize), (st.Blocks - st.Bfree) * uint64(st.Frsize)
}
