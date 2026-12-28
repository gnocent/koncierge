package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// compareAnswer is a flow with what it differs from an older one.
type compareAnswer struct {
	Live     bool                `json:"live"`
	At       int64               `json:"at"`
	Upstream map[string]Upstream `json:"upstream"`
	Usual    map[string]any      `json:"usual"`
	Compare  *struct {
		Vs          int64             `json:"vs"`
		At          int64             `json:"at"`
		None        string            `json:"none"`
		HistoryFrom int64             `json:"history_from"`
		LastRead    int64             `json:"last_read"`
		Nodes       []diag.FlowChange `json:"nodes"`
		Links       []diag.FlowChange `json:"links"`
		New         int               `json:"new"`
		Gone        int               `json:"gone"`
		Rate        int               `json:"rate"`
		FromZero    int               `json:"from_zero"`
		Truncated   bool              `json:"truncated"`
	} `json:"compare"`
	diag.Flow
}

// compareRig has run for 12 minutes, then three topics are created that are produced into, and the clock runs 15 minutes more: two slices
// of 5 minutes apart in the history, the three topics being in the later one only.
func compareRig(t *testing.T) (r *rig, early, late time.Time) {
	t.Helper()
	r = newRig(t)
	r.run(49)
	early = time.Unix(r.clk.Now().Unix()/300*300, 0).UTC()
	for _, name := range []string{"fresh", "fresh-b", "fresh-c"} {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: name, Partitions: 2, RF: 3, RateMsgsPerSec: 20}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(60)
	late = time.Unix(r.clk.Now().Unix()/300*300, 0).UTC()
	return r, early, late
}

// Asked to choose, the flow decides how to gather the groups on the newer side, and both sides follow: 59 groups
// before and 61 now would else compare groups with families.
func TestTheComparisonGroupsBothSidesTheSameWay(t *testing.T) {
	r := newRig(t)
	r.run(5)
	have := len(r.topology().Groups)
	add := func(upTo int) {
		for ; have < upTo; have++ {
			name := fmt.Sprintf("extra%02d-consumer", have)
			if err := r.sim.CreateGroup(sim.GroupSpec{Name: name, Topics: []string{"clickstream"}, Members: 1}); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(59)
	r.run(44)
	early := time.Unix(r.clk.Now().Unix()/300*300, 0).UTC()
	add(61)
	r.run(60)
	late := time.Unix(r.clk.Now().Unix()/300*300, 0).UTC()
	var f compareAnswer
	path := fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&groups=auto&trouble=1&at=%d&vs=%d", late.UnixMilli(), early.UnixMilli())
	if status := r.get(path, &f); status != 200 || f.Compare == nil {
		t.Fatalf("flow: %d", status)
	}
	if f.GroupsBy != diag.GroupsByFamily {
		t.Fatalf("by %q, %d groups", f.GroupsBy, f.GroupsTotal)
	}
	for _, c := range f.Compare.Nodes {
		if c.Kind == "group" {
			t.Errorf("a group compared among families: %+v", c)
		}
	}
	for _, q := range []string{"groups=all", "middle=brokers"} {
		if status := r.get("/api/v1/clusters/demo/flow?"+q, nil); status != 400 {
			t.Errorf("%s: %d", q, status)
		}
	}
}

func TestTheFlowComparesTwoDatesOfTheHistory(t *testing.T) {
	r, early, late := compareRig(t)
	var f compareAnswer
	path := fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&at=%d&vs=%d", late.UnixMilli(), early.UnixMilli())
	if status := r.get(path, &f); status != 200 || f.Live || f.Compare == nil {
		t.Fatalf("flow: %d %+v", status, f.Compare)
	}
	c := f.Compare
	if c.Vs != early.UnixMilli() || c.At != late.UnixMilli() || c.None != "" || f.At != late.UnixMilli() {
		t.Errorf("dates: %+v, at %d", c, f.At)
	}
	var fresh *diag.FlowChange
	for i := range c.Nodes {
		if c.Nodes[i].ID == "t:fresh" {
			fresh = &c.Nodes[i]
		}
	}
	if fresh == nil || fresh.Change != diag.ChangeNew || fresh.After < 15 || fresh.After > 25 || c.New < 1 {
		t.Errorf("the new topic: %+v (%+v)", fresh, c.Nodes)
	}
	// The flow served is the newer one.
	found := false
	for _, n := range f.Topics {
		found = found || n.ID == "t:fresh"
	}
	if !found {
		t.Errorf("the flow of the newer side lacks the topic: %v", nodeNames(f.Topics))
	}
	// The other way round (vs before at, never after): refused.
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&at=%d&vs=%d", early.UnixMilli(), late.UnixMilli()), nil); status != 400 {
		t.Errorf("vs after the date: %d", status)
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&at=%d&vs=%d", late.UnixMilli(), late.UnixMilli()), nil); status != 400 {
		t.Errorf("vs equal to the date: %d", status)
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?vs=hier&at=%d", late.UnixMilli()), nil); status != 400 {
		t.Errorf("vs not a date: %d", status)
	}
}

// Live, the newer side is the last finished slice: the flow served carries nothing that is live only.
func TestTheLiveComparisonStandsOnTheLastFinishedSlice(t *testing.T) {
	r, early, _ := compareRig(t)
	r.putPass(map[string]*usualRef{"orders": usualFig(412, 268)}, map[string]*usualRef{"billing": usualFig(183, 270)})
	var f compareAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&vs=%d", early.UnixMilli()), &f); status != 200 || f.Compare == nil {
		t.Fatalf("flow: %d", status)
	}
	slice := time.Unix(r.clk.Now().Unix()/300*300, 0).UnixMilli()
	if f.Live || f.At != slice || f.Compare.At != slice {
		t.Errorf("live %v at %d, want the slice %d", f.Live, f.At, slice)
	}
	if f.Upstream != nil || f.Usual != nil {
		t.Errorf("what is live only: %+v %+v", f.Upstream, f.Usual)
	}
	for _, n := range f.Topics {
		if n.LastWrite != nil || n.NeverWritten || n.MeanSize != nil {
			t.Errorf("a last write in a comparison: %+v", n)
		}
	}
	for _, p := range f.Producers {
		if !p.Uncounted {
			t.Errorf("producers counted: %+v", p)
		}
	}
}

// A date the history holds nothing of: no comparison, and why.
func TestTheComparisonSaysThatTheHistoryHasNothingAtThatDate(t *testing.T) {
	r, _, late := compareRig(t)
	before := t0.Add(-48 * time.Hour)
	var f compareAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&at=%d&vs=%d", late.UnixMilli(), before.UnixMilli()), &f); status != 200 || f.Compare == nil {
		t.Fatalf("flow: %d", status)
	}
	if f.Compare.None != "no_history" || f.Compare.HistoryFrom == 0 || f.Compare.Nodes != nil || len(f.Topics) == 0 {
		t.Errorf("compare: %+v", f.Compare)
	}
}

// More changes than the bound: the first ones, the totals of all, and truncated.
func TestTheComparisonIsCutAtItsBound(t *testing.T) {
	r, early, late := compareRig(t)
	defer func(n int) { maxFlowChanges = n }(maxFlowChanges)
	maxFlowChanges = 1
	var f compareAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&at=%d&vs=%d", late.UnixMilli(), early.UnixMilli()), &f); status != 200 {
		t.Fatalf("flow: %d", status)
	}
	c := f.Compare
	if c == nil || len(c.Nodes) != 1 || !c.Truncated || c.New+c.Gone+c.Rate+c.FromZero <= 1 {
		t.Errorf("compare: %+v", c)
	}
}

// Without vs nothing changes: no compare field, and the flow is live.
func TestWithoutVsThereIsNoCompare(t *testing.T) {
	r, _, _ := compareRig(t)
	var f compareAnswer
	r.get("/api/v1/clusters/demo/flow?level=topics", &f)
	if !f.Live || f.Compare != nil {
		t.Errorf("live %v compare %+v", f.Live, f.Compare)
	}
}

// The collection stopped before the last slice ended: the newer side is the last reading that was collected, and the answer says its
// date; nothing is declared gone for the lack of a reading.
func TestTheLiveComparisonStandsOnTheLastReadingWhenTheCollectionStopped(t *testing.T) {
	r, early, _ := compareRig(t)
	last, err := r.c.hist.LastCapture(r.ctx)
	if err != nil || last == nil {
		t.Fatalf("last capture: %v %v", last, err)
	}
	r.clk.Advance(12 * time.Minute)
	var f compareAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&vs=%d", early.UnixMilli()), &f); status != 200 || f.Compare == nil {
		t.Fatalf("flow: %d", status)
	}
	c := f.Compare
	if c.None != "" || c.At != last.TS || c.LastRead != last.TS || f.At != last.TS {
		t.Errorf("the newer side is the last reading (%d): %+v, flow at %d", last.TS, c, f.At)
	}
	if c.Gone != 0 || c.New < 3 {
		t.Errorf("a silence is not a disappearance: %+v", c)
	}
	found := false
	for _, n := range f.Topics {
		found = found || n.ID == "t:fresh"
	}
	if !found {
		t.Errorf("the flow drawn lacks the topics read: %v", nodeNames(f.Topics))
	}
}

// Silent for more than an hour, the collection leaves nothing recent to compare: the comparison is refused with its reason, and the
// flow served is the live one, not a flow where everything is gone.
func TestTheComparisonIsRefusedWhenTheCollectionHasBeenSilentForAnHour(t *testing.T) {
	r, early, _ := compareRig(t)
	last, _ := r.c.hist.LastCapture(r.ctx)
	r.clk.Advance(90 * time.Minute)
	var f compareAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&vs=%d", early.UnixMilli()), &f); status != 200 || f.Compare == nil {
		t.Fatalf("flow: %d", status)
	}
	if c := f.Compare; c.None != "collect_silent" || c.LastRead != last.TS || c.Nodes != nil || c.Gone != 0 {
		t.Errorf("compare: %+v", c)
	}
	if !f.Live || len(f.Topics) == 0 {
		t.Errorf("the flow served is the live one: live %v, %d topics", f.Live, len(f.Topics))
	}
}

// The filter applies to what is shown: what the comparison says gone with the filter is gone without it.
func TestTheComparisonWithTheFilterSaysNothingMoreThanWithout(t *testing.T) {
	r, early, late := compareRig(t)
	path := fmt.Sprintf("/api/v1/clusters/demo/flow?level=topics&at=%d&vs=%d", late.UnixMilli(), early.UnixMilli())
	var all, trouble compareAnswer
	if status := r.get(path, &all); status != 200 || all.Compare == nil {
		t.Fatalf("flow: %d", status)
	}
	if status := r.get(path+"&trouble=1", &trouble); status != 200 || trouble.Compare == nil {
		t.Fatalf("flow with the filter: %d", status)
	}
	inAll := map[string]bool{}
	for _, c := range all.Compare.Nodes {
		inAll[c.ID+"/"+c.Change] = true
	}
	for _, c := range trouble.Compare.Nodes {
		if !inAll[c.ID+"/"+c.Change] {
			t.Errorf("a change that only the filter makes: %+v", c)
		}
	}
	if trouble.Compare.Gone > all.Compare.Gone || trouble.Compare.New > all.Compare.New {
		t.Errorf("totals: with the filter %+v, without %+v", trouble.Compare, all.Compare)
	}
}
