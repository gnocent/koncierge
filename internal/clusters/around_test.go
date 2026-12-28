package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/operations"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type fakeAroundHistory struct {
	tally store.EventTally
	evs   []store.Event
	err   error
}

func (f fakeAroundHistory) EventTally(context.Context, int64, int64, int64, []string) (store.EventTally, error) {
	return f.tally, f.err
}
func (f fakeAroundHistory) RebalanceCounts(context.Context, int64, int64) (map[string]int, bool, error) {
	return f.tally.BySubject["group_rebalanced"], false, f.err
}
func (f fakeAroundHistory) Events(_ context.Context, _, _ int64, types []string, _ int, _ *store.EventCursor) ([]store.Event, *store.EventCursor, error) {
	var out []store.Event
	for _, e := range f.evs {
		if slices.Contains(types, e.Type) {
			out = append(out, e)
		}
	}
	return out, nil, f.err
}

func TestAroundWaitsForTheSlowestReading(t *testing.T) {
	// ended at 1000 s, topology 30 s, configurations set to 5 min, advice of 200000 topics (4800 s), pace 10 min
	got := aroundDueFor(1_000_000, 30*time.Second, 5*time.Minute, 200_000, 600_000)
	if want := int64(1_000_000 + 4_800_000 + 60_000); got != want {
		t.Errorf("due %d, want %d", got, want)
	}
	// small cluster: the advice for 10 topics is the shortest run (30 s), the topology 30 s, then a minute
	if got := aroundDueFor(1_000_000, 30*time.Second, 0, 10, 0); got != 1_000_000+30_000+60_000 {
		t.Errorf("small cluster: %d", got)
	}
	// the margin between the events of one restart follows a pace of 10 min, and is a minute at least
	if aroundMargin(10*time.Minute) != 600_000 || aroundMargin(10*time.Second) != 60_000 {
		t.Errorf("margin %d, %d", aroundMargin(10*time.Minute), aroundMargin(10*time.Second))
	}
}

func TestReadAroundSpanGroupsAndMissing(t *testing.T) {
	ctx := context.Background()
	h := fakeAroundHistory{
		tally: store.EventTally{ByType: map[string]int{"leader_changed": 4, "group_rebalanced": 5}, BySubject: map[string]map[string]int{"group_rebalanced": {"a": 3, "b": 2}}},
		evs: []store.Event{
			{Type: "broker_restarted", Subject: "1", TsLo: 900, TsHi: 1500, Details: []byte(`{"down_ms":500}`)},
			{Type: "broker_left", Subject: "2", TsLo: 5000, TsHi: 5100},            // old state after the end: out
			{Type: "broker_joined", Subject: "2", TsHi: 2000},                      // no ts_lo, after the end: out
			{Type: "collection_gap", Subject: "c", TsLo: 800, TsHi: 1200},          // gap inside
			{Type: "broker_log_dirs_changed", Subject: "x", TsLo: 900, TsHi: 1000}, // not a broker id: ignored
		},
	}
	a, err := readAround(ctx, aroundSources{History: h}, []int32{1}, 1000, 1400, 100_000, 100_000, 0)
	if err != nil || a.Missing {
		t.Fatalf("a gap alone is not a missing history: %+v %v", a, err)
	}
	if len(a.Grouped) < 2 || a.Grouped[0].Key != "restarted" || a.Grouped[0].Count != 1 {
		t.Errorf("grouped: %+v", a.Grouped)
	}
	if len(a.Gaps) != 1 || a.Gaps[0].From != 1000 {
		t.Errorf("gaps: %+v", a.Gaps)
	}
	var rb bool
	for _, l := range a.Rest {
		if l.Key == "group_rebalanced" && l.Count == 5 && l.Groups == 2 && l.Names[0] == "a" {
			rb = true
		}
	}
	if !rb {
		t.Errorf("rebalanced: %+v", a.Rest)
	}
	// history absent: said, not read as nothing
	if a, err := readAround(ctx, aroundSources{}, nil, 0, 1, 2, 2, 0); err != nil || !a.Missing {
		t.Errorf("nil history: %+v %v", a, err)
	}
	// a reading that fails is an error, taken up at the next pass: never kept as "no history"
	if a, err := readAround(ctx, aroundSources{History: fakeAroundHistory{err: errors.New("disk")}}, nil, 0, 1, 2, 2, 0); err == nil {
		t.Errorf("unreadable: %+v", a)
	}
	// a deadline is an error, to be taken up later
	dctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := readAround(dctx, aroundSources{History: fakeAroundHistory{err: context.Canceled}}, nil, 0, 1, 2, 2, 0); err == nil {
		t.Error("a cancelled context must be an error")
	}
}

// blockedHistory waits for the context, as a history that does not answer.
type blockedHistory struct{ fakeAroundHistory }

func (blockedHistory) EventTally(ctx context.Context, _, _, _ int64, _ []string) (store.EventTally, error) {
	<-ctx.Done()
	return store.EventTally{}, ctx.Err()
}

func TestAroundSourcesAreNilWhenAbsent(t *testing.T) {
	src := newAroundSources("c", nil, nil)
	if src.History != nil || src.Audit != nil || src.Jobs != nil {
		t.Fatalf("a nil pointer must not become a non-nil interface: %+v", src)
	}
	a, err := readAround(context.Background(), src, nil, 0, 1, 2, 2, 0)
	if err != nil || !a.Missing {
		t.Errorf("absent history: %+v %v", a, err)
	}
}

func TestAroundTakesUpLaterWhenTheBudgetPasses(t *testing.T) {
	old := aroundBudget
	defer func() { aroundBudget = old }()
	aroundBudget = 20 * time.Millisecond
	_, err := readAround(context.Background(), aroundSources{History: blockedHistory{}}, nil, 0, 1, 2, 2, 0)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want a deadline to take up later, got %v", err)
	}
}

// The work reads the history, the journal and the jobs of the store: nothing of the cluster (no client of Kafka, no source).
func TestAroundReadsNothingOfTheCluster(t *testing.T) {
	b, err := os.ReadFile("around.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"kgo.", "source.Source", "Describe(", "Metadata("} {
		if strings.Contains(string(b), bad) {
			t.Errorf("around.go reads the cluster: %s", bad)
		}
	}
}

type fakeAudit struct{ entries []store.AuditEntry }

func (f fakeAudit) AuditNearPage(context.Context, []string, int64, int64) ([]store.AuditEntry, error) {
	return f.entries, nil
}

// The author of a change is the entry of the journal (its number, never a name), "outside Koncierge" or "unknown".
func TestAroundSaysWhoMadeTheChanges(t *testing.T) {
	h := fakeAroundHistory{
		tally: store.EventTally{ByType: map[string]int{"topic_created": 1, "topic_deleted": 1, "acl_added": 1, "topic_config_changed": 1}},
		evs: []store.Event{
			{Type: "topic_created", Subject: "t1", TsLo: 1100, TsHi: 1200},
			{Type: "topic_deleted", Subject: "t2", TsHi: 1300, Details: []byte(`{"by":"outside","actor":"User:x"}`)},
			{Type: "acl_added", Subject: "a", TsHi: 1300, Details: []byte(`{"audit_id":7,"actor":"anne"}`)},
			{Type: "topic_config_changed", Subject: "t3", TsLo: 1100, TsHi: 1200},
		},
	}
	au := fakeAudit{entries: []store.AuditEntry{{ID: 42, Ts: 1150, Actor: "s.martin", Action: "action.topic.create", Target: "c/t1"}}}
	a, err := readAround(context.Background(), aroundSources{Cluster: "c", History: h, Audit: au}, []int32{1}, 1000, 1400, 100_000, 100_000, 0)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]operations.Line{}
	for _, l := range a.Rest {
		by[l.Key] = l
	}
	if l := by["topic_created"]; len(l.Via) != 1 || l.Via[0] != 42 {
		t.Errorf("topic_created: %+v", l)
	}
	if l := by["topic_deleted"]; l.Outside != 1 || len(l.Via) != 0 {
		t.Errorf("topic_deleted: %+v", l)
	}
	if l := by["acl_added"]; len(l.Via) != 1 || l.Via[0] != 7 || len(l.Actors) != 1 || l.Actors[0] != "anne" {
		t.Errorf("acl_added: %+v", l)
	}
	if l := by["topic_config_changed"]; l.Unknown != 1 {
		t.Errorf("topic_config_changed: %+v", l)
	}
	if b, _ := json.Marshal(a); strings.Contains(string(b), "s.martin") {
		t.Errorf("a name in the column: %s", b)
	}
}

type fakeJobs struct{}

func (fakeJobs) MoveJobsNear(context.Context, string, int64, int64) ([]store.MoveJob, error) {
	return []store.MoveJob{{ID: 5, Cluster: "c", Created: 1000, Ended: 1300}}, nil
}
func (fakeJobs) MovedIn(_ context.Context, _ int64, refs []source.PartitionRef) (map[source.PartitionRef]bool, error) {
	return map[source.PartitionRef]bool{{Topic: "orders", Partition: 0}: true}, nil
}

// The moves a job of Koncierge explains are told by the job; the others are told as bars, "outside Koncierge".
func TestAroundTellsJobsAndOutsideMoves(t *testing.T) {
	h := fakeAroundHistory{
		tally: store.EventTally{ByType: map[string]int{"replicas_changed": 3}},
		evs: []store.Event{
			{Type: "replicas_changed", Subject: "orders/0", TsLo: 1100, TsHi: 1200},
			{Type: "replicas_changed", Subject: "orders/1", TsLo: 1100, TsHi: 1200},
			{Type: "replicas_changed", Subject: "orders/2", TsHi: 1250},
		},
	}
	a, err := readAround(context.Background(), aroundSources{Cluster: "c", History: h, Jobs: fakeJobs{}}, []int32{1}, 1000, 1400, 100_000, 100_000, 0)
	if err != nil || a.Missing {
		t.Fatalf("%+v %v", a, err)
	}
	if len(a.Jobs) != 1 || a.Jobs[0] != 5 {
		t.Errorf("jobs: %+v", a.Jobs)
	}
	var l operations.Line
	for _, r := range a.Rest {
		if r.Key == "replicas_changed" {
			l = r
		}
	}
	if l.Count != 2 || l.Bars != 1 {
		t.Errorf("outside moves: %+v", l)
	}
	// moves that cannot be told from the jobs are said, not read as outside
	a, _ = readAround(context.Background(), aroundSources{Cluster: "c", History: h}, nil, 1000, 1400, 100_000, 100_000, 0)
	if !a.Missing {
		t.Errorf("without the jobs: %+v", a)
	}
}

// pagedHistory honours the bounds, the limit and the cursor of the history of the store (newest first), and keeps the latest date
// it was asked to read.
type pagedHistory struct {
	evs     []store.Event
	maxRead *int64
	err     error
}

func (p pagedHistory) EventTally(_ context.Context, _, _, until int64, _ []string) (store.EventTally, error) {
	*p.maxRead = max(*p.maxRead, until)
	return store.EventTally{ByType: map[string]int{}}, p.err
}

func (p pagedHistory) RebalanceCounts(context.Context, int64, int64) (map[string]int, bool, error) {
	return nil, false, p.err
}

func (p pagedHistory) Events(_ context.Context, from, to int64, types []string, limit int, before *store.EventCursor) ([]store.Event, *store.EventCursor, error) {
	if p.err != nil {
		return nil, nil, p.err
	}
	*p.maxRead = max(*p.maxRead, to)
	var all []store.Event
	for i, e := range p.evs {
		e.ID = int64(i + 1)
		if slices.Contains(types, e.Type) && e.TsHi >= from && e.TsHi <= to && (before == nil || e.ID < before.ID) {
			all = append(all, e)
		}
	}
	slices.SortFunc(all, func(a, b store.Event) int { return int(b.ID - a.ID) })
	if len(all) <= limit {
		return all, nil, nil
	}
	return all[:limit], &store.EventCursor{TS: all[limit-1].TsHi, ID: all[limit-1].ID}, nil
}

// A window three months old, with thousands of events after it: the reading stops at the date the window is due.
func TestAroundReadsUpToTheDueDateOnly(t *testing.T) {
	const from, to = int64(1_000_000), int64(1_100_000)
	due := to + 120_000
	now := to + 90*24*3600*1000
	evs := []store.Event{{Type: "broker_restarted", Subject: "1", TsLo: from, TsHi: from + 50_000, Details: []byte(`{"down_ms":10000}`)}}
	for i := 0; i < 2500; i++ {
		evs = append(evs, store.Event{Type: "broker_left", Subject: "2", TsLo: now - 1000 - int64(i), TsHi: now - int64(i)})
	}
	var maxRead int64
	a, err := readAround(context.Background(), aroundSources{History: pagedHistory{evs: evs, maxRead: &maxRead}}, []int32{1}, from, to, now, due, 0)
	if err != nil || a.Missing {
		t.Fatalf("%+v %v", a, err)
	}
	if maxRead > due {
		t.Errorf("read up to %d, past the due date %d", maxRead, due)
	}
	if len(a.Grouped) == 0 || a.Grouped[0].Key != "restarted" {
		t.Errorf("the restart of the window is lost: %+v", a.Grouped)
	}
}

// More than one page of changes of replicas in the window: all of them are read, none is lost, and the window is not "missing".
func TestAroundReadsMoreThanOnePageOfChanges(t *testing.T) {
	var evs []store.Event
	for i := 0; i < 2500; i++ {
		evs = append(evs, store.Event{Type: "replicas_changed", Subject: "orders/" + strconv.Itoa(i+1), TsLo: 1100, TsHi: 1200})
	}
	var maxRead int64
	a, err := readAround(context.Background(), aroundSources{Cluster: "c", History: pagedHistory{evs: evs, maxRead: &maxRead}, Jobs: fakeJobs{}}, []int32{1}, 1000, 1400, 100_000, 100_000, 0)
	if err != nil || a.Missing {
		t.Fatalf("%+v %v", a, err)
	}
	var n int
	for _, l := range a.Rest {
		if l.Key == "replicas_changed" {
			n = l.Count
		}
	}
	if n != 2500 {
		t.Errorf("replicas_changed: %d, want 2500", n)
	}
}

// A passing error of the store is an error, not "no history": the runner takes it up at the next pass and keeps nothing.
func TestAroundPassingErrorIsNotKept(t *testing.T) {
	var maxRead int64
	h := pagedHistory{maxRead: &maxRead, err: errors.New("database is locked")}
	if a, err := readAround(context.Background(), aroundSources{Cluster: "c", History: h}, []int32{1}, 1000, 1400, 100_000, 100_000, 0); err == nil {
		t.Errorf("an error was kept as a result: %+v", a)
	}
}

// A departure of the window is paired with its return read after the window; a restart dated by details.at absorbs its departure
// (counted once); a gap does not go past the window.
func TestAroundPairsLateReturnsAndDatesRestarts(t *testing.T) {
	const from, to = int64(90_000), int64(150_000)
	var maxRead int64
	evs := []store.Event{
		{Type: "broker_left", Subject: "1", TsHi: 100_000},
		{Type: "broker_joined", Subject: "1", TsHi: 170_000}, // after the window, no ts_lo
		{Type: "broker_left", Subject: "2", TsHi: 100_000},
		{Type: "broker_restarted", Subject: "2", TsLo: from, TsHi: 400_000, Details: []byte(`{"down_ms":30000,"at":130000}`)},
		{Type: "collection_gap", Subject: "c", TsLo: 140_000, TsHi: 900_000},
	}
	a, err := readAround(context.Background(), aroundSources{History: pagedHistory{evs: evs, maxRead: &maxRead}}, []int32{1, 2}, from, to, 1_000_000, 1_000_000, 0)
	if err != nil {
		t.Fatal(err)
	}
	var restarted []int32
	for _, l := range a.Grouped {
		if l.Key == "restarted" {
			restarted = l.Brokers
		}
		if l.Key == "left_not_back" || l.Key == "joined_alone" {
			t.Errorf("%s: %+v", l.Key, l)
		}
	}
	if !slices.Equal(restarted, []int32{1, 2}) {
		t.Errorf("restarted: %v (grouped %+v)", restarted, a.Grouped)
	}
	if len(a.Gaps) != 1 || a.Gaps[0].To != to {
		t.Errorf("gaps: %+v", a.Gaps)
	}
}
