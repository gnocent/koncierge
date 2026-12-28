package clusters

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The route tells in one call the partitions of a topic that changed, over the last 24 hours unless asked otherwise.
func TestPartitionsHistoryRouteTellsTheLastDay(t *testing.T) {
	r := newRig(t)
	r.run(2)
	raw, err := json.Marshal(r.c.coll.Latest().Topology)
	if err != nil {
		t.Fatal(err)
	}
	var topo source.Topology
	if err := json.Unmarshal(raw, &topo); err != nil {
		t.Fatal(err)
	}
	tp := &topo.Topics[0]
	name, whole := tp.Name, slices.Clone(tp.Partitions[0].ISR)
	ingest := func(isr []int32) {
		r.clk.Advance(time.Minute)
		topo.At = r.clk.Now().UnixMilli()
		tp.Partitions[0].ISR = isr
		if _, _, err := r.c.hist.Ingest(r.ctx, &topo, store.CaptureOK, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	ingest(whole[:1])
	ingest(whole)

	var got struct {
		Items     []store.PartitionStates `json:"items"`
		Truncated bool                    `json:"truncated"`
	}
	path := "/api/v1/clusters/demo/topics/" + url.PathEscape(name) + "/partitions/history"
	if status := r.get(path, &got); status != 200 || got.Truncated || len(got.Items) != 1 || got.Items[0].Partition != tp.Partitions[0].ID || len(got.Items[0].States) != 3 {
		t.Fatalf("%d %+v", status, got)
	}
	since := topo.At - time.Hour.Milliseconds()
	r.clk.Advance(48 * time.Hour)
	if status := r.get(path, &got); status != 200 || got.Items == nil || len(got.Items) != 0 {
		t.Errorf("the last day: %d %+v", status, got)
	}
	if status := r.get(path+fmt.Sprintf("?from=%d", since), &got); status != 200 || len(got.Items) != 1 {
		t.Errorf("from before the change: %d %+v", status, got)
	}
}
