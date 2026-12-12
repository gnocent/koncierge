package sim

import (
	"context"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// slowdown stretches the time budgets under the race detector.
var slowdown time.Duration = 1

// TestLargePreset builds the large cluster on a manual clock and checks its
// shape and the speed of its readings (criterion 7: under 1 s each).
// Trouble clusters on a few domains, the others stay healthy.
func TestLargeTroubleIsConcentrated(t *testing.T) {
	spec, err := Preset("large")
	if err != nil {
		t.Fatal(err)
	}
	spec = spec.withDefaults()
	rng := rand.New(rand.NewPCG(uint64(spec.Seed), 7))
	groups := generateGroups(rng, *spec.Generate, generateTopics(rng, *spec.Generate))
	bad, total := map[string]int{}, map[string]int{}
	for _, g := range groups {
		domain := strings.SplitN(g.Name, ".", 2)[0]
		total[domain]++
		if g.Behaviour != CaughtUp {
			bad[domain]++
		}
	}
	for domain, n := range total {
		share := float64(bad[domain]) / float64(n)
		want := troubledDomains[domain]
		if want == 0 {
			want = 0.01
		}
		if share > want+0.1 {
			t.Errorf("%s: %.0f %% of %d groups in trouble", domain, 100*share, n)
		}
	}
	if float64(bad["iot"])/float64(total["iot"]) < 0.25 {
		t.Errorf("iot: %d of %d groups in trouble", bad["iot"], total["iot"])
	}
}

func TestLargePreset(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	begin := time.Now()
	c, err := New("large", clk)
	if err != nil {
		t.Fatal(err)
	}
	built := time.Since(begin)
	clk.Advance(15 * time.Second)

	begin = time.Now()
	topo, err := c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	topoTime := time.Since(begin)
	begin = time.Now()
	s, err := c.Offsets(ctx, topo.TopicNames(), topo.GroupNames())
	if err != nil {
		t.Fatal(err)
	}
	offsetsTime := time.Since(begin)
	t.Logf("New %s, Topology %s, Offsets %s", built.Round(time.Millisecond), topoTime.Round(time.Millisecond), offsetsTime.Round(time.Millisecond))
	if budget := time.Second * slowdown; topoTime > budget || offsetsTime > budget {
		t.Errorf("Topology %s, Offsets %s, budget %s", topoTime, offsetsTime, budget)
	}

	counts := topo.Counts()
	within := func(name string, got, want int) {
		t.Helper()
		if math.Abs(float64(got-want)) > 0.02*float64(want) {
			t.Errorf("%s: %d, want %d ± 2 %%", name, got, want)
		}
	}
	if counts.Brokers != 36 || counts.Offline != 0 || counts.UnderReplicated != 0 {
		t.Errorf("counts: %+v", counts)
	}
	within("topics", counts.Topics, 25_000)
	within("partitions", counts.Partitions, 100_000)
	within("groups", counts.Groups, 2_000)
	if counts.Replicas != 3*counts.Partitions {
		t.Errorf("replicas: %+v", counts)
	}
	hosts := map[string]int{}
	for _, b := range topo.Brokers {
		hosts[b.Host]++
	}
	if len(hosts) != 9 || hosts["kafka-b2"] != 4 {
		t.Errorf("machines: %v", hosts)
	}

	families := map[string]bool{}
	leaders, replicas := map[int32]int{}, map[int32]int{}
	shapes := map[int]int{}
	for _, tp := range topo.Topics {
		families[family(tp.Name)] = true
		shapes[len(tp.Partitions)]++
		for _, p := range tp.Partitions {
			leaders[p.Leader]++
			racks := map[string]bool{}
			for _, r := range p.Replicas {
				racks[topo.Broker(r).Rack] = true
				replicas[r]++
			}
			if len(racks) != 3 {
				t.Fatalf("%s/%d: %v is not on three racks", tp.Name, p.ID, p.Replicas)
			}
		}
	}
	if n := len(families); n < 38 || n > 42 {
		t.Errorf("%d families", n)
	}
	if small := shapes[1] + shapes[2] + shapes[3] + shapes[4] + shapes[6]; small < 22_000 || shapes[48] == 0 || shapes[48] > 500 {
		t.Errorf("partition counts: %v", shapes)
	}
	mean := float64(counts.Partitions) / 36
	for b, n := range leaders {
		if math.Abs(float64(n)-mean) > 0.15*mean {
			t.Errorf("broker %d leads %d partitions, mean %.0f", b, n, mean)
		}
	}
	for b, n := range replicas {
		if math.Abs(float64(n)-3*mean) > 0.15*3*mean {
			t.Errorf("broker %d holds %d replicas, mean %.0f", b, n, 3*mean)
		}
	}
	for _, d := range topo.LogDirs {
		if d.Usable <= 0 || d.Usable >= d.Total {
			t.Errorf("log dir: %+v", d)
		}
	}
	if len(s.End) != counts.Topics || len(s.Commits) != counts.Groups || len(s.Errors) != 0 {
		t.Errorf("sample: %d topics, %d groups, %v", len(s.End), len(s.Commits), s.Errors)
	}
	var lagging, stopped, read int
	for _, g := range topo.Groups {
		if g.State == "Empty" {
			stopped++
		}
		for _, parts := range s.Commits[g.Name] {
			read += len(parts)
		}
	}
	for _, g := range c.groups {
		if g.behaviour == Lagging || g.behaviour == Growing {
			lagging++
		}
	}
	if stopped == 0 || lagging == 0 || read < 20_000 {
		t.Errorf("groups: %d stopped, %d lagging, %d positions", stopped, lagging, read)
	}

	// An incident at this scale stays as fast.
	begin = time.Now()
	if err := c.RackDown("dc-b"); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	if err := c.RackUp("dc-b"); err != nil {
		t.Fatal(err)
	}
	clk.Advance(defaultMinRejoin)
	topo, err = c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("rack down and up, then Topology: %s", time.Since(begin).Round(time.Millisecond))
	if counts := topo.Counts(); counts.Offline != 0 || len(topo.Brokers) != 36 {
		t.Errorf("after the incident: %+v", counts)
	}
}

func largeCluster(b *testing.B) (*Cluster, *clock.Manual) {
	b.Helper()
	clk := clock.NewManual(t0)
	c, err := New("large", clk)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	return c, clk
}

func BenchmarkNewLarge(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := New("large", clock.NewManual(t0)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTopologyLarge(b *testing.B) {
	c, clk := largeCluster(b)
	ctx := context.Background()
	for b.Loop() {
		clk.Advance(30 * time.Second)
		if _, err := c.Topology(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkOffsetsLarge(b *testing.B) {
	c, clk := largeCluster(b)
	ctx := context.Background()
	for b.Loop() {
		clk.Advance(15 * time.Second)
		if _, err := c.Offsets(ctx, nil, nil); err != nil {
			b.Fatal(err)
		}
	}
}
