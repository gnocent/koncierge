package clusters

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/source"
)

// The route judges one unit from the last capture, refuses a request that names no unit or two, and reads nothing from the cluster.
func TestRestartReadyRoute(t *testing.T) {
	r := rigWith(t, openCluster)
	rc := r.ready()
	reads := rc.n.Load()
	var out RestartReadyOut
	if code := r.get("/api/v1/clusters/demo/restart-ready?broker=1", &out); code != 200 || out.Unit != "1" || out.Kind != "broker" ||
		len(out.Brokers) != 1 || out.Brokers[0] != 1 || out.Ready.Verdict == "" || out.At == 0 {
		t.Fatalf("%d %+v", code, out)
	}
	var vs VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions?from=0", &vs); code != 200 || len(vs.Groups) == 0 {
		t.Fatalf("%d %+v", code, vs)
	}
	g := vs.Groups[0]
	var mo RestartReadyOut
	if code := r.get("/api/v1/clusters/demo/restart-ready?machine="+g.Host, &mo); code != 200 || mo.Kind != "machine" || len(mo.Brokers) != len(g.Brokers) {
		t.Errorf("machine %d %+v, want the brokers %v", code, mo, g.Brokers)
	}
	for path, want := range map[string]int{
		"/api/v1/clusters/demo/restart-ready":                    400,
		"/api/v1/clusters/demo/restart-ready?broker=1&machine=x": 400,
		"/api/v1/clusters/demo/restart-ready?broker=99":          404,
		"/api/v1/clusters/demo/restart-ready?rack=no-such-rack":  404,
	} {
		if code := r.get(path, nil); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
	if rc.n.Load() != reads {
		t.Errorf("the route read the cluster")
	}
}

// A case that the plan calls unknown is served as unknown by the route: the cluster out of reach, a capture too old, errors of the
// reading, a configuration not read, a minimum at 0. Each is set on the capture the route reads and has its own reason.
func TestRestartReadyRouteUnknownCases(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason string
		set    func(r *rig)
	}{
		{"unreachable", "unreachable", func(r *rig) {
			r.c.health = func() collector.Health {
				return collector.Health{LastTopologyAt: r.clk.Now().UnixMilli(), TopologyError: "dial tcp: refused", LastOffsetsAt: 1}
			}
		}},
		{"old", "capture_old", func(r *rig) { r.clk.Advance(time.Hour) }},
		{"errors", "read_errors", func(r *rig) {
			t := r.c.coll.Latest().Topology
			t.Errors = append(t.Errors, "describe configs: timeout")
		}},
		{"topic config", "topic_config_unread", func(r *rig) {
			for i := range r.c.coll.Latest().Topology.Topics {
				r.c.coll.Latest().Topology.Topics[i].ConfigUnread = true
			}
		}},
		{"min isr 0", "topic_config_unread", func(r *rig) {
			for i := range r.c.coll.Latest().Topology.Topics {
				r.c.coll.Latest().Topology.Topics[i].MinISR = 0
			}
		}},
		{"broker config", "broker_config_unread", func(r *rig) {
			r.c.coll.Latest().Topology.Brokers[0].Config = nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := rigWith(t, openCluster)
			r.run(6)
			tc.set(r)
			var out RestartReadyOut
			id := r.c.coll.Latest().Topology.Brokers[0].ID
			if code := r.get(fmt.Sprintf("/api/v1/clusters/demo/restart-ready?broker=%d", id), &out); code != 200 ||
				out.Ready.Verdict != operations.ReadyUnknown || !slices.Contains(out.Ready.Reasons, tc.reason) {
				t.Fatalf("%d %+v, want unknown for %s", code, out.Ready, tc.reason)
			}
		})
	}
}

// The brokers stopped in the other units are counted: stopping one makes the verdict for another one wait.
func TestRestartReadyRouteStoppedBrokers(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(6)
	if err := r.sim.StopBroker(2); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	var out RestartReadyOut
	if code := r.get("/api/v1/clusters/demo/restart-ready?broker=1", &out); code != 200 || out.Ready.Verdict == operations.ReadyYes ||
		!slices.Contains(out.Ready.Reasons, "other_unit_stopped") {
		t.Fatalf("%d %+v errors=%v, want a wait for the other stopped broker", code, out.Ready, r.c.coll.Latest().Topology.Errors)
	}
}

// A broker that was taken out, known still but holding no replica and no vote, is not a stopped one.
func TestRestartReadyARemovedBrokerIsNotStopped(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(6)
	in, ok := r.c.operationInput(t.Context())
	if !ok {
		t.Fatal("no input")
	}
	in.Known = maps.Clone(in.Known)
	in.Known[99] = source.Broker{ID: 99, Host: "gone", Port: 9092}
	// Without the topics of one replica, whose loss alone says "no" and would hide the reasons to wait.
	topo := *in.Topology
	topo.Topics = slices.DeleteFunc(slices.Clone(topo.Topics), func(tp source.Topic) bool { return len(tp.Partitions[0].Replicas) < 3 })
	in.Topology = &topo
	got := r.c.readyOf(in, diag.ScopeBroker, []int32{1})
	if (got.Verdict != operations.ReadyYes && got.Verdict != operations.ReadyYesBut) || slices.Contains(got.Reasons, "other_unit_stopped") {
		t.Errorf("%+v", got)
	}
}

// The stops are read over a bounded recall, and the answer says so when it cuts: partial with a period that starts after the recall.
func TestVersionsRouteRecallIsSaid(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(6)
	var all, late VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions?from=0", &all); code != 200 || all.Partial {
		t.Fatalf("from 0: %d partial=%v", code, all.Partial)
	}
	if code := r.get(fmt.Sprintf("/api/v1/clusters/demo/versions?from=%d", r.clk.Now().UnixMilli()), &late); code != 200 || !late.Partial {
		t.Fatalf("late: %d partial=%v", code, late.Partial)
	}
}

// With others=true, each broker outside the unit that holds a partition of it is told with how many, and how many of its
// copies are late; without it, nothing is said.
func TestRestartReadyOthers(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(6)
	const route = "/api/v1/clusters/demo/restart-ready?broker=1"
	var plain RestartReadyOut
	if code := r.get(route, &plain); code != 200 || plain.Others != nil {
		t.Fatalf("%d %+v", code, plain.Others)
	}
	shared := func() map[int32]operations.ReadyOther {
		out := map[int32]operations.ReadyOther{}
		for _, tp := range r.c.coll.Latest().Topology.Topics {
			for _, p := range tp.Partitions {
				if !slices.Contains(p.Replicas, 1) {
					continue
				}
				for _, b := range p.Replicas {
					if b == 1 {
						continue
					}
					o := out[b]
					o.Broker, o.Copies = b, o.Copies+1
					if !slices.Contains(p.ISR, b) {
						o.Late++
					}
					out[b] = o
				}
				if p.Leader != 1 {
					continue
				}
				for _, b := range p.Replicas { // the first in assignment order that is in the ISR
					if b != 1 && slices.Contains(p.ISR, b) && !slices.Contains(p.Offline, b) {
						o := out[b]
						o.Takes++
						out[b] = o
						break
					}
				}
			}
		}
		return out
	}
	check := func() map[int32]operations.ReadyOther {
		var out RestartReadyOut
		if code := r.get(route+"&others=true", &out); code != 200 {
			t.Fatalf("status %d", code)
		}
		want := shared()
		if len(want) == 0 || len(out.Others) != len(want) {
			t.Fatalf("%+v, want %+v", out.Others, want)
		}
		for i, o := range out.Others {
			if o != want[o.Broker] || (i > 0 && o.Broker <= out.Others[i-1].Broker) {
				t.Errorf("%+v, want %+v, by broker", o, want[o.Broker])
			}
		}
		taken := 0
		for _, o := range want {
			taken += o.Takes
		}
		if taken == 0 {
			t.Fatalf("nothing is taken over: %+v", want)
		}
		return want
	}
	var stop int32
	for id := range check() {
		if stop == 0 || id < stop {
			stop = id
		}
	}
	if err := r.sim.StopBroker(stop); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	if o := check()[stop]; o.Copies == 0 || o.Late != o.Copies {
		t.Errorf("a stopped broker is late on all it shares: %+v", o)
	}
}

// The quorum is told at the root: who votes, who is left once the unit is stopped, and whether the active controller is in the unit.
func TestReadyActiveControllerGoesLast(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	topo := r.c.coll.Latest().Topology
	topo.Quorum = &source.Quorum{Voters: []int32{1, 2, 3}, LeaderID: 2}
	for id, last := range map[string]bool{"1": false, "2": true} {
		var out RestartReadyOut
		if code := r.get("/api/v1/clusters/demo/restart-ready?broker="+id, &out); code != 200 || out.Quorum == nil || out.Last == nil {
			t.Fatalf("%d %+v", code, out)
		}
		q := out.Quorum
		if *out.Last != last || q.Leader == nil || *q.Leader != 2 || q.Need != 2 || len(q.Voters) != 3 || len(q.Left) != 2 ||
			slices.Contains(q.Left, out.Brokers[0]) || q.Kept == nil || !*q.Kept {
			t.Errorf("broker %s: last %v, %+v", id, *out.Last, q)
		}
	}
	// Dedicated controllers, stop of a machine: nobody knows where they run, so nothing says the quorum is kept or lost.
	q := readyQuorum(topo, "machine", []int32{1}, nil, []int32{1})
	if q.Kept != nil || len(q.Left) != 0 || !slices.Equal(q.Unknown, []int32{2, 3}) {
		t.Errorf("unknown place: %+v", q)
	}
	topo.Quorum = nil
	var out RestartReadyOut
	if code := r.get("/api/v1/clusters/demo/restart-ready?broker=1", &out); code != 200 || out.Quorum != nil || out.Last != nil {
		t.Errorf("%d, quorum not read: %+v %v", code, out.Quorum, out.Last)
	}
}

// The answer names the brokers stopped elsewhere and since when, those late on the partitions of the unit with what they lack,
// and the margin of the tightest of these partitions.
func TestReadyNamesWhoIsLate(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(6)
	if err := r.sim.StopBroker(2); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	topo := r.c.coll.Latest().Topology
	var key string
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			p := &topo.Topics[i].Partitions[j]
			if key == "" && p.Leader != 3 && slices.Contains(p.Replicas, 1) && slices.Contains(p.ISR, 3) {
				p.ISR = slices.DeleteFunc(slices.Clone(p.ISR), func(x int32) bool { return x == 3 })
				key = source.PartitionKey(topo.Topics[i].Name, p.ID)
			}
		}
	}
	var out RestartReadyOut
	if code := r.get("/api/v1/clusters/demo/restart-ready?broker=1", &out); code != 200 {
		t.Fatalf("status %d", code)
	}
	// The preset has a broker 4 gone and a broker 5 behind of its own.
	if len(out.Stopped) != 2 || out.Stopped[0].Broker != 2 || out.Stopped[0].Since == 0 {
		t.Errorf("stopped %+v", out.Stopped)
	}
	if len(out.Late) == 0 || out.Late[0].Broker != 3 || out.Late[0].Partitions != 1 || out.Late[0].First != key || out.Late[0].MissingBytes == nil {
		t.Errorf("late %+v, want the broker 3 on %s", out.Late, key)
	}
	if m := out.Margin; m == nil || m.Factor < 2 || m.Min < 1 || m.Left >= m.Factor {
		t.Errorf("margin %+v", m)
	}
	// Two left of three with a minimum of two, then one once a copy is out.
	two := &source.Topology{Topics: []source.Topic{{Name: "t", MinISR: 2, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}},
		{ID: 1, Leader: 1, Replicas: []int32{1, 2, 3, 4}, ISR: []int32{1, 2}, Adding: []int32{4}},
	}}}}
	late, m := sharedLate(two, []int32{1}, nil)
	if m == nil || *m != (ReadyMargin{Left: 1, Min: 2, Factor: 3}) || len(late) != 1 || !slices.Equal(late[3], []string{"t/1"}) {
		t.Errorf("%v %+v", late, m)
	}
}

// The groups the stop touches and what they have not read, and with wider=true the machine and the rack of the unit.
func TestRestartReadyWider(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	snap := r.c.coll.Latest()
	const route = "/api/v1/clusters/demo/restart-ready?broker=1"
	var plain RestartReadyOut
	if code := r.get(route, &plain); code != 200 || plain.Machine != nil || plain.Rack != nil {
		t.Fatalf("%d %+v", code, plain)
	}
	want, unread := 0, int64(0)
	for _, g := range diag.BrokerGroups(snap.Topology, snap.Offsets, snap.Lag)[1] {
		if g.Partitions > 0 || g.Coordinator {
			want, unread = want+1, unread+g.Lag
		}
	}
	if want == 0 || plain.Groups == nil || *plain.Groups != want || plain.Unread == nil || *plain.Unread != unread {
		t.Errorf("groups %v unread %v, want %d and %d", plain.Groups, plain.Unread, want, unread)
	}
	topo := snap.Topology
	topo.Quorum = &source.Quorum{Voters: []int32{1, 2, 3}, LeaderID: 1}
	var out RestartReadyOut
	if code := r.get(route+"&wider=true", &out); code != 200 {
		t.Fatalf("status %d", code)
	}
	for name, u := range map[string]*ReadyWider{"machine": out.Machine, "rack": out.Rack} {
		if u == nil || !slices.Contains(u.Brokers, 1) || u.State == "" || u.Last == nil || !*u.Last {
			t.Errorf("%s: %+v", name, u)
		}
	}
	// A date without offsets says nothing of the groups.
	if g, u := readyGroups(topo, nil, nil, []int32{1}); g != nil || u != nil {
		t.Errorf("offsets not read: %v %v", g, u)
	}
}

// With topics=true, each topic the unit holds is told with what is to elect, who takes it and who reads it.
func TestRestartReadyTopics(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	snap := r.c.coll.Latest()
	const route = "/api/v1/clusters/demo/restart-ready?broker=1"
	var plain, out RestartReadyOut
	if code := r.get(route, &plain); code != 200 || plain.Topics != nil {
		t.Fatalf("%d %+v", code, plain.Topics)
	}
	if code := r.get(route+"&topics=true", &out); code != 200 || len(out.Topics) == 0 {
		t.Fatalf("%d %+v", code, out.Topics)
	}
	by := map[string]ReadyTopic{}
	for i, tp := range out.Topics {
		by[tp.Topic] = tp
		if i > 0 && tp.Leaders > out.Topics[i-1].Leaders {
			t.Errorf("the most to elect first: %+v after %+v", tp, out.Topics[i-1])
		}
	}
	read := 0
	for _, tp := range snap.Topology.Topics {
		here, led, taken, stuck := 0, 0, false, 0
		for _, p := range tp.Partitions {
			if slices.Contains(p.Replicas, 1) {
				here++
			}
			if p.Leader == 1 {
				led++
				taken = taken || len(p.ISR) > 1
				if _, ok := diag.NextLeader(&p, map[int32]bool{1: true}); !ok {
					stuck++
				}
			}
		}
		got := by[tp.Name]
		if got.Here != here || got.Leaders != led || got.LeadersStuck != stuck || (here > 0 && got.UnderMin == nil) || slices.Contains(got.Takers, 1) || taken == (len(got.Takers) == 0) {
			t.Errorf("%s: %+v, want %d here and %d led", tp.Name, got, here, led)
		}
		for _, g := range got.Groups {
			if g.Unread != nil {
				read++
			}
		}
	}
	if read == 0 {
		t.Error("no group reads anything")
	}
	// Without offsets, nothing is said of the groups; past the bound, the rest is counted.
	many := &source.Topology{}
	for i := range readyTopicsMax + 3 {
		many.Topics = append(many.Topics, source.Topic{Name: fmt.Sprintf("t%02d", i), Partitions: []source.Partition{{Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}}})
	}
	topics, more := readyTopics(many, nil, nil, []int32{1}, nil)
	if len(topics) != readyTopicsMax || more != 3 || topics[0].Groups != nil || topics[0].UnderMin != nil || !slices.Equal(topics[0].Takers, []int32{2}) {
		t.Errorf("%d listed, %d more, %+v", len(topics), more, topics[0])
	}
}
