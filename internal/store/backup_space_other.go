//go:build !linux

package store

// freeSpace is only measured on Linux: elsewhere the space is unknown, Backup does
// not check it and a disk that fills up fails the copy, which leaves nothing behind.
func freeSpace(string) (uint64, bool) { return 0, false }
