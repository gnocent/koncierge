package clusters

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/sim"
)

type pastGroupAnswer struct {
	Live    bool `json:"live"`
	Summary struct {
		Lag    *int64 `json:"lag"`
		Behind *struct {
			Age  int64 `json:"age"`
			Open bool  `json:"open"`
		} `json:"behind"`
		Usual         any  `json:"usual"`
		PositionsRead *int `json:"positions_read"`
		Level         struct {
			State string `json:"state"`
			Cause string `json:"cause"`
		} `json:"level"`
	} `json:"summary"`
	Positions []struct {
		Partition int32    `json:"partition"`
		Lag       *int64   `json:"lag"`
		Rate      *float64 `json:"rate"`
		Produced  *float64 `json:"produced"`
		Behind    *int64   `json:"behind"`
		Lost      *int64   `json:"lost"`
	} `json:"positions"`
	Balance struct {
		State string `json:"state"`
	} `json:"balance"`
	Axes struct {
		Axes []struct {
			Values []map[string]json.RawMessage `json:"values"`
		} `json:"axes"`
	} `json:"axes"`
}

func pastRig(t *testing.T) (r *rig, at int64) {
	t.Helper()
	r = newRig(t)
	for _, s := range []sim.TopicSpec{{Name: "one", Partitions: 1, RF: 3, RateMsgsPerSec: 100}, {Name: "two", Partitions: 2, RF: 3, RateMsgsPerSec: 100}} {
		if err := r.sim.CreateTopic(s); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []sim.GroupSpec{
		{Name: "held", Topics: []string{"one"}, Members: 1, Behaviour: sim.Stuck, Lag: 30_000},
		{Name: "paced", Topics: []string{"two"}, Members: 2, Behaviour: sim.Lagging, Lag: 5_000},
	} {
		if err := r.sim.CreateGroup(s); err != nil {
			t.Fatal(err)
		}
	}
	r.run(120)
	return r, r.clk.Now().Add(-5 * time.Minute).UnixMilli()
}

func (r *rig) pastGroup(name string, at int64) pastGroupAnswer {
	r.t.Helper()
	path := "/api/v1/clusters/demo/groups/" + name
	if at != 0 {
		path += fmt.Sprintf("?at=%d", at)
	}
	var out pastGroupAnswer
	if status := r.get(path, &out); status != 200 || out.Live != (at == 0) {
		r.t.Fatalf("GET %s: %d live %v", path, status, out.Live)
	}
	return out
}

// At a date, a late group says the same age as the grid at that date, on the same partition.
func TestPastGroupSaysTheAgeOfTheGrid(t *testing.T) {
	r, at := pastRig(t)
	g := r.pastGroup("held", at)
	var grid lagByAnswer
	path := fmt.Sprintf("/api/v1/clusters/demo/groups/held/lag-grid?by=member&at=%d&from=%d&to=%d&cols=1", at, at-120_000, at)
	if status := r.get(path, &grid); status != 200 || len(grid.Rows) != 1 || grid.Rows[0].Behind[0] == nil {
		t.Fatalf("grid: %d %+v", status, grid)
	}
	p := g.Positions[0]
	if p.Behind == nil || *p.Behind != *grid.Rows[0].Behind[0]*1000 || *p.Behind < 60_000 {
		t.Errorf("behind %v, the grid %d s", p.Behind, *grid.Rows[0].Behind[0])
	}
	if g.Summary.Behind == nil || g.Summary.Behind.Age != *p.Behind || g.Summary.Behind.Open {
		t.Errorf("summary behind %+v", g.Summary.Behind)
	}
	if g.Summary.Lag == nil || p.Lag == nil || *g.Summary.Lag != *p.Lag || g.Summary.Usual != nil {
		t.Errorf("summary %+v", g.Summary)
	}
	if p.Rate == nil || *p.Rate != 0 || p.Produced == nil || *p.Produced < 50 || p.Lost == nil {
		t.Errorf("measured: rate %v produced %v lost %v", p.Rate, p.Produced, p.Lost)
	}
}

// A group already behind at the first reading has its age from the one kept by topic, the worst of each slice of five minutes. At a date
// in the slice in progress that slice is not read: the age said of the date would be one taken after it, and move at every cycle.
func TestPastGroupAgeInTheSliceInProgressDoesNotMove(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "one", Partitions: 1, RF: 3, RateMsgsPerSec: 100}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "held", Topics: []string{"one"}, Members: 1, Behaviour: sim.Stuck, Lag: 30_000}); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(10 * time.Minute) // nothing read yet: the first end of the log is past the position of the group
	r.run(4*6 + 2)                  // 12:16:30: the minute of the date is over, its slice (12:15 - 12:20) is not
	at := t0.Add(15*time.Minute + 40*time.Second).UnixMilli()
	type ages struct{ page, summary, grid, byMember int64 }
	read := func() ages {
		t.Helper()
		g := r.pastGroup("held", at)
		if g.Positions[0].Behind == nil || g.Summary.Behind == nil {
			t.Fatalf("no age: %+v", g)
		}
		window := fmt.Sprintf("at=%d&from=%d&to=%d&cols=1", at, at-120_000, at)
		var plain struct {
			Rows []struct {
				Behind []*int64 `json:"behind"`
			} `json:"rows"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/held/lag-grid?topic=one&"+window, &plain); status != 200 || len(plain.Rows) != 1 || plain.Rows[0].Behind[0] == nil {
			t.Fatalf("grid: %d %+v", status, plain)
		}
		var by lagByAnswer
		if status := r.get("/api/v1/clusters/demo/groups/held/lag-grid?by=member&"+window, &by); status != 200 || len(by.Rows) != 1 || by.Rows[0].Behind[0] == nil {
			t.Fatalf("grid by member: %d %+v", status, by)
		}
		return ages{*g.Positions[0].Behind, g.Summary.Behind.Age, *plain.Rows[0].Behind[0], *by.Rows[0].Behind[0]}
	}
	before := read()
	r.run(10) // two minutes and a half later, still in the slice: the group is that much later
	if after := read(); after != before {
		t.Errorf("two reads of the same past date differ: %+v then %+v", before, after)
	}
}

// At a date, the level of a late group follows the age of its oldest message not read, on its page as in the list: to treat from
// five minutes. A group that keeps up stays mute: nothing judged it then.
func TestPastGroupIsJudgedOnItsAge(t *testing.T) {
	r, at := pastRig(t)
	g := r.pastGroup("held", at)
	if b := g.Summary.Behind; b == nil || b.Age < 300_000 {
		t.Fatalf("behind %+v, want five minutes at least", b)
	}
	if l := g.Summary.Level; l.State != "bad" {
		t.Errorf("page: level %+v, want bad", l)
	}
	var list levelRows
	if st := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups?at=%d", at), &list); st != 200 {
		t.Fatalf("groups at a date: %d", st)
	}
	for _, it := range list.Items {
		if it.Name == "held" && (it.Level == nil || it.Level.State != "bad") {
			t.Errorf("list: level %+v, want bad", it.Level)
		}
	}
}

// The speeds at a date are close to the live ones, and the balance is measured.
func TestPastGroupSpeedsAreThoseOfLive(t *testing.T) {
	r, at := pastRig(t)
	live, past := r.pastGroup("paced", 0), r.pastGroup("paced", at)
	if len(past.Positions) != 2 {
		t.Fatalf("positions: %+v", past.Positions)
	}
	near := func(a, b *float64) bool { return a != nil && b != nil && *a > *b*0.7 && *a < *b*1.3 }
	for i, p := range past.Positions {
		if !near(p.Rate, live.Positions[i].Rate) || !near(p.Produced, live.Positions[i].Produced) || p.Behind == nil {
			t.Errorf("partition %d: rate %v/%v produced %v/%v behind %v", p.Partition, p.Rate, live.Positions[i].Rate, p.Produced, live.Positions[i].Produced, p.Behind)
		}
	}
	if past.Balance.State == "unmeasured" {
		t.Error("balance unmeasured")
	}
	for _, a := range past.Axes.Axes {
		for _, v := range a.Values {
			if v["produced"] == nil || v["read"] == nil {
				t.Errorf("axes without speeds: %v", v)
			}
		}
	}
}

// A partition whose series are not read says neither a speed nor an age, and the axes do not say 0.
func TestPastGroupUnmeasuredIsAbsent(t *testing.T) {
	old := heatMaxRead
	heatMaxRead = 0
	t.Cleanup(func() { heatMaxRead = old })
	r, at := pastRig(t)
	g := r.pastGroup("paced", at)
	for _, p := range g.Positions {
		if p.Rate != nil || p.Produced != nil || p.Behind != nil || p.Lost != nil {
			t.Errorf("unmeasured partition %d: %+v", p.Partition, p)
		}
	}
	if g.Summary.Behind != nil || g.Balance.State != "unmeasured" || len(g.Axes.Axes) == 0 {
		t.Errorf("behind %+v balance %q", g.Summary.Behind, g.Balance.State)
	}
	for _, a := range g.Axes.Axes {
		for _, v := range a.Values {
			if v["produced"] != nil || v["read"] != nil {
				t.Errorf("unmeasured axis value: %s %s", v["produced"], v["read"])
			}
		}
	}
	// Live is not concerned: the axes always carry both.
	for _, a := range r.pastGroup("paced", 0).Axes.Axes {
		for _, v := range a.Values {
			if v["produced"] == nil || v["read"] == nil {
				t.Errorf("live axes: %v", v)
			}
		}
	}
}

// Past the cap, the worst age of the group is a lower bound.
func TestPastGroupPastTheCap(t *testing.T) {
	old := heatMaxRead
	heatMaxRead = 1
	t.Cleanup(func() { heatMaxRead = old })
	r, at := pastRig(t)
	g := r.pastGroup("paced", at)
	dated := 0
	for _, p := range g.Positions {
		if p.Behind != nil {
			dated++
		}
	}
	if dated != 1 || g.Summary.Behind == nil || !g.Summary.Behind.Open {
		t.Errorf("%d dated, summary %+v", dated, g.Summary.Behind)
	}
	if n := g.Summary.PositionsRead; n == nil || *n != 1 {
		t.Errorf("positions read: %v, want 1", n)
	}
	// Under the cap, and live, the field is absent.
	heatMaxRead = old
	if n := r.pastGroup("paced", at).Summary.PositionsRead; n != nil {
		t.Errorf("under the cap: positions read %d", *n)
	}
	if n := r.pastGroup("paced", 0).Summary.PositionsRead; n != nil {
		t.Errorf("live: positions read %d", *n)
	}
}
