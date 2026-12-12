package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/source"
)

type opinionSource interface {
	TotalOpinion(ctx context.Context, topo *source.Topology) (int, int32, bool, error)
}

// The preset partial reads whole for ten seconds, then lacks for good the topics payments, audit-log and hot-events and
// the half of clickstream; the other brokers know the whole cluster. The simulator that is not wrapped has no opinion.
func TestThePresetPartialLacksPartOfItsReadingForGood(t *testing.T) {
	c, clk := preset(t, "partial")
	p := NewPartial(c)
	ctx := context.Background()
	whole := read(t, c).Counts()
	first, err := p.Topology(ctx)
	if err != nil || first.Counts() != whole {
		t.Fatalf("the first reading: %v %+v, want %+v", err, first.Counts(), whole)
	}
	clk.Advance(9 * time.Second)
	if got, _ := p.Topology(ctx); got.Counts() != whole {
		t.Fatalf("at nine seconds: %+v", got.Counts())
	}
	for _, after := range []time.Duration{time.Second, time.Minute, 48 * time.Hour} {
		clk.Advance(after)
		got, err := p.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		gc := got.Counts()
		if gc.Topics != whole.Topics-3 || gc.Partitions != whole.Partitions-16 {
			t.Fatalf("after %s: %d topics, %d partitions, whole %d and %d", after, gc.Topics, gc.Partitions, whole.Topics, whole.Partitions)
		}
		for _, name := range []string{"payments", "audit-log", "hot-events"} {
			if got.Topic(name) != nil {
				t.Errorf("%s is read", name)
			}
		}
		if tp := got.Topic("clickstream"); tp == nil || len(tp.Partitions) != 6 || len(got.Topic("orders").Partitions) != 6 {
			t.Errorf("clickstream: %+v", tp)
		}
		for _, rs := range got.ReplicaSizes {
			if tp := got.Topic(rs.Topic); tp == nil || int(rs.Partition) >= len(tp.Partitions) {
				t.Fatalf("a size of a replica that is not read: %+v", rs)
			}
		}
		// The others say what the cluster holds.
		n, from, ok, err := p.TotalOpinion(ctx, got)
		if err != nil || !ok || n != whole.Partitions || from == 0 {
			t.Errorf("total: %d %d %v %v", n, from, ok, err)
		}
		ops, err := p.TopicsOpinions(ctx, got, []string{"payments", "clickstream", "ghost"}, 2, nil)
		if err != nil || len(ops) != 2 || ops[0].Broker == ops[1].Broker {
			t.Fatalf("opinions: %+v %v", ops, err)
		}
		if v := ops[0].Topics["payments"]; !v.Known || v.Partitions != 3 {
			t.Errorf("payments: %+v", v)
		}
		if v := ops[0].Topics["clickstream"]; !v.Known || v.Partitions != 12 {
			t.Errorf("clickstream: %+v", v)
		}
		if v := ops[0].Topics["ghost"]; v.Known || v.Err != nil {
			t.Errorf("ghost: %+v", v)
		}
	}

	// A simulator that is not wrapped reads whole and gives no opinion.
	if _, ok := any(c).(opinionSource); ok {
		t.Error("the simulator gives a second opinion")
	}
	small, sclk := preset(t, "small")
	sclk.Advance(time.Hour)
	if got := read(t, small).Counts(); got != whole {
		t.Errorf("small: %+v", got)
	}
}
