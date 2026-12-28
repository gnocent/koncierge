package store

import (
	"fmt"
	"testing"
	"time"
)

// EventCells counts what SearchEvents lists, by column, type and severity, in the archive as in the weeks.
func TestEventCells(t *testing.T) {
	e := newHEnv(t)
	_, due := e.oldWeek()
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	later := hist0.Add(36 * 24 * time.Hour).UnixMilli()
	sevs := []string{SevInfo, SevWarn, SevSevere}
	for i := range 3000 {
		// Two severities of one type, and a second type.
		typ, sev := EvConnectorFailed, sevs[1+i%2]
		if i%5 == 0 {
			typ, sev = EvConnectorRecovered, sevs[0]
		}
		if ok, err := e.h.RecordEvent(e.ctx, typ, sev, fmt.Sprintf("main/c%d", i), later+int64(i)*100, nil); err != nil || !ok {
			t.Fatalf("record: %v %v", ok, err)
		}
	}
	from, to := hist0.UnixMilli()-1000, later+int64(time.Hour/time.Millisecond)
	const width, offset = int64(60_000), int64(3_600_000)
	for name, f := range map[string]EventFilter{"all": {}, "severe": {Severities: []string{SevSevere}}} {
		list, _, err := e.h.SearchEvents(e.ctx, from, to, f, 10_000, nil)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{}
		archived := 0
		for _, ev := range list {
			want[fmt.Sprintf("%d %s %s", (ev.TsHi+offset)/width*width-offset, ev.Type, ev.Severity)]++
			if ev.Week == ArchiveWeek {
				archived++
			}
		}
		if name == "all" && (archived == 0 || len(list)-archived < 3000) {
			t.Fatalf("the list must span the archive and the week: %d of %d archived", archived, len(list))
		}
		cells, err := e.h.EventCells(e.ctx, from, to, f, width, offset)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for start, types := range cells {
			for typ, bySev := range types {
				for sev, n := range bySev {
					got[fmt.Sprintf("%d %s %s", start, typ, sev)] = n
				}
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: cells %v, list %v", name, got, want)
		}
	}
}
