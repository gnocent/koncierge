package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/store"
)

// What was kept of a group (its last commit, its last member, since when Koncierge watches) is given on request in the
// list and in the page of a group, not otherwise; the commits of the group carry the kept date of the last commit.
func TestAGroupHasItsKeptActivity(t *testing.T) {
	r := newRig(t)
	kept := t0.Add(-20 * 24 * time.Hour).UnixMilli()
	since := t0.Add(-30 * 24 * time.Hour).UnixMilli()
	if err := r.c.hist.PutLastActivity(r.ctx, []store.Activity{
		{Kind: collector.ActivityGroup, Name: "clickstream-agg", What: collector.ActivityCommit, At: kept},
		{Kind: collector.ActivityGroup, Name: "clickstream-agg", What: collector.ActivityMember, At: kept},
		{Kind: collector.ActivityCluster, What: collector.ActivitySince, At: since},
	}); err != nil {
		t.Fatal(err)
	}
	r.c.coll = collector.New(r.c.Cfg, r.c.src, r.c.hist, collector.Options{Clock: r.clk}) // a restart: it reads the rows
	r.run(8)
	var list struct {
		Items []groupOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups?seen=true&q=clickstream-agg", &list); status != 200 || len(list.Items) != 1 {
		t.Fatalf("groups: %d %+v", status, list.Items)
	}
	a := list.Items[0].Activity
	if a == nil || a.ObservedSince != since || a.LastCommit == nil || *a.LastCommit < kept || a.LastMember == nil || *a.LastMember < kept {
		t.Errorf("the activity of the group: %+v", a)
	}
	var plain struct {
		Items []groupOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups?q=clickstream-agg", &plain); status != 200 || len(plain.Items) != 1 || plain.Items[0].Activity != nil {
		t.Errorf("without the request the list has an activity: %d %+v", status, plain.Items)
	}
	var detail struct {
		Summary groupOut `json:"summary"`
	}
	if status := r.get("/api/v1/clusters/demo/groups/clickstream-agg?seen=true", &detail); status != 200 || detail.Summary.Activity == nil || detail.Summary.Activity.ObservedSince != since {
		t.Errorf("the page of the group: %d %+v", status, detail.Summary.Activity)
	}
	var commits collector.GroupCommits
	if status := r.get("/api/v1/clusters/demo/groups/clickstream-agg/commits", &commits); status != 200 || commits.LastCommit < kept {
		t.Errorf("the commits of the group: %d last %d, kept %d", status, commits.LastCommit, kept)
	}
}
