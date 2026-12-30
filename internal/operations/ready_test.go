package operations

import (
	"fmt"
	"testing"

	"koncierge/internal/source"
)

func rp(id int32, leader int32, replicas, isr []int32) source.Partition {
	return source.Partition{ID: id, Leader: leader, Replicas: replicas, ISR: isr}
}

func scopeOf(ids ...int32) map[int32]bool {
	m := map[int32]bool{}
	for _, i := range ids {
		m[i] = true
	}
	return m
}

func one(name string, min int32, parts ...source.Partition) source.Topic {
	return source.Topic{Name: name, MinISR: min, Partitions: parts}
}

// Each partition counted by what the stop does to it: the cases of the table, one partition each.
func TestReadyCountsEachCase(t *testing.T) {
	all := []int32{1, 2, 3}
	cases := []struct {
		name  string
		topic source.Topic
		scope map[int32]bool
		want  ReadyCounts
	}{
		{"nothing in the scope", one("t", 2, rp(0, 2, all, all)), scopeOf(9), ReadyCounts{}},
		{"one replica of three, minimum 2: nothing", one("t", 2, rp(0, 2, all, all)), scopeOf(1), ReadyCounts{Partitions: 1}},
		{"minimum equals the factor: acks=all refused", one("t", 3, rp(0, 2, all, all)), scopeOf(1), ReadyCounts{Partitions: 1, AcksAllRefused: 1, AcksAllTopics: 1}},
		{"two of three, minimum 2: under, a replica to come", one("t", 2, rp(0, 3, all, all)), scopeOf(1, 2), ReadyCounts{Partitions: 1, Hopeless: 1}},
		{"two of three, minimum 1: nothing", one("t", 1, rp(0, 3, all, all)), scopeOf(1, 2), ReadyCounts{Partitions: 1}},
		{"all the replicas in the scope: no replica left", one("t", 1, rp(0, 1, []int32{1, 2}, []int32{1, 2})), scopeOf(1, 2), ReadyCounts{Leaders: 1, LeadersStuck: 1, Partitions: 1, Hopeless: 1}},
		{"the others are out of sync: offline, they can come back", one("t", 1, rp(0, 1, all, []int32{1})), scopeOf(1), ReadyCounts{Leaders: 1, LeadersStuck: 1, Partitions: 1, Offline: 1}},
		{"in sync under the minimum for want of one that can come", one("t", 3, rp(0, 1, all, []int32{1, 2})), scopeOf(1), ReadyCounts{Leaders: 1, Partitions: 1, Already: 1}},
		{"under the minimum after the stop, a replica out of sync outside", one("t", 2, rp(0, 1, []int32{1, 2, 3, 4}, []int32{1, 2})), scopeOf(1), ReadyCounts{Leaders: 1, Partitions: 1, UnderMin: 1}},
		{"already offline", one("t", 1, rp(0, -1, all, nil)), scopeOf(1), ReadyCounts{Partitions: 1, Already: 1, OutOfISR: 1}},
		{"a replica of the scope out of sync", one("t", 1, rp(0, 2, all, []int32{2, 3})), scopeOf(1), ReadyCounts{Partitions: 1, OutOfISR: 1}},
		{"a reassignment onto the scope", one("t", 1, source.Partition{Leader: 2, Replicas: all, ISR: all, Adding: []int32{1}}), scopeOf(1), ReadyCounts{Partitions: 1, Reassigning: 1}},
		{"leaders and coordinators told", one("__consumer_offsets", 1, rp(0, 1, all, all)), scopeOf(1), ReadyCounts{Partitions: 1, Leaders: 1, GroupCoordinators: 1}},
		{"transaction state", one("__transaction_state", 1, rp(0, 1, all, all)), scopeOf(1), ReadyCounts{Partitions: 1, Leaders: 1, TxnCoordinators: 1}},
		{"minimum not read", one("t", 0, rp(0, 2, all, all)), scopeOf(1), ReadyCounts{Partitions: 1, Unread: 1}},
	}
	for _, c := range cases {
		got := CountReady(&source.Topology{Topics: []source.Topic{c.topic}}, c.scope)
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// No ceiling on the topics, and a topic out of the scope is not judged: the hundred and fiftieth topic counts, an unread topic
// that has no replica in the scope does not.
func TestReadyCountsMoreThanAHundredTopicsAndOutOfScope(t *testing.T) {
	all := []int32{1, 2, 3}
	tp := &source.Topology{}
	for i := range 150 {
		tp.Topics = append(tp.Topics, one(fmt.Sprintf("t%03d", i), 3, rp(0, 2, all, all)))
	}
	tp.Topics = append(tp.Topics, source.Topic{Name: "away", ConfigUnread: true, Partitions: []source.Partition{rp(0, 5, []int32{5}, []int32{5})}})
	c := CountReady(tp, scopeOf(1))
	if c.AcksAllRefused != 150 || c.AcksAllTopics != 150 || c.Unread != 0 || c.Partitions != 150 {
		t.Errorf("%+v", c)
	}
}

// A broker already stopped and still in the ISR takes no leadership over: the leader of the unit is stuck, as the table of the
// topics says, and the counts that do not look at leaders stay the same.
func TestReadyCountsAStoppedBrokerIsNoTaker(t *testing.T) {
	all := []int32{1, 2, 3}
	tp := &source.Topology{Topics: []source.Topic{one("t", 1, rp(0, 1, all, []int32{1, 2}))}}
	if c := CountReady(tp, scopeOf(1)); c.LeadersStuck != 0 || c.Leaders != 1 {
		t.Errorf("without a stopped broker: %+v", c)
	}
	c := CountReady(tp, scopeOf(1), 2)
	if c.LeadersStuck != 1 || c.Leaders != 1 || c.Partitions != 1 {
		t.Errorf("with broker 2 stopped: %+v", c)
	}
}
