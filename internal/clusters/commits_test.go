package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/store"
)

const streamYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    collect: {consumer_offsets: true}\n"

// Without a stream the commits come from the captures, and the answer says it is not read.
func TestWithoutAStreamTheCommitsComeFromTheCaptures(t *testing.T) {
	r := newRig(t)
	r.run(4)
	var got collector.GroupCommits
	if status := r.get("/api/v1/clusters/demo/groups/billing/commits", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if got.Source != "captures" || got.Stream != "off" || got.LastCommit != 0 || len(got.Partitions) != 0 {
		t.Errorf("%+v", got)
	}
	var sum struct {
		Collection collector.Health `json:"collection"`
	}
	r.get("/api/v1/clusters/demo/summary", &sum)
	if sum.Collection.OffsetStream != nil {
		t.Errorf("a stream in the state of the collection: %+v", sum.Collection.OffsetStream)
	}
	if status := r.get("/api/v1/clusters/demo/groups/nobody/commits", nil); status != 404 {
		t.Errorf("an unknown group: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/groups/billing/commits?limit=0", nil); status != 400 {
		t.Errorf("limit 0: %d", status)
	}
}

// With the stream, the commits of a group are exact, the state of the collection tells the stream,
// and a rebalance of the group is in the journal at its date, once, in place of the changes
// deduced from the captures.
func TestWithTheStreamTheCommitsAndTheRebalancesAreExact(t *testing.T) {
	r := rigWith(t, streamYAML)
	r.run(6)
	var got collector.GroupCommits
	if status := r.get("/api/v1/clusters/demo/groups/billing/commits?limit=2", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if got.Source != "stream" || got.Stream != "live" || got.LastCommit == 0 || got.CommitsTotal == 0 || got.PartitionsTotal != 6 || len(got.Partitions) != 2 ||
		len(got.PerMinute) != 15 || got.Rate == nil {
		t.Fatalf("%+v", got)
	}
	if got.Partitions[0].At > got.Partitions[1].At {
		t.Errorf("the oldest first: %+v", got.Partitions)
	}
	var sum struct {
		Collection collector.Health `json:"collection"`
	}
	r.get("/api/v1/clusters/demo/summary", &sum)
	if s := sum.Collection.OffsetStream; s == nil || s.State != "live" || s.Groups == 0 {
		t.Errorf("state of the collection: %+v", s)
	}

	at := r.clk.Now().Add(-5 * time.Second)
	if err := r.sim.SetGroupMembers("billing", 3); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	r.run(2)
	rebalanced := r.events(store.EvGroupRebalanced)
	if len(rebalanced) != 1 || rebalanced[0].Subject != "billing" || rebalanced[0].TsLo != 0 {
		t.Fatalf("the journal: %+v", rebalanced)
	}
	if hi := time.UnixMilli(rebalanced[0].TsHi); hi.Before(at) || hi.After(r.clk.Now()) {
		t.Errorf("dated %v, after %v", hi, at)
	}
	if deduced := r.events(store.EvGroupMembersChanged, store.EvGroupStateChanged); len(deduced) != 0 {
		t.Errorf("deduced too: %+v", deduced)
	}
}
