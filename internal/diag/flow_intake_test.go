package diag

import (
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

func TestAGroupNodeSetsWhatItsTopicsProduceAgainstWhatItReads(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	keys := func(p []SeriesPart) []string {
		var out []string
		for _, x := range p {
			out = append(out, x.Key)
		}
		slices.Sort(out)
		return out
	}
	got := seriesOf(flowInput(), f, FlowQuery{Level: LevelTopics, Series: true})
	// billing reads two topics: two parts, the same pairs as what it reads; its Produced stays empty.
	b := got["g:billing"]
	if !slices.Equal(keys(b.Intake), []string{"billing|orders.eu.events", "billing|orders.eu.refunds"}) || len(b.Produced) != 0 {
		t.Errorf("billing: %+v", b)
	}
	if !slices.Equal(keys(b.Intake), keys(b.Read)) {
		t.Errorf("not the pairs of Read: %v %v", keys(b.Intake), keys(b.Read))
	}
	for _, p := range b.Intake {
		if p.Weight != 1 {
			t.Errorf("a pair weighs 1: %+v", p)
		}
	}
	// A family of groups adds up the pairs of its groups.
	gf := seriesOf(flowInput(), f, FlowQuery{Series: true})["gf:billing"]
	if len(gf.Intake) != 2 {
		t.Errorf("family of groups: %+v", gf)
	}
	// A topic, a member and a broker have none.
	if tp := got["t:orders.eu.events"]; len(tp.Intake) != 0 {
		t.Errorf("topic: %+v", tp)
	}
	mem := seriesOf(flowInput(), f, FlowQuery{Group: "billing", Members: true, Series: true})
	for id, ns := range mem {
		if id[0] == 'm' && len(ns.Intake) != 0 {
			t.Errorf("member %s: %+v", id, ns)
		}
	}
	// Without the ask, nothing.
	if len(seriesOf(flowInput(), f, FlowQuery{Level: LevelTopics})) != 0 {
		t.Error("series without the ask")
	}
}

func TestTheWorstTopicOfAGroupNode(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	worst := func(in Input, group string) string {
		fl := BuildFlow(in, f, FlowQuery{Group: group})
		n := node(fl.Groups, "g:"+group)
		if n == nil {
			t.Fatalf("no node for %s", group)
		}
		return n.WorstTopic
	}
	// bad before warn before ok.
	in := flowInput()
	in.Lags = append(in.Lags,
		GroupLag{Group: "billing", Topic: "orders.eu.refunds", Lag: 5000, Rate: 1, Growing: true},
	)
	if got := worst(in, "billing"); got != "orders.eu.refunds" {
		t.Errorf("bad first: %s", got)
	}
	// A warning (100 s) before a pair up to date.
	in = flowInput()
	in.Lags[2] = GroupLag{Group: "billing", Topic: "orders.eu.events", Lag: 5, Rate: 10}
	in.Lags[3] = GroupLag{Group: "billing", Topic: "orders.eu.refunds", Lag: 100, Rate: 1}
	if got := worst(in, "billing"); got != "orders.eu.refunds" {
		t.Errorf("warn before ok: %s", got)
	}
	// Both bad: the longer delay, and a delay that cannot be told (nothing read) is the longest.
	in = flowInput()
	in.Lags[2] = GroupLag{Group: "billing", Topic: "orders.eu.events", Lag: 6000, Rate: 10}  // 600 s
	in.Lags[3] = GroupLag{Group: "billing", Topic: "orders.eu.refunds", Lag: 4000, Rate: 10} // 400 s
	if got := worst(in, "billing"); got != "orders.eu.events" {
		t.Errorf("longer delay: %s", got)
	}
	in.Lags[3] = GroupLag{Group: "billing", Topic: "orders.eu.refunds", Lag: 2, Projected: true}
	if got := worst(in, "billing"); got != "orders.eu.refunds" {
		t.Errorf("stopped is the longest: %s", got)
	}
	// Same state, same delay: the larger lag.
	in = flowInput()
	in.Lags[2] = GroupLag{Group: "billing", Topic: "orders.eu.events", Lag: 6000, Rate: 10}
	in.Lags[3] = GroupLag{Group: "billing", Topic: "orders.eu.refunds", Lag: 600, Rate: 1}
	if got := worst(in, "billing"); got != "orders.eu.events" {
		t.Errorf("tie: %s", got)
	}
	// A group with one pair names it; a family of groups names none.
	if got := worst(flowInput(), "analytics"); got != "orders.eu.events" {
		t.Errorf("one pair: %s", got)
	}
	if fl := BuildFlow(flowInput(), f, FlowQuery{}); node(fl.Groups, "gf:billing").WorstTopic != "" {
		t.Error("a family of groups has no worst topic")
	}
}
