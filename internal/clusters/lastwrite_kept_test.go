package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/store"
)

// A write older than the data of the series is no longer "at least that old": the date that the collector kept for it,
// without a limit, is given exact, in the list and in the detail of the topic; without a kept date the write stays open and
// the activity says since when Koncierge has watched.
func TestAWriteOlderThanTheDataHasItsKeptDate(t *testing.T) {
	r := newRig(t)
	wrote := t0.Add(-20 * 24 * time.Hour).UnixMilli()
	since := t0.Add(-30 * 24 * time.Hour).UnixMilli()
	if err := r.c.hist.PutLastActivity(r.ctx, []store.Activity{
		{Kind: collector.ActivityTopic, Name: "orders", What: collector.ActivityWrite, At: wrote},
		{Kind: collector.ActivityCluster, What: collector.ActivitySince, At: since},
	}); err != nil {
		t.Fatal(err)
	}
	r.c.coll = collector.New(r.c.Cfg, r.c.src, r.c.hist, collector.Options{Clock: r.clk}) // a restart: it reads the rows
	r.run(8)
	var page struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?activity=true", &page); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	byName := map[string]topicOut{}
	for _, it := range page.Items {
		byName[it.Name] = it
	}
	if o := byName["orders"]; o.LastWrite == nil || *o.LastWrite != wrote || o.LastWriteOpen || o.Activity == nil || o.Activity.LastWrite == nil ||
		*o.Activity.LastWrite != wrote || o.Activity.ObservedSince != since {
		t.Errorf("orders: %v open %v, activity %+v", o.LastWrite, o.LastWriteOpen, o.Activity)
	}
	// payments holds messages written before the data, and none was kept: open, with the date of the observation.
	if o := byName["payments"]; o.LastWrite == nil || !o.LastWriteOpen || o.Activity == nil || o.Activity.LastWrite != nil || o.Activity.ObservedSince != since {
		t.Errorf("payments: %v open %v, activity %+v", o.LastWrite, o.LastWriteOpen, o.Activity)
	}
	var plain struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics", &plain); status != 200 || len(plain.Items) == 0 || plain.Items[0].Activity != nil {
		t.Errorf("without the request the list has an activity: %d %+v", status, plain.Items)
	}
	var detail struct {
		Summary topicOut `json:"summary"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders?activity=true", &detail); status != 200 {
		t.Fatalf("topic: %d", status)
	}
	if a := detail.Summary.Activity; a == nil || a.LastWrite == nil || *a.LastWrite != wrote {
		t.Errorf("the detail of orders: %+v", a)
	}
}
