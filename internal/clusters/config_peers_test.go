package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// untouched is a source that nothing may call: embedded nil, any call of the cluster panics and the route fails.
type untouched struct{ source.Source }

type gapsAnswer struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	diag.ConfigPeers
}

func gapOf(a gapsAnswer, key string) *diag.ConfigGap {
	for i := range a.Gaps {
		if a.Gaps[i].Key == key {
			return &a.Gaps[i]
		}
	}
	return nil
}

// The route answers from the view the collection holds, without any call to the cluster, and at a date it answers
// from the state of that date.
func TestConfigGapsRouteFromTheViewWithoutACall(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	before := r.clk.Now()
	r.run(2)
	if err := r.sim.SetBrokerConfig(2, "num.partitions", "17"); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	orig := r.c.src
	t.Cleanup(func() { r.c.src = orig }) // the registry closes the real source
	r.c.src = untouched{}

	var live gapsAnswer
	if status := r.get("/api/v1/clusters/demo/brokers/config-gaps", &live); status != 200 {
		t.Fatalf("status %d", status)
	}
	topo := r.c.coll.Latest().Topology
	if want := diag.ComparePeers(topo.Brokers, topo.At); peersJSON(t, live.ConfigPeers) != peersJSON(t, want) || !live.Live || live.At != topo.At {
		t.Fatalf("answer %+v, want the comparison of the view %+v", live, want)
	}
	g := gapOf(live, "num.partitions")
	if g == nil || g.Tie || len(g.Differ) != 1 || g.Differ[0].Broker != 2 || g.Differ[0].Value != "17" {
		t.Fatalf("the key set on broker 2: %+v", g)
	}
	if live.Brokers < 3 || live.Tracked == 0 || live.ReadAt == 0 {
		t.Errorf("counts: %+v", live.ConfigPeers)
	}
	if gapOf(live, "broker.rack") != nil || gapOf(live, "log.dirs") != nil {
		t.Errorf("a key of each broker is a gap: %+v", live.Gaps)
	}
	if !slices.IsSortedFunc(live.Gaps, func(a, b diag.ConfigGap) int { return strings.Compare(a.Key, b.Key) }) {
		t.Errorf("gaps not sorted by key")
	}

	var past gapsAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/config-gaps?at=%d", before.Add(time.Second).UnixMilli()), &past); status != 200 {
		t.Fatalf("past: status %d", status)
	}
	if past.Live || gapOf(past, "num.partitions") != nil {
		t.Errorf("before the change: live=%v gap=%+v", past.Live, gapOf(past, "num.partitions"))
	}
	if status := r.get("/api/v1/clusters/demo/brokers/config-gaps?at=nonsense", nil); status != 400 {
		t.Errorf("a date that is none: %d", status)
	}
}

// A reader of the cluster is let in, an account with no right on it is refused.
func TestConfigGapsRouteRoles(t *testing.T) {
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader, "c": auth.RoleNone})
	alice := r.must("alice", localPassword)
	if status, out := alice.do("GET", "/api/v1/clusters/a/brokers/config-gaps", nil); status != 200 {
		t.Errorf("reader: %d %s", status, out)
	}
	if status, _ := alice.do("GET", "/api/v1/clusters/c/brokers/config-gaps", nil); status != 403 && status != 404 {
		t.Errorf("no right: %d", status)
	}
}

// peersJSON compares two comparisons by what they say: their optional fields are pointers.
func peersJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
