package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

type pairsOut struct {
	Pairs   []MovePair `json:"pairs"`
	Dropped int        `json:"dropped"`
}

func pairsJob(t *testing.T, r *rig, cluster string, st *store.Store) int64 {
	t.Helper()
	items := []store.MoveItem{
		{Topic: "a", Partition: 0, Before: []int32{1, 2}, After: []int32{1, 3}, Bytes: 100},
		{Topic: "a", Partition: 1, Before: []int32{1, 2}, After: []int32{1, 3}, Bytes: 40},
		{Topic: "a", Partition: 2, Before: []int32{1, 2, 4}, After: []int32{1, 2}, Bytes: 10},
	}
	id, err := st.CreateMoveJob(t.Context(), store.MoveJob{Cluster: cluster, Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// The pairs of a job come from the store, whatever the cluster is asked: the counter of the source stays at zero.
func TestMovePairsRouteAnswersFromTheStore(t *testing.T) {
	r := rigWith(t, openCluster)
	asked := r.watched()
	id := pairsJob(t, r, "demo", r.server.Store())
	path := fmt.Sprintf("/api/v1/clusters/demo/moves/%d/pairs", id)
	var out pairsOut
	if code := r.get(path, &out); code != 200 || len(out.Pairs) != 1 || out.Dropped != 1 {
		t.Fatalf("%d %+v", code, out)
	}
	p := out.Pairs[0]
	if p.From != 2 || p.To != 3 || p.Partitions != 2 || p.Bytes != 140 || p.Left != 140 || p.Copied != 0 || p.Done {
		t.Errorf("pair: %+v", p)
	}
	// A job that ended, with no reading of the sizes: all copied, nothing left.
	if err := r.server.Store().SetMoveItems(r.ctx, id, []store.MoveItem{{Topic: "a", Partition: 0}, {Topic: "a", Partition: 1}}, store.ItemDone); err != nil {
		t.Fatal(err)
	}
	out = pairsOut{}
	if code := r.get(path, &out); code != 200 || len(out.Pairs) != 1 || out.Pairs[0].Copied != 140 || out.Pairs[0].Left != 0 || !out.Pairs[0].Done {
		t.Fatalf("done: %d %+v", code, out)
	}
	if code := r.get("/api/v1/clusters/demo/moves/9999/pairs", nil); code != 404 {
		t.Errorf("unknown job: %d", code)
	}
	if code := r.get("/api/v1/clusters/demo/moves/x/pairs", nil); code != 400 {
		t.Errorf("not a number: %d", code)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the route asked the cluster %d times", n)
	}
}

// A reader of the cluster reads the pairs; a person with no role on it is told nothing (404).
func TestMovePairsRouteRoles(t *testing.T) {
	r := newRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword) // operates a, reads b, nothing on c
	b := pairsJob(t, nil, "b", r.st)
	c := pairsJob(t, nil, "c", r.st)
	if code, body := alice.do("GET", fmt.Sprintf("/api/v1/clusters/b/moves/%d/pairs", b), nil); code != 200 {
		t.Errorf("a reader: %d %s", code, body)
	}
	if code, _ := alice.do("GET", fmt.Sprintf("/api/v1/clusters/c/moves/%d/pairs", c), nil); code != 404 {
		t.Errorf("no role: %d", code)
	}
	if code, _ := alice.do("GET", fmt.Sprintf("/api/v1/clusters/b/moves/%d/pairs", c), nil); code != 404 {
		t.Errorf("a job of another cluster: %d", code)
	}
}
