package store

import "syscall"

// freeSpace returns the bytes a process without privileges can still write in the
// file system holding dir; false when it cannot be told.
func freeSpace(dir string) (uint64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return uint64(st.Bavail) * uint64(st.Bsize), true
}
