package diag

import (
	"testing"

	"koncierge/internal/source"
)

func lostSet(ids ...int32) map[int32]bool {
	out := map[int32]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func TestNextLeader(t *testing.T) {
	// The ISR is not in the assignment order: the election follows the latter.
	base := source.Partition{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{3, 2, 1}}
	offline2 := base
	offline2.Offline = []int32{2}
	leaderless := source.Partition{Leader: -1, Replicas: []int32{1, 2}, ISR: []int32{1}}
	for name, c := range map[string]struct {
		p    source.Partition
		lost map[int32]bool
		want int32
		ok   bool
	}{
		"leader lost":        {base, lostSet(1), 2, true},
		"follower lost":      {base, lostSet(3), 1, true},
		"next one offline":   {offline2, lostSet(1), 3, true},
		"all lost":           {base, lostSet(1, 2, 3), -1, false},
		"no leader already":  {leaderless, nil, -1, false},
		"out of ISR skipped": {source.Partition{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 3}}, lostSet(1), 3, true},
	} {
		if id, ok := NextLeader(&c.p, c.lost); id != c.want || ok != c.ok {
			t.Errorf("%s: %d %v, want %d %v", name, id, ok, c.want, c.ok)
		}
	}
}

func TestStopEffect(t *testing.T) {
	three := source.Partition{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}}
	two := source.Partition{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2}}
	one := source.Partition{Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}
	closed := source.Partition{Leader: 2, Replicas: []int32{1, 2, 3}, ISR: []int32{2}}
	leaderless := source.Partition{Leader: -1, Replicas: []int32{1, 2}, ISR: []int32{2}}
	for name, c := range map[string]struct {
		p             source.Partition
		min           int32
		before, after Loss
	}{
		"3 to 2 stays open":     {three, 2, Loss{Copies: 3}, Loss{Copies: 2}},
		"2 to 1 closes":         {two, 2, Loss{Copies: 2}, Loss{Copies: 1, Closed: true}},
		"factor 1 goes offline": {one, 1, Loss{Copies: 1}, Loss{Offline: true}},
		"closed already":        {closed, 2, Loss{Copies: 1, Closed: true}, Loss{Copies: 1, Closed: true}},
		"no leader":             {leaderless, 2, Loss{Offline: true}, Loss{Offline: true}},
		"min 0 counts as 1":     {two, 0, Loss{Copies: 2}, Loss{Copies: 1}},
	} {
		if before, after := StopEffect(&c.p, c.min, lostSet(1)); before != c.before || after != c.after {
			t.Errorf("%s: %+v %+v, want %+v %+v", name, before, after, c.before, c.after)
		}
	}

	// The same sums as the exposure of the broker.
	cl, _, kn := small(t)
	topo := read(t, cl)
	e, ok := Expose(Input{Topology: topo, Known: kn}, "broker", "1")
	if !ok {
		t.Fatal("no broker 1")
	}
	offline, closedN := 0, 0
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			_, after := StopEffect(&topo.Topics[i].Partitions[j], topo.Topics[i].MinISR, lostSet(1))
			if after.Offline {
				offline++
			}
			if after.Closed {
				closedN++
			}
		}
	}
	if offline != e.Offline || closedN != e.UnderMinISR || offline+closedN == 0 {
		t.Errorf("offline %d, closed %d, exposure %d and %d", offline, closedN, e.Offline, e.UnderMinISR)
	}
}

func TestQuorumAfter(t *testing.T) {
	topo := &source.Topology{Quorum: &source.Quorum{LeaderID: 1, Voters: []int32{1, 2, 3}}}
	check := func(name string, lost map[int32]bool, kept int) {
		t.Helper()
		if got := QuorumAfter(topo, lost); got == nil || *got != (QuorumLeft{Voters: 3, Kept: kept, Need: 2}) {
			t.Errorf("%s: %+v, want %d kept", name, got, kept)
		}
	}
	check("one lost", lostSet(1), 2)
	check("two lost", lostSet(1, 2), 1)
	check("not a voter", lostSet(9), 3)
	topo.Quorum.Newest, topo.Quorum.LastFetch = 100_000, map[int32]int64{2: 100_000, 3: 1}
	check("a silent one", lostSet(2), 1)
	if got := QuorumAfter(&source.Topology{}, nil); got != nil {
		t.Errorf("no quorum: %+v", got)
	}
}
