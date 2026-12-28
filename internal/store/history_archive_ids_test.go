package store

import (
	"testing"
	"time"
)

// Two weeks of the archive hold the same id: a level given to one event is not given to the other.
func TestEventFilterMovedTellsArchivedWeeksApart(t *testing.T) {
	e := newHEnv(t)
	first := hist0.UnixMilli()
	later := hist0.Add(8 * 24 * time.Hour).UnixMilli()
	for i, at := range []int64{first, later} {
		e.ingest(baseTopo(at), CaptureOK)
		if ok, err := e.h.RecordEvent(e.ctx, EvConnectorFailed, SevWarn, []string{"main/a", "main/b"}[i], at, nil); err != nil || !ok {
			t.Fatalf("record: %v %v", ok, err)
		}
	}
	e.ingest(baseTopo(hist0.Add(36*24*time.Hour).UnixMilli()), CaptureOK)
	if err := e.h.Retention(e.ctx, hist0.Add(40*24*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	f := EventFilter{Types: []string{EvConnectorFailed}}
	all, _, err := e.h.SearchEvents(e.ctx, first, later, f, 10, nil)
	if err != nil || len(all) != 2 || all[0].Week != ArchiveWeek || all[1].Week != ArchiveWeek || all[0].ID != all[1].ID {
		t.Fatalf("two archived events of one id: %+v %v", all, err)
	}
	f.Severities, f.Moved = []string{SevSevere}, &MovedEvents{In: []EventRef{all[1].Ref()}}
	list, _, err := e.h.SearchEvents(e.ctx, first, later, f, 10, nil)
	if err != nil || len(list) != 1 || list[0].Subject != "main/a" {
		t.Fatalf("only main/a: %+v %v", list, err)
	}
	groups, _, err := e.h.EventGroups(e.ctx, first, later, f, 10)
	if err != nil || len(groups) != 1 || groups[0].RefWeek() != all[1].Ref().Week {
		t.Fatalf("groups: %+v %v", groups, err)
	}
}
