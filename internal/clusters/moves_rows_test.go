package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/store"
)

// rowsJob keeps a job of n partitions of one topic: the first leaves broker 1 for 3, the others 2 for 3.
func (r *rig) rowsJob(n int) string {
	r.t.Helper()
	items := []store.MoveItem{{Topic: "t", Partition: 0, Before: []int32{1, 2}, After: []int32{3, 2}, Bytes: 10}}
	for p := 1; p < n; p++ {
		items = append(items, store.MoveItem{Topic: "t", Partition: int32(p), Before: []int32{2}, After: []int32{3}, Bytes: 10})
	}
	id, err := r.server.Store().CreateMoveJob(r.ctx, store.MoveJob{Cluster: "demo", Kind: actMove, State: store.MoveRunning}, items)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.server.Store().SetMoveItems(r.ctx, id, items[:1], store.ItemMoving); err != nil {
		r.t.Fatal(err)
	}
	return "/api/v1/clusters/demo/moves/" + fmt.Sprint(id)
}

type shortPage struct {
	Job   store.MoveJob    `json:"job"`
	Items []map[string]any `json:"items"`
}

func TestMoveJobShortRows(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	path := r.rowsJob(1200)
	var page shortPage
	if st := r.get(path+"?rows=short&limit=10000", &page); st != 200 || len(page.Items) != 1200 {
		t.Fatalf("%d, %d lines", st, len(page.Items))
	}
	first, second := page.Items[0], page.Items[1]
	if fmt.Sprintln(first["t"], first["p"], first["before"], first["after"], first["state"]) != "t 0 [1 2] [3 2] moving\n" || first["copied"] == nil {
		t.Errorf("moving line: %v", first)
	}
	if _, ok := second["copied"]; ok || second["topic"] != nil {
		t.Errorf("pending line: %v", second)
	}
	if st := r.get(path+"?limit=1200", &page); st != 200 || len(page.Items) != 200 || page.Items[0]["topic"] != "t" {
		t.Errorf("full lines: %d, %d", st, len(page.Items))
	}
}

func TestMoveJobOfABroker(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	path := r.rowsJob(5)
	for _, q := range []string{"?broker=1", "?broker=1&rows=short"} {
		var page shortPage
		if st := r.get(path+q, &page); st != 200 || len(page.Items) != 1 || page.Job.Counts[store.ItemMoving] != 1 || page.Job.Counts[store.ItemPending] != 0 {
			t.Errorf("%s: %d %+v", q, st, page)
		}
	}
	var page shortPage
	if st := r.get(path+"?broker=2&limit=2&offset=4", &page); st != 200 || len(page.Items) != 1 || page.Job.Counts[store.ItemPending] != 4 {
		t.Errorf("page of broker 2: %d %+v", st, page)
	}
	if st := r.get(path+"?broker=x", nil); st != 400 {
		t.Errorf("broker=x: %d", st)
	}
}
