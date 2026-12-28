package diag

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// pathCluster is a cluster of 12 brokers in 3 racks: topics of parts partitions led in turn, read by groups (each
// reading every topic) of members members each, which hold the partitions in turn.
func pathCluster(topics, parts, groups, members int) Input {
	topo := &source.Topology{}
	for b := range int32(12) {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: b, Rack: fmt.Sprintf("r%d", b%3)})
	}
	rates := map[string]float64{}
	for ti := range topics {
		tp := source.Topic{Name: fmt.Sprintf("app%d.events", ti)}
		for p := range parts {
			l := int32((ti + p) % 12)
			ids := []int32{l, (l + 1) % 12, (l + 2) % 12}
			tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(p), Leader: l, Replicas: ids, ISR: ids})
		}
		topo.Topics = append(topo.Topics, tp)
		rates[tp.Name] = float64(10 + ti%7)
	}
	var lags []GroupLag
	for gi := range groups {
		g := source.Group{Name: fmt.Sprintf("grp%d", gi), State: "Stable"}
		for m := range members {
			g.Members = append(g.Members, source.Member{ID: fmt.Sprintf("m%d", m), ClientID: fmt.Sprintf("c%d", m), Rack: fmt.Sprintf("r%d", m%3), Assigned: map[string][]int32{}})
		}
		for ti := range topics {
			name := topo.Topics[ti].Name
			for p := range parts {
				m := &g.Members[(p+gi)%max(members, 1)]
				if members > 0 {
					m.Assigned[name] = append(m.Assigned[name], int32(p))
				}
			}
			lags = append(lags, GroupLag{Group: g.Name, Topic: name, Lag: int64(100 + ti + gi), Rate: rates[name] / 2})
		}
		topo.Groups = append(topo.Groups, g)
	}
	return Input{Topology: topo, Rates: rates, Lags: lags}
}

// samePaths checks that the paths that go through each read and member link add up to its rate and its lag.
//
// With brokers asked, a link of a member to its group keeps what it reads from the other brokers, and the paths do not: only
// the links that leave the brokers asked are checked.
func samePaths(t *testing.T, fl Flow, brokers ...bool) {
	t.Helper()
	if len(fl.Paths) == 0 {
		t.Fatal("no path")
	}
	type sum struct {
		rate float64
		lag  int64
		n    int
	}
	read, member := map[[2]string]*sum{}, map[[2]string]*sum{}
	add := func(m map[[2]string]*sum, a, b string, p FlowPath) {
		s := m[[2]string{a, b}]
		if s == nil {
			s = &sum{}
			m[[2]string{a, b}] = s
		}
		s.rate, s.lag, s.n = s.rate+p.Rate, s.lag+p.Lag, s.n+1
	}
	for _, p := range fl.Paths {
		if p.Member != "" {
			add(read, p.Place, p.Member, p)
			add(member, p.Member, p.Group, p)
		} else {
			add(read, p.Place, p.Group, p)
			// The node of what no member holds, a member of the name of the group.
			none := "m:" + strings.TrimPrefix(strings.TrimPrefix(p.Group, "g:"), "gf:") + "/"
			add(read, p.Place, none, p)
			add(member, none, p.Group, p)
		}
	}
	seen := 0
	for _, l := range fl.Links {
		var got map[[2]string]*sum
		switch l.Kind {
		case LinkRead:
			got = read
		case LinkMember:
			if len(brokers) > 0 && brokers[0] {
				continue
			}
			got = member
		default:
			continue
		}
		s := got[[2]string{l.Source, l.Target}]
		if s == nil {
			t.Errorf("link %s -> %s (%.3f msg/s) has no path", l.Source, l.Target, l.Rate)
			continue
		}
		seen++
		if math.Abs(s.rate-l.Rate) > 1e-6*max(1, l.Rate) {
			t.Errorf("link %s -> %s: rate %v, its paths %v", l.Source, l.Target, l.Rate, s.rate)
		}
		if d := s.lag - l.Lag; d > int64(s.n) || -d > int64(s.n) {
			t.Errorf("link %s -> %s: lag %d, its paths %d", l.Source, l.Target, l.Lag, s.lag)
		}
	}
	if seen == 0 {
		t.Error("no link checked")
	}
}

func TestFlowPathsAddUpToTheLinks(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := pathCluster(6, 8, 3, 4)
	for name, q := range map[string]FlowQuery{
		"rest":       {View: ViewPhysical, Paths: true, Members: true},
		"no members": {View: ViewPhysical, Paths: true},
		"topic":      {View: ViewPhysical, Paths: true, Members: true, Topic: "app1.events"},
		"group":      {View: ViewPhysical, Paths: true, Members: true, Group: "grp1"},
		"a broker":   {View: ViewPhysical, Paths: true, Members: true, Broker: "4"},
		"brokers":    {View: ViewPhysical, Paths: true, Members: true, Broker: "1,2,3"},
		"by topics":  {View: ViewPhysical, Paths: true, Members: true, Level: LevelTopics},
	} {
		t.Run(name, func(t *testing.T) {
			fl := BuildFlow(in, f, q)
			samePaths(t, fl, q.Broker != "")
			for _, p := range fl.Paths {
				if (q.Members) != (p.Member != "") {
					t.Fatalf("members %v, path %+v", q.Members, p)
				}
			}
			if q.Broker == "" {
				return
			}
			for _, p := range fl.Paths {
				if node(fl.Brokers, p.Place) == nil {
					t.Errorf("path through %s, which the flow does not draw", p.Place)
				}
			}
		})
	}
}

// The partitions are numbered along the chains: a broker leads each once, and a consumer group reads each once, whoever holds it.
func TestFlowPathsNumberThePartitions(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in := pathCluster(3, 8, 2, 4)
	fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Members: true, Level: LevelTopics})
	led, read := map[string][]int32{}, map[string][]int32{}
	for _, l := range fl.Links {
		if l.Kind == LinkLeader {
			led[l.Source] = append(led[l.Source], l.Partitions...)
		} else if len(l.Partitions) > 0 {
			t.Errorf("link %s -> %s (%s) numbers %v", l.Source, l.Target, l.Kind, l.Partitions)
		}
	}
	for _, p := range fl.Paths {
		read[p.Topic+" "+p.Group] = append(read[p.Topic+" "+p.Group], p.Partitions...)
	}
	if len(led) != 3 || len(read) != 6 {
		t.Fatalf("%d topics led, %d pairs read", len(led), len(read))
	}
	every := []int32{0, 1, 2, 3, 4, 5, 6, 7}
	for _, m := range []map[string][]int32{led, read} {
		for of, parts := range m {
			if slices.Sort(parts); !slices.Equal(parts, every) {
				t.Errorf("%s: %v", of, parts)
			}
		}
	}

	// Several topics in one node have no number of their own, and too many partitions are not numbered at all.
	for name, fl := range map[string]Flow{
		"families": BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Level: LevelFamilies}),
		"many":     BuildFlow(pathCluster(4, maxPathPartitions/4+1, 1, 2), f, FlowQuery{View: ViewPhysical, Paths: true, Level: LevelTopics}),
		"no paths": BuildFlow(in, f, FlowQuery{View: ViewPhysical, Level: LevelTopics}),
	} {
		for _, l := range fl.Links {
			if len(l.Partitions) > 0 {
				t.Errorf("%s: link %s -> %s numbers %v", name, l.Source, l.Target, l.Partitions)
			}
		}
		for _, p := range fl.Paths {
			if len(p.Partitions) > 0 {
				t.Errorf("%s: path %+v", name, p)
			}
		}
	}
}

// Folded nodes are the ones of the other lists: a path to a folded topic or group goes to the node that holds it.
func TestFlowPathsFollowTheFolding(t *testing.T) {
	in := pathCluster(maxNodes+10, 2, maxNodes+5, 1)
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{View: ViewPhysical, Paths: true, Members: true, Level: LevelTopics, GroupsBy: GroupsByGroup})
	samePaths(t, fl)
	var topics, groups, members bool
	for _, p := range fl.Paths {
		topics = topics || p.Topic == "others:topics"
		groups = groups || p.Group == "others:groups"
		members = members || p.Member == "others:members"
	}
	// The members are given up to maxPathMembers and never folded together.
	if !topics || !groups || members || len(fl.Members) != maxNodes+5 {
		t.Errorf("folded topics %v, groups %v, members %v (%d given)", topics, groups, members, len(fl.Members))
	}
}

// A share group has no commit: its paths are an estimate, as its links are.
func TestFlowPathsOfAShareGroup(t *testing.T) {
	in := pathCluster(2, 4, 1, 2)
	g := &in.Topology.Groups[0]
	g.Type = "share"
	for i := range g.Members {
		g.Members[i].Assigned = map[string][]int32{}
		for _, tp := range in.Topology.Topics {
			g.Members[i].Assigned[tp.Name] = []int32{0, 1, 2, 3}
		}
	}
	for i := range in.Lags {
		in.Lags[i].Rate = 0
	}
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{View: ViewPhysical, Paths: true, Members: true, Level: LevelTopics})
	samePaths(t, fl)
	for _, p := range fl.Paths {
		if !p.Approx || p.Rate <= 0 {
			t.Errorf("path of a share group: %+v", p)
		}
	}
}

// A partition that no member holds is read by its group alone: the path has no member.
func TestFlowPathsOfAPartitionWithoutMember(t *testing.T) {
	in := pathCluster(1, 4, 1, 2)
	m := &in.Topology.Groups[0].Members
	for i := range *m {
		(*m)[i].Assigned["app0.events"] = (*m)[i].Assigned["app0.events"][:1]
	}
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{View: ViewPhysical, Paths: true, Members: true, Level: LevelTopics})
	samePaths(t, fl)
	var held, free float64
	for _, p := range fl.Paths {
		if p.Member == "" {
			free += p.Rate
		} else {
			held += p.Rate
		}
	}
	if math.Abs(held-free) > 1e-9 || free == 0 {
		t.Errorf("held %v, free %v: two partitions of four each", held, free)
	}
}

// Without the measure of each partition (a date in the past), the paths are shared evenly and say it; measured, they do not.
func TestFlowPathsSayWhenTheyAreShared(t *testing.T) {
	in := pathCluster(2, 4, 1, 2)
	f := model.NewFamilies(config.Families{})
	q := FlowQuery{View: ViewPhysical, Paths: true, Members: true, Topic: "app0.events"}
	for _, p := range BuildFlow(in, f, q).Paths {
		if !p.Even {
			t.Errorf("not measured, yet not said even: %+v", p)
		}
	}
	q.LagOf = func(string, string, int32) (int64, bool) { return 10, true }
	q.ReadOf = func(_, _ string, p int32) (float64, bool) { return float64(1 + p), true }
	q.PartRate = func(string, int32) (float64, bool) { return 1, true }
	fl := BuildFlow(in, f, q)
	samePaths(t, fl)
	for _, p := range fl.Paths {
		if p.Even {
			t.Errorf("measured, yet said even: %+v", p)
		}
	}
}

// Past maxPathMembers the members are not given and the paths end at the consumer group.
func TestPathMembers(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	few, many := pathCluster(2, 4, 2, 5), pathCluster(2, 4, 2, maxPathMembers/2+1)
	if !PathMembers(few, f, FlowQuery{}) || PathMembers(many, f, FlowQuery{}) {
		t.Error("10 members are given, 62 are not")
	}
	if !PathMembers(many, f, FlowQuery{Group: "grp0"}) && maxPathMembers/2+1 <= maxPathMembers {
		t.Error("31 members of the one group zoomed are given")
	}
	fl := BuildFlow(many, f, FlowQuery{View: ViewPhysical, Paths: true})
	samePaths(t, fl)
	if len(fl.Members) != 0 {
		t.Errorf("%d members", len(fl.Members))
	}
}

// Paths ask nothing of the flow that is not already counted for the links: at 100,000 partitions the answer allocates less than
// twice what the same does without them. The times are told, not judged: they follow the load of the machine.
func TestFlowPathsAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	in := pathCluster(2000, 50, 12, 4)
	f := model.NewFamilies(config.Families{})
	run := func(q FlowQuery) (time.Duration, float64) {
		start := time.Now()
		// AllocsPerRun builds it once more, to warm up.
		allocs := testing.AllocsPerRun(1, func() { BuildFlow(in, f, q) })
		return time.Since(start) / 2, allocs
	}
	base, plain := run(FlowQuery{View: ViewPhysical, Members: true})
	with, paths := run(FlowQuery{View: ViewPhysical, Members: true, Paths: true})
	t.Logf("100,000 partitions: without paths %v and %.0f allocations, with paths %v and %.0f (x%.2f)", base.Round(time.Millisecond), plain, with.Round(time.Millisecond), paths, paths/plain)
	if paths > 2*plain {
		t.Errorf("%.0f allocations with paths, %.0f without: more than twice", paths, plain)
	}
	// The level auto counts the topics of the scope without building them, and the flow of a broker without its filter is built once.
	builds := func(q FlowQuery) int64 {
		before := flowBuilds.Load()
		BuildFlow(in, f, q)
		return flowBuilds.Load() - before
	}
	q := FlowQuery{View: ViewPhysical, Paths: true, Broker: "1"}
	explicit := builds(q)
	q.Level = LevelAuto
	if auto := builds(q); auto != explicit || explicit != 2 {
		t.Errorf("level auto built %d flows, the level it picks %d (want 2: the flow, and the same without the broker)", auto, explicit)
	}
}

// The chains from end to end hold the topics that the logical flow holds: the heads of the screen say the same counts on every axis.
func TestPathsLeaveOutTheTechnicalTopics(t *testing.T) {
	in, fam := flowInput(), model.NewFamilies(config.Families{})
	in.Topology.Topics = append(in.Topology.Topics, source.Topic{Name: "_schemas", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}})
	logical := BuildFlow(in, fam, FlowQuery{Level: LevelTopics})
	paths := BuildFlow(in, fam, FlowQuery{Level: LevelTopics, View: ViewPhysical, Paths: true})
	if logical.TopicsTotal != paths.TopicsTotal {
		t.Errorf("topics: %d in the logical flow, %d with the paths", logical.TopicsTotal, paths.TopicsTotal)
	}
	if one := BuildFlow(in, fam, FlowQuery{Topic: "_schemas", View: ViewPhysical, Paths: true}); one.TopicsTotal != 1 {
		t.Errorf("the technical topic asked: %d topics", one.TopicsTotal)
	}
}

// Asked for the topics nobody reads, the chain holds them alone: the brokers carry what those topics write, nobody is left on
// the right, and the level auto counts only them.
func TestPathsOfTheTopicsNobodyReads(t *testing.T) {
	in, f := pathCluster(20, 6, 2, 2), model.NewFamilies(config.Families{})
	unread := map[string]bool{"app1.events": true, "app2.events": true}
	in.Lags = slices.DeleteFunc(in.Lags, func(g GroupLag) bool { return unread[g.Topic] })
	q := FlowQuery{View: ViewPhysical, Paths: true, Level: LevelAuto, AskNoReader: true, NoReader: unread, Unread: true}
	fl := BuildFlow(in, f, q)
	if fl.Level != LevelTopics || len(fl.Topics) != 2 || fl.TopicsTotal != 2 || len(fl.Groups) != 0 || len(fl.Paths) != 0 || fl.Reads.Total != 0 {
		t.Fatalf("level %s, topics %+v, total %d, groups %+v, %d paths, reads %+v", fl.Level, fl.Topics, fl.TopicsTotal, fl.Groups, len(fl.Paths), fl.Reads)
	}
	written, carried := 0.0, 0.0
	for _, n := range fl.Topics {
		written += n.Rate
		if n.NoReader != 1 {
			t.Errorf("%s: %d without reader", n.ID, n.NoReader)
		}
	}
	for _, b := range fl.BrokerLoad {
		carried += b.Rate
	}
	if written == 0 || math.Abs(written-carried) > 1e-6 {
		t.Errorf("written %v, the brokers carry %v", written, carried)
	}
	q.NoReader = nil
	if fl := BuildFlow(in, f, q); len(fl.Topics) != 0 || !fl.NoReaderUnknown {
		t.Errorf("not known: %+v", fl.Topics)
	}
}
