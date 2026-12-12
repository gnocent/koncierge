package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestPessimisticPreset(t *testing.T) {
	if testing.Short() {
		t.Skip("builds 100,000 partitions")
	}
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	c, err := New("pessimistic", clk)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	topo, err := c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	counts := topo.Counts()
	if counts.Partitions < 100_000 || counts.Topics != 25_000 || counts.Groups != 4_000 {
		t.Fatalf("counts: %+v", counts)
	}
	biggest := 0
	for _, tp := range topo.Topics {
		biggest = max(biggest, len(tp.Partitions))
	}
	if biggest != 1200 {
		t.Errorf("biggest topic: %d partitions", biggest)
	}

	// Every partition produces enough for a difference of 3 bytes, and the
	// offsets never go back through the bursts.
	before, err := c.Offsets(ctx, topo.TopicNames(), nil)
	if err != nil {
		t.Fatal(err)
	}
	slowest, fastest := int64(1)<<62, int64(0)
	for range 40 {
		clk.Advance(15 * time.Second)
		s, err := c.Offsets(ctx, topo.TopicNames(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for topic, parts := range s.End {
			for p, end := range parts {
				d := end - before.End[topic][p]
				if d < 0 {
					t.Fatalf("%s/%d went back by %d", topic, p, -d)
				}
				slowest, fastest = min(slowest, d), max(fastest, d)
			}
		}
		before = s
	}
	if slowest*20 > fastest {
		t.Errorf("no burst: differences from %d to %d", slowest, fastest)
	}
	if want := int64(1 << 13); fastest < want {
		t.Errorf("fastest difference %d: a series would stay under 3 bytes", fastest)
	}
}

func TestChurnScript(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	spec := smallSpec()
	spec.Script = churnScript(2 * time.Hour)
	c := NewSpec(spec, clk)
	ctx := context.Background()
	has := func(name string) bool {
		topo, err := c.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, tp := range topo.Topics {
			if tp.Name == name {
				return true
			}
		}
		return false
	}
	if has("tmp.churn.00000") {
		t.Error("a topic before its time")
	}
	clk.Advance(11 * time.Minute)
	if !has("tmp.churn.00000") {
		t.Error("the topic was not created")
	}
	clk.Advance(61 * time.Minute)
	if has("tmp.churn.00000") {
		t.Error("the topic was not deleted")
	}
}

func TestCommitEvery(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC))
	spec := smallSpec()
	spec.Groups = []GroupSpec{{Name: "batch", Topics: []string{"clickstream"}, CommitEvery: time.Minute}}
	c := NewSpec(spec, clk)
	ctx := context.Background()
	commit := func() int64 {
		s, err := c.Offsets(ctx, nil, []string{"batch"})
		if err != nil {
			t.Fatal(err)
		}
		return s.Commits["batch"]["clickstream"][0]
	}
	first := commit()
	clk.Advance(20 * time.Second)
	if got := commit(); got != first {
		t.Errorf("committed within the minute: %d, then %d", first, got)
	}
	clk.Advance(50 * time.Second)
	if got := commit(); got <= first {
		t.Errorf("no commit past the minute: %d, then %d", first, got)
	}
}

// The preset pessimistic10 is the cluster the load pass builds with a scale of 10: a server that runs on the
// history that pass left finds the topics, the partitions and the groups it holds.
func TestThePresetOfATenthIsTheClusterOfTheScaledPass(t *testing.T) {
	want, err := Preset("pessimistic")
	if err != nil {
		t.Fatal(err)
	}
	if want, err = Scaled(want, 10); err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	a := NewSpec(want, clk)
	b, err := New("pessimistic10", clk)
	if err != nil {
		t.Fatal(err)
	}
	ta, err := a.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tb, err := b.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ta.ClusterID != tb.ClusterID || ta.Counts() != tb.Counts() {
		t.Fatalf("the two clusters differ: %q %+v, %q %+v", ta.ClusterID, ta.Counts(), tb.ClusterID, tb.Counts())
	}
	if c := tb.Counts(); c.Topics < 2400 || c.Topics > 2600 || c.Groups != 400 {
		t.Errorf("a tenth of pessimistic: %+v", c)
	}
	for i := range ta.Topics {
		if ta.Topics[i].Name != tb.Topics[i].Name || len(ta.Topics[i].Partitions) != len(tb.Topics[i].Partitions) {
			t.Fatalf("topic %d differs: %s (%d), %s (%d)", i, ta.Topics[i].Name, len(ta.Topics[i].Partitions), tb.Topics[i].Name, len(tb.Topics[i].Partitions))
		}
	}
	if _, err := Scaled(smallSpec(), 10); err == nil {
		t.Error("a preset that is not generated was scaled")
	}
}
