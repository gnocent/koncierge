package clusters

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/sim"
)

func TestThroughGroups(t *testing.T) {
	r := newRig(t)
	r.run(40)
	if err := r.sim.SetGroupBehaviour("clickstream-agg", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.run(200)
	out := r.through("scope=broker&name=1&cols=8")
	g := out.Groups
	if g == nil || g.Late == 0 || g.Stopped == 0 || len(g.Rows) == 0 {
		t.Fatalf("groups: %+v", g)
	}
	n := len(g.Rows)
	if g.Others != nil {
		n += g.Others.N
	}
	first := g.Rows[0]
	if n != g.Total || !first.Late || first.BehindMs <= 0 || first.Topics == 0 || first.Unread == nil || *first.Unread <= 0 {
		t.Errorf("total %d for %d lines, first %+v", g.Total, n, first)
	}
	i := slices.IndexFunc(g.Rows, func(x *throughGroup) bool { return x.Name == "clickstream-agg" })
	if i < 0 {
		t.Fatalf("no clickstream-agg in %+v", g.Rows)
	}
	if b := g.Rows[i]; !b.Stopped || b.LagUnknown || b.StoppedAt == 0 || len(b.Read) != 8 || b.Read[7] == nil || *b.Read[7] >= *b.Wanted[7] || b.Wanted[7] == nil || *b.Wanted[7] <= 0 {
		t.Errorf("clickstream-agg: %+v", b)
	}
	if !slices.ContainsFunc(out.Topics.Rows, func(x *throughTopic) bool { return len(x.Read) == 8 && x.Read[7] != nil }) {
		t.Error("no line of topic says what is read of it")
	}
	// The search of the topics does not filter the consumer groups.
	if found := r.through("scope=broker&name=1&cols=8&q=nothing").Groups; found.Total != g.Total || found.Late != g.Late {
		t.Errorf("with a search: %+v", found)
	}
	rack := r.c.coll.Latest().Topology.Broker(1).Rack
	if x := r.through("scope=rack&name=" + rack).Groups; x.Total == 0 || x.Rows != nil || x.Others != nil {
		t.Errorf("rack: %+v", x)
	}

	// Forty late groups: five lines and the others, the oldest delay first; one on time besides.
	var all []*throughGroup
	for i := range 40 {
		all = append(all, &throughGroup{Name: fmt.Sprintf("g%02d", i), Late: true, BehindMs: int64(i + 1)})
	}
	all = append(all, &throughGroup{Name: "fine"}, &throughGroup{Name: "quiet"})
	lines := groupLines(all, 1, 1, 0, 3600_000)
	if lines.Total != 42 || lines.Late != 40 || len(lines.Rows) != 6 || lines.Rows[0].Name != "g39" || lines.Rows[5].Late || lines.Others.N != 36 || lines.Others.Late != 35 {
		t.Errorf("forty late: %d rows, %+v", len(lines.Rows), lines.Others)
	}
	// A group whose commits are not read has no series, never a 0.
	v := 10.0
	led := &ledTopic{name: "a", size: 1, part: []float64{1}, written: []*float64{&v}}
	if read, partial := groupRead(1, []*ledTopic{led}, nil); read != nil || !partial {
		t.Errorf("unread commits: %v %v", read, partial)
	}
}
