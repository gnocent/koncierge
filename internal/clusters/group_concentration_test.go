package clusters

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// A group of 4 members on 2 machines whose first machine stopped committing: the lag sits on that machine alone, and the axes
// are the same whatever page of the positions is asked.
func TestTheAxesOfAGroupSayWhereTheLagSits(t *testing.T) {
	r := topologieRig(t)
	// the members 0 and 2 run on the first machine (the address of the group)
	for _, rank := range []int{0, 2} {
		if err := r.sim.LoseMember(sim.TopologieBusy, rank); err != nil {
			t.Fatal(err)
		}
	}
	r.run(40)
	type answer struct {
		Axes           *diag.Concentration `json:"axes"`
		Positions      []positionOut       `json:"positions"`
		PositionsTotal int                 `json:"positions_total"`
	}
	get := func(query string) answer {
		var a answer
		if s := r.get("/api/v1/clusters/demo/groups/"+url.PathEscape(sim.TopologieBusy)+query, &a); s != 200 {
			t.Fatalf("group%s: %d", query, s)
		}
		return a
	}
	whole := get("")
	if whole.Axes == nil || whole.Axes.Conclusion != diag.ConcOneValue || whole.Axes.DefaultAxis != diag.AxisHost {
		t.Fatalf("axes: %+v", whole.Axes)
	}
	if whole.Axes.ConclusionAxis != diag.AxisHost || whole.Axes.ConclusionValue != "10.20.1.10" {
		t.Errorf("the lag sits on %s %q", whole.Axes.ConclusionAxis, whole.Axes.ConclusionValue)
	}
	if sn := whole.Axes.Sentence; sn == nil || !strings.Contains(sn.FR, "10.20.1.10") || !strings.Contains(sn.EN, "10.20.1.10") {
		t.Errorf("the route serves the sentence in both languages: %+v", sn)
	}
	if whole.Axes.Base != diag.ConcBaseProduced {
		t.Errorf("live, the load is the rate produced: %q", whole.Axes.Base)
	}
	if p := whole.Positions[0]; p.Produced == nil {
		t.Errorf("a position carries the rate produced: %+v", p)
	}
	page := get("?limit=1")
	if len(page.Positions) != 1 || page.PositionsTotal != len(whole.Positions) {
		t.Fatalf("page: %d positions of %d", len(page.Positions), page.PositionsTotal)
	}
	if !reflect.DeepEqual(page.Axes, whole.Axes) {
		t.Errorf("the page changes the axes:\n%+v\n%+v", page.Axes, whole.Axes)
	}
}

// A share group commits nothing: there is no lag per partition to place, so no axes.
func TestAShareGroupHasNoAxes(t *testing.T) {
	g := &source.Group{Type: "share", Members: []source.Member{{ID: "m1", ClientHost: "10.0.0.3"}}}
	if a := concentrationOf(g, nil, []positionOut{{Topic: "t", Partition: 0}}); a != nil {
		t.Fatalf("share group: axes %+v, want none", a)
	}
}

// Two instances of one application often share a client.id: on the member axis they stay two values (named by their member id),
// while a member alone with its client.id is named by it.
func TestMembersSharingAClientIDStayApart(t *testing.T) {
	lag := func(n int64) *int64 { return &n }
	g := &source.Group{Members: []source.Member{
		{ID: "app-1-aaaa", ClientID: "app", ClientHost: "10.0.0.1"},
		{ID: "app-2-bbbb", ClientID: "app", ClientHost: "10.0.0.2"},
		{ID: "solo-cccc", ClientID: "solo", ClientHost: "10.0.0.3"},
	}}
	pos := []positionOut{
		{Topic: "t", Partition: 0, Lag: lag(90000), Member: "app-1-aaaa"},
		{Topic: "t", Partition: 1, Lag: lag(10), Member: "app-2-bbbb"},
		{Topic: "t", Partition: 2, Lag: lag(10), Member: "solo-cccc"},
	}
	c := concentrationOf(g, nil, pos)
	if c == nil {
		t.Fatal("no axes")
	}
	keys := map[string]bool{}
	for _, a := range c.Axes {
		if a.Axis != diag.AxisMember {
			continue
		}
		for _, v := range a.Values {
			keys[v.Key] = true
		}
	}
	want := map[string]bool{"app-1-aaaa": true, "app-2-bbbb": true, "solo": true}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("member keys: %v, want %v", keys, want)
	}
}

// The age of a position and the racks of its member and of its leader reach the axes; a partition with no member has no rack of a
// reader, hence does not count in cross_rack.
func TestTheAxesSayTheAgeAndTheRacksOfThePositions(t *testing.T) {
	ms := func(n int64) *int64 { return &n }
	broker := func(n int32) *int32 { return &n }
	g := &source.Group{Members: []source.Member{
		{ID: "a", ClientID: "a", ClientHost: "10.0.0.1", Rack: "r1"},
		{ID: "b", ClientID: "b", ClientHost: "10.0.0.2"},
	}}
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "r1"}, {ID: 2, Rack: "r2"}}}
	pos := []positionOut{
		{Topic: "t", Partition: 0, Member: "a", Leader: broker(1), Behind: ms(10_000)},
		{Topic: "t", Partition: 1, Member: "a", Leader: broker(2), Behind: ms(400_000)},
		{Topic: "t", Partition: 2, Member: "b", Leader: broker(2)},
		{Topic: "t", Partition: 3, Leader: broker(2), Behind: ms(60_000)},
	}
	c := concentrationOf(g, topo, pos)
	if c == nil {
		t.Fatal("no axes")
	}
	if x := c.CrossRack; x == nil || x.Count != 1 || x.Known != 2 {
		t.Errorf("cross rack: %+v", x)
	}
	want := map[string][]int64{"a": {1, 1, 400_000}, "": {1, 0, 60_000}}
	for _, a := range c.Axes {
		if a.Axis != diag.AxisMember {
			continue
		}
		for _, v := range a.Values {
			if v.Key == "b" {
				if v.Late != nil || v.Beyond != nil || v.Behind != nil {
					t.Errorf("no age: %+v", v)
				}
				continue
			}
			w := want[v.Key]
			if v.Late == nil || v.Beyond == nil || v.Behind == nil || int64(*v.Late) != w[0] || int64(*v.Beyond) != w[1] || *v.Behind != w[2] {
				t.Errorf("%q: %+v", v.Key, v)
			}
		}
	}
}
