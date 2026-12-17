package collector

import (
	"testing"

	"koncierge/internal/sim"
)

// The bytes produced into the topics are those that the brokers take in: what the topics hold adds up to bytes_in of
// the brokers, a byte a counter near (each is truncated on its own).
func TestTopicEstAddsUpToTheBytesInOfTheBrokers(t *testing.T) {
	r := newRig(t)
	r.run(40)
	topics := r.coll.Latest().Topology.Topics
	var got int64
	for _, tp := range topics {
		v, ok := lastOf(r.coll.aggTopicEst, tp.Name)
		if !ok {
			t.Fatalf("topic %q has no counter", tp.Name)
		}
		got += v
	}
	want := sum(r.estimated("bytes_in"))
	if want == 0 {
		t.Fatal("the brokers took in no bytes")
	}
	if slack := int64(len(topics) + 12); got < want-slack || got > want+slack {
		t.Errorf("the topics hold %d bytes, the brokers took in %d", got, want)
	}
}

// A compacted topic is at 0: its offsets count what compaction removed, so no bytes are told of it.
func TestTopicEstOfACompactedTopicIsZero(t *testing.T) {
	r := newRig(t)
	spec := sim.Spec{Seed: 3,
		Topics: []sim.TopicSpec{{Name: "state", Partitions: 3, RF: 3, Compact: true, RateMsgsPerSec: 90, Messages: 5000}},
		Groups: []sim.GroupSpec{{Name: "loader", Topics: []string{"state"}}},
	}
	r.coll = New(r.cfg, sim.NewSpec(spec, r.clk), r.hist, Options{Clock: r.clk})
	r.run(40)
	if sum(r.estimated("messages_in")) == 0 {
		t.Fatal("the messages of the compacted topic are not counted")
	}
	if v, ok := lastOf(r.coll.aggTopicEst, "state"); !ok || v != 0 {
		t.Errorf("state: %d bytes (written: %v), want 0 written", v, ok)
	}
}

// A topic that is deleted leaves the table: it is not written any more, and the counter is forgotten.
func TestTopicEstOfADeletedTopicIsNotWrittenAnyMore(t *testing.T) {
	r := newRig(t)
	r.run(20)
	name := r.coll.Latest().Topology.Topics[0].Name
	if _, ok := lastOf(r.coll.aggTopicEst, name); !ok {
		t.Fatalf("topic %q has no counter", name)
	}
	if err := r.sim.DeleteTopic(name); err != nil {
		t.Fatal(err)
	}
	r.run(4) // two captures of the topology: the topic is no longer in the routes
	at, _, _ := r.coll.aggTopicEst.Last(name)
	r.run(10)
	if again, _, _ := r.coll.aggTopicEst.Last(name); again != at {
		t.Errorf("topic %q written at %d, again at %d", name, at, again)
	}
	r.coll.bufMu.Lock()
	_, kept := r.coll.topicEst[name]
	r.coll.bufMu.Unlock()
	if kept {
		t.Errorf("topic %q is still counted", name)
	}
}
