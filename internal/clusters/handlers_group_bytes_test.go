package clusters

import (
	"fmt"
	"math"
	"testing"

	"koncierge/internal/diag"
)

// The bytes of a group are, topic by topic, what it reads and what it has not read times the mean size of the topic.
func TestGroupBytes(t *testing.T) {
	means := map[string]int64{"small": 10, "large": 1000}
	rows := []diag.GroupLag{{Topic: "small", Lag: 7, Rate: 2}, {Topic: "large", Lag: 3, Rate: 5}}
	var o groupOut
	o.addBytes(rows, means)
	if o.ReadBytes == nil || *o.ReadBytes != 5020 || o.LagBytes == nil || *o.LagBytes != 3070 || o.BytesPartial {
		t.Errorf("two topics: %+v", o)
	}

	// A topic with a lag or a rate and no mean size: the sums are floors.
	o = groupOut{}
	o.addBytes(append(rows, diag.GroupLag{Topic: "unsized", Lag: 1}), means)
	if o.ReadBytes == nil || *o.ReadBytes != 5020 || o.LagBytes == nil || *o.LagBytes != 3070 || !o.BytesPartial {
		t.Errorf("a topic without a size: %+v", o)
	}

	// One that has nothing to count takes nothing away.
	o = groupOut{}
	o.addBytes(append(rows, diag.GroupLag{Topic: "unsized"}), means)
	if o.BytesPartial {
		t.Errorf("an idle topic without a size: %+v", o)
	}

	// No topic measured, and a date in the past (no mean sizes): nothing, not 0.
	for _, m := range []map[string]int64{{}, nil} {
		o = groupOut{}
		o.addBytes(rows, m)
		if o.ReadBytes != nil || o.LagBytes != nil || o.BytesPartial {
			t.Errorf("means %v: %+v", m, o)
		}
	}

	// A rate that is not known is no rate: no read bytes, the lag stays.
	o = groupOut{}
	o.addBytes([]diag.GroupLag{{Topic: "small", Lag: 7, RateUnknown: true}}, means)
	if o.ReadBytes != nil || o.LagBytes == nil || *o.LagBytes != 70 || !o.BytesPartial {
		t.Errorf("unknown rate: %+v", o)
	}
}

// The page of a group and the list serve the same bytes, live; a view at a date has none.
func TestTheGroupRoutesServeTheBytesLiveOnly(t *testing.T) {
	r := newRig(t)
	r.run(9)
	at := r.clk.Now().UnixMilli()
	r.run(9)
	type bytes struct {
		Read    *float64 `json:"read_bytes"`
		Lag     *float64 `json:"lag_bytes"`
		Partial bool     `json:"bytes_partial"`
	}
	var page struct {
		Summary bytes `json:"summary"`
	}
	r.get("/api/v1/clusters/demo/groups/analytics", &page)
	if page.Summary.Read == nil || page.Summary.Lag == nil || *page.Summary.Lag <= 0 {
		t.Fatalf("live: %+v", page.Summary)
	}
	var list struct {
		Items []struct {
			Name string `json:"name"`
			bytes
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/groups?q=analytics", &list)
	if len(list.Items) != 1 || list.Items[0].Lag == nil || math.Abs(*list.Items[0].Lag-*page.Summary.Lag) > 0.5 {
		t.Errorf("list: %+v", list.Items)
	}
	page.Summary = bytes{}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups/analytics?at=%d", at), &page); status != 200 {
		t.Fatalf("at a date: %d", status)
	}
	if page.Summary.Read != nil || page.Summary.Lag != nil || page.Summary.Partial {
		t.Errorf("at a date: %+v", page.Summary)
	}
}
