//go:build !linux

package selfwatch

// volumeOf is only measured on Linux: elsewhere the volume is unknown, and said so.
func volumeOf(string) (total, free uint64, ok bool) { return 0, 0, false }
