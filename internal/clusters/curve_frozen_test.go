package clusters

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// A curve at a past date is frozen (v12, step 6): when the date falls in a slice that is not
// finished, the slot of that slice holds a measure taken after the date and moves at every cycle, so
// only the finished slices are read, as the aggregates at a date do. The live one reads them all.
func TestACurveAtAPastDateInTheSliceInProgressDoesNotMove(t *testing.T) {
	for _, c := range []struct {
		kind, key string
		fine      bool // read every 15 s: a cycle of 15 s does not move a slot
		still     bool // the simulator keeps its value
	}{
		{collector.KindTopicEnd, "clickstream", false, false}, // a counter: its speed
		{collector.KindTopicBytes, "orders", false, true},     // a value
		{collector.KindEnd, "clickstream/0", true, false},     // read every 15 s
	} {
		t.Run(c.kind, func(t *testing.T) {
			r := newRig(t)
			r.run(4*18 + 6) // 12:19:30, in the slice 12:15 - 12:20
			at := t0.Add(17*time.Minute + 30*time.Second)
			read := func(past bool) []CurvePoint {
				var out struct {
					Points []CurvePoint `json:"points"`
				}
				to, extra := r.clk.Now(), ""
				if past {
					to, extra = at, fmt.Sprintf("&at=%d", at.UnixMilli())
				}
				path := fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=%s&from=%d&to=%d%s", c.kind, c.key, t0.UnixMilli(), to.UnixMilli(), extra)
				if status := r.get(path, &out); status != 200 {
					t.Fatalf("%d", status)
				}
				return out.Points
			}
			pastBefore, liveBefore := read(true), read(false)
			r.run(1) // 12:19:45: still the same slice
			pastAfter, liveAfter := read(true), read(false)
			if len(pastBefore) == 0 {
				t.Fatal("no point")
			}
			if !reflect.DeepEqual(pastBefore, pastAfter) {
				t.Errorf("two reads of the same past date differ:\n%v\n%v", pastBefore, pastAfter)
			}
			if c.fine {
				return // the slot of 15 s is not moved by a cycle of 15 s: only the bound is checked
			}
			if last := pastAfter[len(pastAfter)-1]; last.T >= t0.Add(15*time.Minute).Unix() {
				t.Errorf("the slice in progress was read: %+v", last)
			}
			if len(liveAfter) <= len(pastAfter) || (!c.still && reflect.DeepEqual(liveBefore, liveAfter)) {
				t.Errorf("the live curve must see the latest measure:\n%v\n%v", liveBefore, liveAfter)
			}
		})
	}
}

// The metrics of a broker at a past date in the minute in progress do not move either: the slot of
// the minute holds the running mean of what the agent gave in it.
func TestTheMetricsOfABrokerAtAPastDateInTheMinuteInProgressDoNotMove(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(20) // on a minute boundary
	r.clk.Advance(20 * time.Second)
	r.c.coll.CollectBrokerAgents(r.ctx)
	at := r.clk.Now().Add(-10 * time.Second)
	read := func() metricsAnswer {
		var out metricsAnswer
		if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/metrics?at=%d", at.UnixMilli()), &out); status != 200 {
			t.Fatalf("metrics: %d", status)
		}
		return out
	}
	before, _ := json.Marshal(read().Items)
	r.clk.Advance(20 * time.Second)
	r.c.coll.CollectBrokerAgents(r.ctx)
	if after, _ := json.Marshal(read().Items); string(before) != string(after) {
		t.Errorf("two reads of the same past date differ:\n%s\n%s", before, after)
	}
}
