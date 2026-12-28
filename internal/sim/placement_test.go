package sim

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// A move takes the time of its copy at the rate of the throttle, and then the
// replicas that leave are gone.
func TestMoveFollowsTheThrottle(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	c := NewSpec(Spec{Racks: []string{"a", "b", "c"}, MachinesPerRack: 1, BrokersPerMachine: 2, Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 3, RateMsgsPerSec: 1000, MsgBytes: 1000, Age: time.Hour}}}, clk)
	ctx := context.Background()
	topo, err := c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := topo.Topic("t").Partitions[0]
	from := slices.Clone(p.Replicas)
	var to []int32
	for _, b := range topo.Brokers {
		if !slices.Contains(from, b.ID) && b.Rack == rackOf(topo, from[0]) {
			to = []int32{b.ID, from[1], from[2]}
		}
	}
	if to == nil {
		t.Fatal("no broker free in the rack")
	}
	if err := c.ThrottleBrokers(ctx, []int32{to[0]}, 1<<20); err != nil {
		t.Fatal(err)
	}
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	refused, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: ref, Replicas: to}})
	if err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	moving, err := c.ReplicasMoving(ctx)
	if err != nil || !slices.Equal(moving, []source.PartitionRef{ref}) {
		t.Fatalf("moving %v, %v", moving, err)
	}
	// 3.6 GiB at 1 MiB/s: an hour's worth of 1,000 messages of 1,000 bytes.
	clk.Advance(time.Minute)
	if moving, _ = c.ReplicasMoving(ctx); len(moving) != 1 {
		t.Errorf("finished within a minute: %v", moving)
	}
	clk.Advance(2 * time.Hour)
	if moving, _ = c.ReplicasMoving(ctx); len(moving) != 0 {
		t.Errorf("still moving: %v", moving)
	}
	topo, _ = c.Topology(ctx)
	if got := topo.Topic("t").Partitions[0].Replicas; !slices.Equal(got, to) {
		t.Errorf("replicas %v, want %v", got, to)
	}
}

func rackOf(topo *source.Topology, id int32) string {
	for _, b := range topo.Brokers {
		if b.ID == id {
			return b.Rack
		}
	}
	return ""
}

func TestCancelGoesBack(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	c := NewSpec(Spec{Racks: []string{"a", "b", "c"}, MachinesPerRack: 1, BrokersPerMachine: 2, Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 3, RateMsgsPerSec: 1000, MsgBytes: 1000, Age: time.Hour}}}, clk)
	ctx := context.Background()
	topo, _ := c.Topology(ctx)
	from := slices.Clone(topo.Topic("t").Partitions[0].Replicas)
	var free int32 = -1
	for _, b := range topo.Brokers {
		if !slices.Contains(from, b.ID) {
			free = b.ID
		}
	}
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	if _, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: ref, Replicas: []int32{free, from[1], from[2]}}}); err != nil {
		t.Fatal(err)
	}
	refused, err := c.ReplicasCancel(ctx, []source.PartitionRef{ref})
	if err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	topo, _ = c.Topology(ctx)
	p := topo.Topic("t").Partitions[0]
	// As Kafka: the same brokers, the one that was leaving last.
	if !slices.Equal(p.Replicas, []int32{from[1], from[2], from[0]}) || len(p.Adding)+len(p.Removing) != 0 {
		t.Errorf("after: %+v", p)
	}
	if refused, _ = c.ReplicasCancel(ctx, []source.PartitionRef{ref}); len(refused) != 1 {
		t.Errorf("nothing to cancel: %v", refused)
	}
}

func TestReorderAndElect(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	c := NewSpec(Spec{Racks: []string{"a", "b", "c"}, MachinesPerRack: 1, BrokersPerMachine: 1, Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 3, RateMsgsPerSec: 10, MsgBytes: 100, Age: time.Hour}}}, clk)
	ctx := context.Background()
	topo, _ := c.Topology(ctx)
	p := topo.Topic("t").Partitions[0]
	to := []int32{p.Replicas[1], p.Replicas[0], p.Replicas[2]}
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	if refused, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: ref, Replicas: to}}); err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	if moving, _ := c.ReplicasMoving(ctx); len(moving) != 0 {
		t.Errorf("an order costs no copy: %v", moving)
	}
	topo, _ = c.Topology(ctx)
	if got := topo.Topic("t").Partitions[0]; !slices.Equal(got.Replicas, to) || got.Leader != p.Leader {
		t.Errorf("after the order: %+v", got)
	}
	if refused, err := c.LeadersElect(ctx, []source.PartitionRef{ref}); err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	topo, _ = c.Topology(ctx)
	if got := topo.Topic("t").Partitions[0]; got.Leader != to[0] {
		t.Errorf("leader %d, want %d", got.Leader, to[0])
	}
}

func TestThrottleIsAConfiguration(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	c := NewSpec(Spec{Racks: []string{"a"}, MachinesPerRack: 1, BrokersPerMachine: 3, Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 1, RateMsgsPerSec: 1, MsgBytes: 1}}}, clk)
	ctx := context.Background()
	if err := c.ThrottleBrokers(ctx, []int32{1}, 1000); err != nil {
		t.Fatal(err)
	}
	if err := c.ThrottleTopics(ctx, map[string]source.TopicThrottle{"t": {Leader: "0:1", Follower: "0:2"}}); err != nil {
		t.Fatal(err)
	}
	topo, _ := c.Topology(ctx)
	if v := topo.Brokers[0].Config["leader.replication.throttled.rate"]; v != "1000" {
		t.Errorf("rate %q", v)
	}
	if v := topo.Topic("t").Config["follower.replication.throttled.replicas"]; v != "0:2" {
		t.Errorf("replicas %q", v)
	}
	if err := c.ThrottleBrokers(ctx, []int32{1}, 0); err != nil {
		t.Fatal(err)
	}
	if err := c.ThrottleTopics(ctx, map[string]source.TopicThrottle{"t": {}}); err != nil {
		t.Fatal(err)
	}
	topo, _ = c.Topology(ctx)
	if _, set := topo.Brokers[0].Config["leader.replication.throttled.rate"]; set {
		t.Errorf("rate left: %v", topo.Brokers[0].Config)
	}
	if _, set := topo.Topic("t").Config["leader.replication.throttled.replicas"]; set {
		t.Errorf("replicas left: %v", topo.Topic("t").Config)
	}
}

// moveSpec is one partition of an hour of 1,000 messages of 1,000 bytes
// (3.6 GB, 3 minutes at the 20 MiB/s of a copy), on six brokers: its
// replicas, then the free brokers.
func moveSpec(t *testing.T) (*Cluster, *clock.Manual, []int32, []int32) {
	t.Helper()
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	c := NewSpec(Spec{Racks: []string{"a", "b", "c"}, MachinesPerRack: 1, BrokersPerMachine: 2, Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 3, RateMsgsPerSec: 1000, MsgBytes: 1000, Age: time.Hour}}}, clk)
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	from := slices.Clone(topo.Topic("t").Partitions[0].Replicas)
	var free []int32
	for _, b := range topo.Brokers {
		if !slices.Contains(from, b.ID) {
			free = append(free, b.ID)
		}
	}
	return c, clk, from, free
}

// A cancellation that removes the leader, an added replica, elects another.
func TestCancelReelectsTheLeader(t *testing.T) {
	c, clk, from, free := moveSpec(t)
	ctx := context.Background()
	must(t, c.ThrottleBrokers(ctx, free[1:2], 1<<20))
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	if refused, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: ref, Replicas: []int32{free[0], free[1], from[2]}}}); err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	clk.Advance(5 * time.Minute) // free[0] has copied, free[1] has not
	if refused, err := c.LeadersElect(ctx, []source.PartitionRef{ref}); err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	if p := read(t, c).Topic("t").Partitions[0]; p.Leader != free[0] {
		t.Fatalf("not led by the added replica: %+v", p)
	}
	if refused, err := c.ReplicasCancel(ctx, []source.PartitionRef{ref}); err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	topo := read(t, c)
	p := topo.Topic("t").Partitions[0]
	if !slices.Contains(p.ISR, p.Leader) || !slices.Contains(from, p.Leader) {
		t.Errorf("after the cancellation: %+v", p)
	}
	checkISRInvariants(t, topo)
}

// A step may call the actions that read the time, ReplicasMove among them.
func TestAStepMayMoveReplicas(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	done := make(chan error, 1)
	c := NewSpec(Spec{
		Topics: []TopicSpec{{Name: "t", Assignment: [][]int32{{1, 5}}, RateMsgsPerSec: 10_000}}, // half an hour of copy
		Script: Script{{After: time.Minute, Do: func(c *Cluster) {
			ctx := context.Background()
			refused, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: ref, Replicas: []int32{1, 9}}})
			if err == nil && len(refused) > 0 {
				err = refused[ref]
			}
			if err == nil {
				_, err = c.ReplicasMoving(ctx)
			}
			done <- err
		}}},
	}, clk)
	clk.Advance(2 * time.Minute)
	go c.Topology(context.Background())
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the step is stuck")
	}
	if moving, err := c.ReplicasMoving(context.Background()); err != nil || !slices.Equal(moving, []source.PartitionRef{ref}) {
		t.Errorf("moving %v, %v", moving, err)
	}
}

// A move follows the changes of the throttle while it copies.
func TestMoveFollowsAChangedThrottle(t *testing.T) {
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	ctx := context.Background()
	t.Run("raised", func(t *testing.T) {
		c, clk, from, free := moveSpec(t)
		must(t, c.ThrottleBrokers(ctx, free[:1], 1<<20))
		if _, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: ref, Replicas: []int32{free[0], from[1], from[2]}}}); err != nil {
			t.Fatal(err)
		}
		clk.Advance(10 * time.Minute) // a sixth of an hour at 1 MiB/s
		must(t, c.ThrottleBrokers(ctx, free[:1], 100<<20))
		clk.Advance(5 * time.Minute) // the rest at 20 MiB/s, under three minutes
		if moving, _ := c.ReplicasMoving(ctx); len(moving) != 0 {
			t.Errorf("still moving: %v", moving)
		}
	})
	t.Run("lowered", func(t *testing.T) {
		c, clk, from, free := moveSpec(t)
		if _, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: ref, Replicas: []int32{free[0], from[1], from[2]}}}); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Minute)
		must(t, c.ThrottleBrokers(ctx, free[:1], 1<<20))
		clk.Advance(5 * time.Minute)
		if moving, _ := c.ReplicasMoving(ctx); len(moving) != 1 {
			t.Errorf("finished at the old rate: %v", moving)
		}
	})
}

// A new replica whose broker goes down keeps what it copied and, back,
// copies the rest before it joins the ISR.
func TestNewReplicaBackCopiesTheRest(t *testing.T) {
	c, clk, from, free := moveSpec(t)
	ctx := context.Background()
	must(t, c.ThrottleBrokers(ctx, free[:1], 1<<20))
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	if _, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: ref, Replicas: []int32{free[0], from[1], from[2]}}}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(10 * time.Minute)
	must(t, c.BrokerDown(free[0]))
	clk.Advance(5 * time.Minute)
	must(t, c.BrokerUp(free[0]))
	var arriving, full int64
	for _, r := range read(t, c).ReplicaSizes {
		if r.Broker == free[0] {
			arriving = r.Size
		} else {
			full = r.Size
		}
	}
	if arriving == 0 || arriving > full/4 {
		t.Errorf("back with %d of %d", arriving, full)
	}
	clk.Advance(time.Minute)
	if moving, _ := c.ReplicasMoving(ctx); len(moving) != 1 {
		t.Errorf("finished without copying: %v", moving)
	}
	clk.Advance(2 * time.Hour)
	if moving, _ := c.ReplicasMoving(ctx); len(moving) != 0 {
		t.Errorf("still moving: %v", moving)
	}
}

// A cancel whose ISR holds only replicas that arrive is refused as Kafka does without unclean elections, with its text; one with
// nothing in progress is refused with the code and no text.
func TestCancelRefusesAnUncleanRevertAndNothingMoving(t *testing.T) {
	c := validCluster()
	ctx := context.Background()
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	topo, _ := c.Topology(ctx)
	p := topo.Topic("t").Partitions[0]
	to := append([]int32{}, p.Replicas...)
	for _, b := range topo.Brokers {
		if !slices.Contains(p.Replicas, b.ID) {
			to[len(to)-1] = b.ID
			break
		}
	}
	if err := c.Reassign("t", 0, to); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.byName["t"].parts[0].isr = slices.Clone(c.byName["t"].parts[0].isr[:0])
	c.byName["t"].parts[0].isr = append(c.byName["t"].parts[0].isr, to[len(to)-1])
	c.mu.Unlock()
	out, err := c.ReplicasCancel(ctx, []source.PartitionRef{ref})
	var r *kafkaclient.Refusal
	if err != nil || !errors.As(out[ref], &r) || r.Code != "INVALID_REPLICA_ASSIGNMENT" || r.Text == "" {
		t.Fatalf("%v %v", err, out)
	}
	c.mu.Lock()
	c.byName["t"].parts[0].move = nil
	c.mu.Unlock()
	out, _ = c.ReplicasCancel(ctx, []source.PartitionRef{ref})
	if !errors.As(out[ref], &r) || r.Code != "NO_REASSIGNMENT_IN_PROGRESS" || r.Text != "" {
		t.Errorf("%v", out)
	}
}

// The throttle is that of a broker: the new replicas it copies share it, and
// the others take back what one of them leaves.
func TestThrottleIsSharedByTheCopiesOfABroker(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
	c := NewSpec(Spec{Racks: []string{"a"}, MachinesPerRack: 1, BrokersPerMachine: 2, Topics: []TopicSpec{{Name: "t", Partitions: 2, RF: 1, RateMsgsPerSec: 1000, MsgBytes: 1000, Age: time.Hour}}}, clk)
	topo := read(t, c)
	first := topo.Topic("t").Partitions[0].Replicas[0]
	var to int32
	for _, b := range topo.Brokers {
		if b.ID != first {
			to = b.ID
		}
	}
	// Both partitions on the broker that does not take them.
	if _, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: source.PartitionRef{Topic: "t", Partition: 1}, Replicas: []int32{first}}}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Hour)
	const rate = 1 << 20
	must(t, c.ThrottleBrokers(ctx, []int32{to}, rate))
	var size [2]float64 // bytes to copy: the size of the partition when it was moved
	move := func(p int32) {
		t.Helper()
		for _, r := range read(t, c).ReplicaSizes {
			if r.Partition == p {
				size[p] = float64(r.Size)
			}
		}
		refused, err := c.ReplicasMove(ctx, []source.Move{{PartitionRef: source.PartitionRef{Topic: "t", Partition: p}, Replicas: []int32{to}}})
		if err != nil || len(refused) != 0 {
			t.Fatal(err, refused)
		}
	}
	// A copy is reported as its share of a partition that goes on growing.
	copied := func() (n float64) {
		var arriving, full [2]float64
		for _, r := range read(t, c).ReplicaSizes {
			if r.Broker == to {
				arriving[r.Partition] = float64(r.Size)
			} else {
				full[r.Partition] = float64(r.Size)
			}
		}
		return arriving[0]/full[0]*size[0] + arriving[1]/full[1]*size[1]
	}
	move(0)
	clk.Advance(10 * time.Minute)
	move(1)
	clk.Advance(10 * time.Minute)
	if got, want := copied(), float64(rate*1200); got < 0.99*want || got > 1.01*want {
		t.Errorf("copied %.0f in 20 minutes, want %.0f", got, want)
	}
	// Both are done once their bytes went through at the rate of the broker, the second one alone after the first.
	total := time.Duration((size[0] + size[1]) / rate * float64(time.Second))
	clk.Advance(total - 20*time.Minute - time.Minute)
	if moving, _ := c.ReplicasMoving(ctx); len(moving) != 1 {
		t.Errorf("a minute early: %v", moving)
	}
	clk.Advance(2 * time.Minute)
	if moving, _ := c.ReplicasMoving(ctx); len(moving) != 0 {
		t.Errorf("still moving: %v", moving)
	}
}
