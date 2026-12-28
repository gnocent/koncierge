package diag

import (
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// lagInput is volumeInput with the delay of two pairs: what the lag of a group node says in bytes and in time.
func lagInput() Input {
	in := volumeInput()
	in.Lags = slices.Clone(in.Lags)
	for i := range in.Lags {
		switch {
		case in.Lags[i].Group == "analytics":
			in.Lags[i].Behind = &Behind{Lo: 600_000, Hi: 900_000}
		case in.Lags[i].Group == "billing" && in.Lags[i].Topic == "orders.eu.events":
			in.Lags[i].Behind = &Behind{Lo: 2_000, Hi: 3_000}
		}
	}
	return in
}

// The lag of a group node in bytes is the lag of each pair times the mean size of its topic; a pair that has a lag and
// no mean size is not counted and the figure says so; nothing is said where no mean size is read at all.
func TestAGroupNodeCarriesItsLagInBytes(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(lagInput(), f, FlowQuery{Topic: "orders.eu.events"})
	for id, want := range map[string]float64{"g:billing": 5 * 1000, "g:analytics": 1998 * 1000} {
		n := node(fl.Groups, id)
		if n == nil || n.LagBytes == nil || *n.LagBytes != want || n.LagBytesPartial {
			t.Errorf("%s: lag bytes %+v, want %v exact", id, n, want)
		}
	}

	// At the level of the topics, billing also reads refunds, which has no mean size: it has no lag either, so
	// nothing is missing from the sum. Give it one: the sum becomes a floor.
	in := lagInput()
	in.Lags = slices.Clone(in.Lags)
	for i := range in.Lags {
		if in.Lags[i].Topic == "orders.eu.refunds" {
			in.Lags[i].Lag = 40
		}
	}
	all := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	if b := node(all.Groups, "g:billing"); b == nil || b.LagBytes == nil || *b.LagBytes != 5000 || !b.LagBytesPartial {
		t.Errorf("billing with a lag on a topic of unknown size: %+v", b)
	}
	// The group that has a lag on topics of unknown size only has no figure.
	in.Lags = append(slices.Clone(in.Lags), GroupLag{Group: "mirror", Topic: "orders.eu.refunds", Lag: 7, Rate: 1})
	if m := node(BuildFlow(in, f, FlowQuery{Level: LevelTopics}).Groups, "g:mirror"); m == nil || m.LagBytes != nil {
		t.Errorf("mirror reads a topic of unknown size only: %+v", m)
	}

	// A date in the past reads no mean size: no node has bytes.
	for _, n := range BuildFlow(flowInput(), f, FlowQuery{Topic: "orders.eu.events"}).Groups {
		if n.LagBytes != nil {
			t.Errorf("%s: lag bytes without any mean size", n.ID)
		}
	}
}

// A group node says how old the oldest message it has not read can be: the worst of its pairs, the bounds of the
// pair kept. None where no pair says it (a date in the past).
func TestAGroupNodeCarriesTheWorstDelayOfItsPairs(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(lagInput(), f, FlowQuery{Level: LevelTopics})
	if n := node(fl.Groups, "g:analytics"); n == nil || n.Behind == nil || n.Behind.Lo != 600_000 || n.Behind.Hi != 900_000 {
		t.Errorf("analytics: %+v", n)
	}
	if n := node(fl.Groups, "g:billing"); n == nil || n.Behind == nil || n.Behind.Lo != 2_000 {
		t.Errorf("billing: %+v", n)
	}
	if n := node(fl.Groups, "g:agg-clicks"); n == nil || n.Behind != nil {
		t.Errorf("agg-clicks has no delay known: %+v", n)
	}
	// An open bound counts for its lower bound: here it is older than the closed one.
	in := lagInput()
	in.Lags = slices.Clone(in.Lags)
	in.Lags = append(in.Lags, GroupLag{Group: "billing", Topic: "clicks.web.raw", Lag: 1, Rate: 1, Behind: &Behind{Lo: 5_000, Open: true}})
	if n := node(BuildFlow(in, f, FlowQuery{Level: LevelTopics}).Groups, "g:billing"); n == nil || n.Behind == nil || !n.Behind.Open || n.Behind.Lo != 5_000 {
		t.Errorf("billing with an open bound: %+v", n)
	}
	// The families of groups carry no delay: only the group nodes are drawn with one.
	for _, n := range BuildFlow(lagInput(), f, FlowQuery{}).Groups {
		if n.Behind != nil || n.LagBytes != nil {
			t.Errorf("%s: a node that is not a group carries %+v %v", n.ID, n.Behind, n.LagBytes)
		}
	}
}

// A flow asked for its curves tells what each node's curves are made of: a group node the pairs it adds up, a family of groups all
// those of its groups, a member its share of the pairs, in the physical view as in the logical one; a topic node its topics, a broker
// the share of each topic that it leads, a partition its own series. Without the ask it says nothing.
func seriesOf(in Input, f *model.Families, q FlowQuery) map[string]NodeSeries {
	fl := BuildFlow(in, f, q)
	return fl.Series()
}

func TestTheNodesTellWhatTheirCurvesAreMadeOf(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	keys := func(p []SeriesPart) []string {
		var out []string
		for _, x := range p {
			out = append(out, x.Key)
		}
		slices.Sort(out)
		return out
	}
	weight := func(p []SeriesPart) (sum float64) {
		for _, x := range p {
			sum += x.Weight
		}
		return sum
	}
	got := seriesOf(lagInput(), f, FlowQuery{Topic: "orders.eu.events", Series: true})
	if g := got["g:billing"]; !slices.Equal(keys(g.Read), []string{"billing|orders.eu.events"}) || !g.Lag || len(g.Produced) != 0 {
		t.Errorf("billing: %+v", g)
	}
	if len(got["g:analytics"].Read) != 1 || len(got) != 2+1+1 { // two groups, the partition (the fixture gives all its partitions the id 0), the topic
		t.Errorf("analytics, and only the nodes of the topic: %d nodes, %v", len(got), got["g:analytics"])
	}
	if p := got["pa:orders.eu.events/0"]; !p.Partition || !slices.Equal(keys(p.Produced), []string{"orders.eu.events/0"}) || p.Lag {
		t.Errorf("a partition: %+v", p)
	}
	if tp := got["t:orders.eu.events"]; !slices.Equal(keys(tp.Produced), []string{"orders.eu.events"}) || len(tp.Read) != 0 || tp.Lag {
		t.Errorf("the topic: %+v", tp)
	}
	// By families, a family of groups adds up the pairs of its groups, and a family of topics its topics.
	got = seriesOf(lagInput(), f, FlowQuery{Series: true})
	if g := got["gf:billing"]; len(g.Read) != 2 || !g.Lag {
		t.Errorf("a family of groups: %+v", g)
	}
	if o := got["f:orders.eu"]; len(o.Produced) != 2 {
		t.Errorf("a family of topics: %+v", o)
	}
	// In the physical view with the members: a broker takes in what it leads and gives what is read from it, a member the partitions that it holds.
	got = seriesOf(lagInput(), f, FlowQuery{Topic: "orders.eu.events", View: ViewPhysical, Members: true, Series: true})
	if b := got["b:0"]; len(b.Produced) != 1 || !near(weight(b.Produced), 1) || len(b.Read) != 2 || b.Lag {
		t.Errorf("a broker: %+v", b)
	}
	if m := got["m:billing/"]; len(m.Read) != 0 || len(m.Held) == 0 || !m.Lag {
		t.Errorf("a member (here the node of what none holds): %+v", m)
	}
	// Without the ask, nothing.
	if got := seriesOf(lagInput(), f, FlowQuery{Topic: "orders.eu.events"}); len(got) != 0 {
		t.Errorf("not asked for: %v", got)
	}
}

// A group node whose lag was not read at all (a share group: no position to read) says so, where its lag of 0 would
// read as a group up to date; one that has a pair read does not.
func TestAGroupNodeSaysThatItsLagWasNotRead(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := lagInput()
	in.Lags = append(slices.Clone(in.Lags),
		GroupLag{Group: "shared", Topic: "orders.eu.events", Unreadable: "denied"},
		GroupLag{Group: "mixed", Topic: "orders.eu.events", Unreadable: "denied"},
		GroupLag{Group: "mixed", Topic: "clicks.web.raw", Lag: 3, Rate: 1})
	fl := BuildFlow(in, f, FlowQuery{Level: LevelTopics})
	for id, want := range map[string]bool{"g:shared": true, "g:mixed": false, "g:billing": false} {
		if n := node(fl.Groups, id); n == nil || n.LagUnknown != want {
			t.Errorf("%s: lag unknown %+v, want %v", id, n, want)
		}
	}
}
