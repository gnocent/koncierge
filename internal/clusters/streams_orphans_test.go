package clusters

import (
	"koncierge/internal/source"
	"slices"
	"testing"

	"koncierge/internal/store"
	"koncierge/internal/streams"
)

const orphanDay = int64(24 * 3600_000)

func orphanIn(j streams.Judge) streamsOrphansIn {
	now := 20 * orphanDay
	j.Now, j.HistoryMs = now, 15*orphanDay
	return streamsOrphansIn{
		Apps: []string{"orders"},
		Lives: map[string]streamsLifeOut{
			"orders-old-changelog":  {Status: streams.StatusAbandoned, Life: streams.Life{Topic: "orders-old-changelog", LastWrite: now - 9*orphanDay}},
			"orders-live-changelog": {Status: streams.StatusLive},
		},
		Loose: []streams.Loose{
			{Topic: "gone-KSTREAM-aggregate-state-store-0000000003-changelog", App: "gone", Generated: true},
			{Topic: "back-KSTREAM-aggregate-state-store-0000000003-changelog", App: "back", Generated: true},
			{Topic: "fresh-KSTREAM-aggregate-state-store-0000000003-changelog", App: "fresh", Generated: true},
			{Topic: "nowrite-KSTREAM-aggregate-state-store-0000000003-changelog", App: "nowrite", Generated: true},
			{Topic: "seen-named-changelog", App: "seen"},
		},
		Writes: map[string]lastWrite{
			"gone-KSTREAM-aggregate-state-store-0000000003-changelog":  {At: now - 8*orphanDay},
			"back-KSTREAM-aggregate-state-store-0000000003-changelog":  {At: now - 8*orphanDay},
			"fresh-KSTREAM-aggregate-state-store-0000000003-changelog": {At: now - orphanDay},
			"seen-named-changelog": {At: now - 8*orphanDay},
		},
		Intervals: map[string]int{"back": 3},
		Judge:     j,
	}
}

func orphanTopics(o streamsOrphansOut) []string {
	var out []string
	for _, it := range o.Items {
		out = append(out, it.Topic)
	}
	return out
}

func TestStreamsOrphansAbandonedAndGeneratedWithoutAGroupForSevenDays(t *testing.T) {
	got := streamsOrphansFrom(orphanIn(streams.Judge{}))
	want := []string{"gone-KSTREAM-aggregate-state-store-0000000003-changelog", "orders-old-changelog"}
	topics := orphanTopics(got)
	slices.Sort(topics)
	if !got.Judged || !slices.Equal(topics, want) {
		t.Fatalf("judged=%v orphans=%v, want %v: a group seen in 7 days, a fresh write, an unknown write and a name that says nothing are never listed", got.Judged, topics, want)
	}
	for _, it := range got.Items {
		if it.Topic == "orders-old-changelog" && (!it.Abandoned || it.App != "orders") {
			t.Fatalf("the abandoned one belongs to its application: %+v", it)
		}
	}
}

func TestStreamsOrphansJudgeNothingWhenTheReadingMayHaveHoles(t *testing.T) {
	for name, j := range map[string]streams.Judge{
		"unread": {Unread: true}, "incomplete": {Incomplete: true}, "no describe": {NoDescribe: true},
	} {
		if got := streamsOrphansFrom(orphanIn(j)); got.Judged || len(got.Items) != 0 {
			t.Errorf("%s: %+v, not judged and no item", name, got)
		}
	}
	in := orphanIn(streams.Judge{})
	in.Judge.HistoryMs = 6 * orphanDay
	if got := streamsOrphansFrom(in); got.Judged || len(got.Items) != 0 {
		t.Errorf("under 7 days of history: %+v", got)
	}
}

// An abandoned topic is attached as the deduction does: the generated name of a gone application is its own, and a
// group seen in 15 days owns its topics, not the shorter group that is there.
func TestStreamsOrphansAttachAbandonedTopicsLikeTheDeduction(t *testing.T) {
	in := orphanIn(streams.Judge{})
	now := in.Judge.Now
	in.Seen = []string{"orders-batch"}
	for _, t := range []string{"orders-enricher-KSTREAM-aggregate-state-store-0000000003-changelog", "orders-batch-state-changelog"} {
		in.Lives[t] = streamsLifeOut{Status: streams.StatusAbandoned, Life: streams.Life{Topic: t, LastWrite: now - 9*orphanDay}}
	}
	apps := map[string]string{}
	for _, it := range streamsOrphansFrom(in).Items {
		apps[it.Topic] = it.App
	}
	if got := apps["orders-enricher-KSTREAM-aggregate-state-store-0000000003-changelog"]; got != "orders-enricher" {
		t.Errorf("generated name: app %q, want orders-enricher", got)
	}
	if got := apps["orders-batch-state-changelog"]; got != "orders-batch" {
		t.Errorf("group seen: app %q, want orders-batch", got)
	}
}

// Why nothing is judged: the history comes first, with the whole days read, then the rights, then the holes.
func TestStreamsOrphansSayWhyNothingIsJudged(t *testing.T) {
	for name, c := range map[string]struct {
		j      streams.Judge
		reason string
		days   int
	}{
		"judged":        {streams.Judge{}, "", 0},
		"short history": {streams.Judge{Unread: true}, orphanShortHistory, 2},
		"no describe":   {streams.Judge{NoDescribe: true}, orphanNoDescribe, 0},
		"unread":        {streams.Judge{Unread: true}, orphanPartial, 0},
		"incomplete":    {streams.Judge{Incomplete: true}, orphanPartial, 0},
	} {
		in := orphanIn(c.j)
		if c.reason == orphanShortHistory {
			in.Judge.HistoryMs = 2*orphanDay + orphanDay/2
		}
		got := streamsOrphansFrom(in)
		if got.Reason != c.reason || got.HistoryDays != c.days {
			t.Errorf("%s: reason %q days %d, want %q %d", name, got.Reason, got.HistoryDays, c.reason, c.days)
		}
	}
}

// The size of an orphan is read from the topology, on one copy (the leader of each partition); a partition without a
// known size makes the whole size unknown, and a topic the topology lacks has no entry.
func TestStreamsOrphansSizesFromTheTopologyOnOneCopy(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{
			{Name: "a", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2}}, {ID: 1, Leader: 2, Replicas: []int32{2, 1}}}},
			{Name: "b", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}}, {ID: 1, Leader: 1, Replicas: []int32{1}}}},
		},
		ReplicaSizes: []source.ReplicaSize{
			{Topic: "a", Partition: 0, Broker: 1, Size: 100}, {Topic: "a", Partition: 0, Broker: 2, Size: 100},
			{Topic: "a", Partition: 1, Broker: 2, Size: 50}, {Topic: "a", Partition: 1, Broker: 1, Size: 50},
			{Topic: "b", Partition: 0, Broker: 1, Size: 7},
		},
	}
	got := orphanSizesOf(topo, []string{"a", "b", "gone"})
	if a := got["a"]; a.Partitions != 2 || a.Bytes == nil || *a.Bytes != 150 {
		t.Errorf("a: %+v, want 2 partitions and 150 bytes", a)
	}
	if b := got["b"]; b.Partitions != 2 || b.Bytes != nil {
		t.Errorf("b: %+v, want 2 partitions and unknown bytes", b)
	}
	if _, ok := got["gone"]; ok {
		t.Errorf("gone: an entry for a topic that is not in the topology")
	}
}

// A stop of the collection in the 7 days makes the reading incomplete; a failed capture alone does not, a partial one does.
func TestStreamsOrphanReadingIsIncompleteOnAGapOrAPartialCaptureNotOnAFailedOne(t *testing.T) {
	failed := []store.Capture{{Status: store.CaptureFailed}, {Status: store.CaptureOK}}
	if streamsOrphanReadingIncomplete(failed, nil, true, 0, 0) {
		t.Fatal("a failed capture read nothing and closed nothing")
	}
	if streamsOrphanReadingIncomplete(failed, [][2]int64{{0, 300_000}}, true, 0, 0) {
		t.Fatal("the interval between two captures is no stop")
	}
	if !streamsOrphanReadingIncomplete(failed, [][2]int64{{0, 5 * orphanDay}}, true, 0, 0) {
		t.Fatal("a stop of the collection touches the 7 days")
	}
	if !streamsOrphanReadingIncomplete(nil, nil, false, 0, 0) {
		t.Fatal("gaps that cannot be read judge nothing")
	}
	if !streamsOrphanReadingIncomplete([]store.Capture{{Status: store.CapturePartial}}, nil, true, 0, 0) {
		t.Fatal("a partial capture counts")
	}
}

// 5 days of failed captures between two good ones, and several short stops that add up, make the reading incomplete; the interval does not.
func TestStreamsOrphanReadingCountsTheHolesBetweenCapturesThatRead(t *testing.T) {
	min := int64(60_000)
	ok := func(ts int64) store.Capture { return store.Capture{TS: ts, Status: store.CaptureOK} }
	fail := func(ts int64) store.Capture { return store.Capture{TS: ts, Status: store.CaptureFailed} }
	long := []store.Capture{ok(1000 * min)}
	for ts := 1001 * min; ts < 1000*min+5*orphanDay; ts += 2 * min {
		long = append(long, fail(ts))
	}
	long = append(long, ok(1000*min+5*orphanDay))
	if !streamsOrphanReadingIncomplete(long, nil, true, 1000*min, 1000*min+5*orphanDay) {
		t.Fatal("5 days of failures between two good captures read nothing")
	}
	var steps []store.Capture
	ts := int64(1000 * min)
	for i := 0; i < 8; i++ { // 8 stops of 30 min: 20 min beyond the step each
		steps = append(steps, ok(ts))
		ts += 30 * min
	}
	if !streamsOrphanReadingIncomplete(steps, nil, true, 1000*min, ts-30*min) {
		t.Fatal("short stops add up to more than an hour")
	}
	if streamsOrphanReadingIncomplete(steps[:3], nil, true, 1000*min, 1060*min) {
		t.Fatal("two short stops are under the hour")
	}
	if streamsOrphanReadingIncomplete([]store.Capture{ok(1000 * min), fail(1005 * min), ok(1008 * min)}, nil, true, 1000*min, 1008*min) {
		t.Fatal("a failure between captures at the usual step is no hole")
	}
}

// The stretch from the start of the window to the first capture that read, and from the last one to now, are holes too.
func TestStreamsOrphanReadingCountsTheEdgesOfTheWindow(t *testing.T) {
	ok := func(ts int64) store.Capture { return store.Capture{TS: ts, Status: store.CaptureOK} }
	fail := func(ts int64) store.Capture { return store.Capture{TS: ts, Status: store.CaptureFailed} }
	from, now := int64(0), 7*orphanDay
	// unreachable for the first 8 days of the window (here all of it but its last minutes), then read
	if !streamsOrphanReadingIncomplete([]store.Capture{fail(orphanDay), ok(now - 300_000), ok(now)}, nil, true, from, now) {
		t.Fatal("a cluster unreachable from the start of the window and read again at its end")
	}
	// read at the start, then failures up to now
	if !streamsOrphanReadingIncomplete([]store.Capture{ok(from), fail(now - 600_000), fail(now)}, nil, true, from, now) {
		t.Fatal("failures up to now")
	}
	var all []store.Capture
	for ts := from + 60_000; ts < now; ts += 300_000 {
		all = append(all, ok(ts))
	}
	if streamsOrphanReadingIncomplete(all, nil, true, from, now) {
		t.Fatal("no hole beyond the step at the edges")
	}
}
