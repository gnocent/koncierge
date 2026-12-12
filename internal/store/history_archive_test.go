package store

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

// archived counts the rows of the archive, by type when one is given.
func (e *henv) archived(typ string) int {
	e.t.Helper()
	q, args := `SELECT count(*) FROM event_archive`, []any{}
	if typ != "" {
		q, args = q+` WHERE type = ?`, []any{typ}
	}
	var n int
	if err := e.h.marks.QueryRowContext(e.ctx, q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// twoWeeks writes a first week with a topic created and a leader changed, then a capture five weeks later, so that the
// first week is old enough to go. It gives the first week and the date from which it goes (its end and the retention of
// the topology).
func (e *henv) oldWeek() (Week, int64) {
	e.t.Helper()
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	cur = next(cur, 2*time.Minute)
	cur.Topic("orders").Partitions[0].Leader = 5
	addTopic(cur, "fresh", "id-fresh", 2, nil)
	cur.Sort()
	_, evs := e.ingest(cur, CaptureOK)
	wantEvents(e.t, evs, EvTopicCreated, EvLeaderChanged)
	e.ingest(next(cur, 35*24*time.Hour), CaptureOK)
	wk := WeekOf(hist0.UnixMilli())
	return wk, wk.ToMs + e.h.ret.Topology.Milliseconds()
}

// The events of a week that goes are copied before it, but those told per partition: a copy played twice writes each
// event once, the week is gone, and the archive stays.
func TestArchiveCopyIsPlayedTwiceWithoutDuplicates(t *testing.T) {
	e := newHEnv(t)
	wk, due := e.oldWeek()
	before := e.count(hist0.UnixMilli(), `SELECT count(*) FROM event WHERE type NOT IN ('leader_changed')`)
	if before == 0 {
		t.Fatal("no event to archive")
	}
	for range 2 {
		if err := e.h.archiveWeek(e.ctx, wk); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.archived(""); n != before {
		t.Errorf("%d events archived, %d to archive", n, before)
	}
	if e.archived(EvLeaderChanged) != 0 || e.archived(EvTopicCreated) != 1 {
		t.Errorf("the types: leader %d, topic created %d", e.archived(EvLeaderChanged), e.archived(EvTopicCreated))
	}
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.h.Dir(), wk.Key+".db")); !os.IsNotExist(err) {
		t.Fatalf("the week is still there: %v", err)
	}
	if n := e.archived(""); n != before {
		t.Errorf("after the deletion %d events archived, %d expected", n, before)
	}
}

// A stop between the copy and the deletion: the next run copies again (nothing twice) and deletes; until then the
// journal shows each event once.
func TestArchiveStopBetweenTheCopyAndTheDeletion(t *testing.T) {
	e := newHEnv(t)
	wk, due := e.oldWeek()
	if err := e.h.archiveWeek(e.ctx, wk); err != nil {
		t.Fatal(err)
	}
	e.reopen() // the stop: the week is still a file, and its events are in both places
	all := func() int {
		evs, _, err := e.h.Events(e.ctx, 0, due, []string{EvTopicCreated}, 100, nil)
		if err != nil {
			t.Fatal(err)
		}
		return len(evs)
	}
	if n := all(); n != 1 {
		t.Errorf("the topic created is read %d times before the deletion", n)
	}
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	if e.archived(EvTopicCreated) != 1 {
		t.Errorf("archived twice: %d", e.archived(EvTopicCreated))
	}
	if n := all(); n != 1 {
		t.Errorf("the topic created is read %d times after", n)
	}
}

// The archive goes at retention.events, not before; the journal kept as long as the weeks is not archived at all.
func TestArchivePurge(t *testing.T) {
	e := newHEnv(t)
	wk, due := e.oldWeek()
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	if e.archived("") == 0 {
		t.Fatal("nothing archived")
	}
	ev := hist0.UnixMilli() + 2*60_000
	if err := e.h.Retention(e.ctx, ev+e.h.ret.EventsKept().Milliseconds()-1); err != nil {
		t.Fatal(err)
	}
	if e.archived(EvTopicCreated) != 1 {
		t.Error("purged a day early")
	}
	if err := e.h.Retention(e.ctx, ev+e.h.ret.EventsKept().Milliseconds()+1); err != nil {
		t.Fatal(err)
	}
	if n := e.archived(""); n != 0 {
		t.Errorf("%d events left past retention.events", n)
	}
	_ = wk

	// A journal kept as long as the weeks has no archive.
	e2 := newHEnv(t)
	e2.h.ret.Events = e2.h.ret.Topology
	_, due2 := e2.oldWeek()
	if err := e2.h.Retention(e2.ctx, due2); err != nil {
		t.Fatal(err)
	}
	if n := e2.archived(""); n != 0 {
		t.Errorf("%d events archived with events = topology", n)
	}
}

// TestArchiveCost measures the copy of a week that goes and the purge of the archive (the plan of the lot I2, step 12a):
// a week of more than 15 days with 600,000 events, 500,000 of them per partition, written straight into the file of
// the week. It reports the duration of the copy, what marks.db grows by (with its WAL), and the duration of the purge at
// 180 days. Played on its own, on a machine that does nothing else: KONCIERGE_LOAD=1 go test -run TestArchiveCost -v ./internal/store/
func TestArchiveCost(t *testing.T) {
	if os.Getenv("KONCIERGE_LOAD") != "1" {
		t.Skip("a measure: KONCIERGE_LOAD=1")
	}
	const total, perPartition = 600_000, 500_000
	e := newHEnv(t)
	wk, due := e.oldWeek()
	d, err := e.h.week(e.ctx, wk, false)
	if err != nil || d == nil {
		t.Fatalf("the week: %v", err)
	}
	// The events of the week: the others types in turn, the per partition ones for the rest.
	others := []string{EvTopicConfigChanged, EvGroupStateChanged, EvGroupMembersChanged, EvGroupRebalanced, EvBrokerConfigChanged}
	per := []string{EvLeaderChanged, EvISRShrunk, EvISRExpanded, EvPartitionOffline, EvPartitionOnline}
	tx, err := d.w.BeginTx(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	ins, err := tx.PrepareContext(e.ctx, `INSERT INTO event(ts_lo, ts_hi, type, severity, subject, details_json) VALUES (?, ?, ?, 'info', ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	start := wk.FromMs + 3600_000
	for i := range total {
		ts := start + int64(i)*(wk.ToMs-wk.FromMs-7200_000)/total
		if i < total-perPartition {
			_, err = ins.ExecContext(e.ctx, ts-15_000, ts, others[i%len(others)], "group-"+strconv.Itoa(i%2000), `{"from":"Stable","to":"PreparingRebalance","generation":12}`)
		} else {
			_, err = ins.ExecContext(e.ctx, ts-15_000, ts, per[i%len(per)], "orders-"+strconv.Itoa(i%18000)+"/"+strconv.Itoa(i%4), `{"removed":[3],"isr":[1,2],"returned_after_ms":480}`)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	marksSize := func() int64 {
		var n int64
		for _, f := range []string{"marks.db", "marks.db-wal"} {
			if st, err := os.Stat(filepath.Join(e.h.Dir(), f)); err == nil {
				n += st.Size()
			}
		}
		return n
	}
	before := marksSize()
	t0 := time.Now()
	if err := e.h.archiveWeek(e.ctx, wk); err != nil {
		t.Fatal(err)
	}
	copying := time.Since(t0)
	grown := marksSize() - before
	t.Logf("copy: %s for %d events archived of %d written; marks.db grew by %.1f MiB (%.0f bytes an event)", copying, e.archived(""), total, float64(grown)/(1<<20), float64(grown)/float64(e.archived("")))
	t0 = time.Now()
	if err := e.h.Retention(e.ctx, due); err != nil { // the week goes: its copy is played again, ignored row by row
		t.Fatal(err)
	}
	t.Logf("the week deleted after a copy already made: %s", time.Since(t0))
	t0 = time.Now()
	if err := e.h.Retention(e.ctx, due+e.h.ret.EventsKept().Milliseconds()); err != nil {
		t.Fatal(err)
	}
	t.Logf("purge at %s: %s, %d events left", e.h.ret.EventsKept(), time.Since(t0), e.archived(""))
}

// The journal reads the archive past its oldest week: a topic created 35 days ago is read, the leader changed of the same
// minute is not, in the list and in the groups of the chronology; a window that does not reach the archive does not read it.
func TestTheJournalReadsTheArchive(t *testing.T) {
	e := newHEnv(t)
	_, due := e.oldWeek()
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	if len(e.h.Weeks()) != 1 {
		t.Fatalf("weeks: %+v", e.h.Weeks())
	}
	from, to := hist0.UnixMilli()-1000, hist0.UnixMilli()+10*60_000
	evs, next, err := e.h.Events(e.ctx, from, to, nil, 100, nil)
	if err != nil || next != nil {
		t.Fatalf("events: %v %v", err, next)
	}
	var types []string
	for _, ev := range evs {
		types = append(types, ev.Type)
		if ev.Type == EvTopicCreated && (ev.Subject != "fresh" || len(ev.Details) == 0) {
			t.Errorf("the event as archived: %+v", ev)
		}
	}
	if !slices.Contains(types, EvTopicCreated) || slices.Contains(types, EvLeaderChanged) {
		t.Errorf("journal of the old week: %v", types)
	}
	// Paged by one: the cursor goes through the archive as it does through the weeks, nothing twice.
	var seen []string
	var cur *EventCursor
	for {
		page, c, err := e.h.Events(e.ctx, from, to, nil, 1, cur)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range page {
			seen = append(seen, ev.Type+"/"+ev.Subject)
		}
		if c == nil {
			break
		}
		cur = c
	}
	if len(seen) != len(evs) {
		t.Errorf("by pages of one %d events, %d at once: %v", len(seen), len(evs), seen)
	}
	groups, _, err := e.h.EventGroups(e.ctx, from, to, EventFilter{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	var gtypes []string
	for _, g := range groups {
		gtypes = append(gtypes, g.Type)
	}
	if !slices.Contains(gtypes, EvTopicCreated) || slices.Contains(gtypes, EvLeaderChanged) {
		t.Errorf("groups of the old week: %v", gtypes)
	}
	// A filter holds on the archive as on the weeks.
	if one, _, err := e.h.SearchEvents(e.ctx, from, to, EventFilter{Types: []string{EvTopicCreated}, Subject: "fresh"}, 10, nil); err != nil || len(one) != 1 {
		t.Errorf("filtered: %d %v", len(one), err)
	}
	// What notified for an archived event is kept as long as the event: the journal begins where the archive does.
	if start := e.h.JournalStart(); start > hist0.UnixMilli()+2*60_000 {
		t.Errorf("the journal begins at %d, after the archived event", start)
	}
	// "See at this date" does not exist for it: the topology of a week that is gone is not kept, and the routes that resolve a
	// date answer 404 no_data (handlers.resolve) when the state is nil.
	if topo, c, err := e.h.StateAt(e.ctx, hist0.UnixMilli()+2*60_000); topo != nil || c != nil || err != nil {
		t.Errorf("a state at the date of an archived event: %v %v %v", topo != nil, c != nil, err)
	}
	// Past retention.events the event is gone from the journal.
	if err := e.h.Retention(e.ctx, to+e.h.ret.EventsKept().Milliseconds()); err != nil {
		t.Fatal(err)
	}
	if gone, _, err := e.h.Events(e.ctx, from, to, nil, 100, nil); err != nil || len(gone) != 0 {
		t.Errorf("after retention.events: %d %v", len(gone), err)
	}
}
