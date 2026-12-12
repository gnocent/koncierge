package clusters

import (
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

func distBrokers(n int, racks int) []source.Broker {
	var out []source.Broker
	for i := 1; i <= n; i++ {
		b := source.Broker{ID: int32(i)}
		if racks > 0 {
			b.Rack = string(rune('a' + (i-1)%racks))
		}
		out = append(out, b)
	}
	return out
}

func distTopic(name string, parts int, brokers int, rf int) *source.Topic {
	tp := &source.Topic{Name: name}
	for p := 0; p < parts; p++ {
		var reps []int32
		for r := 0; r < rf; r++ {
			reps = append(reps, int32((p+r)%brokers+1))
		}
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(p), Leader: reps[0], Replicas: reps})
	}
	return tp
}

func distAxisOf(d *distribution, key string) distAxis {
	for _, a := range d.Axes {
		if a.Key == key {
			return a
		}
	}
	return distAxis{}
}

func loadsOf(msg ...float64) []diag.PartitionLoad {
	var out []diag.PartitionLoad
	for i, m := range msg {
		out = append(out, diag.PartitionLoad{Topic: "t", Partition: int32(i), Leader: -1, Size: int64(m * 100), MsgIn: m, BytesIn: m * 10, MsgOut: -1, Lag: -1})
	}
	return out
}

// One partition that takes ten times the median is red on the produced axis, and the axis names it.
func TestDistributionNamesTheHeaviestPartitionAndJudgesTheSkew(t *testing.T) {
	d := distributionOf(distInput{Topic: distTopic("t", 6, 6, 3), Brokers: distBrokers(6, 3), Loads: loadsOf(10, 10, 10, 10, 10, 100)})
	a := distAxisOf(d, "produced")
	if a.Skew == nil || *a.Skew != 10 || a.Top != "5" || a.Level != "red" || a.Reference != 10 {
		t.Errorf("produced: %+v", a)
	}
	if got := distAxisOf(d, "read"); got.Level != "none" || got.Note != "unmeasured" {
		t.Errorf("read, nothing measured: %+v", got)
	}
	if got := distAxisOf(d, "size"); got.Level != "red" {
		t.Errorf("size follows: %+v", got)
	}
	orange := distributionOf(distInput{Topic: distTopic("t", 6, 6, 3), Brokers: distBrokers(6, 3), Loads: loadsOf(10, 10, 10, 10, 10, 25)})
	if a := distAxisOf(orange, "produced"); a.Level != "orange" {
		t.Errorf("x2.5: %+v", a)
	}
}

// A topic of three partitions on twelve brokers is not at fault because one broker holds one of them: the fair share is 1.
func TestDistributionFairShareOfASmallTopicIsNotOrange(t *testing.T) {
	tp := &source.Topic{Name: "t"}
	for p := int32(0); p < 3; p++ {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: p, Leader: 3*p + 1, Replicas: []int32{3*p + 1, 3*p + 2, 3*p + 3}})
	}
	d := distributionOf(distInput{Topic: tp, Brokers: distBrokers(12, 3), Loads: loadsOf(1, 1, 1)})
	for _, k := range []string{"leaders_by_broker", "replicas_by_broker", "replicas_by_rack"} {
		if a := distAxisOf(d, k); a.Level != "ok" {
			t.Errorf("%s: %+v", k, a)
		}
	}
	if a := distAxisOf(d, "leaders_by_broker"); a.Reference != 1 || len(a.Values) != 12 {
		t.Errorf("leaders: %+v", a)
	}
	if d.Concentrated {
		t.Errorf("3 partitions are fewer than 12 brokers")
	}
}

// All the leaders on two brokers of twelve, 24 partitions: the fair share is 2, the heaviest broker leads 12.
func TestDistributionLeadersOnFewBrokersAreRedAndTheTopicIsConcentrated(t *testing.T) {
	tp := &source.Topic{Name: "t"}
	for p := 0; p < 24; p++ {
		l := int32(p%2 + 1)
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(p), Leader: l, Replicas: []int32{l, 3, 4}})
	}
	d := distributionOf(distInput{Topic: tp, Brokers: distBrokers(12, 3), Loads: nil})
	if a := distAxisOf(d, "leaders_by_broker"); a.Level != "red" || *a.Skew != 6 {
		t.Errorf("leaders: %+v", a)
	}
	if !d.Concentrated {
		t.Errorf("held by 4 brokers of 12: concentrated")
	}
}

// A median of zero is not divided: one partition carries it all, or there is nothing to spread.
func TestDistributionMedianZero(t *testing.T) {
	d := distributionOf(distInput{Topic: distTopic("t", 4, 4, 1), Brokers: distBrokers(4, 0), Loads: loadsOf(0, 0, 0, 9)})
	if a := distAxisOf(d, "produced"); a.Level != "none" || a.Note != "one_carries_all" || a.Top != "3" || a.Skew != nil {
		t.Errorf("one carries all: %+v", a)
	}
	d = distributionOf(distInput{Topic: distTopic("t", 4, 4, 1), Brokers: distBrokers(4, 0), Loads: loadsOf(0, 0, 0, 0)})
	if a := distAxisOf(d, "produced"); a.Note != "nothing_to_spread" {
		t.Errorf("nothing: %+v", a)
	}
	if a := distAxisOf(d, "replicas_by_rack"); a.Key != "" {
		t.Errorf("no racks, no rack axis: %+v", a)
	}
}

func TestDistributionPreferredLeaders(t *testing.T) {
	tp := &source.Topic{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}},
		{ID: 1, Leader: 1, Replicas: []int32{2, 1}},
		{ID: 2, Leader: -1, Replicas: []int32{2, 1}},
	}}
	d := distributionOf(distInput{Topic: tp, Brokers: distBrokers(2, 0)})
	if p := d.Preferred; p == nil || p.Led != 1 || p.Of != 2 || p.AwayCount != 1 || p.Away[0] != (distAway{Partition: 1, Preferred: 2, Leader: 1}) {
		t.Errorf("preferred: %+v", p)
	}
}

// The read and the lag sum the groups of the topic, a share group not counted.
func TestDistributionLoadsSumTheGroupsAndIgnoreAShareGroup(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{*distTopic("t", 1, 1, 1)},
		Groups: []source.Group{{Name: "a"}, {Name: "b"}, {Name: "s", Type: "share"}},
	}
	snap := &collector.Snapshot{
		Previous: &source.OffsetsSample{At: 0, End: map[string]map[int32]int64{"t": {0: 0}}, Commits: map[string]map[string]map[int32]int64{"a": {"t": {0: 0}}, "b": {"t": {0: 0}}, "s": {"t": {0: 0}}}},
		Offsets:  &source.OffsetsSample{At: 10000, End: map[string]map[int32]int64{"t": {0: 1000}}, Commits: map[string]map[string]map[int32]int64{"a": {"t": {0: 100}}, "b": {"t": {0: 300}}, "s": {"t": {0: 900}}}},
	}
	in := loadInputsOf(topo, snap, map[string]float64{source.PartitionKey("t", 0): 5})
	got := diag.PartitionLoads(topo, in, nil)[0]
	if got.MsgOut != 40 || got.Lag != 1600 || got.MsgIn != 5 {
		t.Errorf("load: %+v", got)
	}
}
