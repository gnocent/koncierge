package placement

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// withRates reads a preset of the simulator as fromSim does, with the sizes and
// the rates of its partitions: the produced rate is what the end moved in a
// minute times the mean size of a message, the read rate that times the groups
// with members that commit on the partition.
func withRates(t *testing.T, preset string) Cluster {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC))
	s, err := sim.New(preset, clk)
	if err != nil {
		t.Fatal(err)
	}
	topo, err := s.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Offsets(ctx, topo.Readable(), topo.GroupNames())
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	second, err := s.Offsets(ctx, topo.Readable(), topo.GroupNames())
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[source.PartitionRef]int64{}
	for _, r := range topo.ReplicaSizes {
		ref := source.PartitionRef{Topic: r.Topic, Partition: r.Partition}
		sizes[ref] = max(sizes[ref], r.Size)
	}
	readers := map[source.PartitionRef]int64{}
	for _, g := range topo.Groups {
		if len(g.Members) == 0 {
			continue
		}
		for topic, parts := range second.Commits[g.Name] {
			for id := range parts {
				readers[source.PartitionRef{Topic: topic, Partition: id}]++
			}
		}
	}
	var c Cluster
	listed := map[int32]bool{}
	for _, b := range topo.Brokers {
		c.Brokers = append(c.Brokers, Broker{ID: b.ID, Rack: b.Rack, Machine: b.Host, DiskTotal: -1, DiskUsable: -1})
		listed[b.ID] = true
	}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			for _, id := range p.Replicas {
				if !listed[id] {
					listed[id] = true
					c.Brokers = append(c.Brokers, Broker{ID: id, Lost: true, DiskTotal: -1, DiskUsable: -1})
				}
			}
			ref := source.PartitionRef{Topic: tp.Name, Partition: p.ID}
			x := Partition{Topic: tp.Name, ID: p.ID, Replicas: p.Replicas, Leader: p.Leader, Size: sizes[ref],
				Moving: len(p.Adding)+len(p.Removing) > 0 || len(p.ISR) < len(p.Replicas)}
			if held := second.End[tp.Name][p.ID] - second.Start[tp.Name][p.ID]; held > 0 {
				rate := float64(second.End[tp.Name][p.ID]-first.End[tp.Name][p.ID]) / 60
				x.Produced = int64(rate * float64(sizes[ref]) / float64(held))
				x.Read = x.Produced * readers[ref]
			}
			c.Partitions = append(c.Partitions, x)
		}
	}
	return c
}

// worstRack gives the largest spread, (max − min) ÷ mean, between the brokers
// alive of a rack, of what each holds of the copies: written apart from the
// engine.
func worstRack(c Cluster, of func(Partition) float64) float64 {
	held := map[int32]float64{}
	for _, p := range c.Partitions {
		for _, id := range p.Replicas {
			held[id] += of(p)
		}
	}
	byRack := map[string][]float64{}
	for _, b := range c.Brokers {
		if !b.Lost {
			byRack[b.Rack] = append(byRack[b.Rack], held[b.ID])
		}
	}
	worst := 0.0
	for _, vals := range byRack {
		sum := 0.0
		for _, v := range vals {
			sum += v
		}
		if sum > 0 {
			worst = max(worst, (slices.Max(vals)-slices.Min(vals))*float64(len(vals))/sum)
		}
	}
	return worst
}

// leaderSpread is the same over the brokers alive of the cluster, of what each
// leads.
func leaderSpread(c Cluster, of func(Partition) float64) float64 {
	led := map[int32]float64{}
	for _, p := range c.Partitions {
		if len(p.Replicas) > 0 {
			led[p.Replicas[0]] += of(p)
		}
	}
	var vals []float64
	sum := 0.0
	for _, b := range c.Brokers {
		if !b.Lost {
			vals = append(vals, led[b.ID])
			sum += led[b.ID]
		}
	}
	if sum <= 0 {
		return 0
	}
	return (slices.Max(vals) - slices.Min(vals)) * float64(len(vals)) / sum
}

var (
	bySize     = func(p Partition) float64 { return float64(p.Size) }
	byCount    = func(Partition) float64 { return 1 }
	byProduced = func(p Partition) float64 { return float64(p.Produced) }
	byRead     = func(p Partition) float64 { return float64(p.Read) }
)

// skewed draws a bench whose produced rate sits on a third of the brokers of
// each rack, on small partitions, while the large ones, which barely produce,
// are spread over all of them: disk and rate pull apart.
func skewed(r *rand.Rand, hosts int) Cluster {
	brokers := bank(hosts)
	hot := random(r, brokers, 600, 0.34)
	cold := random(r, brokers, 1800, 1)
	for i := range hot {
		hot[i].Topic, hot[i].Size = "hot."+hot[i].Topic, 1<<20+int64(r.Intn(1<<20))
		hot[i].Produced = int64(math.Min(math.Pow(1-r.Float64(), -1/1.3), 200) * 100_000)
		hot[i].Read = hot[i].Produced * int64(r.Intn(3))
	}
	for i := range cold {
		cold[i].Produced = int64(r.Intn(1000))
	}
	return Cluster{Brokers: brokers, Partitions: append(hot, cold...)}
}

// The rebalance of criterion 5 of the v4: with the produced rate first, then
// disk and replicas, it narrows the spread of the estimated rate within each
// rack, leaves disk and replicas within their tolerance or no wider than they
// were, and every list keeps the rule of the racks and of the hosts; on the
// presets of the simulator and on benches whose rate is skewed.
func TestARebalanceOnTheProducedRate(t *testing.T) {
	by := []Criterion{{ByProduced, 0.10}, {ByDisk, 0.10}, {ByReplicas, 0.10}}
	type named struct {
		name string
		c    Cluster
	}
	var clusters []named
	for _, preset := range []string{"demo", "showcase2", "showcase3", "showcase5"} {
		clusters = append(clusters, named{preset, withRates(t, preset)})
	}
	seeds := int64(20)
	if testing.Short() {
		seeds = 4
	}
	for seed := range seeds {
		clusters = append(clusters, named{fmt.Sprint("skewed/", seed), skewed(rand.New(rand.NewSource(seed)), 2+int(seed)%2)})
	}
	for _, x := range clusters {
		c := x.c
		begin := time.Now()
		moves, refused := Rebalance(c, by...)
		took := time.Since(begin)
		if len(refused) != 0 {
			t.Fatalf("%s: %+v", x.name, refused[0])
		}
		checkMoves(t, c, moves)
		checkKept(t, 0, c, moves)
		after := apply(c, moves)
		rate := [2]float64{worstRack(c, byProduced), worstRack(after, byProduced)}
		disk := [2]float64{worstRack(c, bySize), worstRack(after, bySize)}
		count := [2]float64{worstRack(c, byCount), worstRack(after, byCount)}
		if rate[0] > 0.10 && rate[1] >= rate[0] {
			t.Errorf("%s: produced rate from %.3f to %.3f", x.name, rate[0], rate[1])
		}
		if disk[1] > max(disk[0], 0.10)+1e-9 || count[1] > max(count[0], 0.10)+1e-9 {
			t.Errorf("%s: disk from %.3f to %.3f, replicas from %.3f to %.3f", x.name, disk[0], disk[1], count[0], count[1])
		}
		// The preview says the same spreads.
		for _, s := range Spreads(c, moves, by) {
			want := map[string][2]float64{ByProduced: rate, ByDisk: disk, ByReplicas: count}[s.Name]
			if math.Abs(s.Before-want[0]) > 1e-9 || math.Abs(s.After-want[1]) > 1e-9 {
				t.Errorf("%s: %s spread %.4f → %.4f, measured %.4f → %.4f", x.name, s.Name, s.Before, s.After, want[0], want[1])
			}
		}
		t.Logf("%s: %d moves in %s, produced %.3f → %.3f, disk %.3f → %.3f, replicas %.3f → %.3f",
			x.name, len(moves), took.Round(time.Millisecond), rate[0], rate[1], disk[0], disk[1], count[0], count[1])
	}
}

// A partition that produces less than the minimal gain is not worth a copy:
// a gap made of such partitions alone stays, whatever the tolerance.
func TestAMoveCarriesTheMinimalGain(t *testing.T) {
	brokers := bank(1)
	var parts []Partition
	for i := range 4 * 30 {
		replicas := []int32{int32(1 + i%4), int32(5 + i%4), int32(9 + i%4)}
		parts = append(parts, Partition{Topic: "big", ID: int32(i), Replicas: replicas, Leader: replicas[0], Produced: 1000})
	}
	// Broker 1, 5 and 9 carry 2 % more, in partitions of 0.17 % of the mean each.
	for i := range 12 {
		parts = append(parts, Partition{Topic: "tiny", ID: int32(i), Replicas: []int32{1, 5, 9}, Leader: 1, Produced: 50})
	}
	c := Cluster{Brokers: brokers, Partitions: parts}
	moves, _ := Rebalance(c, Criterion{ByProduced, 0.01})
	if len(moves) != 0 {
		t.Errorf("%d moves of partitions under the minimal gain: %+v", len(moves), moves[0])
	}
	// Ten times larger, they carry it, and the gap closes.
	for i := range parts {
		if parts[i].Topic == "tiny" {
			parts[i].Produced = 500
		}
	}
	moves, _ = Rebalance(c, Criterion{ByProduced, 0.01})
	if len(moves) == 0 || worstRack(apply(c, moves), byProduced) > 0.05 {
		t.Errorf("%d moves, spread %.3f", len(moves), worstRack(apply(c, moves), byProduced))
	}
}

// The read rate lands on the leaders: evened out by orders alone, nothing is
// copied, and the count of leaders ranked above keeps within its tolerance.
func TestTheReadRateIsEvenedOutByOrders(t *testing.T) {
	for seed := range int64(10) {
		r := rand.New(rand.NewSource(seed))
		brokers := bank(2)
		parts := random(r, brokers, 1200, 1)
		for i := range parts {
			// The lowest broker first: rack dc0 serves every read.
			slices.Sort(parts[i].Replicas)
			parts[i].Leader = parts[i].Replicas[0]
			parts[i].Read = int64(math.Min(math.Pow(1-r.Float64(), -1/1.3), 200) * 10_000)
		}
		c := Cluster{Brokers: brokers, Partitions: parts}
		for _, by := range [][]Criterion{{{ByRead, 0.10}}, {{ByLeaders, 0.10}, {ByRead, 0.10}}, {{ByRead, 0.10}, {ByLeaders, 0.10}}} {
			moves, refused := Rebalance(c, by...)
			if len(refused) != 0 {
				t.Fatalf("seed %d, %v: %+v", seed, by, refused[0])
			}
			all := func(Partition) bool { return true }
			checkOrders(t, seed, c, moves, all)
			after := apply(c, moves)
			read := [2]float64{leaderSpread(c, byRead), leaderSpread(after, byRead)}
			leaders := [2]float64{leaderSpread(c, byCount), leaderSpread(after, byCount)}
			if read[1] > max(0.10, read[0]/2) {
				t.Errorf("seed %d, %v: read from %.3f to %.3f", seed, by, read[0], read[1])
			}
			if by[0].Name == ByLeaders && leaders[1] > max(0.10, leaders[0]) {
				t.Errorf("seed %d, %v: leaders from %.3f to %.3f", seed, by, leaders[0], leaders[1])
			}
			if seed == 0 {
				t.Logf("%v: %d reordered, read %.3f → %.3f, leaders %.3f → %.3f", by, len(moves), read[0], read[1], leaders[0], leaders[1])
			}
		}
	}
}

// A copy placed goes to the broker lightest by the criteria of copies in their
// order: by the produced rate first, it avoids the busy broker that disk alone
// would pick.
func TestACopyPlacedFollowsTheCriteria(t *testing.T) {
	brokers := bank(1)
	// In rack dc0, broker 2 holds little but produces much, broker 3 the reverse.
	c := Cluster{Brokers: brokers, Partitions: []Partition{
		{Topic: "t", ID: 0, Replicas: []int32{1, 5, 9}, Leader: 1, Size: 10},
		{Topic: "busy", ID: 0, Replicas: []int32{2, 6, 10}, Leader: 2, Size: 1, Produced: 1000},
		{Topic: "full", ID: 0, Replicas: []int32{3, 7, 11}, Leader: 3, Size: 1000},
		{Topic: "full", ID: 1, Replicas: []int32{4, 8, 12}, Leader: 4, Size: 1000},
	}}
	only := func(p Partition) bool { return p.Topic == "t" }
	moves, _ := Relocate(c, only, []int32{1}, []int32{2, 3})
	if len(moves) != 1 || moves[0].To[0] != 2 {
		t.Errorf("by disk: %+v", moves)
	}
	moves, _ = Relocate(c, only, []int32{1}, []int32{2, 3}, Criterion{ByProduced, 0.1}, Criterion{ByDisk, 0.1})
	if len(moves) != 1 || moves[0].To[0] != 3 {
		t.Errorf("by produced rate: %+v", moves)
	}
	// A drain and a factor follow them too.
	if moves, _ := Drain(c, 1, Criterion{ByProduced, 0.1}); len(moves) == 0 || moves[0].To[0] == 2 {
		t.Errorf("drain: %+v", moves)
	}
	if moves, _ := Resize(c, only, 4, Criterion{ByProduced, 0.1}); len(moves) != 1 || slices.Contains(moves[0].To, 2) {
		t.Errorf("factor: %+v", moves)
	}
}

func TestCheckCriteria(t *testing.T) {
	for _, by := range [][]Criterion{nil, DefaultCriteria, {{ByRead, 1}, {ByProduced, 0.05}}} {
		if err := CheckCriteria(by); err != nil {
			t.Errorf("%v: %v", by, err)
		}
	}
	for want, by := range map[string][]Criterion{
		"unknown":   {{"cpu", 0.1}},
		"twice":     {{ByDisk, 0.1}, {ByDisk, 0.2}},
		"tolerance": {{ByDisk, 0}},
	} {
		if err := CheckCriteria(by); err == nil || !strings.Contains(err.Error(), want) && !strings.Contains(err.Error(), "above 0") {
			t.Errorf("%v: %v", by, err)
		}
	}
	if err := CheckCriteria([]Criterion{{ByDisk, 1.5}}); err == nil {
		t.Error("a tolerance above 1")
	}
}

// Looser doubles the tolerance of the first criterion of copies, whatever the
// leaders before it, and touches neither the list given nor the others.
func TestLooser(t *testing.T) {
	disk, replicas, produced := Criterion{ByDisk, 0.1}, Criterion{ByReplicas, 0.05}, Criterion{ByProduced, 0.7}
	for name, c := range map[string]struct {
		by     []Criterion
		want   []Criterion
		widens Criterion
		ok     bool
	}{
		"default":         {nil, []Criterion{{ByDisk, 0.2}, DefaultCriteria[1], DefaultCriteria[2]}, Criterion{ByDisk, 0.2}, true},
		"leaders first":   {[]Criterion{{ByLeaders, 0.1}, replicas, disk}, []Criterion{{ByLeaders, 0.1}, {ByReplicas, 0.1}, disk}, Criterion{ByReplicas, 0.1}, true},
		"up to the whole": {[]Criterion{produced, disk}, []Criterion{{ByProduced, 1}, disk}, Criterion{ByProduced, 1}, true},
		"leaders only":    {[]Criterion{{ByLeaders, 0.1}, {ByRead, 0.1}}, nil, Criterion{}, false},
		"already whole":   {[]Criterion{{ByDisk, 1}, replicas}, nil, Criterion{}, false},
	} {
		given := slices.Clone(c.by)
		got, widened, ok := Looser(c.by)
		if ok != c.ok || widened != c.widens || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, %v, %v", name, got, widened, ok)
		}
		if !slices.Equal(c.by, given) || DefaultCriteria[0].Tolerance != 0.1 {
			t.Errorf("%s: the criteria given changed: %v", name, c.by)
		}
	}
}

// The spreads of a plan, by hand: the copies in their worst rack, the leaders
// over the cluster as Balance counts them.
func TestSpreads(t *testing.T) {
	brokers := bank(1)
	c := Cluster{Brokers: brokers, Partitions: []Partition{
		{Topic: "t", ID: 0, Replicas: []int32{1, 5, 9}, Leader: 1, Size: 300, Produced: 30, Read: 60},
		{Topic: "t", ID: 1, Replicas: []int32{1, 6, 10}, Leader: 1, Size: 100, Produced: 10, Read: 20},
	}}
	moves := []Move{{Topic: "t", Partition: 0, From: []int32{1, 5, 9}, To: []int32{2, 5, 9}}}
	got := Spreads(c, moves, []Criterion{{ByDisk, 0.1}, {ByReplicas, 0.2}, {ByProduced, 0.1}, {ByRead, 0.1}, {ByLeaders, 0.1}})
	// In dc0, 400 bytes on broker 1 of 4, then 100 and 300: a mean of 100.
	want := []CriterionSpread{
		{ByDisk, 0.1, 4, 3}, {ByReplicas, 0.2, 4, 2}, {ByProduced, 0.1, 4, 3},
		{ByRead, 0.1, 12, 9}, {ByLeaders, 0.1, 12, 6},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// Whatever the criteria, their order and their tolerances, every plan keeps
// the rule of the racks and of the hosts, a rebalance refuses nothing the
// brokers alive can receive, and the moves made for the leaders alone copy
// nothing.
func TestCriteriaKeepTheRule(t *testing.T) {
	seeds := int64(1500)
	if testing.Short() {
		seeds = 150
	}
	names := []string{ByDisk, ByReplicas, ByProduced, ByRead, ByLeaders}
	tolerances := []float64{0.05, 0.10, 0.20, 0.50}
	for seed := range seeds {
		r := rand.New(rand.NewSource(seed))
		brokers := tangled(r)
		alive := receiving(brokers)
		if len(alive) < 2 {
			continue
		}
		c := Cluster{Brokers: brokers, Partitions: randomPartitions(r, brokers, 40, 6)}
		for i := range c.Partitions {
			c.Partitions[i].Produced = int64(r.ExpFloat64() * 1e5)
			c.Partitions[i].Read = c.Partitions[i].Produced * int64(r.Intn(4))
		}
		var by []Criterion
		for _, k := range r.Perm(len(names))[:1+r.Intn(len(names))] {
			by = append(by, Criterion{names[k], tolerances[r.Intn(len(tolerances))]})
		}
		moves, refused := Rebalance(c, by...)
		for _, f := range refused {
			if n := len(c.Partitions[slices.IndexFunc(c.Partitions, func(p Partition) bool { return p.Topic == f.Topic && p.ID == f.Partition })].Replicas); n <= len(alive) {
				t.Fatalf("seed %d, %v: rebalance refuses %+v, of %d copies on %d brokers alive", seed, by, f, n, len(alive))
			}
		}
		checkMoves(t, c, moves)
		checkKept(t, seed, c, moves)
		checkFactor(t, seed, moves, 0)
		for _, p := range apply(c, moves).Partitions {
			if len(p.Replicas) <= len(alive) && !keeps(brokers, p.Replicas) {
				t.Fatalf("seed %d, %v: %s/%d left at %v", seed, by, p.Topic, p.ID, p.Replicas)
			}
		}
		// The criteria of leaders alone, on a cluster that keeps the rule: orders only.
		legalOnes := Cluster{Brokers: brokers}
		for _, p := range apply(c, moves).Partitions {
			if keeps(brokers, p.Replicas) && !slices.ContainsFunc(p.Replicas, func(id int32) bool { return brokers[id-1].Lost }) {
				legalOnes.Partitions = append(legalOnes.Partitions, p)
			}
		}
		leads := []Criterion{{ByRead, tolerances[r.Intn(4)]}, {ByLeaders, tolerances[r.Intn(4)]}}
		if r.Intn(2) == 0 {
			leads[0], leads[1] = leads[1], leads[0]
		}
		ordered, _ := Rebalance(legalOnes, leads...)
		checkOrders(t, seed, legalOnes, ordered, func(Partition) bool { return true })

		// The placements weigh the criteria of copies, and keep the rule.
		factor := 1 + r.Intn(min(6, len(alive)))
		moves, refused = Resize(c, func(Partition) bool { return true }, factor, by...)
		if len(refused) != 0 {
			t.Fatalf("seed %d, %v: factor %d refused: %+v", seed, by, factor, refused[0])
		}
		checkMoves(t, c, moves)
		checkFactor(t, seed, moves, factor)
		id := alive[r.Intn(len(alive))].ID
		moves, _ = Drain(c, id, by...)
		checkMoves(t, c, moves, id)
		checkKept(t, seed, c, moves, id)
		checkFactor(t, seed, moves, 0)
	}
}

// Whatever the order of the criteria of copies and their tolerance, with a
// broker lost or none, a rebalance with the produced rate among them leaves disk
// and replicas within their tolerance or no wider than they were, in each rack:
// the copies of the lost broker go, among the brokers the rule weighs alike,
// where they keep them, before the guard of the moves takes what they leave as
// its reference.
func TestTheToleranceHoldsInEveryOrder(t *testing.T) {
	orders := [][]string{
		{ByDisk, ByReplicas, ByProduced},
		{ByReplicas, ByProduced, ByDisk},
		{ByProduced, ByReplicas},
		{ByDisk, ByProduced},
		{ByProduced, ByDisk, ByReplicas},
	}
	seeds := int64(40)
	if testing.Short() {
		seeds = 8
	}
	for seed := range seeds {
		r := rand.New(rand.NewSource(seed))
		c := skewed(r, 2+int(seed)%2)
		if seed%2 == 1 {
			c.Brokers[r.Intn(len(c.Brokers))].Lost = true
		}
		for _, o := range orders {
			tol := []float64{0.05, 0.10, 0.20}[r.Intn(3)]
			var by []Criterion
			for _, name := range o {
				by = append(by, Criterion{name, tol})
			}
			moves, refused := Rebalance(c, by...)
			if len(refused) != 0 {
				t.Fatalf("seed %d, %v: %+v", seed, o, refused[0])
			}
			checkMoves(t, c, moves)
			checkKept(t, seed, c, moves)
			for _, s := range Spreads(c, moves, by) {
				if s.Name != ByProduced && s.After > max(s.Before, tol)+1e-9 {
					t.Errorf("seed %d, %v at %.2f: %s from %.3f to %.3f", seed, o, tol, s.Name, s.Before, s.After)
				}
			}
		}
	}
}

// The criteria of leaders keep each other: ranked first, the count of leaders
// does not push the read rate below it further than it was, beyond its
// tolerance, nor the read rate the count; on the presets, where the count
// alone once took the read rate of demo from 30 to 210 %.
func TestTheCriteriaOfLeadersKeepEachOther(t *testing.T) {
	for _, preset := range []string{"demo", "showcase2", "showcase3", "showcase5"} {
		c := withRates(t, preset)
		for _, by := range [][]Criterion{{{ByLeaders, 0.10}, {ByRead, 0.10}}, {{ByRead, 0.10}, {ByLeaders, 0.10}}} {
			moves, _ := Rebalance(c, by...)
			for _, s := range Spreads(c, moves, by) {
				if s.After > max(s.Before, s.Tolerance)+1e-9 {
					t.Errorf("%s, %v: %s from %.3f to %.3f", preset, by, s.Name, s.Before, s.After)
				}
			}
			t.Logf("%s, %v: %s", preset, by, spreadsText(c, moves, by))
		}
	}
}

// spreadsText writes the spreads of a plan.
func spreadsText(c Cluster, moves []Move, by []Criterion) string {
	var out []string
	for _, s := range Spreads(c, moves, by) {
		out = append(out, fmt.Sprintf("%s %.3f → %.3f", s.Name, s.Before, s.After))
	}
	return strings.Join(out, ", ")
}

// A hand-over copies nothing: partitions that read less than the minimal gain
// of a copy still hand their lead over, and the read rate evens out.
func TestAHandOverCarriesAnyRate(t *testing.T) {
	brokers := bank(1)
	var parts []Partition
	// Each broker leads ten partitions of one replica, which cannot move.
	for i := range 120 {
		id := int32(1 + i%12)
		parts = append(parts, Partition{Topic: "single", ID: int32(i), Replicas: []int32{id}, Leader: id, Read: 1000})
	}
	// Broker 1 leads 12 % more, in partitions of 0.5 % of the mean each.
	for i := range 24 {
		parts = append(parts, Partition{Topic: "tiny", ID: int32(i), Replicas: []int32{1, 5, 9}, Leader: 1, Read: 50})
	}
	c := Cluster{Brokers: brokers, Partitions: parts}
	moves, refused := Rebalance(c, Criterion{ByRead, 0.10})
	if len(refused) != 0 {
		t.Fatalf("%+v", refused[0])
	}
	checkOrders(t, 0, c, moves, func(Partition) bool { return true })
	if before, after := leaderSpread(c, byRead), leaderSpread(apply(c, moves), byRead); after > 0.10 {
		t.Errorf("read from %.3f to %.3f in %d hand-overs", before, after, len(moves))
	}
}

// The read rate at the scale of the cadre, 100,000 partitions, their rates
// skewed as on large, the leaders as Kafka spreads them or all in one rack: the
// hand-overs bring it within its tolerance, alone or after the criteria of
// copies, in seconds at most.
func TestTheReadRateAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	for _, gathered := range []bool{false, true} {
		r := rand.New(rand.NewSource(13))
		brokers := bank(3)
		parts := random(r, brokers, 100_000, 1)
		for i := range parts {
			if gathered {
				slices.Sort(parts[i].Replicas)
				parts[i].Leader = parts[i].Replicas[0]
			}
			parts[i].Produced = int64(math.Min(math.Pow(1-r.Float64(), -1/1.3), 2000) * 1000)
			parts[i].Read = parts[i].Produced * int64(r.Intn(3))
		}
		c := Cluster{Brokers: brokers, Partitions: parts}
		for _, by := range [][]Criterion{{{ByRead, 0.10}}, {{ByProduced, 0.10}, {ByDisk, 0.10}, {ByReplicas, 0.10}, {ByRead, 0.10}, {ByLeaders, 0.10}}} {
			begin := time.Now()
			moves, _ := Rebalance(c, by...)
			took := time.Since(begin)
			read := leaderSpread(apply(c, moves), byRead)
			t.Logf("gathered %v, %v: %d moves in %s: %s", gathered, by, len(moves), took.Round(time.Millisecond), spreadsText(c, moves, by))
			if read > 0.10+1e-9 || took > 10*time.Second {
				t.Errorf("gathered %v, %v: read %.3f, %s", gathered, by, read, took)
			}
		}
	}
}

// The spreads of a drain are those of the brokers that stay: the broker emptied
// counts neither before nor after.
func TestTheSpreadsOfADrain(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	brokers := bank(1)
	c := Cluster{Brokers: brokers, Partitions: random(r, brokers, 600, 1)}
	by := []Criterion{{ByDisk, 0.1}, {ByReplicas, 0.1}}
	moves, refused := Drain(c, 1, by...)
	if len(refused) != 0 || len(moves) == 0 {
		t.Fatalf("%d moves, refused %+v", len(moves), refused)
	}
	// The same cluster, the broker drained taken as lost: what stays.
	stay := Cluster{Brokers: slices.Clone(brokers), Partitions: c.Partitions}
	stay.Brokers[0].Lost = true
	for _, s := range Spreads(c, moves, by, 1) {
		of := map[string]func(Partition) float64{ByDisk: bySize, ByReplicas: byCount}[s.Name]
		before, after := worstRack(stay, of), worstRack(apply(stay, moves), of)
		if math.Abs(s.Before-before) > 1e-9 || math.Abs(s.After-after) > 1e-9 || s.After >= 1 {
			t.Errorf("%s: %.3f → %.3f, among those that stay %.3f → %.3f", s.Name, s.Before, s.After, before, after)
		}
	}
}

// The rebalance on the produced rate at the scale of the cadre, 100,000
// partitions spread over the bench, their rates skewed as on large.
func TestARebalanceOnTheProducedRateAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	r := rand.New(rand.NewSource(13))
	brokers := bank(3)
	parts := random(r, brokers, 100_000, 1)
	for i := range parts {
		parts[i].Produced = int64(math.Min(math.Pow(1-r.Float64(), -1/1.3), 2000) * 1000)
		parts[i].Read = parts[i].Produced * int64(r.Intn(3))
	}
	c := Cluster{Brokers: brokers, Partitions: parts}
	by := []Criterion{{ByProduced, 0.10}, {ByDisk, 0.10}, {ByReplicas, 0.10}, {ByRead, 0.10}, {ByLeaders, 0.10}}
	begin := time.Now()
	moves, refused := Rebalance(c, by...)
	took := time.Since(begin)
	var spreads []string
	for _, s := range Spreads(c, moves, by) {
		spreads = append(spreads, fmt.Sprintf("%s %.3f → %.3f", s.Name, s.Before, s.After))
	}
	t.Logf("%d moves, %d refused, %s, spreads in %s: %s", len(moves), len(refused), took.Round(time.Millisecond), (time.Since(begin) - took).Round(time.Millisecond), strings.Join(spreads, ", "))
	if took > 10*time.Second {
		t.Errorf("%s", took)
	}
}
