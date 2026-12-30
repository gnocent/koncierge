package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// fakeHistory serves events, newest first, as the history of a cluster does: filtered by the cursor, cut to the page, and
// stopped on a budget when asked.
type fakeHistory struct {
	events  []store.Event // newest first
	stopAt  int           // a text search reads this many events and stops (0: never)
	err     error
	filters []store.EventFilter
}

func (h *fakeHistory) SearchEventsBudget(ctx context.Context, from, to int64, f store.EventFilter, limit int, before *store.EventCursor) ([]store.Event, *store.EventCursor, bool, error) {
	h.filters = append(h.filters, f)
	if h.err != nil {
		return nil, nil, false, h.err
	}
	var out []store.Event
	read := 0
	for _, e := range h.events {
		if e.TsHi < from || e.TsHi > to || !slices.Contains(f.Types, e.Type) {
			continue
		}
		if before != nil && !(e.TsHi < before.TS || (e.TsHi == before.TS && e.ID < before.ID)) {
			continue
		}
		read++
		if len(out) == limit+1 {
			break
		}
		out = append(out, e)
		if h.stopAt > 0 && read >= h.stopAt && f.Text != "" {
			// The event that ends the budget has been read (and kept: the text is in them all): the cursor is past it.
			return out, &store.EventCursor{TS: e.TsHi, ID: e.ID}, true, nil
		}
	}
	if len(out) > limit {
		out = out[:limit]
		return out, &store.EventCursor{TS: out[limit-1].TsHi, ID: out[limit-1].ID}, false, nil
	}
	return out, nil, false, nil
}

func ev(id, ts int64, week, typ string) store.Event {
	return store.Event{ID: id, TsHi: ts, TsLo: ts, Type: typ, Subject: fmt.Sprintf("s%d", id), Week: week}
}

func ids(p ChangePage) []string {
	var out []string
	for _, c := range p.Changes {
		out = append(out, c.ID)
	}
	return out
}

// Three clusters are merged in the order of the list, pages follow without a gap or a repeat, an id that two weeks share is
// two identifiers, and a cluster without a history or with an error does not stop the others.
func TestAuditChangesMergeThreeClusters(t *testing.T) {
	ctx := context.Background()
	a := &fakeHistory{events: []store.Event{ev(9, 100, "2026-W48", store.EvTopicCreated), ev(5, 80, "2026-W48", store.EvACLAdded), ev(3, 50, "2026-W47", store.EvTopicDeleted), ev(2, 10, "2026-W47", store.EvLeaderChanged)}}
	b := &fakeHistory{events: []store.Event{ev(7, 100, "2026-W48", store.EvTopicConfigChanged), ev(3, 60, "2026-W47", store.EvGroupDeleted), ev(3, 5, store.ArchiveWeek, store.EvACLRemoved)}}
	c := &fakeHistory{events: []store.Event{ev(1, 90, "2026-W48", store.EvOffsetsRewound)}}
	srcs := []ChangeSource{{"a", a}, {"b", b}, {"c", c}, {"d", nil}, {"e", &fakeHistory{err: errors.New("boom")}}}
	page, err := ReadChanges(ctx, srcs, ChangeQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/2026-W48/9", "b/2026-W48/7", "c/2026-W48/1", "a/2026-W48/5", "b/2026-W47/3", "a/2026-W47/3", "b/archive/3"}
	if !slices.Equal(ids(page), want) || page.Stopped || page.Cursor != nil || !slices.Equal(page.Missing, []string{"d", "e"}) {
		t.Fatalf("merged: %v stopped=%v cursor=%v missing=%v", ids(page), page.Stopped, page.Cursor, page.Missing)
	}
	// The two events of id 3 are two identifiers (a, W47) and (b, W47), and the states are not changes (a's id 2).
	// By pages of two: the same list, no gap, no repeat.
	var got []string
	var cur *ChangeCursor
	for n := 0; n < 10; n++ {
		p, err := ReadChanges(ctx, srcs[:3], ChangeQuery{Limit: 2, After: cur})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, ids(p)...)
		if p.Cursor == nil {
			break
		}
		cur = p.Cursor
		// A cursor goes through the address.
		back, err := ParseChangeCursor(cur.String())
		if err != nil || back != *cur {
			t.Fatalf("cursor %v: %v %v", cur, back, err)
		}
	}
	if !slices.Equal(got, want[:len(want)-0]) {
		t.Errorf("by pages of two: %v, want %v", got, want)
	}
	// Families narrow the types read.
	if p, _ := ReadChanges(ctx, srcs[:3], ChangeQuery{Limit: 10, Families: []string{store.FamilyACL}}); !slices.Equal(ids(p), []string{"a/2026-W48/5", "b/archive/3"}) {
		t.Errorf("acl: %v", ids(p))
	}
	if p, _ := ReadChanges(ctx, srcs[:3], ChangeQuery{Limit: 10, Families: []string{store.FamilyMessages}}); len(p.Changes) != 0 {
		t.Errorf("a family without a change type: %v", ids(p))
	}
	// The period.
	if p, _ := ReadChanges(ctx, srcs[:3], ChangeQuery{Limit: 10, From: 60, To: 90}); !slices.Equal(ids(p), []string{"c/2026-W48/1", "a/2026-W48/5", "b/2026-W47/3"}) {
		t.Errorf("period: %v", ids(p))
	}
	if _, err := ParseChangeCursor("x"); err == nil {
		t.Error("a cursor that is not one")
	}
}

// A text search that stopped on its budget in one cluster gives what lies above the stop, says it stopped, and its cursor goes on
// from there without losing what the other clusters hold below.
func TestAuditChangesStopOnTheBudgetOfOneCluster(t *testing.T) {
	ctx := context.Background()
	a := &fakeHistory{events: []store.Event{ev(9, 100, "w", store.EvTopicCreated), ev(8, 70, "w", store.EvTopicCreated), ev(7, 40, "w", store.EvTopicCreated)}, stopAt: 2}
	b := &fakeHistory{events: []store.Event{ev(5, 90, "w", store.EvTopicCreated), ev(4, 60, "w", store.EvTopicCreated), ev(3, 30, "w", store.EvTopicCreated)}}
	srcs := []ChangeSource{{"a", a}, {"b", b}}
	p, err := ReadChanges(ctx, srcs, ChangeQuery{Limit: 10, Text: "s"})
	if err != nil {
		t.Fatal(err)
	}
	// a read 100 and 70, and stopped there; b gave all it has; what is under the stop (b 60 and 30) waits.
	if !p.Stopped || p.Cursor == nil || !slices.Equal(ids(p), []string{"a/w/9", "b/w/5", "a/w/8"}) {
		t.Fatalf("first: %v stopped=%v cursor=%v", ids(p), p.Stopped, p.Cursor)
	}
	a.stopAt = 0
	var got = ids(p)
	for n := 0; n < 5 && p.Cursor != nil; n++ {
		if p, err = ReadChanges(ctx, srcs, ChangeQuery{Limit: 10, Text: "s", After: p.Cursor}); err != nil {
			t.Fatal(err)
		}
		got = append(got, ids(p)...)
	}
	if want := []string{"a/w/9", "b/w/5", "a/w/8", "b/w/4", "a/w/7", "b/w/3"}; !slices.Equal(got, want) {
		t.Errorf("going on: %v, want %v", got, want)
	}
	if a.filters[0].Budget != ChangeBudget || a.filters[0].Text != "s" {
		t.Errorf("the filter of a text search: %+v", a.filters[0])
	}
}

type countingReader struct {
	r      GestureReader
	calls  int
	ranges [][2]int64
}

func (c *countingReader) AuditNearPage(ctx context.Context, cl []string, from, to int64) ([]store.AuditEntry, error) {
	c.calls++
	c.ranges = append(c.ranges, [2]int64{from, to})
	return c.r.AuditNearPage(ctx, cl, from, to)
}

func TestMatchGesturesTiesAChangeToTheGestureThatExplainsIt(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.UnixMilli(1_000_000))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	put := func(at time.Duration, action, target string, d any) int64 {
		clk.Set(time.UnixMilli(1_000_000).Add(at))
		if err := st.Audit(ctx, "t.durand", action, target, d); err != nil {
			t.Fatal(err)
		}
		var id int64
		st.Meta.QueryRow(`SELECT max(id) FROM audit`).Scan(&id)
		return id
	}
	created := put(0, "action.topic.create", "atelier/orders", nil)
	put(5*time.Minute, "action.failed.topic.create", "atelier/refused", map[string]any{"error": "boom"})
	put(5*time.Minute, "action.started.topic.create", "atelier/started", nil)
	put(8*time.Minute, "action.topic.create", "other/orders", nil) // another cluster
	// A change at 20 s: topic created by Koncierge; a failure's topic created by someone else; the same name made outside 10 min
	// later; a change that says it was made outside, and one the collection tied itself.
	at := func(d time.Duration) int64 { return time.UnixMilli(1_000_000).Add(d).UnixMilli() }
	mk := func(id int64, ts int64, typ, subject string, d any) Change {
		raw, _ := json.Marshal(d)
		return Change{ID: fmt.Sprintf("atelier/w/%d", id), Cluster: "atelier", Event: store.Event{ID: id, TsLo: ts, TsHi: ts, Type: typ, Subject: subject, Details: raw}}
	}
	changes := []Change{
		mk(1, at(20*time.Second), store.EvTopicCreated, "orders", nil),
		mk(2, at(5*time.Minute+20*time.Second), store.EvTopicCreated, "refused", nil),
		mk(3, at(10*time.Minute), store.EvTopicCreated, "orders", nil),
		mk(4, at(30*time.Second), store.EvACLAdded, "Topic:x", map[string]any{"by": "outside"}),
		mk(5, at(30*time.Second), store.EvACLAdded, "Topic:y", map[string]any{"by": "koncierge", "audit_id": 777}),
		mk(6, at(30*time.Second), store.EvBrokerConfigChanged, "1", nil),
		mk(7, at(5*time.Minute+10*time.Second), store.EvTopicCreated, "started", nil),
	}
	rd := &countingReader{r: st}
	got, err := MatchGestures(ctx, rd, changes, func(string) time.Duration { return 30 * time.Second })
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"atelier/w/1": created, "atelier/w/5": 777}
	if !maps.Equal(got, want) {
		t.Errorf("tied: %v, want %v", got, want)
	}
	// The changes 1, 7 and 2 and 3 are made at 20 s, 5 min 10 s, 5 min 20 s and 10 min: three groups of close changes (the second holds
	// two), one read each, and none reads the ten minutes between.
	if rd.calls != 3 {
		t.Errorf("%d reads of the journal for three groups of close changes", rd.calls)
	}
	// Fifty changes still make one read; none that needs a gesture makes none.
	rd.calls = 0
	var many []Change
	for i := range 50 {
		many = append(many, mk(int64(100+i), at(20*time.Second), store.EvTopicCreated, fmt.Sprintf("t%d", i), nil))
	}
	if _, err := MatchGestures(ctx, rd, many, func(string) time.Duration { return 30 * time.Second }); err != nil || rd.calls != 1 {
		t.Errorf("a page of 50: %d reads, %v", rd.calls, err)
	}
	rd.calls = 0
	MatchGestures(ctx, rd, changes[3:6], func(string) time.Duration { return 30 * time.Second })
	if rd.calls != 0 {
		t.Errorf("changes that need no gesture read the journal %d times", rd.calls)
	}
}

// A consumer group deleted from Koncierge is its gesture, not a change made outside.
func TestMatchGesturesTiesADeletedGroup(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.UnixMilli(1_000_000))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Audit(ctx, "t.durand", "action."+actGroupDelete, "atelier/billing", nil); err != nil {
		t.Fatal(err)
	}
	var id int64
	st.Meta.QueryRow(`SELECT max(id) FROM audit`).Scan(&id)
	gone := Change{ID: "atelier/w/1", Cluster: "atelier", Event: store.Event{ID: 1, TsLo: 990_000, TsHi: 1_050_000, Type: store.EvGroupDeleted, Subject: "billing"}}
	got, err := MatchGestures(ctx, st, []Change{gone}, func(string) time.Duration { return 30 * time.Second })
	if err != nil || got[gone.ID] != id {
		t.Errorf("tied: %v %v, want %d", got, err, id)
	}
}

// A page over 40 clusters: the time is reported, not asserted (the machine is slow and shared).
func TestAuditChangesOverFortyClusters(t *testing.T) {
	ctx := context.Background()
	var srcs []ChangeSource
	for i := range 40 {
		h := &fakeHistory{}
		for n := range 1000 {
			h.events = append(h.events, ev(int64(1000-n), int64(1_000_000-n*7-i), "w", store.EvTopicConfigChanged))
		}
		srcs = append(srcs, ChangeSource{fmt.Sprintf("cl%02d", i), h})
	}
	start := time.Now()
	p, err := ReadChanges(ctx, srcs, ChangeQuery{Limit: 50})
	took := time.Since(start)
	if err != nil || len(p.Changes) != 50 || p.Cursor == nil {
		t.Fatalf("%d %v %v", len(p.Changes), p.Cursor, err)
	}
	t.Logf("a page of 50 over 40 clusters of 1000 events: %s", took)
}

// A configuration is read every 10 minutes on a large cluster, so the change goes back to the last reading of the old value: a gesture
// of Koncierge made 5 minutes after that reading, and 5 minutes before the one that saw the new value, explains it. One made before the
// old reading, or long after the new one, does not.
func TestMatchGesturesUsesTheWholeIntervalOfAChange(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(1_000_000)
	clk := clock.NewManual(base)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	put := func(at time.Duration, action, target string) int64 {
		clk.Set(base.Add(at))
		if err := st.Audit(ctx, "t.durand", action, target, nil); err != nil {
			t.Fatal(err)
		}
		var id int64
		st.Meta.QueryRow(`SELECT max(id) FROM audit`).Scan(&id)
		return id
	}
	// The old value was last read at base+20 min, the new one first at base+30 min.
	oldRead, newRead := base.Add(20*time.Minute).UnixMilli(), base.Add(30*time.Minute).UnixMilli()
	early := put(0, "action.topic.config", "atelier/before")
	explains := put(25*time.Minute, "action.topic.config", "atelier/orders") // 5 minutes after the last reading of the old value
	justAfter := put(30*time.Minute+20*time.Second, "action.topic.config", "atelier/slow")
	late := put(45*time.Minute, "action.topic.config", "atelier/after")
	mk := func(id int64, typ, subject string) Change {
		return Change{ID: fmt.Sprintf("atelier/w/%d", id), Cluster: "atelier", Event: store.Event{ID: id, TsLo: oldRead, TsHi: newRead, Type: typ, Subject: subject}}
	}
	got, err := MatchGestures(ctx, st, []Change{mk(1, store.EvTopicConfigChanged, "orders"), mk(2, store.EvTopicConfigChanged, "before"), mk(3, store.EvTopicConfigChanged, "after")},
		func(string) time.Duration { return 30 * time.Second })
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int64{"atelier/w/1": explains}; !maps.Equal(got, want) {
		t.Errorf("tied: %v, want %v (not %d, made before the old reading, nor %d, long after the new one)", got, want, early, late)
	}
	// A gesture a few seconds after the capture that saw the change (the line is written when the gesture ends) still explains it.
	got, _ = MatchGestures(ctx, st, []Change{mk(4, store.EvTopicConfigChanged, "slow")}, func(string) time.Duration { return 30 * time.Second })
	if got["atelier/w/4"] != justAfter {
		t.Errorf("a gesture 20 s after the capture: %v, want %d", got, justAfter)
	}
	// The interval of capture of the cluster is the real one: a change seen by a capture every 10 minutes tolerates that much more.
	if got := captureInterval(config.Collect{TopologyInterval: 30 * time.Second, ConfigInterval: 10 * time.Minute}); got != 10*time.Minute {
		t.Errorf("capture interval %s", got)
	}
	if got := captureInterval(config.Collect{}); got != 30*time.Second {
		t.Errorf("default capture interval %s", got)
	}
}

// Changes far apart in time are read by groups of close ones, each query bounded: a page that spans days does not read the days.
func TestMatchGesturesReadsEachGroupOfCloseChangesApart(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(1_000_000_000)
	clk := clock.NewManual(base)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var changes []Change
	want := map[string]int64{}
	for i, day := range []time.Duration{0, 24 * time.Hour, 24 * time.Hour, 72 * time.Hour} {
		clk.Set(base.Add(day))
		subject := fmt.Sprintf("t%d", i)
		if err := st.Audit(ctx, "t.durand", "action.topic.create", "atelier/"+subject, nil); err != nil {
			t.Fatal(err)
		}
		var id int64
		st.Meta.QueryRow(`SELECT max(id) FROM audit`).Scan(&id)
		ts := base.Add(day + 20*time.Second).UnixMilli()
		c := Change{ID: fmt.Sprintf("atelier/w/%d", i), Cluster: "atelier", Event: store.Event{ID: int64(i), TsLo: ts, TsHi: ts, Type: store.EvTopicCreated, Subject: subject}}
		changes = append(changes, c)
		want[c.ID] = id
	}
	rd := &countingReader{r: st}
	got, err := MatchGestures(ctx, rd, changes, func(string) time.Duration { return 30 * time.Second })
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("tied: %v %v, want %v", got, err, want)
	}
	if rd.calls != 3 {
		t.Errorf("%d queries for three groups (day 0, day 1 with two changes, day 3)", rd.calls)
	}
	for _, r := range rd.ranges {
		if r[1]-r[0] > time.Hour.Milliseconds() {
			t.Errorf("a query reads %s of the journal", time.Duration(r[1]-r[0])*time.Millisecond)
		}
	}
}

// The histories of the clusters are read together, not one after the other: each waits for the others to have begun.
func TestReadChangesReadsTheHistoriesTogether(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var begun sync.WaitGroup
	begun.Add(4)
	var srcs []ChangeSource
	for i := range 4 {
		h := &fakeHistory{events: []store.Event{ev(int64(i+1), int64(100-i), "w", store.EvTopicCreated)}}
		srcs = append(srcs, ChangeSource{ID: fmt.Sprintf("c%d", i), History: &waitingHistory{fakeHistory: h, begun: &begun, ctx: ctx}})
	}
	p, err := ReadChanges(ctx, srcs, ChangeQuery{Limit: 10})
	if err != nil || len(p.Changes) != 4 || len(p.Missing) != 0 {
		t.Fatalf("%d changes, missing %v, %v: the histories were read one at a time", len(p.Changes), p.Missing, err)
	}
	if got := ids(p); !slices.Equal(got, []string{"c0/w/1", "c1/w/2", "c2/w/3", "c3/w/4"}) {
		t.Errorf("merged: %v", got)
	}
}

// waitingHistory answers once every history of the page has been asked.
type waitingHistory struct {
	*fakeHistory
	begun *sync.WaitGroup
	ctx   context.Context
}

func (w *waitingHistory) SearchEventsBudget(ctx context.Context, from, to int64, f store.EventFilter, limit int, before *store.EventCursor) ([]store.Event, *store.EventCursor, bool, error) {
	w.begun.Done()
	done := make(chan struct{})
	go func() { w.begun.Wait(); close(done) }()
	select {
	case <-done:
	case <-w.ctx.Done():
		return nil, nil, false, w.ctx.Err()
	}
	return w.fakeHistory.SearchEventsBudget(ctx, from, to, f, limit, before)
}

// The ids of the events repeat from a week to the next: those of the archive are named by the week they come from.
func TestAuditChangeIDsOfTheArchive(t *testing.T) {
	first, second := ev(3, 20, store.ArchiveWeek, store.EvACLRemoved), ev(3, 10, store.ArchiveWeek, store.EvACLRemoved)
	first.ArchivedWeek, second.ArchivedWeek = "2026-W02", "2026-W01"
	page, err := ReadChanges(context.Background(), []ChangeSource{{"a", &fakeHistory{events: []store.Event{first, second}}}}, ChangeQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Changes) != 2 || page.Changes[0].ID != "a/2026-W02/3" || page.Changes[1].ID != "a/2026-W01/3" {
		t.Fatalf("%+v", page.Changes)
	}
}
