package diag

import (
	"strconv"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

func outsideTopo() *source.Topology {
	return &source.Topology{
		At: 1000, MovesAt: 900,
		Brokers: []source.Broker{
			{ID: 1, Config: map[string]string{kafkaclient.LeaderThrottleRate: "100"}, ConfigAt: 500},
			{ID: 2, Config: map[string]string{kafkaclient.FollowerThrottleRate: "200"}, ConfigAt: 500},
			{ID: 3},
		},
		Topics: []source.Topic{
			{Name: "a", Partitions: []source.Partition{
				{ID: 0, Replicas: []int32{1, 2, 3}, Adding: []int32{3}, Removing: []int32{1}},
				{ID: 1, Replicas: []int32{1, 2, 3}, Adding: []int32{3}, Removing: []int32{1}},
			}},
			{Name: "b", ConfigAt: 600, Config: map[string]string{kafkaclient.LeaderThrottleReplicas: "*"}, Partitions: []source.Partition{
				{ID: 0, Replicas: []int32{1, 2, 3}}, {ID: 1, Replicas: []int32{1, 2, 3}},
			}},
			{Name: "c", ConfigAt: 600, Config: map[string]string{kafkaclient.FollowerThrottleReplicas: "0:1,1:2"}, Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2}}}},
		},
	}
}

func TestOutsideListsWhatNoJobAccountsFor(t *testing.T) {
	o := OutsideOf(outsideTopo(), nil, false)
	if o.MovePartitions != 2 || o.MoveTopics != 1 || len(o.Moves) != 1 || o.Moves[0].Parts[0].To[0] != 2 {
		t.Errorf("moves: %+v", o)
	}
	if o.ThrottleTopics != 2 || o.ThrottleReplica != 8 || o.Topics[0].Topic != "b" || !o.Topics[0].Star || o.Topics[0].Replicas != 6 || o.Topics[1].Replicas != 2 {
		t.Errorf("topics: %+v", o.Topics)
	}
	if len(o.Brokers) != 2 || o.Brokers[0].Leader != 100 || o.Brokers[1].Follower != 200 || o.ThrottleAt != 500 || o.MovesAt != 900 {
		t.Errorf("brokers: %+v at %d", o.Brokers, o.ThrottleAt)
	}
}

func TestOutsideLeavesWhatAJobAccountsFor(t *testing.T) {
	sent := map[string]bool{source.PartitionKey("a", 0): true}
	// the active job: a partition sent, even when the capture still shows it moving; its topic, its brokers
	active := OutsideJob{ID: 5, Active: true, Parts: sent, Topics: map[string]bool{"b": true}, Brokers: []int32{1}}
	o := OutsideOf(outsideTopo(), []OutsideJob{active}, false)
	if o.MovePartitions != 1 || o.Moves[0].Parts[0].Partition != 1 || o.ThrottleTopics != 1 || o.Topics[0].Topic != "c" || len(o.Brokers) != 1 || o.Brokers[0].ID != 2 {
		t.Errorf("active job: %+v", o)
	}
	// a finished job: only what it ended after the reading
	before := OutsideJob{ID: 4, Ended: 400, Parts: sent, Topics: map[string]bool{"b": true}, Brokers: []int32{1}}
	if o := OutsideOf(outsideTopo(), []OutsideJob{before}, false); o.MovePartitions != 2 || o.ThrottleTopics != 2 || len(o.Brokers) != 2 {
		t.Errorf("a job that ended before every reading explains nothing: %+v", o)
	}
	after := OutsideJob{ID: 6, Ended: 950, Parts: sent, Topics: map[string]bool{"b": true}, Brokers: []int32{1}}
	if o := OutsideOf(outsideTopo(), []OutsideJob{after}, false); o.MovePartitions != 1 || o.ThrottleTopics != 1 || len(o.Brokers) != 1 {
		t.Errorf("finished after: %+v", o)
	}
	// a topic that the job said it left stays, and says the job
	after.Left = []string{"b"}
	o = OutsideOf(outsideTopo(), []OutsideJob{after}, false)
	if o.ThrottleTopics != 2 || o.Topics[0].Topic != "b" || o.Topics[0].Job != 6 {
		t.Errorf("left: %+v", o.Topics)
	}
}

func TestOutsideLimitsAndANilReading(t *testing.T) {
	if o := OutsideOf(nil, nil, false); o.Moves == nil || o.Topics == nil || o.Brokers == nil {
		t.Error("slices must not be nil")
	}
	top := &source.Topology{At: 10}
	for i := 0; i < 30; i++ {
		tp := source.Topic{Name: "t" + strconv.Itoa(i)}
		for p := 0; p < 12; p++ {
			tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(p), Replicas: []int32{1, 2}, Adding: []int32{2}})
		}
		top.Topics = append(top.Topics, tp)
	}
	o := OutsideOf(top, nil, false)
	if o.MoveTopics != 30 || o.MovePartitions != 360 || len(o.Moves) != 20 || !o.MovesTruncated || len(o.Moves[0].Parts) != 10 || o.Moves[0].Partitions != 12 {
		t.Errorf("panel: %d %d %d %v", o.MoveTopics, o.MovePartitions, len(o.Moves), o.MovesTruncated)
	}
	o = OutsideOf(top, nil, true)
	if len(o.Moves) != 30 || o.MovesTruncated || len(o.Moves[0].Parts) != 12 {
		t.Errorf("form: %d %v", len(o.Moves), o.MovesTruncated)
	}
}

func TestOutsideOfAHundredThousandPartitionsIsFast(t *testing.T) {
	top := &source.Topology{At: 10}
	for i := 0; i < 100; i++ {
		tp := source.Topic{Name: "t" + strconv.Itoa(i)}
		for p := 0; p < 1000; p++ {
			pp := source.Partition{ID: int32(p), Replicas: []int32{1, 2, 3}}
			if p%10 == 0 {
				pp.Adding = []int32{4}
			}
			tp.Partitions = append(tp.Partitions, pp)
		}
		top.Topics = append(top.Topics, tp)
	}
	jobs := []OutsideJob{{ID: 1, Active: true, Parts: map[string]bool{}}}
	for i := 0; i < 5000; i++ {
		jobs[0].Parts[source.PartitionKey("t1", int32(i))] = true
	}
	start := time.Now()
	o := OutsideOf(top, jobs, false)
	if d := time.Since(start); d > 50*time.Millisecond*4 { // the CPUs of the VM are slow: a wide margin on the 50 ms of the plan
		t.Errorf("%v", d)
	}
	if o.MovePartitions != 10000-100 {
		t.Errorf("%d", o.MovePartitions)
	}
}

// More than 200 brokers with a rate: the list keeps 200 (a gesture takes no more), the total and the cut are said.
func TestOutsideBoundsTheBrokersAndSaysTheTotal(t *testing.T) {
	tp := &source.Topology{At: 1000}
	for i := 1; i <= 250; i++ {
		tp.Brokers = append(tp.Brokers, source.Broker{ID: int32(i), Config: map[string]string{kafkaclient.LeaderThrottleRate: "100"}, ConfigAt: 500})
	}
	o := OutsideOf(tp, nil, true)
	if len(o.Brokers) != OutsideBrokersShown || o.BrokersTotal != 250 || !o.BrokersTruncated || o.Brokers[0].ID != 1 {
		t.Errorf("%d listed, total %d, truncated %v", len(o.Brokers), o.BrokersTotal, o.BrokersTruncated)
	}
}

// A throttle that a finished job left keeps its link to the job when the capture was read after the job ended.
func TestOutsideKeepsTheJobThatLeftAThrottleAfterANewReading(t *testing.T) {
	old := OutsideJob{ID: 3, Ended: 700, Topics: map[string]bool{"b": true}, Left: []string{"b"}}  // topic b read at 600: the job ended after
	late := OutsideJob{ID: 3, Ended: 550, Topics: map[string]bool{"b": true}, Left: []string{"b"}} // ended before the reading of b
	for name, j := range map[string]OutsideJob{"ended after the reading": old, "ended before the reading": late} {
		o := OutsideOf(outsideTopo(), []OutsideJob{j}, false)
		if o.ThrottleTopics != 2 || o.Topics[0].Topic != "b" || o.Topics[0].Job != 3 {
			t.Errorf("%s: %+v", name, o.Topics)
		}
	}
}
