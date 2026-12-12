package placement

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

// tangled draws a topology without the symmetry of a bench: 1 to 5 racks, or
// none, each of 1 to 4 hosts of 1 to 4 brokers, host names shared across racks
// at times, and a broker in ten lost.
func tangled(r *rand.Rand) []Broker {
	var out []Broker
	id := int32(1)
	racks := r.Intn(6)
	shared := r.Intn(3) == 0
	for rack := range max(racks, 1) {
		name := ""
		if racks > 0 {
			name = fmt.Sprint("r", rack)
		}
		for h := range 1 + r.Intn(4) {
			host := fmt.Sprintf("%s-h%d", name, h)
			if shared {
				host = fmt.Sprint("h", h)
			}
			for range 1 + r.Intn(4) {
				out = append(out, Broker{ID: id, Rack: name, Machine: host, Lost: r.Intn(10) == 0, DiskTotal: -1, DiskUsable: -1})
				id++
			}
		}
	}
	return out
}

// receiving lists the brokers that can receive: alive, and not leaving.
func receiving(brokers []Broker, leaving ...int32) []Broker {
	var out []Broker
	for _, b := range brokers {
		if !b.Lost && !slices.Contains(leaving, b.ID) {
			out = append(out, b)
		}
	}
	return out
}

// spreadAs gives the most of n copies that the largest of domains must hold
// when each takes one in turn while it has room: the rule written again, apart
// from the engine.
func spreadAs(sizes map[string]int, n int) int {
	for most := 1; ; most++ {
		held := 0
		for _, size := range sizes {
			held += min(most, size)
		}
		if held >= n || most >= n {
			return most
		}
	}
}

// keeps is the oracle of the rule: the copies split among the racks as Kafka
// splits them, then in each rack among its hosts by the copies it holds; as
// many racks, and in each rack as many hosts, as they can reach.
func keeps(brokers []Broker, list []int32, leaving ...int32) bool {
	byID := map[int32]Broker{}
	for _, b := range brokers {
		byID[b.ID] = b
	}
	room := map[string]int{}
	hosts := map[string]map[string]int{}
	for _, b := range receiving(brokers, leaving...) {
		room[b.Rack]++
		if hosts[b.Rack] == nil {
			hosts[b.Rack] = map[string]int{}
		}
		hosts[b.Rack][b.Machine]++
	}
	inRack := map[string]int{}
	onHost := map[string]map[string]int{}
	for _, id := range list {
		b := byID[id]
		inRack[b.Rack]++
		if onHost[b.Rack] == nil {
			onHost[b.Rack] = map[string]int{}
		}
		onHost[b.Rack][b.Machine]++
	}
	if len(inRack) < min(len(list), max(len(room), 1)) {
		return false
	}
	for rack, held := range inRack {
		if held > spreadAs(room, len(list)) {
			return false
		}
		if len(onHost[rack]) < min(held, len(hosts[rack])) {
			return false
		}
		for _, on := range onHost[rack] {
			if len(hosts[rack]) > 0 && on > spreadAs(hosts[rack], held) {
				return false
			}
		}
	}
	return true
}

// stripedHosts places n copies as Kafka places them among the racks, a rack in
// turn while it has room, then each rack its copies among its hosts the same
// way: the list that shows the rule can be kept.
func stripedHosts(brokers []Broker, n int) []int32 {
	type host struct {
		ids  []int32
		used int
	}
	var racks []string
	byRack := map[string][]*host{}
	at := map[[2]string]*host{}
	for _, b := range brokers {
		key := [2]string{b.Rack, b.Machine}
		if byRack[b.Rack] == nil {
			racks = append(racks, b.Rack)
		}
		if at[key] == nil {
			at[key] = &host{}
			byRack[b.Rack] = append(byRack[b.Rack], at[key])
		}
		at[key].ids = append(at[key].ids, b.ID)
	}
	turn := map[string]int{}
	var out []int32
	for len(out) < n {
		before := len(out)
		for _, rack := range racks {
			if len(out) == n {
				break
			}
			// The next host of the rack that has a broker left.
			hs := byRack[rack]
			for k := range len(hs) {
				h := hs[(turn[rack]+k)%len(hs)]
				if h.used < len(h.ids) {
					out = append(out, h.ids[h.used])
					h.used++
					turn[rack] = (turn[rack] + k + 1) % len(hs)
					break
				}
			}
		}
		if len(out) == before {
			return nil
		}
	}
	return out
}

// randomPartitions gives partitions of factor 1 to most on brokers drawn at
// random, lost ones included: most of them break the rule.
func randomPartitions(r *rand.Rand, brokers []Broker, n, most int) []Partition {
	out := make([]Partition, n)
	for i := range out {
		f := 1 + r.Intn(min(most, len(brokers)))
		var replicas []int32
		for _, k := range r.Perm(len(brokers))[:f] {
			replicas = append(replicas, brokers[k].ID)
		}
		out[i] = Partition{Topic: fmt.Sprint("t", i/8), ID: int32(i % 8), Replicas: replicas, Leader: replicas[0], Size: 1 << r.Intn(24)}
	}
	return out
}

// checkKept fails on a move whose list breaks the rule as the oracle reads it,
// or keeps a broker lost or leaving, a new order of the same brokers aside.
func checkKept(t *testing.T, seed int64, c Cluster, moves []Move, leaving ...int32) {
	t.Helper()
	gone := map[int32]bool{}
	for _, b := range c.Brokers {
		gone[b.ID] = b.Lost || slices.Contains(leaving, b.ID)
	}
	for _, m := range moves {
		same := slices.Equal(slices.Sorted(slices.Values(m.From)), slices.Sorted(slices.Values(m.To)))
		if !same && (!keeps(c.Brokers, m.To, leaving...) || slices.ContainsFunc(m.To, func(id int32) bool { return gone[id] })) {
			t.Fatalf("seed %d: %s/%d: %v breaks the rule on %+v", seed, m.Topic, m.Partition, m.To, c.Brokers)
		}
	}
}

// legalAmong says whether some list of n of the brokers given keeps the rule,
// trying them all; false with too many to try, said by tried.
func legalAmong(brokers []Broker, among []int32, n int, leaving ...int32) (found, tried bool) {
	combos := 1.0
	for i := range n {
		combos = combos * float64(len(among)-i) / float64(i+1)
	}
	if combos > 200_000 {
		return false, false
	}
	// A list with more copies in a rack than a rack may hold is cut short.
	rackOf, room := map[int32]string{}, map[string]int{}
	for _, b := range brokers {
		rackOf[b.ID] = b.Rack
	}
	for _, b := range receiving(brokers, leaving...) {
		room[b.Rack]++
	}
	most, inRack := spreadAs(room, n), map[string]int{}
	var pick func(from int, list []int32) bool
	pick = func(from int, list []int32) bool {
		if len(list) == n {
			return keeps(brokers, list, leaving...)
		}
		for i := from; i < len(among); i++ {
			rack := rackOf[among[i]]
			if inRack[rack] == most {
				continue
			}
			inRack[rack]++
			found := pick(i+1, append(list, among[i]))
			inRack[rack]--
			if found {
				return true
			}
		}
		return false
	}
	return pick(0, nil), true
}

// The rule on the hosts holds whenever the one on the racks does: the copies of
// a partition fit as soon as there are brokers enough to receive them, whatever
// the racks, the hosts and the brokers lost. The engine finds such a list each
// time, every list it gives keeps both rules, and what it refuses no list keeps.
func TestTheHostRuleHoldsWheneverTheRackRuleDoes(t *testing.T) {
	seeds := int64(1500)
	if testing.Short() {
		seeds = 150
	}
	checked, skipped := 0, 0
	for seed := range seeds {
		r := rand.New(rand.NewSource(seed))
		brokers := tangled(r)
		alive := receiving(brokers)
		if len(alive) < 2 {
			continue
		}
		// Satisfiable: a list striped by rack then by host keeps the rule for
		// every factor the brokers alive can receive.
		for n := 1; n <= min(6, len(alive)); n++ {
			if list := stripedHosts(alive, n); list == nil || !keeps(brokers, list) {
				t.Fatalf("seed %d: no list of %d striped by rack then host: %v on %+v", seed, n, list, brokers)
			}
		}
		c := Cluster{Brokers: brokers, Partitions: randomPartitions(r, brokers, 40, 6)}

		// A rebalance puts every partition right, and refuses none.
		moves, refused := Rebalance(c)
		for _, f := range refused {
			if n := len(c.Partitions[slices.IndexFunc(c.Partitions, func(p Partition) bool { return p.Topic == f.Topic && p.ID == f.Partition })].Replicas); n <= len(alive) {
				t.Fatalf("seed %d: rebalance refuses %+v, of %d copies on %d brokers alive", seed, f, n, len(alive))
			}
		}
		checkMoves(t, c, moves)
		checkKept(t, seed, c, moves)
		checkFactor(t, seed, moves, 0)
		for _, p := range apply(c, moves).Partitions {
			if len(p.Replicas) <= len(alive) && !keeps(brokers, p.Replicas) {
				t.Fatalf("seed %d: %s/%d left at %v", seed, p.Topic, p.ID, p.Replicas)
			}
		}

		// A factor that the brokers alive can receive is always given.
		factor := 1 + r.Intn(min(6, len(alive)))
		moves, refused = Resize(c, func(Partition) bool { return true }, factor)
		if len(refused) != 0 {
			t.Fatalf("seed %d: factor %d refused on %d brokers alive: %+v", seed, factor, len(alive), refused[0])
		}
		checkMoves(t, c, moves)
		for _, p := range apply(c, moves).Partitions {
			if len(p.Replicas) != factor || !keeps(brokers, p.Replicas) {
				t.Fatalf("seed %d: factor %d: %s/%d at %v", seed, factor, p.Topic, p.ID, p.Replicas)
			}
		}

		// A drain refuses only what the brokers left cannot receive.
		id := alive[r.Intn(len(alive))].ID
		moves, refused = Drain(c, id)
		checkMoves(t, c, moves, id)
		checkKept(t, seed, c, moves, id)
		checkFactor(t, seed, moves, 0)
		for _, f := range refused {
			p := c.Partitions[slices.IndexFunc(c.Partitions, func(p Partition) bool { return p.Topic == f.Topic && p.ID == f.Partition })]
			if len(p.Replicas) <= len(alive)-1 {
				t.Fatalf("seed %d: the drain of %d refuses %v, %d brokers left", seed, id, p.Replicas, len(alive)-1)
			}
		}
		for _, m := range moves {
			if slices.Contains(m.To, id) {
				t.Fatalf("seed %d: %s/%d stays on %d", seed, m.Topic, m.Partition, id)
			}
		}

		// A relocation to some brokers: what it refuses, no list of the
		// brokers allowed keeps. Of every partition, it relocates whole
		// brokers: the rule is weighed without them, as in a drain.
		var from, to []int32
		for _, b := range brokers {
			switch r.Intn(4) {
			case 0:
				from = append(from, b.ID)
			case 1, 2:
				to = append(to, b.ID)
			}
		}
		if len(from) == 0 {
			continue
		}
		moves, refused = Relocate(c, func(Partition) bool { return true }, from, to)
		checkMoves(t, c, moves, from...)
		checkKept(t, seed, c, moves, from...)
		checkFactor(t, seed, moves, 0)
		for _, f := range refused {
			p := c.Partitions[slices.IndexFunc(c.Partitions, func(p Partition) bool { return p.Topic == f.Topic && p.ID == f.Partition })]
			var among []int32
			for _, b := range alive {
				if !slices.Contains(from, b.ID) && (slices.Contains(to, b.ID) || slices.Contains(p.Replicas, b.ID)) {
					among = append(among, b.ID)
				}
			}
			found, tried := legalAmong(brokers, among, len(p.Replicas), from...)
			if !tried {
				skipped++
				continue
			}
			checked++
			if found {
				t.Fatalf("seed %d: %s/%d refused, while a list of %v keeps the rule", seed, p.Topic, p.ID, among)
			}
		}
	}
	t.Logf("%d seeds; refusals of a relocation proven by trying every list: %d, too many lists to try: %d", seeds, checked, skipped)
}

// A factor refused moves nothing: no list beside the refusal, as the shrink
// before it used to leave.
func TestARefusedResizeMovesNothing(t *testing.T) {
	brokers := bank(1)
	for i := 4; i < len(brokers); i++ {
		brokers[i].Lost = true
	}
	c := Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 2, 5, 6, 9, 10}, Leader: 1}}}
	moves, refused := Resize(c, func(Partition) bool { return true }, 5)
	if len(refused) != 1 || refused[0].Reason != ReasonTooFew || len(moves) != 0 {
		t.Errorf("moves %+v, refused %+v", moves, refused)
	}
}

// The case of the review of the 3rd of November: a rack of one host beside a
// rack of three, factor 4. Two copies go to each rack, both on the one host of
// the first: the rule on the hosts weighs each rack apart.
func TestOneHostBesideThreeAtFactorFour(t *testing.T) {
	brokers := []Broker{}
	for id := int32(1); id <= 4; id++ {
		brokers = append(brokers, Broker{ID: id, Rack: "a", Machine: "a1", DiskTotal: -1, DiskUsable: -1})
	}
	for id := int32(5); id <= 16; id++ {
		brokers = append(brokers, Broker{ID: id, Rack: "b", Machine: fmt.Sprint("b", (id-5)/4), DiskTotal: -1, DiskUsable: -1})
	}
	c := Cluster{Brokers: brokers}
	if !legal(c, []int32{1, 2, 5, 9}) || !keeps(brokers, []int32{1, 2, 5, 9}) {
		t.Error("two on the one host of a, two on two hosts of b: refused")
	}
	for _, list := range [][]int32{{1, 5, 9, 13}, {1, 2, 5, 6}, {1, 2, 3, 5}} {
		if legal(c, list) || keeps(brokers, list) {
			t.Errorf("%v kept", list)
		}
	}
	c.Partitions = []Partition{
		{Topic: "t", ID: 0, Replicas: []int32{1, 5, 9}, Leader: 1, Size: 10},
		{Topic: "t", ID: 1, Replicas: []int32{1, 5, 9, 13}, Leader: 1, Size: 10},
	}
	moves, refused := Resize(c, func(p Partition) bool { return p.ID == 0 }, 4)
	if len(refused) != 0 || len(moves) != 1 || !legal(c, moves[0].To) || !slices.Equal(moves[0].To[:3], []int32{1, 5, 9}) {
		t.Errorf("factor 4: %+v %+v", moves, refused)
	}
	moves, refused = Rebalance(c)
	if len(refused) != 0 {
		t.Fatalf("rebalance: %+v", refused)
	}
	checkMoves(t, c, moves)
	for _, p := range apply(c, moves).Partitions {
		if len(p.Replicas) == 4 && !legal(c, p.Replicas) {
			t.Errorf("%d left at %v", p.ID, p.Replicas)
		}
	}
	// Each drain of a broker of b leaves a legal list too.
	for id := int32(5); id <= 16; id++ {
		moves, refused := Drain(Cluster{Brokers: brokers, Partitions: []Partition{{Topic: "t", Replicas: []int32{1, 2, 5, 9}, Leader: 1}}}, id)
		if len(refused) != 0 {
			t.Fatalf("drain of %d: %+v", id, refused)
		}
		checkMoves(t, c, moves, id)
	}
}
