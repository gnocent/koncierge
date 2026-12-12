// Package buildinfo exposes the version stamped into the binary at build time.
package buildinfo

import (
	"fmt"
	"runtime"
)

// Version is set with -ldflags "-X koncierge/internal/buildinfo.Version=..."
// (see the Makefile). Development builds keep the default.
var Version = "dev"

// String returns a one-line human-readable description of the build.
func String(program string) string {
	return fmt.Sprintf("%s %s (%s %s/%s)", program, Version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}
