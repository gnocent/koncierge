package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// flowAnswer is a flow, with what the nodes say that the lot H0 added.
type flowAnswer struct {
	Live bool `json:"live"`
	diag.Flow
}

func (a flowAnswer) topic(name string) *diag.FlowNode {
	for i := range a.Topics {
		if a.Topics[i].ID == "t:"+name {
			return &a.Topics[i]
		}
	}
	return nil
}

func (a flowAnswer) group(name string) *diag.FlowNode {
	for i := range a.Groups {
		if a.Groups[i].ID == "g:"+name {
			return &a.Groups[i]
		}
	}
	return nil
}

// The filter "in trouble" gives the sub-graph of the readers judged warn or bad, with their topics.
func TestFlowTroubleRoute(t *testing.T) {
	r := newRig(t)
	r.run(13)
	var all, bad flowAnswer
	r.get("/api/v1/clusters/demo/flow?level=topics", &all)
	if status := r.get("/api/v1/clusters/demo/flow?level=topics&trouble=1", &bad); status != 200 {
		t.Fatalf("trouble: %d", status)
	}
	if bad.group("analytics") == nil || bad.group("billing") != nil {
		t.Errorf("groups in trouble: %v of %v", nodeNames(bad.Groups), nodeNames(all.Groups))
	}
	if len(bad.Groups) >= len(all.Groups) || len(bad.Topics) >= len(all.Topics) || bad.GroupsTotal != len(bad.Groups) {
		t.Errorf("not a sub-graph: %d groups of %d, %d topics of %d, total %d", len(bad.Groups), len(all.Groups), len(bad.Topics), len(all.Topics), bad.GroupsTotal)
	}
	for _, n := range bad.Topics {
		if n.Readers == 0 || n.Trouble == 0 {
			t.Errorf("a topic with no reader in trouble: %+v", n)
		}
	}
	var zoom flowAnswer
	r.get("/api/v1/clusters/demo/flow?topic=orders&trouble=true", &zoom)
	if zoom.group("analytics") == nil || zoom.group("billing") != nil {
		t.Errorf("zoomed on orders: %v", nodeNames(zoom.Groups))
	}
	if status := r.get("/api/v1/clusters/demo/flow?trouble=maybe", nil); status != 200 {
		t.Errorf("an unknown value is the default: %d", status)
	}
}

func nodeNames(nodes []diag.FlowNode) []string {
	var out []string
	for _, n := range nodes {
		out = append(out, n.ID)
	}
	return out
}

// A topic node gives the last write and the mean size as the list of the topics does, live only.
func TestFlowTopicNodesSayTheirLastWrite(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "empty", Partitions: 2, RF: 3}); err != nil {
		t.Fatal(err)
	}
	r.run(40)
	var f flowAnswer
	if status := r.get("/api/v1/clusters/demo/flow?level=topics", &f); status != 200 || !f.Live {
		t.Fatalf("flow: %d", status)
	}
	click := f.topic("clickstream")
	if click == nil || click.LastWrite == nil || click.LastWriteOpen || click.NeverWritten || click.MeanSize == nil {
		t.Errorf("clickstream: %+v", click)
	}
	if want := t0.Add(39 * 15 * time.Second).UnixMilli(); click != nil && click.LastWrite != nil && *click.LastWrite != want {
		t.Errorf("clickstream written at %d, want %d", *click.LastWrite, want)
	}
	// Older than the data: open, the date being the start of the data.
	if o := f.topic("orders"); o == nil || o.LastWrite == nil || !o.LastWriteOpen || o.NeverWritten {
		t.Errorf("orders: %+v", o)
	}
	if e := f.topic("empty"); e == nil || !e.NeverWritten || e.LastWrite != nil {
		t.Errorf("empty: %+v", e)
	}
	// The same as the list says.
	var list struct {
		Items []topicOut `json:"items"`
	}
	r.get("/api/v1/clusters/demo/topics", &list)
	for _, it := range list.Items {
		n := f.topic(it.Name)
		if n == nil {
			continue
		}
		if (it.LastWrite == nil) != (n.LastWrite == nil) || (it.LastWrite != nil && *it.LastWrite != *n.LastWrite) || it.NeverWritten != n.NeverWritten || it.LastWriteOpen != n.LastWriteOpen {
			t.Errorf("%s: list %v/%v/%v, flow %v/%v/%v", it.Name, it.LastWrite, it.LastWriteOpen, it.NeverWritten, n.LastWrite, n.LastWriteOpen, n.NeverWritten)
		}
		if (it.MeanSize == nil) != (n.MeanSize == nil) || (it.MeanSize != nil && *it.MeanSize != *n.MeanSize) {
			t.Errorf("%s: mean size %v, flow %v", it.Name, it.MeanSize, n.MeanSize)
		}
	}
	// By families, no topic node: the response does not carry the fields.
	var fam flowAnswer
	r.get("/api/v1/clusters/demo/flow", &fam)
	for _, n := range fam.Topics {
		if n.LastWrite != nil || n.NeverWritten || n.MeanSize != nil {
			t.Errorf("a family node with the columns of a topic: %+v", n)
		}
	}
}

// At a date, none of the three: nothing is read, and the sub-graph is the same.
func TestFlowAtADateHasNoLastWrite(t *testing.T) {
	r := newRig(t)
	r.run(49)
	at := r.clk.Now().Add(-time.Minute)
	r.run(13)
	var f flowAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&at=%d", at.UnixMilli()), &f); status != 200 || f.Live {
		t.Fatalf("flow at a date: %d", status)
	}
	for _, n := range f.Topics {
		if n.LastWrite != nil || n.LastWriteOpen || n.NeverWritten || n.MeanSize != nil {
			t.Errorf("%s at a date: %+v", n.ID, n)
		}
	}
	var tr flowAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&trouble=1&at=%d", at.UnixMilli()), &tr); status != 200 || tr.group("analytics") == nil {
		t.Errorf("trouble at a date: %d %v", status, nodeNames(tr.Groups))
	}
}
