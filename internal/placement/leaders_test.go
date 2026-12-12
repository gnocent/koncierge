package placement

import (
	"context"
	"math/rand"
	"slices"
	"testing"
	"time"

	"koncierge/internal/sim"
)

// flow is a network for the oracle of the leaders: Dinic's maximum flow.
type flow struct {
	head, level, iter []int
	to, next, room    []int
}

func newFlow(n int) *flow {
	f := &flow{head: make([]int, n), level: make([]int, n), iter: make([]int, n)}
	for i := range f.head {
		f.head[i] = -1
	}
	return f
}

func (f *flow) add(u, v, c int) {
	for _, e := range [][3]int{{u, v, c}, {v, u, 0}} {
		f.to, f.room, f.next = append(f.to, e[1]), append(f.room, e[2]), append(f.next, f.head[e[0]])
		f.head[e[0]] = len(f.to) - 1
	}
}

func (f *flow) push(u, t, most int) int {
	if u == t {
		return most
	}
	for ; f.iter[u] >= 0; f.iter[u] = f.next[f.iter[u]] {
		e := f.iter[u]
		if v := f.to[e]; f.room[e] > 0 && f.level[v] == f.level[u]+1 {
			if got := f.push(v, t, min(most, f.room[e])); got > 0 {
				f.room[e] -= got
				f.room[e^1] += got
				return got
			}
		}
	}
	return 0
}

func (f *flow) max(s, t int) int {
	total := 0
	for {
		for i := range f.level {
			f.level[i] = -1
		}
		f.level[s] = 0
		queue := []int{s}
		for len(queue) > 0 {
			u := queue[0]
			queue = queue[1:]
			for e := f.head[u]; e >= 0; e = f.next[e] {
				if f.room[e] > 0 && f.level[f.to[e]] < 0 {
					f.level[f.to[e]] = f.level[u] + 1
					queue = append(queue, f.to[e])
				}
			}
		}
		if f.level[t] < 0 {
			return total
		}
		copy(f.iter, f.head)
		for {
			got := f.push(s, t, 1<<30)
			if got == 0 {
				break
			}
			total += got
		}
	}
}

// choices gives, for each partition that can lead on a broker alive, the
// brokers alive it may be led by: its first replica only when it cannot change
// order, any replica alive otherwise.
func choices(c Cluster) [][]int32 {
	lost := map[int32]bool{}
	for _, b := range c.Brokers {
		lost[b.ID] = b.Lost
	}
	var out [][]int32
	for _, p := range c.Partitions {
		var can []int32
		for i, id := range p.Replicas {
			if !lost[id] && (i == 0 || !p.Moving && len(p.Replicas) > 1) {
				can = append(can, id)
			}
			if p.Moving || len(p.Replicas) < 2 {
				break
			}
		}
		if len(can) > 0 {
			out = append(out, can)
		}
	}
	return out
}

// even says, apart from the engine, whether the partitions can be led with
// between lo and hi leaders on every broker alive: a circulation with bounds.
func even(c Cluster, lo, hi int) bool {
	alive := receiving(c.Brokers)
	index := map[int32]int{}
	for i, b := range alive {
		index[b.ID] = i
	}
	parts := choices(c)
	// Nodes: s, t, the partitions, the brokers, then the source and the sink of
	// the lower bounds.
	s, t, first := 0, 1, 2
	brokers := first + len(parts)
	ss, tt := brokers+len(alive), brokers+len(alive)+1
	f := newFlow(tt + 1)
	for i, can := range parts {
		f.add(ss, first+i, 1) // each partition is led exactly once
		for _, id := range can {
			f.add(first+i, brokers+index[id], 1)
		}
	}
	for i := range alive {
		f.add(brokers+i, t, hi-lo)
		f.add(brokers+i, tt, lo)
	}
	f.add(ss, t, lo*len(alive))
	f.add(s, tt, len(parts))
	f.add(t, s, 1<<30)
	return f.max(ss, tt) == len(parts)+lo*len(alive)
}

// evenWithin says whether some order leads the partitions with at most gap
// between the brokers alive that lead the most and the fewest.
func evenWithin(c Cluster, gap int) bool {
	alive, total := len(receiving(c.Brokers)), len(choices(c))
	if gap < 0 || alive == 0 {
		return gap >= 0
	}
	for lo := max(0, (total+alive-1)/alive-gap); lo*alive <= total; lo++ {
		if (lo+gap)*alive >= total && even(c, lo, lo+gap) {
			return true
		}
	}
	return false
}

// leads counts, by broker alive, the partitions whose first replica it is.
func leads(c Cluster) []int {
	at := map[int32]int{}
	for _, p := range c.Partitions {
		if len(p.Replicas) > 0 {
			at[p.Replicas[0]]++
		}
	}
	var out []int
	for _, b := range receiving(c.Brokers) {
		out = append(out, at[b.ID])
	}
	return out
}

func gapOf(counts []int) int {
	if len(counts) == 0 {
		return 0
	}
	return slices.Max(counts) - slices.Min(counts)
}

// checkOrders fails on a move that changes more than an order, or a partition
// moving or not selected.
func checkOrders(t *testing.T, seed int64, c Cluster, moves []Move, selected func(Partition) bool) {
	t.Helper()
	for _, m := range moves {
		if !slices.Equal(slices.Sorted(slices.Values(m.From)), slices.Sorted(slices.Values(m.To))) || m.Bytes != 0 || slices.Equal(m.From, m.To) {
			t.Fatalf("seed %d: %s/%d: %v to %v, %d bytes", seed, m.Topic, m.Partition, m.From, m.To, m.Bytes)
		}
		i := slices.IndexFunc(c.Partitions, func(p Partition) bool { return p.Topic == m.Topic && p.ID == m.Partition })
		if p := c.Partitions[i]; p.Moving || !selected(p) {
			t.Fatalf("seed %d: %s/%d moving %v, selected %v", seed, p.Topic, p.ID, p.Moving, selected(p))
		}
	}
	if b := Across(c, moves); b != 0 {
		t.Fatalf("seed %d: %d bytes from another rack", seed, b)
	}
}

// The leaders alone: only orders change, nothing is copied, and the leaders end
// as even as any order of the replicas could make them, which the oracle of a
// flow with bounds proves: no order leads them with a smaller gap.
func TestLeadersAreAsEvenAsTheReplicasAllow(t *testing.T) {
	seeds := int64(1500)
	if testing.Short() {
		seeds = 150
	}
	within, beyond := 0, 0
	for seed := range seeds {
		r := rand.New(rand.NewSource(seed))
		brokers := tangled(r)
		if len(receiving(brokers)) < 2 {
			continue
		}
		c := Cluster{Brokers: brokers, Partitions: randomPartitions(r, brokers, 20+r.Intn(100), 5)}
		for i := range c.Partitions {
			c.Partitions[i].Moving = r.Intn(20) == 0
		}
		all := func(Partition) bool { return true }
		moves := Leaders(c, all)
		checkOrders(t, seed, c, moves, all)
		after := apply(c, moves)
		gap := gapOf(leads(after))
		if gap > gapOf(leads(c)) && !slices.ContainsFunc(c.Partitions, func(p Partition) bool { return !p.Moving && len(p.Replicas) > 1 && brokers[p.Replicas[0]-1].Lost }) {
			t.Fatalf("seed %d: the gap grows from %d to %d", seed, gapOf(leads(c)), gap)
		}
		if evenWithin(after, gap-1) {
			t.Fatalf("seed %d: gap %d, while an order of the replicas leads them within %d", seed, gap, gap-1)
		}
		if Spread(leads(after)) <= 0.10 {
			within++
		} else {
			beyond++
		}
		// The same plan for the same cluster, and a topic alone keeps the others.
		if again := Leaders(c, all); !slices.EqualFunc(again, moves, func(a, b Move) bool {
			return a.Topic == b.Topic && a.Partition == b.Partition && slices.Equal(a.To, b.To)
		}) {
			t.Fatalf("seed %d: another plan the second time", seed)
		}
		one := func(p Partition) bool { return p.Topic == "t0" }
		checkOrders(t, seed, c, Leaders(c, one), one)
	}
	t.Logf("%d seeds: leaders within 10 %% %d times, as even as they can be but beyond %d times", seeds, within, beyond)
}

// The criterion of leaders of a rebalance reaches its tolerance, as a gap of a
// whole leader at least, whenever an order of the replicas the plan leaves can,
// which the oracle of a flow with bounds says; the brokers below the mean are
// raised too. The default criteria, given or left out, as well.
func TestTheLeadersCriterionReachesItsTolerance(t *testing.T) {
	seeds := int64(1500)
	if testing.Short() {
		seeds = 150
	}
	reached := 0
	for seed := range seeds {
		r := rand.New(rand.NewSource(seed))
		brokers := tangled(r)
		if len(receiving(brokers)) < 2 {
			continue
		}
		c := Cluster{Brokers: brokers, Partitions: randomPartitions(r, brokers, 20+r.Intn(100), 5)}
		for i := range c.Partitions {
			c.Partitions[i].Moving = r.Intn(20) == 0
		}
		tol := []float64{0.05, 0.10, 0.20}[r.Intn(3)]
		by := []Criterion{{ByLeaders, tol}}
		switch r.Intn(3) {
		case 0:
			by = append([]Criterion{{ByDisk, 0.10}, {ByReplicas, 0.20}}, by...)
		case 1:
			by, tol = nil, aimedGap
		}
		moves, _ := Rebalance(c, by...)
		after := apply(c, moves)
		counts := leads(after)
		total := 0
		for _, n := range counts {
			total += n
		}
		allowed := max(1, int(tol*float64(total)/float64(len(counts))))
		if gapOf(counts) > allowed && evenWithin(after, allowed) {
			t.Fatalf("seed %d, %v: a gap of %d leaders, while an order leads them within %d", seed, by, gapOf(counts), allowed)
		}
		if gapOf(counts) <= allowed {
			reached++
		}
	}
	// showcase5: 17 to 23 leaders on 60 brokers, 27 %, by default, before the
	// brokers below the mean were raised.
	c := fromSim(t, "showcase5")
	for tol, by := range map[float64][]Criterion{aimedGap: nil, 0.05: {{ByDisk, 0.10}, {ByReplicas, 0.10}, {ByLeaders, 0.05}}} {
		moves, _ := Rebalance(c, by...)
		if after := apply(c, moves); Spread(leads(after)) > tol && evenWithin(after, gapOf(leads(after))-1) {
			t.Errorf("showcase5, %v: %v, spread %.3f", by, leads(after), Spread(leads(after)))
		}
	}
	t.Logf("%d seeds: within the tolerance %d times, as close as the replicas allow the others", seeds, reached)
}

// A cluster whose preferred leaders all sit on a third of the brokers: they
// spread within 10 %, by orders only.
func TestLeadersSpreadOverTheBank(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	brokers := bank(2)
	parts := random(r, brokers, 3000, 1)
	for i := range parts {
		// The replica on the first host of its rack goes first.
		slices.SortFunc(parts[i].Replicas, func(a, b int32) int { return int((a-1)%8/4) - int((b-1)%8/4) })
		parts[i].Leader = parts[i].Replicas[0]
	}
	c := Cluster{Brokers: brokers, Partitions: parts}
	before := Spread(leads(c))
	moves := Leaders(c, func(Partition) bool { return true })
	checkOrders(t, 0, c, moves, func(Partition) bool { return true })
	after := Spread(leads(apply(c, moves)))
	if after > 0.10 {
		t.Errorf("spread from %.3f to %.3f", before, after)
	}
	// The balance says it, broker by broker.
	var to []int
	for _, b := range Balance(c, moves) {
		to = append(to, b.LeadersTo)
		if b.In != 0 || b.Out != 0 || b.BytesIn != 0 || b.ReplicasTo != b.Replicas {
			t.Errorf("broker %d: %+v", b.ID, b)
		}
	}
	if Spread(to) != after {
		t.Errorf("balance %.3f, leads %.3f", Spread(to), after)
	}
	t.Logf("%d partitions reordered, spread %.3f to %.3f", len(moves), before, after)
}

// fromSim reads a preset of the simulator as the engine sees a cluster; a
// partition with a copy out of the ISR is left as it is, as the action does.
func fromSim(t *testing.T, preset string) Cluster {
	t.Helper()
	s, err := sim.New(preset, nil)
	if err != nil {
		t.Fatal(err)
	}
	topo, err := s.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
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
			c.Partitions = append(c.Partitions, Partition{Topic: tp.Name, ID: p.ID, Replicas: p.Replicas, Leader: p.Leader,
				Moving: len(p.Adding)+len(p.Removing) > 0 || len(p.ISR) < len(p.Replicas)})
		}
	}
	return c
}

// The presets of the simulator: leaders within 10 % by orders only, or, where
// no order can, as close as the replicas allow.
func TestLeadersOnThePresets(t *testing.T) {
	for _, preset := range []string{"small", "demo", "showcase2", "showcase3", "showcase5", "wide"} {
		c := fromSim(t, preset)
		all := func(Partition) bool { return true }
		begin := time.Now()
		moves := Leaders(c, all)
		took := time.Since(begin)
		checkOrders(t, 0, c, moves, all)
		after := apply(c, moves)
		spread, gap := Spread(leads(after)), gapOf(leads(after))
		if spread > 0.10 && evenWithin(after, gap-1) {
			t.Errorf("%s: spread %.3f, gap %d, while an order leads them within %d", preset, spread, gap, gap-1)
		}
		t.Logf("%s: %d partitions, %d reordered in %s, spread %.3f to %.3f", preset, len(c.Partitions), len(moves), took, Spread(leads(c)), spread)
	}
}

func TestLeadersAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	r := rand.New(rand.NewSource(12))
	brokers := bank(3)
	parts := random(r, brokers, 100_000, 1)
	for i := range parts {
		// The lowest broker first: rack dc0 leads everything.
		slices.Sort(parts[i].Replicas)
		parts[i].Leader = parts[i].Replicas[0]
	}
	c := Cluster{Brokers: brokers, Partitions: parts}
	begin := time.Now()
	moves := Leaders(c, func(Partition) bool { return true })
	took := time.Since(begin)
	var to []int
	for _, b := range Balance(c, moves) {
		to = append(to, b.LeadersTo)
	}
	after := Spread(to)
	t.Logf("%d reordered in %s, spread %.3f to %.3f", len(moves), took, Spread(leads(c)), after)
	if took > 10*time.Second || after > 0.10 {
		t.Errorf("%s, spread %.3f", took, after)
	}
}
