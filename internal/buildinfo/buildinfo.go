// Package buildinfo exposes the version stamped into the binary at build time.
package buildinfo

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"time"
)

// Version is set with -ldflags "-X koncierge/internal/buildinfo.Version=..."
// (see the Makefile). Development builds keep the default.
var Version = "dev"

// String returns a one-line human-readable description of the build.
func String(program string) string {
	return fmt.Sprintf("%s %s (%s %s/%s)", program, Version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

// BuiltMs is the date of the version, in milliseconds since the epoch: the time of its commit, read in the build information of the
// binary. 0 when it is not there (a build outside a git tree, or without VCS stamping).
func BuiltMs() int64 {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return 0
	}
	return builtMsOf(info)
}

func builtMsOf(info *debug.BuildInfo) int64 {
	for _, s := range info.Settings {
		if s.Key != "vcs.time" {
			continue
		}
		if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}
