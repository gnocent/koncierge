package clusters

import (
	"math"
	"strconv"
	"testing"

	"koncierge/internal/diag"
)

// One reading writes a rate alike everywhere: the physical flow, the page of a broker and the partitions of the topic give a
// leader the sum of what its partitions take, not an equal share of the topic.
func TestFlowAgreesOnWhatABrokerLeads(t *testing.T) {
	const topic = "web.clickstream.raw.v1"
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: video-prod-par1\n")
	r.run(8)
	var parts struct {
		Partitions []struct {
			Leader int32
			Rate   float64
		}
	}
	if status := r.get("/api/v1/clusters/demo/topics/"+topic, &parts); status != 200 {
		t.Fatalf("topic: %d", status)
	}
	led, total := map[int32]float64{}, 0.0
	for _, p := range parts.Partitions {
		led[p.Leader] += p.Rate
		total += p.Rate
	}
	var f diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?view=physical&topic="+topic, &f); status != 200 {
		t.Fatalf("flow: %d", status)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) <= 0.01*b }
	var low, high float64 = math.Inf(1), 0
	for id, want := range led {
		low, high = math.Min(low, want), math.Max(high, want)
		n := flowNode(f.Brokers, "b:"+strconv.Itoa(int(id)))
		if n == nil || !near(n.Rate, want) || n.Even {
			t.Errorf("broker %d in the flow: %+v, its partitions take %v", id, n, want)
		}
		for _, l := range f.Links {
			if l.Kind == diag.LinkLeader && l.Target == "b:"+strconv.Itoa(int(id)) && (!near(l.Rate, want) || l.Even) {
				t.Errorf("link to broker %d: %v even=%v, want %v", id, l.Rate, l.Even, want)
			}
		}
		var page flowTest
		if status := r.get("/api/v1/clusters/demo/brokers/"+strconv.Itoa(int(id))+"/flow", &page); status != 200 {
			t.Fatalf("broker %d: %d", id, status)
		}
		for _, row := range page.Rows {
			if row.Name == topic && (row.Messages == nil || !near(*row.Messages, want)) {
				t.Errorf("page of broker %d: %v, its partitions take %v", id, row.Messages, want)
			}
		}
	}
	if high < 2*low || total == 0 {
		t.Fatalf("no hot partition to tell apart: from %v to %v, %v in all", low, high, total)
	}
	// At a past date the series of its partitions say the same of the topic zoomed: they are read over an hour.
	r.run(4 * 65)
	var past diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?view=physical&topic="+topic+"&at="+strconv.FormatInt(r.clk.Now().UnixMilli()-20_000, 10), &past); status != 200 {
		t.Fatalf("past flow: %d", status)
	}
	var lo, hi float64 = math.Inf(1), 0
	for _, n := range past.Brokers {
		lo, hi = math.Min(lo, n.Rate), math.Max(hi, n.Rate)
		if n.Even {
			t.Errorf("past, measured from the series: %+v", n)
		}
	}
	if hi < 2*lo {
		t.Errorf("past shared evenly: from %v to %v", lo, hi)
	}
}

func flowNode(nodes []diag.FlowNode, id string) *diag.FlowNode {
	for i := range nodes {
		if nodes[i].ID == id {
			return &nodes[i]
		}
	}
	return nil
}
