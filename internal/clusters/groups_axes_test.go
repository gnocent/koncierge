package clusters

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// Of the partitions a late group waits on: a partition without leader has a machine and no broker, a group without member or
// that assigns its partitions itself has no machine, a share group counts on the topics alone.
func TestGroupAxesCountsLateValues(t *testing.T) {
	member := func(id, host string, topic string, parts ...int32) source.Member {
		return source.Member{ID: id, ClientHost: host, Assigned: map[string][]int32{topic: parts}}
	}
	topo := &source.Topology{
		Topics: []source.Topic{
			{Name: "s", Partitions: []source.Partition{{ID: 0, Leader: 3}}},
			{Name: "t", Partitions: []source.Partition{{ID: 0, Leader: 1}, {ID: 1, Leader: 2}, {ID: 2, Leader: -1}}},
		},
		Groups: []source.Group{
			{Name: "a", Members: []source.Member{member("a1", "/10.0.0.1", "t", 0), member("a2", "10.0.0.2", "t", 2)}},
			{Name: "b", Members: []source.Member{member("b1", "10.0.1.2", "t", 1)}},
			{Name: "gone"},
			{Name: "manual"},
			{Name: "shared", Type: "share", Members: []source.Member{member("s1", "10.0.2.1", "s", 0)}},
		},
	}
	old := &diag.Behind{Est: 120_000}
	lines := []diag.GroupLag{{Group: "a", Topic: "t", Behind: old}, {Group: "b", Topic: "t", Behind: &diag.Behind{Est: 1000}},
		{Group: "gone", Topic: "t", Behind: old}, {Group: "manual", Topic: "t", Behind: old}, {Group: "shared", Topic: "s", Behind: old}}
	late := map[string]bool{"a": true, "gone": true, "manual": true, "shared": true}
	speed := func(v float64) *float64 { return &v }
	positions := map[string][]axisPosition{
		"a": {
			{Topic: "t", Partition: 0, Member: "a1", Age: 90_000, Lag: 5, Read: speed(1), Produced: speed(4)},
			{Topic: "t", Partition: 2, Member: "a2", Age: 100_000, Lag: 5, Produced: speed(9)},
		},
		"gone":   {{Topic: "t", Partition: 0, Age: 90_000, Lag: 5}},
		"manual": {{Topic: "t", Partition: 0, Age: 90_000, Lag: 5}},
	}
	axes, hosts := groupAxes(topo, lines, late, true, positions, nil)
	want := boardAxes{Host: axisCount{Late: 2, Total: 3}, Subnet: axisCount{Late: 1, Total: 2}, Broker: axisCount{Late: 1, Total: 2}, Topic: axisCount{Late: 2, Total: 2}}
	if axes != want {
		t.Errorf("axes %+v, want %+v", axes, want)
	}
	names := []string{}
	for _, h := range hosts["a"] {
		names = append(names, h.Host)
	}
	if len(hosts) != 1 || !slices.Equal(names, []string{"10.0.0.2", "10.0.0.1"}) {
		t.Fatalf("late hosts: %v", hosts)
	}
	if h := hosts["a"]; h[0].Read != nil || h[0].Produced != nil || *h[1].Read != 1 || *h[1].Produced != 4 {
		t.Errorf("speeds: %+v", h)
	}

	past, hosts := groupAxes(topo, lines, late, false, nil, nil)
	want = boardAxes{Host: axisCount{Late: 2, Total: 3, ByTopic: true}, Subnet: axisCount{Late: 1, Total: 2, ByTopic: true},
		Broker: axisCount{Late: 2, Total: 2, ByTopic: true}, Topic: axisCount{Late: 2, Total: 2}}
	if past != want || len(hosts) != 0 {
		t.Errorf("at a date: %+v, want %+v; hosts %v", past, want, hosts)
	}
}

// valuesFixture is a late group of two machines beside one up to date, a late group without member and a share group.
func valuesFixture() axisInput {
	member := func(id, host string, parts ...int32) source.Member {
		return source.Member{ID: id, ClientHost: host, Assigned: map[string][]int32{"t": parts}}
	}
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0, Leader: 1}, {ID: 1, Leader: 2}, {ID: 2, Leader: -1}}}},
		Groups: []source.Group{
			{Name: "a", Members: []source.Member{member("a1", "10.0.0.1", 0), member("a2", "10.0.0.2", 1, 2)}},
			{Name: "b", Members: []source.Member{member("b1", "10.0.1.2", 0, 1, 2)}},
			{Name: "gone"},
			{Name: "manual"},
			{Name: "shared", Type: "share", Members: []source.Member{member("s1", "10.0.2.1", 0)}},
		},
	}
	old := &diag.Behind{Est: 120_000}
	speed := func(v float64) *float64 { return &v }
	return axisInput{
		topo: topo, live: true, rates: map[string]float64{"t": 30},
		lines: []diag.GroupLag{{Group: "a", Topic: "t", Lag: 12, Rate: 3, Behind: old}, {Group: "b", Topic: "t", Behind: &diag.Behind{}},
			{Group: "gone", Topic: "t", Lag: 7, Behind: old}, {Group: "manual", Topic: "t", Lag: 2, RateUnknown: true, Behind: old},
			{Group: "shared", Topic: "t", Lag: 1, Behind: old}},
		kept:   []string{"gone", "a", "manual", "shared", "b"},
		late:   map[string]bool{"gone": true, "a": true, "manual": true, "shared": true},
		manual: map[string]bool{"manual": true},
		positions: map[string][]axisPosition{
			"a": {
				{Topic: "t", Partition: 0, Member: "a1", Age: 90_000, Lag: 5, Read: speed(1), Produced: speed(10)},
				{Topic: "t", Partition: 1, Member: "a2", Lag: 3, Read: speed(2), Produced: speed(20)},
				{Topic: "t", Partition: 2, Member: "a2", Age: 100_000, Lag: 4},
			},
			"gone":   {{Topic: "t", Partition: 0, Age: 90_000, Lag: 7}},
			"manual": {{Topic: "t", Partition: 1, Age: 90_000, LagUnknown: true}},
		},
	}
}

// saidValues writes a value and its groups on one line each, "-" for what is not known.
func saidValues(values []boardValue) []string {
	figure := func(late *int, lag *int64, produced, read *float64) string {
		out := []string{}
		for _, v := range []any{late, lag, produced, read} {
			if p := reflect.ValueOf(v); p.IsNil() {
				out = append(out, "-")
			} else {
				out = append(out, fmt.Sprint(p.Elem()))
			}
		}
		return strings.Join(out, " ")
	}
	lines := []string{}
	for _, v := range values {
		line := fmt.Sprintf("%q %v %d %s", v.Value, v.Manual, v.Partitions, figure(v.Late, v.Lag, v.Produced, v.Read))
		for _, g := range v.Groups {
			line += fmt.Sprintf(" | %s %d/%d %s", g.Name, g.LateOf, g.Of, figure(g.Late, g.Lag, g.Produced, g.Read))
		}
		lines = append(lines, line)
	}
	return lines
}

func TestGroupAxesValues(t *testing.T) {
	check := func(by string, live bool, rest boardRest, want ...string) {
		t.Helper()
		in := valuesFixture()
		if in.live = live; !live {
			in.positions = nil
		}
		got := axisValuesOf(by, in)
		if !slices.Equal(saidValues(got.Values), want) || got.More != 0 || got.Rest.Count != rest.Count || !slices.Equal(got.Rest.Names, rest.Names) {
			t.Errorf("by %s, live %v: more %d rest %+v\n%s\nwant %+v\n%s", by, live, got.More, got.Rest, strings.Join(saidValues(got.Values), "\n"), rest, strings.Join(want, "\n"))
		}
	}
	// The values come in the order of their first group, the most lag first within one group.
	check("host", true, boardRest{Count: 1, Names: []string{"10.0.1.2"}},
		`"" false 1 1 7 - - | gone 0/0 1 7 - -`,
		`"10.0.0.2" false 2 1 7 20 2 | a 2/2 1 7 20 2`,
		`"10.0.0.1" false 1 1 5 10 1 | a 2/2 1 5 10 1`,
		`"" true 1 1 - - - | manual 0/0 1 - - -`)
	check("broker", true, boardRest{},
		`"1" false 1 1 12 10 1 | gone 1/1 1 7 - - | a 1/2 1 5 10 1`,
		`"2" false 1 1 - - - | manual 1/1 1 - - -`)
	check("topic", true, boardRest{},
		`"t" false 3 3 22 90 3 | gone 1/1 1 7 30 0 | a 1/1 2 12 30 3 | manual 1/1 1 2 - - | shared 1/1 - 1 30 0`)
	check("host", false, boardRest{Count: 1, Names: []string{"10.0.1.2"}},
		`"" false 3 - - - - | gone 0/0 - - - -`,
		`"10.0.0.1" false 1 - - - - | a 2/2 - - - -`,
		`"10.0.0.2" false 2 - - - - | a 2/2 - - - -`,
		`"" true 3 - - - - | manual 0/0 - - - -`)
	check("topic", false, boardRest{},
		`"t" false 3 - 22 90 3 | gone 1/1 - 7 30 0 | a 1/1 - 12 30 3 | manual 1/1 - 2 - - | shared 1/1 - 1 30 0`)

	many := axisInput{topo: &source.Topology{Groups: []source.Group{{Name: "a"}}}, live: true, kept: []string{"a"}, late: map[string]bool{"a": true}}
	for i := range boardValuesMax + 2 {
		many.lines = append(many.lines, diag.GroupLag{Group: "a", Topic: fmt.Sprintf("t%02d", i), Lag: int64(i), Behind: &diag.Behind{Est: 90_000}})
	}
	if got := axisValuesOf("topic", many); len(got.Values) != boardValuesMax || got.More != 2 || got.Values[0].Value != "t61" {
		t.Errorf("cut: %d values, %d more", len(got.Values), got.More)
	}
}

// The partitions of a group whose members are not known are not under "no member".
func TestGroupAxesValuesMembersUnknown(t *testing.T) {
	for _, c := range []struct {
		group source.Group
		live  bool
	}{{source.Group{Name: "g", Undescribed: true}, true}, {source.Group{Name: "g", Type: "consumer"}, false}} {
		in := valuesFixture()
		in.topo.Groups, in.live = []source.Group{c.group}, c.live
		in.lines = []diag.GroupLag{{Group: "g", Topic: "t", Lag: 7, Behind: &diag.Behind{Est: 120_000}}}
		in.kept, in.late = []string{"g"}, map[string]bool{"g": true}
		in.positions = map[string][]axisPosition{}
		if c.live {
			in.positions["g"] = []axisPosition{{Topic: "t", Partition: 0, Age: 90_000, Lag: 7}}
		}
		if got := axisValuesOf("host", in); len(got.Values) != 0 {
			t.Errorf("live %v: %s", c.live, saidValues(got.Values))
		}
	}
}
