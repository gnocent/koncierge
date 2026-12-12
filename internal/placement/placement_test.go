package placement

import (
	"cmp"
	"fmt"
	"math/rand"
	"slices"
	"testing"
	"time"
)

// bank is the parc of the user: 3 racks, which are datacenters there, hosts of
// 4 brokers.
func bank(hostsPerRack int) []Broker {
	var out []Broker
	id := int32(1)
	for rack := range 3 {
		for host := range hostsPerRack {
			for range 4 {
				out = append(out, Broker{ID: id, Rack: fmt.Sprint("dc", rack), Machine: fmt.Sprintf("dc%d-h%d", rack, host), DiskTotal: -1, DiskUsable: -1})
				id++
			}
		}
	}
	return out
}

func inRack(brokers []Broker, rack string) []int32 {
	var out []int32
	for _, b := range brokers {
		if b.Rack == rack {
			out = append(out, b.ID)
		}
	}
	return out
}

// random gives partitions of factor 3, one replica per rack, with sizes
// over several orders of magnitude, on a share of the brokers of each
// rack when skew is under 1.
func random(r *rand.Rand, brokers []Broker, n int, skew float64) []Partition {
	out := make([]Partition, n)
	racks := [][]int32{inRack(brokers, "dc0"), inRack(brokers, "dc1"), inRack(brokers, "dc2")}
	for i := range out {
		var replicas []int32
		for _, ids := range racks {
			replicas = append(replicas, ids[r.Intn(max(1, int(float64(len(ids))*skew)))])
		}
		r.Shuffle(3, func(a, b int) { replicas[a], replicas[b] = replicas[b], replicas[a] })
		out[i] = Partition{Topic: fmt.Sprint("t", i/12), ID: int32(i % 12), Replicas: replicas, Leader: replicas[0], Size: 1 << r.Intn(30)}
	}
	return out
}

func apply(c Cluster, moves []Move) Cluster {
	after := Cluster{Brokers: c.Brokers, Partitions: slices.Clone(c.Partitions)}
	for i := range after.Partitions {
		p := &after.Partitions[i]
		for _, m := range moves {
			if m.Topic == p.Topic && m.Partition == p.ID {
				p.Replicas = m.To
			}
		}
	}
	return after
}

// legal weighs the rule on the brokers that stay.
func legal(c Cluster, replicas []int32, leaving ...int32) bool {
	w := newWorld(Cluster{Brokers: c.Brokers})
	w.measure(func(id int32) bool { return slices.Contains(leaving, id) })
	return w.legal(replicas)
}

func checkMoves(t *testing.T, c Cluster, moves []Move, leaving ...int32) {
	t.Helper()
	lost := map[int32]bool{}
	for _, b := range c.Brokers {
		lost[b.ID] = b.Lost
	}
	for _, m := range moves {
		// A new order of the same brokers places nothing: a partition the
		// rule refuses may still change leader.
		same := slices.Equal(slices.Sorted(slices.Values(m.From)), slices.Sorted(slices.Values(m.To)))
		if !same && !legal(c, m.To, leaving...) {
			t.Fatalf("%s/%d: %v breaks the rule", m.Topic, m.Partition, m.To)
		}
		seen := map[int32]bool{}
		for _, id := range m.To {
			if seen[id] {
				t.Fatalf("%s/%d: %v twice on a broker", m.Topic, m.Partition, m.To)
			}
			seen[id] = true
			// A lost broker receives nothing, and a broker leaving keeps nothing.
			if !slices.Contains(m.From, id) && lost[id] || slices.Contains(leaving, id) {
				t.Fatalf("%s/%d: %v to %v, on %d, lost or leaving", m.Topic, m.Partition, m.From, m.To, id)
			}
		}
		if slices.Equal(m.From, m.To) {
			t.Fatalf("%s/%d: a move that moves nothing", m.Topic, m.Partition)
		}
	}
}

// checkFactor fails on a move that changes the number of replicas of its
// partition, or, when factor is given, that does not bring it to factor.
func checkFactor(t *testing.T, seed int64, moves []Move, factor int) {
	t.Helper()
	for _, m := range moves {
		if want := cmp.Or(factor, len(m.From)); len(m.To) != want {
			t.Fatalf("seed %d: %s/%d: %v to %v, %d replicas wanted", seed, m.Topic, m.Partition, m.From, m.To, want)
		}
	}
}

func TestRelocateKeepsTheRuleOnRandomClusters(t *testing.T) {
	for seed := range int64(50) {
		r := rand.New(rand.NewSource(seed))
		brokers := bank(1 + r.Intn(4))
		c := Cluster{Brokers: brokers, Partitions: random(r, brokers, 300, 1)}
		// A few brokers left, a random half of the others open.
		var from, to []int32
		for _, b := range brokers {
			switch r.Intn(6) {
			case 0:
				from = append(from, b.ID)
			case 1, 2, 3:
				to = append(to, b.ID)
			}
		}
		selected := func(p Partition) bool { return p.ID%2 == 0 }
		moves, refused := Relocate(c, selected, from, to)
		checkMoves(t, c, moves)
		for _, m := range moves {
			for i, id := range m.To {
				switch {
				case slices.Contains(from, id):
					t.Fatalf("seed %d: %s/%d stays on %d, which it leaves", seed, m.Topic, m.Partition, id)
				case !slices.Contains(m.From, id) && !slices.Contains(to, id):
					t.Fatalf("seed %d: %d is not allowed", seed, id)
				case !slices.Contains(from, m.From[i]) && m.From[i] != id:
					t.Fatalf("seed %d: %s/%d: %d left without being asked to", seed, m.Topic, m.Partition, m.From[i])
				}
			}
			if m.Partition%2 != 0 {
				t.Fatalf("seed %d: %s/%d was not selected", seed, m.Topic, m.Partition)
			}
		}
		// Only what no allowed broker of its domains could take is refused.
		for _, f := range refused {
			if f.Reason != ReasonNoBroker {
				t.Errorf("seed %d: %+v", seed, f)
			}
		}
	}
}

func TestRelocateMovesOnlyWhatLeaves(t *testing.T) {
	brokers := bank(2)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 9, 17}, Leader: 1, Size: 100}}}
	moves, refused := Relocate(c, func(Partition) bool { return true }, []int32{17}, []int32{2, 10, 18})
	if len(refused) != 0 || len(moves) != 1 {
		t.Fatalf("moves %+v, refused %+v", moves, refused)
	}
	if m := moves[0]; !slices.Equal(m.To, []int32{1, 9, 18}) || m.Bytes != 100 {
		t.Errorf("%+v", m)
	}
}

// The human pass of the 3rd of November: payments/0 on 12, 3 and 7, its copy
// on 3 sent anywhere goes to another broker of 3's rack, in its place.
func TestRelocateOneCopyToAnyBroker(t *testing.T) {
	brokers := bank(1)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "payments", Replicas: []int32{12, 3, 7}, Leader: 12}}}
	var others []int32
	for _, b := range brokers {
		if b.ID != 3 {
			others = append(others, b.ID)
		}
	}
	moves, refused := Relocate(c, func(Partition) bool { return true }, []int32{3}, others)
	if len(refused) != 0 || len(moves) != 1 {
		t.Fatalf("moves %+v, refused %+v", moves, refused)
	}
	if to := moves[0].To; to[0] != 12 || to[2] != 7 || !slices.Contains([]int32{1, 2, 4}, to[1]) {
		t.Errorf("%v", to)
	}
}

func TestUndoTakesBackWhatDidNotChange(t *testing.T) {
	brokers := bank(1)
	brokers[11].Lost = true // 12
	c := Cluster{Brokers: brokers, Partitions: []Partition{
		{Topic: "t", ID: 0, Replicas: []int32{2, 5, 9}, Size: 10},
		{Topic: "t", ID: 1, Replicas: []int32{3, 6, 10}, Size: 10},
		{Topic: "t", ID: 2, Replicas: []int32{1, 6, 10}, Size: 10},
		{Topic: "t", ID: 3, Replicas: []int32{1, 5, 9}, Size: 10},
	}}
	done := []Move{
		{Topic: "t", Partition: 0, From: []int32{1, 5, 9}, To: []int32{2, 5, 9}},
		// Moved again since.
		{Topic: "t", Partition: 1, From: []int32{1, 6, 10}, To: []int32{2, 6, 10}},
		// Back onto a lost broker, or onto a place that breaks the rule.
		{Topic: "t", Partition: 2, From: []int32{12, 6, 10}, To: []int32{1, 6, 10}},
		{Topic: "t", Partition: 3, From: []int32{1, 2, 9}, To: []int32{1, 5, 9}},
		{Topic: "gone", Partition: 0, From: []int32{1, 5, 9}, To: []int32{2, 5, 9}},
	}
	back, skipped := Undo(c, done)
	if skipped != (Skipped{Changed: 2, Rule: 1, Lost: 1}) || len(back) != 1 {
		t.Fatalf("back %+v, skipped %+v", back, skipped)
	}
	if m := back[0]; m.Partition != 0 || !slices.Equal(m.From, []int32{2, 5, 9}) || !slices.Equal(m.To, []int32{1, 5, 9}) || m.Bytes != 10 {
		t.Errorf("%+v", m)
	}
}

func TestPlanThatBreaksTheRuleIsRefused(t *testing.T) {
	brokers := bank(1)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 5, 9}, Leader: 1}}}
	// The copies of the other racks to the first one.
	moves, refused := Relocate(c, func(Partition) bool { return true }, []int32{5, 9}, inRack(brokers, "dc0"))
	if len(moves) != 0 || len(refused) != 1 || refused[0].Reason != ReasonNoBroker {
		t.Errorf("moves %+v, refused %+v", moves, refused)
	}
}

func TestReplacementStaysInItsRack(t *testing.T) {
	brokers := bank(2)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 9, 17}, Leader: 1}}}
	moves, refused := Drain(c, 1)
	if len(refused) != 0 || len(moves) != 1 {
		t.Fatalf("moves %+v, refused %+v", moves, refused)
	}
	to := moves[0].To
	if slices.Contains(to, 1) {
		t.Errorf("still on the broker: %v", to)
	}
	if !slices.Contains(inRack(brokers, "dc0"), to[0]) {
		t.Errorf("left its rack: %v", to)
	}
}

func TestDrainEmptiesTheBroker(t *testing.T) {
	for seed := range int64(20) {
		r := rand.New(rand.NewSource(seed))
		brokers := bank(2 + r.Intn(3))
		c := Cluster{Brokers: brokers, Partitions: random(r, brokers, 500, 1)}
		id := brokers[r.Intn(len(brokers))].ID
		moves, refused := Drain(c, id)
		if len(refused) != 0 {
			t.Fatalf("seed %d: %+v", seed, refused[:1])
		}
		checkMoves(t, c, moves)
		for _, p := range apply(c, moves).Partitions {
			if slices.Contains(p.Replicas, id) {
				t.Fatalf("seed %d: %s/%d stays on %d", seed, p.Topic, p.ID, id)
			}
		}
	}
}

func TestDrainOfALostBrokerRestoresThreeCopies(t *testing.T) {
	brokers := bank(2)
	brokers[0].Lost = true
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 9, 17}, Leader: 9}}}
	moves, refused := Drain(c, 1)
	if len(refused) != 0 || len(moves) != 1 || slices.Contains(moves[0].To, 1) || len(moves[0].To) != 3 {
		t.Errorf("moves %+v, refused %+v", moves, refused)
	}
}

// A partition already wrong is put right when it is touched, or a decommission
// would hold on to its fault.
func TestDrainMendsTheRule(t *testing.T) {
	brokers := bank(2)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 2, 9}, Leader: 1}}}
	moves, refused := Drain(c, 9)
	if len(refused) != 0 {
		t.Fatalf("%+v", refused)
	}
	checkMoves(t, c, moves)
}

func TestResize(t *testing.T) {
	brokers := bank(2)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 9, 17}, Leader: 1, Size: 10}}}
	all := func(Partition) bool { return true }
	moves, refused := Resize(c, all, 4)
	if len(refused) != 0 || len(moves) != 1 || len(moves[0].To) != 4 || moves[0].Bytes != 10 {
		t.Fatalf("grow: %+v %+v", moves, refused)
	}
	checkMoves(t, c, moves)
	if !slices.Equal(moves[0].To[:3], []int32{1, 9, 17}) {
		t.Errorf("the replicas that stay keep their place: %v", moves[0].To)
	}
	grown := apply(c, moves)
	moves, refused = Resize(grown, all, 3)
	if len(refused) != 0 || len(moves) != 1 || !slices.Equal(moves[0].To, []int32{1, 9, 17}) {
		t.Errorf("shrink: %+v %+v", moves, refused)
	}
	moves, refused = Resize(c, all, 2)
	if len(refused) != 0 || len(moves) != 1 || len(moves[0].To) != 2 || moves[0].To[0] != 1 {
		t.Errorf("below: %+v %+v", moves, refused)
	}
	few := Cluster{Brokers: brokers[:3], Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 2, 3}}}}
	if _, refused := Resize(few, all, 4); len(refused) != 1 || refused[0].Reason != ReasonTooFew {
		t.Errorf("too few: %+v", refused)
	}
}

// With more replicas than racks, each rack still holds one: losing
// one must not cost half of them.
func TestResizeReachesEveryRack(t *testing.T) {
	brokers := bank(2)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 9}, Leader: 1}}}
	moves, refused := Resize(c, func(Partition) bool { return true }, 4)
	if len(refused) != 0 || len(moves) != 1 {
		t.Fatalf("%+v %+v", moves, refused)
	}
	seen := map[string]int{}
	for _, id := range moves[0].To {
		seen[brokers[id-1].Rack]++
	}
	if len(seen) != 3 {
		t.Errorf("%v: %v", moves[0].To, seen)
	}
}

// classic draws a setup that Kafka meets in the field: no rack, or 1 to 6 racks
// of unequal sizes; one broker per host, or two on some hosts when shared.
func classic(r *rand.Rand, shared bool) []Broker {
	var out []Broker
	id := int32(1)
	racks := r.Intn(7)
	for rack := range max(racks, 1) {
		name := ""
		if racks > 0 {
			name = fmt.Sprint("r", rack)
		}
		for i := range 1 + r.Intn(5) {
			host := fmt.Sprint("h", id)
			if shared {
				host = fmt.Sprintf("%s-h%d", name, i/2)
			}
			out = append(out, Broker{ID: id, Rack: name, Machine: host, DiskTotal: -1, DiskUsable: -1})
			id++
		}
	}
	return out
}

// striped places n replicas as Kafka's StripedReplicaPlacer does: the racks in
// turn from a random one, a random broker in each, a rack that has none left
// skipped. n is at most the number of brokers.
func striped(r *rand.Rand, brokers []Broker, n int) []int32 {
	byRack := map[string][]int32{}
	var racks []string
	for _, b := range brokers {
		if byRack[b.Rack] == nil {
			racks = append(racks, b.Rack)
		}
		byRack[b.Rack] = append(byRack[b.Rack], b.ID)
	}
	for _, rack := range racks {
		ids := byRack[rack]
		r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	}
	var out []int32
	used := map[string]int{}
	for k := r.Intn(len(racks)); len(out) < n; k++ {
		rack := racks[k%len(racks)]
		if used[rack] < len(byRack[rack]) {
			out = append(out, byRack[rack][used[rack]])
			used[rack]++
		}
	}
	return out
}

// classicPartitions gives partitions of factor 1 to most, placed by Kafka.
func classicPartitions(r *rand.Rand, brokers []Broker, n, most int) []Partition {
	out := make([]Partition, n)
	for i := range out {
		replicas := striped(r, brokers, 1+r.Intn(min(most, len(brokers))))
		out[i] = Partition{Topic: fmt.Sprint("t", i/12), ID: int32(i % 12), Replicas: replicas, Leader: replicas[0], Size: 1 << r.Intn(30)}
	}
	return out
}

// What Kafka places on its own keeps the rule, more replicas than racks and
// racks of unequal sizes included.
func TestKafkaPlacementKeepsTheRule(t *testing.T) {
	for seed := range int64(300) {
		r := rand.New(rand.NewSource(seed))
		brokers := classic(r, false)
		c := Cluster{Brokers: brokers}
		for range 20 {
			if replicas := striped(r, brokers, 1+r.Intn(min(5, len(brokers)))); !legal(c, replicas) {
				t.Fatalf("seed %d: %v on %+v", seed, replicas, brokers)
			}
		}
	}
	// A rack of one broker and a rack of five, factor 4: Kafka puts 3 in the
	// large one.
	brokers := []Broker{{ID: 1, Rack: "a", Machine: "1"}}
	for id := int32(2); id <= 6; id++ {
		brokers = append(brokers, Broker{ID: id, Rack: "b", Machine: fmt.Sprint(id)})
	}
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 2, 3}, Leader: 1}}}
	if !legal(c, []int32{1, 2, 3, 4}) {
		t.Error("1 + 3 refused")
	}
	if legal(c, []int32{2, 3, 4, 5}) {
		t.Error("4 in one rack while the other has room")
	}
	if moves, refused := Resize(c, func(Partition) bool { return true }, 4); len(refused) != 0 || len(moves) != 1 {
		t.Errorf("factor 4: %+v %+v", moves, refused)
	}
}

func TestPlansKeepTheRuleOnClassicSetups(t *testing.T) {
	for seed := range int64(60) {
		r := rand.New(rand.NewSource(seed))
		shared := seed%2 == 1
		brokers := classic(r, shared)
		if len(brokers) < 2 {
			continue
		}
		c := Cluster{Brokers: brokers, Partitions: classicPartitions(r, brokers, 200, min(5, len(brokers)-1))}
		id := brokers[r.Intn(len(brokers))].ID
		moves, refused := Drain(c, id)
		checkMoves(t, c, moves, id)
		for _, p := range apply(c, moves).Partitions {
			if slices.Contains(p.Replicas, id) && !slices.ContainsFunc(refused, func(f Refusal) bool { return f.Topic == p.Topic && f.Partition == p.ID }) {
				t.Fatalf("seed %d: %s/%d stays on %d", seed, p.Topic, p.ID, id)
			}
		}
		// Only what no list of the brokers that stay could hold is refused.
		checkRefusals(t, c, refused, id)
		moves, refused = Rebalance(c)
		checkMoves(t, c, moves)
		checkRefusals(t, c, refused)
	}
}

// checkRefusals fails on a refused partition that some list of the brokers
// left could hold within the rule.
func checkRefusals(t *testing.T, c Cluster, refused []Refusal, leaving ...int32) {
	t.Helper()
	w := newWorld(Cluster{Brokers: c.Brokers})
	w.measure(func(id int32) bool { return slices.Contains(leaving, id) })
	var among []int32
	for _, b := range c.Brokers {
		if !b.Lost && !slices.Contains(leaving, b.ID) {
			among = append(among, b.ID)
		}
	}
	for _, f := range refused {
		n := 0
		for _, p := range c.Partitions {
			if p.Topic == f.Topic && p.ID == f.Partition {
				n = len(p.Replicas)
			}
		}
		var pick func(from int, list []int32) []int32
		pick = func(from int, list []int32) []int32 {
			if len(list) == n {
				if w.legal(list) {
					return slices.Clone(list)
				}
				return nil
			}
			for i := from; i < len(among); i++ {
				if found := pick(i+1, append(list, among[i])); found != nil {
					return found
				}
			}
			return nil
		}
		if found := pick(0, nil); found != nil {
			t.Fatalf("%s/%d refused, while %v keeps the rule on %+v", f.Topic, f.Partition, found, c.Brokers)
		}
	}
}

// A host name found in two racks is two hosts: the pass across racks does not
// take it for one and gather copies.
func TestHostNamesSharedAcrossRacks(t *testing.T) {
	brokers := []Broker{{ID: 1, Rack: "a", Machine: "kafka1"}, {ID: 2, Rack: "a", Machine: "kafka2"}, {ID: 3, Rack: "b", Machine: "kafka1"}}
	for id := int32(4); id <= 10; id++ {
		rack := "b"
		if id >= 7 {
			rack = "c"
		}
		brokers = append(brokers, Broker{ID: id, Rack: rack, Machine: fmt.Sprint("kafka", id)})
	}
	r := rand.New(rand.NewSource(9))
	c := Cluster{Brokers: brokers}
	for len(c.Partitions) < 400 {
		replicas := []int32{int32(1 + r.Intn(2)), int32(3 + r.Intn(4)), int32(7 + r.Intn(4))}
		if legal(c, replicas) {
			c.Partitions = append(c.Partitions, Partition{Topic: "t", ID: int32(len(c.Partitions)), Replicas: replicas, Leader: replicas[0], Size: 1 << r.Intn(20)})
		}
	}
	moves, refused := Rebalance(c)
	if len(refused) != 0 {
		t.Fatalf("%+v", refused[0])
	}
	checkMoves(t, c, moves)
}

// The factor above the number of hosts: the copy taken out is the one whose
// new place reaches a host left out.
func TestRebalanceReachesTheHostLeftOut(t *testing.T) {
	brokers := []Broker{
		{ID: 1, Rack: "r0", Machine: "r0-h0"}, {ID: 2, Rack: "r0", Machine: "r0-h0"},
		{ID: 3, Rack: "r1", Machine: "r1-h0"}, {ID: 4, Rack: "r1", Machine: "r1-h0"},
		{ID: 5, Rack: "r1", Machine: "r1-h1"}, {ID: 6, Rack: "r1", Machine: "r1-h1"},
	}
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{3, 1, 4, 2}, Leader: 3}}}
	moves, refused := Rebalance(c)
	if len(refused) != 0 || len(moves) != 1 {
		t.Fatalf("%+v %+v", moves, refused)
	}
	checkMoves(t, c, moves)
}

// Emptying the only broker of a rack spreads its copies over the racks left.
func TestDrainOfTheOnlyBrokerOfARack(t *testing.T) {
	brokers := []Broker{{ID: 1, Rack: "a", Machine: "1"}}
	for id := int32(2); id <= 7; id++ {
		brokers = append(brokers, Broker{ID: id, Rack: fmt.Sprint("r", id%2), Machine: fmt.Sprint(id)})
	}
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 2, 3}, Leader: 1}}}
	moves, refused := Drain(c, 1)
	if len(refused) != 0 || len(moves) != 1 || slices.Contains(moves[0].To, 1) || len(moves[0].To) != 3 {
		t.Fatalf("%+v %+v", moves, refused)
	}
	checkMoves(t, c, moves, 1)
}

func TestRebalanceSpreadsWhatIsGathered(t *testing.T) {
	brokers := bank(2)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 5, 9, 13}, Leader: 1}}}
	if legal(c, []int32{1, 5, 9, 13}) {
		t.Error("2 + 2 + 0 leaves a rack out")
	}
	moves, refused := Rebalance(c)
	if len(refused) != 0 || len(moves) != 1 {
		t.Fatalf("%+v %+v", moves, refused)
	}
	checkMoves(t, c, moves)
	if moves[0].To[0] != 1 {
		t.Errorf("the preferred leader goes first: %v", moves[0].To)
	}
}

// spreadOf gives the largest gap between the brokers of a rack, as a share
// of their mean.
func spreadOf(balance []BrokerBalance, brokers []Broker, measure func(BrokerBalance) float64) float64 {
	worst := 0.0
	for _, rack := range []string{"dc0", "dc1", "dc2"} {
		ids := inRack(brokers, rack)
		lo, hi, sum := -1.0, 0.0, 0.0
		for _, b := range balance {
			if slices.Contains(ids, b.ID) {
				v := measure(b)
				sum += v
				hi = max(hi, v)
				if lo < 0 || v < lo {
					lo = v
				}
			}
		}
		if sum > 0 {
			worst = max(worst, (hi-lo)/(sum/float64(len(ids))))
		}
	}
	return worst
}

func TestRebalanceEvensOutARack(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	brokers := bank(3)
	// A third of the brokers of each rack hold everything.
	c := Cluster{Brokers: brokers, Partitions: random(r, brokers, 6000, 0.34)}
	moves, refused := Rebalance(c)
	if len(refused) != 0 {
		t.Fatalf("%+v", refused[:1])
	}
	checkMoves(t, c, moves)
	rackOf := map[int32]string{}
	for _, b := range brokers {
		rackOf[b.ID] = b.Rack
	}
	for _, m := range moves {
		from := map[string]int{}
		for _, id := range m.From {
			from[rackOf[id]]++
		}
		for _, id := range m.To {
			from[rackOf[id]]--
		}
		for rack, n := range from {
			if n != 0 {
				t.Fatalf("%s/%d changes rack %s: %v to %v", m.Topic, m.Partition, rack, m.From, m.To)
			}
		}
	}
	after := Balance(c, moves)
	bytes := spreadOf(after, brokers, func(b BrokerBalance) float64 { return float64(b.BytesTo) })
	replicas := spreadOf(after, brokers, func(b BrokerBalance) float64 { return float64(b.ReplicasTo) })
	if bytes > 0.12 || replicas > 0.12 {
		t.Errorf("gap left: bytes %.3f, replicas %.3f", bytes, replicas)
	}
	lo, hi := 1<<30, 0
	for _, b := range after {
		lo, hi = min(lo, b.LeadersTo), max(hi, b.LeadersTo)
	}
	if mean := 6000 / len(brokers); float64(hi-lo) > 0.2*float64(mean)+2 {
		t.Errorf("leaders from %d to %d, mean %d", lo, hi, mean)
	}
	t.Logf("%d moves, gaps: bytes %.3f, replicas %.3f, leaders %d to %d", len(moves), bytes, replicas, lo, hi)
}

// Six racks and a factor of 3: racks that hold different shares only level out
// across racks.
func TestRebalanceLevelsRacksApart(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	var brokers []Broker
	for id := int32(1); id <= 12; id++ {
		brokers = append(brokers, Broker{ID: id, Rack: fmt.Sprint("r", (id-1)/2), Machine: fmt.Sprint(id), DiskTotal: -1, DiskUsable: -1})
	}
	parts := make([]Partition, 3000)
	for i := range parts {
		// Most of them on the first three racks.
		racks := r.Perm(6)[:3]
		if r.Intn(5) > 0 {
			racks = r.Perm(3)
		}
		var replicas []int32
		for _, rack := range racks {
			replicas = append(replicas, int32(rack*2+1+r.Intn(2)))
		}
		parts[i] = Partition{Topic: fmt.Sprint("t", i/12), ID: int32(i % 12), Replicas: replicas, Leader: replicas[0], Size: 1 << r.Intn(20)}
	}
	c := Cluster{Brokers: brokers, Partitions: parts}
	moves, refused := Rebalance(c)
	if len(refused) != 0 {
		t.Fatalf("%+v", refused[:1])
	}
	checkMoves(t, c, moves)
	gap := func(measure func(BrokerBalance) float64) float64 {
		lo, hi, sum := -1.0, 0.0, 0.0
		for _, b := range Balance(c, moves) {
			v := measure(b)
			sum += v
			hi = max(hi, v)
			if lo < 0 || v < lo {
				lo = v
			}
		}
		return (hi - lo) / (sum / float64(len(brokers)))
	}
	bytes := gap(func(b BrokerBalance) float64 { return float64(b.BytesTo) })
	replicas := gap(func(b BrokerBalance) float64 { return float64(b.ReplicasTo) })
	if bytes > 0.12 || replicas > 0.12 {
		t.Errorf("gap left over the cluster: bytes %.3f, replicas %.3f", bytes, replicas)
	}
	t.Logf("%d moves, %d bytes from another rack, gaps: bytes %.3f, replicas %.3f", len(moves), Across(c, moves), bytes, replicas)
}

func TestAcross(t *testing.T) {
	brokers := bank(1)
	c := Cluster{Brokers: brokers, Partitions: []Partition{
		{Topic: "t", ID: 0, Replicas: []int32{1, 5, 9}, Leader: 1, Size: 100},
		{Topic: "t", ID: 1, Replicas: []int32{1, 5, 9}, Leader: 1, Size: 10},
		{Topic: "t", ID: 2, Replicas: []int32{1, 5, 9}, Leader: -1, Size: 1},
	}}
	moves := []Move{
		// A follower within its rack fetches from the leader in another.
		{Topic: "t", Partition: 0, From: []int32{1, 5, 9}, To: []int32{1, 6, 9}},
		// The leader within its rack stays there.
		{Topic: "t", Partition: 1, From: []int32{1, 5, 9}, To: []int32{2, 5, 9}},
		// Without a leader, nothing is fetched yet.
		{Topic: "t", Partition: 2, From: []int32{1, 5, 9}, To: []int32{1, 6, 9}},
	}
	if got := Across(c, moves); got != 100 {
		t.Errorf("%d", got)
	}
}

func TestRebalanceOfABalancedClusterMovesLittle(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	brokers := bank(3)
	c := Cluster{Brokers: brokers, Partitions: random(r, brokers, 6000, 1)}
	first, _ := Rebalance(c)
	again, _ := Rebalance(apply(c, first))
	if len(again) > len(first)/10 {
		t.Errorf("%d moves, then %d more", len(first), len(again))
	}
}

func TestRebalanceIsBounded(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	brokers := bank(3)
	c := Cluster{Brokers: brokers, Partitions: random(r, brokers, 6000, 0.34)}
	moves, _ := rebalance(c, 50)
	data := 0
	for _, m := range moves {
		if m.Bytes > 0 {
			data++
		}
	}
	if data > 50 {
		t.Errorf("%d moves of data", data)
	}
}

func TestMovingPartitionsAreLeftAlone(t *testing.T) {
	brokers := bank(2)
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 9, 17}, Leader: 1, Moving: true}}}
	if moves, _ := Drain(c, 1); len(moves) != 0 {
		t.Errorf("%+v", moves)
	}
}

func TestRebalanceAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	r := rand.New(rand.NewSource(11))
	brokers := bank(3)
	c := Cluster{Brokers: brokers, Partitions: random(r, brokers, 100_000, 0.5)}
	begin := time.Now()
	moves, refused := Rebalance(c)
	took := time.Since(begin)
	balance := Balance(c, moves)
	t.Logf("%d moves, %d refused, %s, balance %s", len(moves), len(refused), took, time.Since(begin)-took)
	if took > 10*time.Second {
		t.Errorf("%s", took)
	}
	if len(balance) != len(brokers) {
		t.Errorf("%d brokers", len(balance))
	}
}

func TestBalance(t *testing.T) {
	brokers := bank(2)
	brokers[1].DiskTotal, brokers[1].DiskUsable = 1000, 200
	brokers[2].DiskTotal, brokers[2].DiskUsable = 1000, 900
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 9, 17}, Leader: 1, Size: 150}}}
	moves := []Move{{Topic: "t", Partition: 0, From: []int32{1, 9, 17}, To: []int32{2, 9, 17}, Bytes: 150}}
	b := Balance(c, moves)
	if b[0].Out != 1 || b[0].ReplicasTo != 0 || b[0].LeadersTo != 0 {
		t.Errorf("leaving: %+v", b[0])
	}
	if b[1].In != 1 || b[1].BytesIn != 150 || b[1].LeadersTo != 1 || b[1].DiskPercent != 95 {
		t.Errorf("arriving: %+v", b[1])
	}
	if b[2].DiskPercent != 10 {
		t.Errorf("not concerned: %+v", b[2])
	}
	if got := Overfull(b); !slices.Equal(got, []int32{2}) {
		t.Errorf("overfull: %v", got)
	}
}

// Brokers without a rack among racks are no rack of their own: with a factor
// above the racks named, the rule would put a copy of every partition on them.
// A plan is refused and names them, as Kafka refuses such a mix; a drain of
// those brokers, which leaves racks only, goes.
func TestBrokersWithoutARackAmongRacksAreRefused(t *testing.T) {
	var brokers []Broker
	for id := int32(1); id <= 12; id++ {
		rack := "a"
		if id > 6 {
			rack = "b"
		}
		brokers = append(brokers, Broker{ID: id, Rack: rack, Machine: fmt.Sprint("h", id), DiskTotal: -1, DiskUsable: -1})
	}
	brokers = append(brokers, Broker{ID: 13, Machine: "h13", DiskTotal: -1, DiskUsable: -1})
	var parts []Partition
	for i := range int32(6) {
		parts = append(parts, Partition{Topic: "t", ID: i, Replicas: []int32{1 + i, 7 + i, 1 + (i+1)%6}, Leader: 1 + i, Size: 1})
	}
	parts = append(parts, Partition{Topic: "t", ID: 6, Replicas: []int32{13, 1, 7}, Leader: 13, Size: 1})
	c := Cluster{Brokers: brokers, Partitions: parts}
	all := func(Partition) bool { return true }
	refusedAll := func(name string, moves []Move, refused []Refusal, n int) {
		t.Helper()
		if len(moves) != 0 || len(refused) != n {
			t.Fatalf("%s: moves %+v, refused %+v", name, moves, refused)
		}
		for _, f := range refused {
			if f.Reason != ReasonUnracked+":13" {
				t.Errorf("%s: %+v", name, f)
			}
		}
	}
	moves, refused := Rebalance(c)
	refusedAll("rebalance", moves, refused, len(parts))
	moves, refused = Resize(c, all, 3)
	refusedAll("resize", moves, refused, len(parts))
	moves, refused = Relocate(c, all, []int32{1}, []int32{2, 3})
	refusedAll("relocate", moves, refused, 3)
	moves, refused = Drain(c, 13)
	if len(refused) != 0 || len(moves) != 1 || slices.Contains(moves[0].To, 13) {
		t.Fatalf("drain: moves %+v, refused %+v", moves, refused)
	}
	checkMoves(t, c, moves, 13)
}

// A relocation of every broker of a rack weighs the rule without them, as the
// drains of those brokers one by one would.
func TestRelocatingARackIsWeighedAsDrains(t *testing.T) {
	brokers := bank(1)
	var parts []Partition
	for i := range int32(4) {
		parts = append(parts, Partition{Topic: "t", ID: i, Replicas: []int32{1 + i, 5 + i, 9 + i}, Leader: 1 + i, Size: 1})
	}
	c := Cluster{Brokers: brokers, Partitions: parts}
	from := inRack(brokers, "dc2")
	moves, refused := Relocate(c, func(Partition) bool { return true }, from, append(inRack(brokers, "dc0"), inRack(brokers, "dc1")...))
	if len(refused) != 0 || len(moves) != len(parts) {
		t.Fatalf("moves %+v, refused %+v", moves, refused)
	}
	checkMoves(t, c, moves, from...)
	for _, m := range moves {
		if slices.ContainsFunc(m.To, func(id int32) bool { return slices.Contains(from, id) }) {
			t.Errorf("stays on the rack: %+v", m)
		}
	}
}

// A selection that names partitions of two topics moves those and no other, off the brokers
// asked and onto those allowed, in one list.
func TestRelocateTakesPartitionsOfSeveralTopics(t *testing.T) {
	c := Cluster{Brokers: bank(2), Partitions: []Partition{
		{Topic: "a", ID: 0, Replicas: []int32{1, 9, 17}, Size: 10},
		{Topic: "a", ID: 1, Replicas: []int32{1, 9, 17}, Size: 10},
		{Topic: "b", ID: 0, Replicas: []int32{1, 9, 17}, Size: 10},
		{Topic: "b", ID: 1, Replicas: []int32{2, 10, 18}, Size: 10},
		{Topic: "c", ID: 0, Replicas: []int32{1, 9, 17}, Size: 10},
	}}
	chosen := map[string]map[int32]bool{"a": {1: true}, "b": {0: true, 1: true}}
	moves, refused := Relocate(c, func(p Partition) bool { return chosen[p.Topic][p.ID] }, []int32{1}, []int32{3, 4, 5, 6})
	if len(refused) != 0 {
		t.Fatalf("refused %+v", refused)
	}
	// b/1 does not hold broker 1: nothing leaves it.
	var got []string
	for _, m := range moves {
		got = append(got, fmt.Sprintf("%s/%d", m.Topic, m.Partition))
		if slices.Contains(m.To, 1) || !slices.Contains([]int32{3, 4, 5, 6}, m.To[0]) || !slices.Equal(m.To[1:], []int32{9, 17}) {
			t.Errorf("%+v", m)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"a/1", "b/0"}) {
		t.Errorf("moved %v", got)
	}
}
