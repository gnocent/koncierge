//go:build linux

package selfwatch

import "syscall"

// volumeOf gives the size and the free room (for a process without privileges) of the file system that holds dir.
func volumeOf(dir string) (total, free uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, 0, false
	}
	return uint64(st.Blocks) * uint64(st.Bsize), uint64(st.Bavail) * uint64(st.Bsize), true
}
