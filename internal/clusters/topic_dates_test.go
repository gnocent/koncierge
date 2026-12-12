package clusters

import (
	"fmt"
	"net/url"
	"testing"
	"time"
)

// A topic page says the date of its topology and, apart, the date of its offsets:
// the two are read at their own pace, and a figure is not as old as the structure
// beside it.
func TestATopicDatesItsOffsetsApart(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	r.clk.Advance(40 * time.Second)
	r.c.coll.CollectOffsets(r.ctx)
	var topic struct {
		At        int64 `json:"at"`
		Live      bool  `json:"live"`
		OffsetsAt int64 `json:"offsets_at"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders", &topic); status != 200 || !topic.Live {
		t.Fatalf("topic: %d %+v", status, topic)
	}
	if topic.At != t0.UnixMilli() || topic.OffsetsAt != t0.Add(40*time.Second).UnixMilli() {
		t.Errorf("topology at %d, offsets at %d, read at %d and %d", topic.At, topic.OffsetsAt, t0.UnixMilli(), t0.Add(40*time.Second).UnixMilli())
	}
	// At a date the figures come from the stored series: no date of a reading to give.
	var past struct {
		Live      bool  `json:"live"`
		OffsetsAt int64 `json:"offsets_at"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders?at=%d", t0.UnixMilli()), &past); status != 200 || past.Live || past.OffsetsAt != 0 {
		t.Errorf("at a date: %d %+v", status, past)
	}
}

// A partition led away from its preferred replica names it, and one that breaks the rule of the racks says why, as the distribution does.
func TestTopicDetailMarksThePartitions(t *testing.T) {
	r := newRig(t)
	r.run(3)
	name := r.c.coll.Latest().Topology.Topics[0].Name
	var topic struct {
		Partitions []struct {
			ID        int32   `json:"id"`
			Leader    int32   `json:"leader"`
			Replicas  []int32 `json:"replicas"`
			Preferred *int32  `json:"preferred"`
			Rule      string  `json:"rule"`
		} `json:"partitions"`
	}
	var d distribution
	if status := r.get("/api/v1/clusters/demo/topics/"+url.PathEscape(name), &topic); status != 200 {
		t.Fatalf("topic: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/topics/"+url.PathEscape(name)+"/distribution", &d); status != 200 {
		t.Fatalf("distribution: %d", status)
	}
	why := map[int32]string{}
	for _, b := range d.RuleBroken {
		why[b.Partition] = b.Why
	}
	for _, p := range topic.Partitions {
		away := p.Leader >= 0 && len(p.Replicas) > 0 && p.Leader != p.Replicas[0]
		if away != (p.Preferred != nil) || (away && *p.Preferred != p.Replicas[0]) {
			t.Errorf("partition %d: leader %d, replicas %v, preferred %v", p.ID, p.Leader, p.Replicas, p.Preferred)
		}
		if p.Rule != why[p.ID] {
			t.Errorf("partition %d: rule %q, distribution %q", p.ID, p.Rule, why[p.ID])
		}
	}
}

// On the preset split31 the topic outside the rule says so on its partitions, and a leader led away from its preferred replica names it.
func TestTopicDetailMarksANonEmptyCase(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: split31\n")
	r.run(3)
	type part struct {
		ID        int32   `json:"id"`
		Leader    int32   `json:"leader"`
		Replicas  []int32 `json:"replicas"`
		Preferred *int32  `json:"preferred"`
		Rule      string  `json:"rule"`
	}
	var off struct {
		Partitions []part `json:"partitions"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/hors-regle.demandes", &off); status != 200 || len(off.Partitions) == 0 {
		t.Fatalf("hors-regle.demandes: %d %+v", status, off)
	}
	for _, p := range off.Partitions {
		if p.Rule != "rack" {
			t.Errorf("partition %d keeps the rule of the racks: %+v", p.ID, p)
		}
	}
	// No simulated leader is away from its preferred replica: lead partition 0 by its second replica, in the snapshot the page reads.
	tp := r.c.coll.Latest().Topology.Topic("hors-regle.demandes")
	tp.Partitions[0].Leader = tp.Partitions[0].Replicas[1]
	first := tp.Partitions[0].Replicas[0]
	var moved struct {
		Partitions []part `json:"partitions"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/hors-regle.demandes", &moved); status != 200 {
		t.Fatalf("status %d", status)
	}
	for _, p := range moved.Partitions {
		switch {
		case p.ID == 0 && (p.Preferred == nil || *p.Preferred != first || p.Rule != "rack"):
			t.Errorf("partition 0 led away: %+v (preferred %d)", p, first)
		case p.ID != 0 && p.Preferred != nil:
			t.Errorf("partition %d is led by its preferred replica: %+v", p.ID, p)
		}
	}
}
