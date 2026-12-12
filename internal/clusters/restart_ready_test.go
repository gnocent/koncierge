package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/operations"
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
