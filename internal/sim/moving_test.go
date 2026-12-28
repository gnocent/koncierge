package sim

import (
	"context"
	"slices"
	"testing"
)

func TestMovingPresetHasMovesInProgress(t *testing.T) {
	ctx := context.Background()
	r := newVideoRun(t, VideoPar1Moving)
	r.to(r.end)
	moving, err := r.c.ReplicasMoving(ctx)
	if err != nil || len(moving) != movingParts {
		t.Fatalf("moving: %v %v", moving, err)
	}
	topo := read(t, r.c)
	for _, ref := range moving {
		p := topo.Topic(ref.Topic).Partitions[ref.Partition]
		if ref.Topic != "web.clickstream.raw.v1" || !slices.Equal(p.Adding, []int32{movingBroker}) || slices.Contains(p.ISR, movingBroker) {
			t.Errorf("%v: %+v", ref, p)
		}
	}
	for _, b := range topo.Brokers {
		if set := b.Config["follower.replication.throttled.rate"]; (b.ID == movingBroker) != (set == "2097152") {
			t.Errorf("broker %d: throttle %q", b.ID, set)
		}
	}
	// The move of the day before is over: two partitions of the refunds are on broker 9.
	on := 0
	for _, p := range topo.Topic("payments.refunded.v1").Partitions {
		if slices.Contains(p.Replicas, movingBroker) && len(p.Adding)+len(p.Removing) == 0 {
			on++
		}
	}
	if on < 2 {
		t.Errorf("%d partitions of the refunds on broker 9", on)
	}
}

func TestThrottledPresetLeavesAThrottle(t *testing.T) {
	r := newVideoRun(t, VideoPar1Throttled)
	r.to(r.end)
	if moving, err := r.c.ReplicasMoving(context.Background()); err != nil || len(moving) != 0 {
		t.Errorf("moving: %v %v", moving, err)
	}
	for _, b := range read(t, r.c).Brokers {
		if b.ID == movingBroker && b.Config["leader.replication.throttled.rate"] != "2097152" {
			t.Errorf("throttle of broker 9: %v", b.Config)
		}
	}
}
