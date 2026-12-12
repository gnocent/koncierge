package config

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func parsedRetention(t *testing.T, yaml string) Retention {
	t.Helper()
	cfg, err := Parse([]byte("clusters:\n  - id: prod\n    sim: small\n" + yaml))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Clusters[0].Retention
}

// The journal is kept 180 days by default, never under the topology, and the longer value a cluster asks for stands.
func TestEventsRetention(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		name, yaml string
		want       time.Duration
	}{
		{"default", "", 180 * day},
		{"asked", "    retention: {events: 1000h}\n", 1000 * time.Hour},
		{"raised to the topology", "    retention: {events: 48h}\n", 15 * day},
		{"raised to a long topology", "    retention: {topology: 4400h, events: 1000h}\n", 4400 * time.Hour},
		{"topology longer than the default", "    retention: {topology: 4400h}\n", 4400 * time.Hour},
	} {
		if got := parsedRetention(t, c.yaml).Events; got != c.want {
			t.Errorf("%s: events %s, want %s", c.name, got, c.want)
		}
	}
	if _, err := Parse([]byte("clusters:\n  - id: prod\n    sim: small\n    retention: {events: -1h}\n")); err == nil || !strings.Contains(err.Error(), "retention.events") {
		t.Errorf("a negative events: %v", err)
	}
	// A retention built by hand (a test, a tool) has no Events: the default stands.
	if got := (Retention{Topology: 15 * day}).EventsKept(); got != 180*day {
		t.Errorf("a retention without events: %s", got)
	}
}

// A detail under the floor starts, with a warning that names it; at the floor and above, nothing is said.
func TestRetentionWarnings(t *testing.T) {
	r := parsedRetention(t, "    retention: {aggregates: 72h, topology: 100h}\n")
	w := RetentionWarnings(r)
	if len(w) != 2 || !strings.Contains(w[0], "retention.aggregates") || !strings.Contains(w[1], "retention.topology") {
		t.Errorf("warnings: %q", w)
	}
	if w := RetentionWarnings(parsedRetention(t, "")); len(w) != 0 {
		t.Errorf("the defaults warn: %q", w)
	}
	if w := RetentionWarnings(parsedRetention(t, "    retention: {aggregates: 360h, topology: 720h}\n")); len(w) != 0 {
		t.Errorf("the floor warns: %q", w)
	}
}

const floorHead = "clusters:\n  - id: prod\n    sim: small\n"

// A save that poses or lowers a detail under 15 days is refused, in the section of the clusters; a value already under it
// that is not lowered goes through; a cluster of the file is not the save's business.
func TestRetentionFloorAtSave(t *testing.T) {
	under := floorHead + "    retention: {topology: 100h}\n"
	for _, c := range []struct {
		name, settings, previous string
		refused                  bool
	}{
		{"a new cluster under the floor", under, "", true},
		{"lowered under the floor", floorHead + "    retention: {aggregates: 100h}\n", floorHead + "    retention: {aggregates: 720h}\n", true},
		{"lowered from the default", floorHead + "    retention: {topology: 100h}\n", floorHead, true},
		{"already under, unchanged", under, under, false},
		{"already under, raised but still under", floorHead + "    retention: {topology: 200h}\n", under, false},
		{"already under, lowered again", floorHead + "    retention: {topology: 50h}\n", under, true},
		{"at the floor", floorHead + "    retention: {topology: 360h, aggregates: 360h}\n", "", false},
		{"above", floorHead + "    retention: {topology: 720h}\n", floorHead, false},
		{"no retention", floorHead, "", false},
	} {
		err := checkRetentionFloor(c.settings, c.previous)
		var loc *Located
		if c.refused != (err != nil) || (err != nil && (!errors.As(err, &loc) || loc.Section != "clusters" || !strings.Contains(err.Error(), "retention."))) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// Validate says it with the rest: the file stays out of it.
	file := "clusters:\n  - id: other\n    sim: small\n    retention: {topology: 100h}\n"
	if err := Validate(file, "", ""); err != nil {
		t.Errorf("a cluster of the file under the floor refuses a save: %v", err)
	}
}

// A detail kept longer than 15 days, new or raised, is confirmed; the same value again, or less, is not.
func TestRetentionExtendedIsConfirmed(t *testing.T) {
	long := floorHead + "    retention: {topology: 720h}\n"
	kinds := func(prev, next string) []string {
		ws, err := Weakenings(prev, next)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, w := range ws {
			if w.Kind == WeakRetentionExtended {
				out = append(out, w.Detail)
			}
		}
		return out
	}
	if got := kinds(floorHead, long); len(got) != 1 || got[0] != "prod: retention.topology" {
		t.Errorf("raised: %v", got)
	}
	if got := kinds("", long); len(got) != 1 {
		t.Errorf("new cluster: %v", got)
	}
	if got := kinds(long, long); len(got) != 0 {
		t.Errorf("unchanged: %v", got)
	}
	if got := kinds(long, floorHead+"    retention: {topology: 500h}\n"); len(got) != 0 {
		t.Errorf("lowered: %v", got)
	}
	if got := kinds(floorHead, floorHead+"    retention: {topology: 360h, events: 9000h}\n"); len(got) != 0 {
		t.Errorf("the journal is not the detail: %v", got)
	}
}
