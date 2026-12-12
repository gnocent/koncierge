package collector

import (
	"testing"

	"koncierge/internal/source"
)

type ends = map[string]map[int32]int64
type commits = map[string]map[string]map[int32]int64

// A partition that does not answer keeps its last end: a sum that falls then
// leaps would read as traffic on the curves, and a lag of 0 as a group caught up.
func TestPartialEndsKeepTheSums(t *testing.T) {
	r := newRig(t)
	at := start.UnixMilli()
	read := commits{"g": {"t": {0: 40, 1: 40}}}
	r.coll.feed(&source.OffsetsSample{At: at, End: ends{"t": {0: 100, 1: 100}}, Commits: read}, false)
	r.coll.feed(&source.OffsetsSample{At: at + 15_000, End: ends{"t": {0: 110}}, Commits: read}, false)
	if _, sum, _ := r.coll.aggTopicEnd.Last("t"); sum != 210 {
		t.Errorf("sum of the ends: %d", sum)
	}
	if _, lag, _ := r.coll.aggGroupTotal.Last("g"); lag != 130 {
		t.Errorf("lag: %d", lag)
	}
	// Nothing of the topic this time: still known, not caught up.
	r.coll.feed(&source.OffsetsSample{At: at + 30_000, End: ends{}, Commits: read}, false)
	if _, lag, _ := r.coll.aggGroupTotal.Last("g"); lag != 130 {
		t.Errorf("lag of a topic not read: %d", lag)
	}
}

// A group not read is unknown, not gone: forgetting it would end its alerts,
// and start them again at its return.
func TestUnreadGroupIsNotForgotten(t *testing.T) {
	r := newRig(t)
	at := start.UnixMilli()
	end := ends{"t": {0: 100}}
	one := commits{"g2": {"t": {0: 40}}}
	r.coll.feed(&source.OffsetsSample{At: at, End: end, Commits: commits{"g1": {"t": {0: 40}}, "g2": {"t": {0: 40}}}}, false)
	r.coll.feed(&source.OffsetsSample{At: at + 15_000, End: end, Commits: one, GroupErrors: map[string]string{"g1": "coordinator gone"}}, false)
	if r.coll.lags["g1|t"] == nil {
		t.Fatal("a group not read is forgotten")
	}
	r.coll.feed(&source.OffsetsSample{At: at + 30_000, End: end, Commits: one}, true)
	if r.coll.lags["g1|t"] == nil {
		t.Fatal("a group not listed by an incomplete reading is forgotten")
	}
	r.coll.feed(&source.OffsetsSample{At: at + 45_000, End: end, Commits: one}, false)
	if r.coll.lags["g1|t"] != nil {
		t.Error("a group gone stays")
	}
}

// A broker that does not answer has no disk reading, not an empty disk.
func TestLogDirsNotReadAreNotEmpty(t *testing.T) {
	r := newRig(t)
	r.coll.feedTopology(&source.Topology{At: start.UnixMilli(),
		Brokers:      []source.Broker{{ID: 1}, {ID: 2}},
		LogDirs:      []source.LogDir{{Broker: 1, Total: 100, Usable: 40}, {Broker: 2, Err: "no answer"}},
		ReplicaSizes: []source.ReplicaSize{{Topic: "t", Size: 7}},
	})
	if _, used, ok := r.coll.aggBrokerDisk.Last("1"); !ok || used != 60 {
		t.Errorf("broker 1: %d", used)
	}
	if _, used, ok := r.coll.aggBrokerDisk.Last("2"); ok {
		t.Errorf("broker 2 not read: %d", used)
	}
	if _, size, ok := r.coll.aggTopicBytes.Last("t"); ok {
		t.Errorf("a size short of a broker: %d", size)
	}
}

// A topic deleted and created again with fewer partitions forgets the old ones:
// their last ends would stay in its sum for good. A topic not described says
// nothing of its partitions.
func TestRecreatedTopicForgetsItsPartitions(t *testing.T) {
	r := newRig(t)
	at := start.UnixMilli()
	r.coll.feed(&source.OffsetsSample{At: at, End: ends{"t": {0: 100, 1: 100}}}, false)
	r.coll.feedTopology(&source.Topology{At: at + 5_000, Topics: []source.Topic{{Name: "t", Err: "not authorized"}}})
	r.coll.feed(&source.OffsetsSample{At: at + 15_000, End: ends{"t": {0: 110}}}, false)
	if _, sum, _ := r.coll.aggTopicEnd.Last("t"); sum != 210 {
		t.Errorf("sum after a topic not described: %d", sum)
	}
	r.coll.feedTopology(&source.Topology{At: at + 20_000, Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0}}}}})
	r.coll.feed(&source.OffsetsSample{At: at + 30_000, End: ends{"t": {0: 5}}}, false)
	if _, sum, _ := r.coll.aggTopicEnd.Last("t"); sum != 5 {
		t.Errorf("sum of the topic created again: %d", sum)
	}
}

// A topic marked undescribable is fed without partitions and keeps its last ends.
func TestUndescribableTopicIsKept(t *testing.T) {
	r := newRig(t)
	at := start.UnixMilli()
	r.coll.feed(&source.OffsetsSample{At: at, End: ends{"t": {0: 100}}}, false)
	r.coll.feedTopology(&source.Topology{At: at + 5_000, Topics: []source.Topic{{Name: "t", Err: "undescribable", Undescribable: true}}})
	r.coll.feedTopology(&source.Topology{At: at + 20_000, Topics: []source.Topic{{Name: "t", Err: "undescribable", Undescribable: true}}})
	if _, sum, _ := r.coll.aggTopicEnd.Last("t"); sum != 100 {
		t.Errorf("end: %d", sum)
	}
}

// A group ID may hold a '|', a topic name cannot: the pair splits at the last one.
func TestGroupWithABar(t *testing.T) {
	r := newRig(t)
	at := start.UnixMilli()
	r.coll.latest.Offsets = &source.OffsetsSample{At: at}
	r.coll.feed(&source.OffsetsSample{At: at, End: ends{"t": {0: 100}}, Commits: commits{"a|b": {"t": {0: 40}}}}, false)
	live := r.coll.Live().Lags
	if len(live) != 1 || live[0].Group != "a|b" || live[0].Topic != "t" || live[0].Lag != 60 {
		t.Errorf("live: %+v", live)
	}
	past, err := r.coll.AggregatesAt(r.ctx, at+600_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(past.Lags) != 1 || past.Lags[0].Group != "a|b" || past.Lags[0].Topic != "t" || past.Lags[0].Lag != 60 {
		t.Errorf("at a date: %+v", past.Lags)
	}
}

// A topic deleted and created again with an end above the old one is another log (its ID says so): the marks of the
// old one say nothing of the new, a bracket of the delay taken from them would be false. Only a fall of the end
// emptied them.
func TestRecreatedTopicDoesNotKeepTheMarksOfTheOldOne(t *testing.T) {
	r := newRig(t)
	at := start.UnixMilli()
	topo := func(id string, at int64) *source.Topology {
		return &source.Topology{At: at, Topics: []source.Topic{{Name: "t", ID: id, Partitions: []source.Partition{{ID: 0}}}}}
	}
	r.coll.feedTopology(topo("old", at))
	r.coll.feed(&source.OffsetsSample{At: at + 1_000, End: ends{"t": {0: 100}}}, false)
	r.coll.feed(&source.OffsetsSample{At: at + 16_000, End: ends{"t": {0: 110}}}, false)
	r.coll.feedTopology(topo("old", at+20_000)) // the same topic: its marks stay
	if n := len(r.coll.ends["t"].parts[0]); n != 2 {
		t.Fatalf("%d marks of the topic as it was, want 2", n)
	}
	r.coll.feedTopology(topo("new", at+30_000)) // deleted and created again, between two captures
	r.coll.feed(&source.OffsetsSample{At: at + 31_000, End: ends{"t": {0: 500}}}, false)
	if m := r.coll.ends["t"].parts[0]; len(m) != 1 || m[0].end != 500 {
		t.Errorf("marks of the topic created again: %+v, want the new end alone", m)
	}
}
