package store

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// A filter on levels: an event that left its severity is out of it, one that came in is in, once, and the same id in
// another week is another event.
func TestEventFilterMoved(t *testing.T) {
	e := newHEnv(t)
	first := hist0.UnixMilli()
	e.ingest(baseTopo(first), CaptureOK)
	later := hist0.Add(8 * 24 * time.Hour).UnixMilli()
	e.ingest(baseTopo(later), CaptureOK)
	for i, at := range []int64{first, later} {
		for j, sev := range []string{SevWarn, SevWarn, SevSevere} {
			if ok, err := e.h.RecordEvent(e.ctx, EvConnectorFailed, sev, fmt.Sprintf("main/%d-%d", i, j), at+int64(j)*1000, nil); err != nil || !ok {
				t.Fatalf("record: %v %v", ok, err)
			}
		}
	}
	from, to := first, later+60_000
	f := EventFilter{Types: []string{EvConnectorFailed}}
	all, _, err := e.h.SearchEvents(e.ctx, from, to, f, 100, nil)
	if err != nil || len(all) != 6 {
		t.Fatalf("all: %d %v", len(all), err)
	}
	ref := func(subject string) EventRef {
		i := slices.IndexFunc(all, func(ev Event) bool { return ev.Subject == subject })
		return EventRef{all[i].Week, all[i].ID}
	}
	if a, b := ref("main/0-0"), ref("main/1-0"); a.ID != b.ID || a.Week == b.Week {
		t.Logf("ids of the two weeks differ: %v %v", a, b)
	}
	// main/0-0 is raised from warn to severe.
	moved := &MovedEvents{In: []EventRef{ref("main/0-0")}, Out: []EventRef{ref("main/0-0")}}
	for _, c := range []struct {
		name string
		sevs []string
		m    *MovedEvents
		want []string
	}{
		{"severe", []string{SevSevere}, &MovedEvents{In: moved.In}, []string{"main/0-0", "main/0-2", "main/1-2"}},
		{"warn", []string{SevWarn}, &MovedEvents{Out: moved.Out}, []string{"main/0-1", "main/1-0", "main/1-1"}},
		{"both", []string{SevWarn, SevSevere}, moved, []string{"main/0-0", "main/0-1", "main/0-2", "main/1-0", "main/1-1", "main/1-2"}},
		{"the incoming only", nil, &MovedEvents{In: moved.In}, []string{"main/0-0"}},
	} {
		g := f
		g.Severities, g.Moved = c.sevs, c.m
		list, _, err := e.h.SearchEvents(e.ctx, from, to, g, 100, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, ev := range list {
			got = append(got, ev.Subject)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: list %v, want %v", c.name, got, c.want)
		}
		groups, _, err := e.h.EventGroups(e.ctx, from, to, g, 100)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, gr := range groups {
			n += gr.Count
		}
		cells, err := e.h.EventCells(e.ctx, from, to, g, 60_000, 0)
		if err != nil {
			t.Fatal(err)
		}
		m := 0
		for _, types := range cells {
			for _, bySev := range types {
				for _, v := range bySev {
					m += v
				}
			}
		}
		if n != len(c.want) || m != len(c.want) {
			t.Errorf("%s: groups %d, cells %d, want %d", c.name, n, m, len(c.want))
		}
	}
}
