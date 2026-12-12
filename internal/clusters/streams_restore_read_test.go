package clusters

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

func asg(host string, parts map[string][]int32) source.Member {
	return source.Member{ID: host, ClientID: "app-" + host + "-StreamThread-1-consumer", ClientHost: "/" + host, Assigned: parts}
}

func gspan(from, to int64, proto string, ms ...source.Member) store.GroupSpan {
	return store.GroupSpan{From: from, To: to, State: "Stable", ProtocolType: proto, Members: ms}
}

func TestStreamsStartsAReceiverIsOneThatGotPartitionsItDidNotHold(t *testing.T) {
	spans := []store.GroupSpan{
		gspan(0, tDay, "consumer", asg("h1", map[string][]int32{"in": {0, 1}}), asg("h2", map[string][]int32{"in": {2, 3}})),
		gspan(tDay, 2*tDay, "consumer", asg("h1", map[string][]int32{"in": {0, 1, 2}}), asg("h2", map[string][]int32{"in": {3}})),
	}
	got := streamsStartsFrom(spans)
	if len(got) != 1 || got[0].Receiver == "" || got[0].At != tDay || len(got[0].Parts["in"]) != 1 || got[0].Parts["in"][0] != 2 || got[0].HeldBefore != 2 || got[0].Gap {
		t.Fatalf("starts: %+v", got)
	}
}

func TestStreamsStartsAnIntervalNotDescribedBetweenIsAGapNeverAnAbsence(t *testing.T) {
	spans := []store.GroupSpan{
		gspan(0, tDay, "consumer", asg("h1", map[string][]int32{"in": {0}}), asg("h2", map[string][]int32{"in": {1}})),
		{From: tDay, To: tDay + tMin*30},
		gspan(tDay+tMin*30, 2*tDay, "consumer", asg("h1", map[string][]int32{"in": {0, 1}})),
	}
	got := streamsStartsFrom(spans)
	if len(got) != 1 || !got[0].Gap {
		t.Fatalf("a hole between the intervals makes the start a gap: %+v", got)
	}
}

func TestStreamsCaseOnlyTheBytesOfSureStoresAndNeverAnInventedSize(t *testing.T) {
	app := &streams.Application{
		Subtopologies: []streams.Subtopology{{Index: 0}},
		Sources:       []streams.Source{{Topic: "in"}},
		Stores:        []streams.Store{{Name: "a", Changelog: "a-changelog"}, {Name: "b", Changelog: "b-changelog", Approx: true}},
	}
	st := streamsStart{Receiver: "h1", At: 10, Parts: map[string][]int32{"in": {1}}, Instances: 2, HeldBefore: 2}
	pos := map[string][]streams.Sample{"in/1": {{At: 10, Commit: 1, End: 5}}}
	rc := streamsCaseOf(app, st, map[string][]int64{"a-changelog": {7, 100}, "b-changelog": {1, 1}}, pos, nil)
	if len(rc.Received) != 1 || rc.Received[0].Bytes != 100 || rc.Gap || len(rc.Received[0].Samples) != 1 {
		t.Fatalf("only the sure store counts: %+v", rc)
	}
	rc = streamsCaseOf(app, st, map[string][]int64{"a-changelog": {7, -1}}, pos, nil)
	if !rc.Gap || len(rc.Received) != 0 {
		t.Fatalf("an unknown size is a gap, not 0: %+v", rc)
	}
}

func TestStreamsSamplesNeedBothThePositionAndTheEnd(t *testing.T) {
	got := streamsSamplesFrom(map[int64]int64{10: 1, 20: 2, 30: 3}, map[int64]int64{20: 9, 30: 9}, 15_000)
	if len(got) != 2 || got[0].At != 20_000 || got[1].Commit != 3 {
		t.Fatalf("samples: %+v", got)
	}
}

func TestStreamsPositionsNothingReadIsNoPosition(t *testing.T) {
	if got := (&Cluster{}).streamsPositions(context.Background(), "g", []string{"t"}, 0, 1000); len(got) != 0 {
		t.Fatalf("without a collection: %v", got)
	}
	r := streamsRig(t)
	now := r.clk.Now().UnixMilli()
	if got := r.c.streamsPositions(r.ctx, "no-such-group", []string{"orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition"}, 0, now); len(got) != 0 {
		t.Fatalf("an absent key: %v", got)
	}
	if got := r.c.streamsPositions(r.ctx, "orders-enricher", []string{"no-such-topic"}, 0, now); len(got) != 0 {
		t.Fatalf("an absent topic: %v", got)
	}
}

func TestStreamsPositionsReadTheSeriesOfTheCollection(t *testing.T) {
	r := streamsRig(t)
	got := r.c.streamsPositions(r.ctx, "orders-enricher", []string{"orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition"}, 0, r.clk.Now().UnixMilli())
	n := 0
	for k, ss := range got {
		if !strings.HasPrefix(k, "orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition/") {
			t.Fatalf("key %q", k)
		}
		for _, s := range ss {
			if s.At <= 0 || s.End <= 0 {
				t.Fatalf("a sample has both the position and the end: %+v", s)
			}
		}
		n += len(ss)
	}
	if n == 0 {
		t.Fatalf("the group reads this repartition: %v", got)
	}
}

func TestStreamsCaseTheBytesOfAChangelogPartitionCountOnce(t *testing.T) {
	app := &streams.Application{
		Subtopologies: []streams.Subtopology{{Index: 0}},
		Sources:       []streams.Source{{Topic: "left"}, {Topic: "right"}},
		Stores:        []streams.Store{{Name: "a", Changelog: "a-changelog"}, {Name: "b", Changelog: "b-changelog"}},
	}
	st := streamsStart{Receiver: "h1", At: 10, Parts: map[string][]int32{"left": {1}, "right": {1}}, Instances: 2, HeldBefore: 2}
	rc := streamsCaseOf(app, st, map[string][]int64{"a-changelog": {0, 100}, "b-changelog": {0, 10}}, nil, nil)
	var total int64
	for _, r := range rc.Received {
		total += r.Bytes
	}
	if total != 110 || len(rc.Received) != 2 {
		t.Fatalf("a join reads two topics of one partition: the bytes are those of the two changelogs, once: %+v", rc.Received)
	}
}

func TestStreamsStartsChangedIsWhatCameOrWentWithin10MinutesNotBetweenTwoNeighbours(t *testing.T) {
	spans := []store.GroupSpan{
		gspan(0, tDay, "consumer", asg("h1", map[string][]int32{"in": {0, 1}}), asg("h2", map[string][]int32{"in": {2, 3}})),
		gspan(tDay, tDay+5*tMin, "consumer", asg("h1", map[string][]int32{"in": {0}}), asg("h2", map[string][]int32{"in": {2}}), asg("h3", map[string][]int32{"in": {1}}), asg("h4", map[string][]int32{"in": {3}})),
		gspan(tDay+5*tMin, 2*tDay, "consumer", asg("h1", map[string][]int32{"in": {0, 1}}), asg("h2", map[string][]int32{"in": {2}}), asg("h3", map[string][]int32{"in": {3}}), asg("h4", map[string][]int32{})),
	}
	var last streamsStart
	for _, st := range streamsStartsFrom(spans) {
		if st.At == tDay+5*tMin {
			last = st
		}
	}
	if last.At == 0 || last.Left+last.Came != 2 {
		t.Fatalf("two instances came 5 minutes before: %+v", last)
	}
}

func TestStreamsStartsAnEmptyIntervalCrossedIsAFullRestart(t *testing.T) {
	spans := []store.GroupSpan{
		gspan(0, tDay, "consumer", asg("h1", map[string][]int32{"in": {0}})),
		{From: tDay, To: tDay + tMin*20, State: "Empty", ProtocolType: "consumer"},
		gspan(tDay+tMin*20, 2*tDay, "consumer", asg("h1", map[string][]int32{"in": {0}})),
	}
	got := streamsStartsFrom(spans)
	if len(got) != 1 || got[0].HeldBefore != 0 || len(got[0].Parts["in"]) != 1 || got[0].Gap {
		t.Fatalf("nobody held the partitions while the group was empty: %+v", got)
	}
}

func TestStreamsStartsTwoInstancesOfOneIdentifierOnTwoAddressesAreTwoReceivers(t *testing.T) {
	m := func(host string, ps []int32) source.Member {
		return source.Member{ID: "m-" + host, ClientID: "app-same-StreamThread-1-consumer", ClientHost: "/" + host, Assigned: map[string][]int32{"in": ps}}
	}
	spans := []store.GroupSpan{
		gspan(0, tDay, "consumer", m("10.0.0.1", []int32{0, 1}), m("10.0.0.2", []int32{2, 3})),
		gspan(tDay, 2*tDay, "consumer", m("10.0.0.1", []int32{0, 2}), m("10.0.0.2", []int32{1, 3})),
	}
	got := streamsStartsFrom(spans)
	if len(got) != 2 || got[0].Receiver == got[1].Receiver {
		t.Fatalf("the receiver carries its address: %+v", got)
	}
}

func TestStreamsSizesOfReadsTheTopicsAskedInOneReading(t *testing.T) {
	r := streamsRig(t)
	now := r.clk.Now().UnixMilli() / 1000
	topics := []string{"orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition", "orders"}
	got := r.c.streamsSizesOf(r.ctx, topics, now-86400, now)
	if len(got["orders"]) == 0 || len(got) > 2 {
		t.Fatalf("sizes: %v", got)
	}
	if only := r.c.streamsSizesOf(r.ctx, []string{"orders"}, now-86400, now); len(only) != 1 {
		t.Fatalf("only what is asked: %v", only)
	}
}

// Three instances then two: one left, which is a third of the instances and not half of the two that remain.
func TestStreamsStartsCountTheInstancesOfTheLargerSide(t *testing.T) {
	spans := []store.GroupSpan{
		gspan(0, tDay, "consumer", asg("h1", map[string][]int32{"in": {0}}), asg("h2", map[string][]int32{"in": {1}}), asg("h3", map[string][]int32{"in": {2}})),
		gspan(tDay, 2*tDay, "consumer", asg("h1", map[string][]int32{"in": {0, 1}}), asg("h2", map[string][]int32{"in": {2}})),
	}
	got := streamsStartsFrom(spans)
	if len(got) == 0 || got[0].Instances != 3 || got[0].Left+got[0].Came != 1 {
		t.Fatalf("starts: %+v", got)
	}
}

// The identities are read for the intervals of the window and the one before it, not for all the older ones.
func TestStreamsChangedAroundReadsOnlyTheIntervalsOfTheWindow(t *testing.T) {
	var spans []store.GroupSpan
	for i := 0; i < 40; i++ {
		spans = append(spans, gspan(int64(i)*tDay, int64(i+1)*tDay, "consumer", asg("h1", map[string][]int32{"in": {0}})))
	}
	spans = append(spans, gspan(40*tDay, 41*tDay, "consumer", asg("h1", map[string][]int32{"in": {0}}), asg("h2", map[string][]int32{"in": {1}})))
	reads := 0
	left, came := streamsChangedAroundWith(spans, 40, func(s store.GroupSpan) map[string]bool { reads++; return streamsIdentities(s) })
	if left+came != 1 || reads != 3 {
		t.Fatalf("changed %d, %d reads", left+came, reads)
	}
}

// Each interval is read once for all the starts of a group, not three times by start.
func TestStreamsStartsFromReadsEachIntervalOnce(t *testing.T) {
	var spans []store.GroupSpan
	for i := 0; i < 30; i++ {
		spans = append(spans, gspan(int64(i)*tDay, int64(i+1)*tDay, "consumer", asg("h1", map[string][]int32{"in": {int32(i % 2)}}), asg("h2", map[string][]int32{"in": {int32(1 - i%2)}})))
	}
	reads := 0
	got := streamsStartsFromWith(spans, func(s store.GroupSpan) map[string]bool { reads++; return streamsIdentities(s) })
	if len(got) == 0 || reads != len(spans) {
		t.Fatalf("%d starts, %d reads of %d intervals", len(got), reads, len(spans))
	}
}
