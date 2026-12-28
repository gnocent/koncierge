package collector

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// pairLag gives the live lag of a group on a topic.
func (r *rig) pairLag(group, topic string) diag.GroupLag {
	r.t.Helper()
	for _, g := range r.coll.Live().Lags {
		if g.Group == group && g.Topic == topic {
			return g
		}
	}
	r.t.Fatalf("no lag for %s on %s", group, topic)
	return diag.GroupLag{}
}

// The messages the retention deleted before they were read are counted partition by partition and summed by pair: the
// lag keeps them, as Kafka counts them. A partition without a position counts for nothing.
func TestLostMessagesAreCountedPerPartition(t *testing.T) {
	r := newRig(t)
	r.run(1)
	at := r.clk.Now().UnixMilli()
	parts := map[int32]int64{0: 150, 1: 150, 2: 150}
	begin := map[int32]int64{0: 100, 1: 100, 2: 100}
	r.coll.feed(&source.OffsetsSample{At: at, End: map[string]map[int32]int64{"t": parts}, Start: map[string]map[int32]int64{"t": begin},
		Commits: map[string]map[string]map[int32]int64{
			"behind": {"t": {0: 40}},
			"within": {"t": {1: 120}},
			"both":   {"t": {0: 40, 1: 120}},
		}}, false)
	for group, want := range map[string]struct{ lag, lost int64 }{"behind": {110, 60}, "within": {30, 0}, "both": {140, 60}} {
		g := r.pairLag(group, "t")
		if g.Lag != want.lag || g.LostMessages != want.lost || !g.LostKnown || g.Lost != (want.lost > 0) {
			t.Errorf("%s: lag %d, lost %d (known %v, flag %v), want lag %d, lost %d", group, g.Lag, g.LostMessages, g.LostKnown, g.Lost, want.lag, want.lost)
		}
	}
}

// Without the start of the log of a partition, how many messages are gone is unknown, not 0 nor the part that is read.
func TestLostIsAbsentWithoutTheStartOfTheLog(t *testing.T) {
	r := newRig(t)
	r.run(1)
	at := r.clk.Now().UnixMilli()
	r.coll.feed(&source.OffsetsSample{At: at, End: map[string]map[int32]int64{"t": {0: 150, 1: 150}}, Start: map[string]map[int32]int64{"t": {0: 100}},
		Commits: map[string]map[string]map[int32]int64{"app": {"t": {0: 40, 1: 40}}}}, false)
	g := r.pairLag("app", "t")
	if g.LostKnown || g.LostMessages != 0 || !g.Lost || g.Lag != 220 {
		t.Errorf("lag %d, lost %d (known %v, flag %v)", g.Lag, g.LostMessages, g.LostKnown, g.Lost)
	}
}

// A partition that lost its leader has no end in the reading: its last known end is kept, for the lag of the pair and for the
// partition most behind.
func TestAPartitionWithoutLeaderKeepsItsLastEndInTheLag(t *testing.T) {
	r := newRig(t)
	r.run(1)
	at := r.clk.Now().UnixMilli()
	commits := map[string]map[string]map[int32]int64{"app": {"t": {0: 100, 1: 100}}}
	r.coll.feed(&source.OffsetsSample{At: at, End: map[string]map[int32]int64{"t": {0: 150, 1: 50_100}}, Commits: commits}, false)
	r.coll.feed(&source.OffsetsSample{At: at + 30_000, End: map[string]map[int32]int64{"t": {0: 150}}, Commits: commits}, false)
	if g := r.pairLag("app", "t"); g.Lag != 50_050 || g.LagMax != 50_000 {
		t.Errorf("lag %d, most behind %d", g.Lag, g.LagMax)
	}
}
