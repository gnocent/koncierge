package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestBuiltMsReadsTheTimeOfTheCommit(t *testing.T) {
	info := &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.time", Value: "2026-12-27T10:00:00Z"}}}
	if got := builtMsOf(info); got != 1798365600000 {
		t.Errorf("got %d", got)
	}
	for name, in := range map[string]*debug.BuildInfo{
		"no time":    {},
		"not a date": {Settings: []debug.BuildSetting{{Key: "vcs.time", Value: "yesterday"}}},
	} {
		if got := builtMsOf(in); got != 0 {
			t.Errorf("%s: %d, want 0", name, got)
		}
	}
}
