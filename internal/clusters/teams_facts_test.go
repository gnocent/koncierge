package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

func TestTeamFacts(t *testing.T) {
	member := []source.Member{{ID: "m"}}
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "__consumer_offsets", Internal: true}, {Name: "free-big"}, {Name: "free-small"}, {Name: "p-x"}, {Name: "s-a"}, {Name: "s-b"}},
		Groups: []source.Group{
			{Name: "loose", Members: member},
			{Name: "pg-59", Members: member},
			{Name: "pg-blind", Members: member},
			{Name: "sg-60", Members: member},
			{Name: "sg-manual"},
			{Name: "sg-stopped", ProtocolType: "consumer"},
		},
	}
	behind := func(s int64) *diag.Behind { return &diag.Behind{Est: s * 1000} }
	in := diag.Input{
		Topology: topo,
		Rates:    map[string]float64{"s-a": 2, "s-b": 0, "p-x": 10, "free-big": 1},
		// s-b is a 0 that nothing measured.
		RateUnknown: map[string]bool{"s-b": true},
		Manual:      map[string]diag.Activity{"sg-manual": {State: diag.ActivityActive}},
		Lags: []diag.GroupLag{
			{Group: "loose", Topic: "p-x", Rate: 1},
			{Group: "pg-59", Topic: "s-a", Lag: 5, Behind: behind(59), Rate: 3},
			{Group: "pg-blind", Topic: "p-x", Lag: 5, RateUnknown: true},
			{Group: "sg-60", Topic: "s-a", Lag: 5, Behind: behind(60), Rate: 2},
			{Group: "sg-manual", Topic: "free-big", Rate: 1},
			{Group: "sg-stopped", Topic: "s-b", Lag: 5, Behind: behind(900)},
		},
	}
	f := teamFactsOf(flowTeams(), topo, in, nil, map[string]int64{"s-a": 10, "s-b": 20, "p-x": 5, "free-big": 100, "free-small": 1}, diag.Levels{}, true)

	sales, pay, none := f.Teams[0], f.Teams[1], f.None
	if sales.Late != 2 || *sales.AgeS != 900 || *sales.Worst != (teamWorst{Group: "sg-60", AgeS: 60, Level: f.Groups[3].Level}) {
		t.Errorf("a stopped group is older than the worst one that reads: %+v %+v", sales, sales.Worst)
	}
	if *sales.Bytes != 30 || *sales.Rate != 2 {
		t.Errorf("the unknown rate is left out: %v %v", *sales.Bytes, *sales.Rate)
	}
	if fmt.Sprint(sales.ReadBy, sales.ReadsFrom) != "[pay] []" {
		t.Errorf("read by another team: %v %v", sales.ReadBy, sales.ReadsFrom)
	}
	if pay.Late != 0 || pay.AgeS != nil || pay.Worst != nil || pay.LagUnknown != 1 {
		t.Errorf("59 s is not late, and an undated delay is unknown: %+v", pay)
	}
	if len(pay.ReadBy) != 0 || fmt.Sprint(pay.ReadsFrom) != "[sales]" {
		t.Errorf("read by no team only is not lent: %v %v", pay.ReadBy, pay.ReadsFrom)
	}
	if none.First == nil || *none.First != (teamObjectRef{objTopic, "free-big"}) || none.Late != 0 {
		t.Errorf("no late group: the largest topic first: %+v", none.First)
	}
	manual, stopped := f.Groups[4], f.Groups[5]
	if *manual.Members != 0 || manual.Stopped || !stopped.Stopped {
		t.Errorf("a manual assignment reads: %+v %+v", manual, stopped)
	}
	if f.Groups[2].Rate != nil || f.Groups[2].Reads[0].Rate != nil || f.Topics[len(f.Topics)-1].Rate != nil {
		t.Errorf("an unknown rate is absent")
	}
	s := f.Summary
	if s.Topics != 5 || s.Groups != 6 || s.None != 3 || s.NoneTopics != 2 || s.NoneGroups != 1 || s.LateTeams != 1 || s.LentTeams != 1 || *s.Bytes != 136 || *s.Rate != 13 {
		t.Errorf("summary: %+v", s)
	}

	if f.ReadsUnknown {
		t.Errorf("every group was read")
	}
	if blind := teamFactsOf(flowTeams(), topo, diag.Input{}, nil, nil, diag.Levels{}, true); !blind.ReadsUnknown {
		t.Errorf("without the lags, no topic is said to have no reader")
	}

	in.Lags[0].Behind, in.Lags[0].Lag = behind(120), 3
	f = teamFactsOf(flowTeams(), topo, in, nil, nil, diag.Levels{}, false)
	if *f.None.First != (teamObjectRef{objGroup, "loose"}) {
		t.Errorf("a late group first: %+v", f.None.First)
	}
	if f.Summary.Bytes != nil || f.None.Bytes != nil || f.Topics[0].Bytes != nil {
		t.Errorf("sizes not kept are absent: %+v", f.Summary)
	}
	f = teamFactsOf(flowTeams(), topo, diag.Input{}, nil, nil, diag.Levels{}, true)
	if f.Summary.Rate != nil || f.Teams[0].Rate != nil || f.Teams[0].AgeS != nil || f.Teams[0].Late != 0 || f.Teams[0].LagUnknown != 3 || f.Teams[1].LagUnknown != 2 {
		t.Errorf("nothing measured: %+v %+v", f.Teams[0], f.Teams[1])
	}
	// One pair read at 2 s, another one unreadable: the age says nothing of the whole group.
	part := diag.Input{Lags: []diag.GroupLag{{Group: "sg-60", Topic: "s-a", Lag: 1, Behind: behind(2)}, {Group: "sg-60", Topic: "s-b", Unreadable: "no leader"}}}
	if f = teamFactsOf(flowTeams(), topo, part, nil, nil, diag.Levels{}, true); !f.Groups[3].LagUnknown || f.Groups[3].AgeS == nil || f.Groups[0].LagUnknown {
		t.Errorf("a group read in part: %+v %+v", f.Groups[3], f.Groups[0])
	}
	in.ShareNotRead = map[string]bool{"sg-manual": true}
	if f = teamFactsOf(flowTeams(), topo, in, nil, nil, diag.Levels{}, true); f.Teams[0].LagUnknown != 1 {
		t.Errorf("a share group that is not read: %+v", f.Teams[0])
	}
	in.ShareNotRead = nil

	// The coordinator of sg-60 does not answer: the row that the collection kept says nothing.
	f = teamFactsOf(flowTeams(), topo, in, map[string]string{"sg-60": "coordinator 1 is not available"}, nil, diag.Levels{}, true)
	if g := f.Groups[3]; g.Late || g.AgeS != nil || g.Rate != nil || len(g.Reads) != 1 || g.Reads[0].Rate != nil || f.Teams[0].Late != 1 || f.Teams[0].LagUnknown != 1 {
		t.Errorf("a group whose positions are refused: %+v %+v", g, f.Teams[0])
	}

	// A manual assignment that nothing says to be still is not said stopped.
	for _, m := range []map[string]diag.Activity{nil, {"sg-manual": {State: diag.ActivityUnknown}}} {
		in.Manual = m
		if f = teamFactsOf(flowTeams(), topo, in, nil, nil, diag.Levels{}, m != nil); f.Groups[4].Stopped {
			t.Errorf("not known to be stopped (%v): %+v", m, f.Groups[4])
		}
	}
	in.Manual = map[string]diag.Activity{"sg-manual": {State: diag.ActivityInactive}}
	if f = teamFactsOf(flowTeams(), topo, in, nil, nil, diag.Levels{}, true); !f.Groups[4].Stopped {
		t.Errorf("seen inactive: %+v", f.Groups[4])
	}
}

func TestTeamFactsSayThatASumIsPartial(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "s-a"}, {Name: "s-b"}},
		Groups: []source.Group{{Name: "sg-1", Members: []source.Member{{ID: "m"}}}},
	}
	in := diag.Input{
		Topology: topo,
		Rates:    map[string]float64{"s-a": 2},
		Lags:     []diag.GroupLag{{Group: "sg-1", Topic: "s-a", Rate: 1}, {Group: "sg-1", Topic: "s-b", RateUnknown: true}},
	}
	f := teamFactsOf(flowTeams(), topo, in, nil, map[string]int64{"s-a": 10}, diag.Levels{}, true)
	sales, s, g := f.Teams[0], f.Summary, f.Groups[0]
	if !sales.RatePartial || !sales.BytesPartial || !s.RatePartial || !s.BytesPartial || !g.RatePartial {
		t.Errorf("a topic is not counted: %+v %+v %+v", sales, s, g)
	}
	in.Rates["s-b"], in.Lags[1].RateUnknown = 3, false
	f = teamFactsOf(flowTeams(), topo, in, nil, map[string]int64{"s-a": 10, "s-b": 1}, diag.Levels{}, true)
	if f.Teams[0].RatePartial || f.Teams[0].BytesPartial || f.Summary.RatePartial || f.Summary.BytesPartial || f.Groups[0].RatePartial {
		t.Errorf("all is measured: %+v", f.Teams[0])
	}
	// Nothing measured: the figure is absent, not partial.
	in.Rates = map[string]float64{}
	if f = teamFactsOf(flowTeams(), topo, in, nil, nil, diag.Levels{}, true); f.Teams[0].Rate != nil || f.Teams[0].RatePartial {
		t.Errorf("no rate: %+v", f.Teams[0])
	}
}

// Before the first reading of the offsets the collection has no row: that says nothing of what is late.
func TestTeamsDoNotCallNoneLateBeforeTheOffsetsAreRead(t *testing.T) {
	v := &view{Live: true}
	if got := teamLags([]diag.GroupLag{}, v); got != nil {
		t.Fatalf("no reading yet: want no rows, got %v", got)
	}
	v.Snapshot.Offsets = &source.OffsetsSample{}
	if got := teamLags([]diag.GroupLag{}, v); got == nil {
		t.Fatal("read and empty: want an empty list")
	}
}

// One rule says that a group is stopped, for the board, the flow and the teams: an empty group whose retention is at risk is
// stopped there too, whatever its verdict.
func TestKnownStoppedIsOneRuleForAnEmptyGroup(t *testing.T) {
	empty := &source.Group{Name: "g", ProtocolType: "consumer"}
	if !diag.KnownStopped(empty, nil, false) {
		t.Error("an empty described group is stopped")
	}
	if diag.KnownStopped(&source.Group{Name: "g", Undescribed: true}, nil, false) {
		t.Error("an undescribed group is not known to be stopped")
	}
	if diag.KnownStopped(&source.Group{Name: "g"}, nil, true) {
		t.Error("at a date, a group without protocol type is not known to be stopped")
	}
	if r := boardRowOf(&groupOut{Name: "g", stopped: true, Verdict: nil}); !r.stopped {
		t.Error("the board row carries the rule")
	}
	if s := boardSummaryOf([]boardRow{{Name: "g", Verdict: diag.VerdictRetention, stopped: true}}); s.Stopped != 1 {
		t.Errorf("a stopped group whose verdict is retention is counted stopped: %+v", s)
	}
}
