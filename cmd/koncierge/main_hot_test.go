package main

import (
	"testing"

	"koncierge/internal/api"
)

func TestHotVersionsWordsTheSectionsPutInForceSinceTheStart(t *testing.T) {
	if got := hotVersions(nil); got != "" {
		t.Errorf("nothing was put in force: %q", got)
	}
	got := hotVersions(map[string]api.HotSection{"teams": {Version: 6, State: "applied"}, "alerts": {Version: 5, State: "partial"}})
	if want := "; hot sections put in force since the start: alerts version 5 (partial), teams version 6 (applied)"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
