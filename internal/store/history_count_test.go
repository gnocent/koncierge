package store

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// CountEvents counts what SearchEvents lists, by type, under the same filter.
func TestCountEventsEqualTheList(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	second := next(first, 30*time.Second)
	e.ingest(second, CaptureOK)
	for _, ev := range []struct{ typ, subject string }{
		{EvConnectorFailed, "main/a"}, {EvConnectorFailed, "main/b"}, {EvConnectorRecovered, "main/a"},
	} {
		if ok, err := e.h.RecordEvent(e.ctx, ev.typ, SevWarn, ev.subject, first.At, nil); err != nil || !ok {
			t.Fatalf("record: %v %v", ok, err)
		}
	}
	to := second.At + 60_000
	for name, f := range map[string]EventFilter{
		"all": {}, "type": {Types: []string{EvConnectorFailed}}, "subject": {Search: "main/a"}, "none": {Types: []string{"nothing"}},
	} {
		list, _, err := e.h.SearchEvents(e.ctx, 0, to, f, 1000, nil)
		if err != nil {
			t.Fatal(err)
		}
		total, by, err := e.h.CountEvents(e.ctx, 0, to, f)
		if err != nil {
			t.Fatal(err)
		}
		sum := 0
		for _, n := range by {
			sum += n
		}
		if total != len(list) || sum != total {
			t.Errorf("%s: count %d (by type %d), list %d", name, total, sum, len(list))
		}
	}
	if total, by, _ := e.h.CountEvents(e.ctx, 0, to, EventFilter{Types: []string{EvConnectorFailed}}); total != 2 || by[EvConnectorFailed] != 2 {
		t.Errorf("failed: %d %v", total, by)
	}
}

// Review 9: Without leaves out an object, and the partitions of a topic with it.
func TestCountEventsWithoutAnObjectAndItsPartitions(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	for _, ev := range []struct{ typ, subject string }{
		{EvReplicasChanged, "orders/0"}, {EvReplicasChanged, "orders/1"}, {EvReplicasChanged, "orders2/0"}, {EvTopicCreated, "orders"}, {EvTopicCreated, "other"},
	} {
		if ok, err := e.h.RecordEvent(e.ctx, ev.typ, SevWarn, ev.subject, first.At, nil); err != nil || !ok {
			t.Fatalf("record: %v %v", ok, err)
		}
	}
	total, by, err := e.h.CountEvents(e.ctx, 0, first.At+60_000, EventFilter{Types: []string{EvReplicasChanged, EvTopicCreated}, Without: []string{"orders"}})
	if err != nil || total != 2 || by[EvReplicasChanged] != 1 || by[EvTopicCreated] != 1 {
		t.Errorf("total %d by %v: %v", total, by, err)
	}
}

// Review 10 (D4a): "elsewhere" counts facts: 500 replicas_changed of a topic at one date are 1, at two dates 2; another type and
// another topic are other facts. The plan is read by an index, in the weeks and in the archive.
func TestCountEventFactsCountsFactsNotLines(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	later := first.At + 3_600_000
	record := func(n int, typ, prefix string) {
		for i := 0; i < n; i++ {
			if ok, err := e.h.RecordEvent(e.ctx, typ, SevWarn, fmt.Sprintf("%s%d", prefix, i), 0, nil); err != nil || !ok {
				t.Fatalf("record: %v %v", ok, err)
			}
		}
	}
	record(500, EvReplicasChanged, "big/") // the partitions of one topic, dated at the first capture
	for _, ev := range []struct{ typ, subject string }{{EvTopicCreated, "t1"}, {EvTopicCreated, "t2"}, {EvTopicCreated, "t1"}} {
		if _, err := e.h.RecordEvent(e.ctx, ev.typ, SevWarn, ev.subject, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	e.ingest(baseTopo(later), CaptureOK)
	record(250, EvReplicasChanged, "big/")
	f := EventFilter{Types: []string{EvReplicasChanged, EvTopicCreated}}
	total, by, err := e.h.CountEventFacts(e.ctx, 0, later+60_000, f)
	if err != nil || by[EvReplicasChanged] != 2 || by[EvTopicCreated] != 2 || total != 4 {
		t.Errorf("total %d by %v: %v", total, by, err)
	}
	if total, by, _ = e.h.CountEventFacts(e.ctx, 0, later+60_000, EventFilter{Types: f.Types, Without: []string{"big"}}); total != 2 || by[EvReplicasChanged] != 0 {
		t.Errorf("without big: %d %v", total, by)
	}
}

func TestCountEventFactsIsReadByAnIndex(t *testing.T) {
	e := newHEnv(t)
	wk, due := e.oldWeek()
	if err := e.h.archiveWeek(e.ctx, wk); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	from, to := hist0.UnixMilli()-1000, hist0.Add(40*24*time.Hour).UnixMilli()
	cond, condArgs := EventFilter{Types: []string{EvReplicasChanged, EvTopicCreated}, Without: []string{"a", "b"}}.where()
	srcs, err := e.h.eventSources(e.ctx, from, to)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range srcs {
		q := `SELECT type, count(*) FROM (SELECT DISTINCT type, subject AS base, ts_hi / 1000 AS second FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + `) GROUP BY type`
		args := append(append([]any{from, to}, src.args...), condArgs...)
		plan := subjectPlan(t, e.ctx, src.db, q, args)
		if !strings.Contains(plan, "INDEX") || strings.Contains(plan, "SCAN "+src.table) {
			t.Errorf("%s is scanned:\n%s", src.table, plan)
		}
	}
}
