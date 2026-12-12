package clusters

import (
	"fmt"
	"net/url"
	"testing"

	"koncierge/internal/store"
)

// The page of a job gives its failures grouped by error, and the filter ?error= keeps the partitions of one error.
func TestTheRouteOfAJobGroupsItsFailuresAndFiltersByError(t *testing.T) {
	r := rigWith(t, openCluster)
	st := r.server.Store()
	e1, e2 := "kafka:INVALID_REPLICA_ASSIGNMENT: not the same factor", "topic_gone"
	var items []store.MoveItem
	for p := int32(0); p < 4; p++ {
		items = append(items, store.MoveItem{Topic: "a", Partition: p, Before: []int32{1}, After: []int32{2}})
	}
	id, err := st.CreateMoveJob(r.ctx, store.MoveJob{Cluster: "demo", Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	failed := []store.MoveItem{{Topic: "a", Partition: 0, Error: e1}, {Topic: "a", Partition: 1, Error: e1}, {Topic: "a", Partition: 2, Error: e2}}
	if err := st.SetMoveItems(r.ctx, id, failed, store.ItemFailed); err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items    []moveItemOut       `json:"items"`
		Failures []store.MoveFailure `json:"failures"`
	}
	base := fmt.Sprintf("/api/v1/clusters/demo/moves/%d", id)
	if code := r.get(base, &page); code != 200 || len(page.Failures) != 2 || page.Failures[0] != (store.MoveFailure{Error: e1, N: 2}) || page.Failures[1].Error != e2 {
		t.Fatalf("%d failures: %+v", code, page.Failures)
	}
	page.Items, page.Failures = nil, nil
	if code := r.get(base+"?state=failed&error="+url.QueryEscape(e1), &page); code != 200 || len(page.Items) != 2 || page.Items[0].Error != e1 || page.Items[1].Error != e1 {
		t.Fatalf("%d filtered: %+v", code, page.Items)
	}
	page.Items = nil
	if code := r.get(base+"?error="+url.QueryEscape("never_seen"), &page); code != 200 || len(page.Items) != 0 {
		t.Errorf("%d unknown error: %+v", code, page.Items)
	}
}
