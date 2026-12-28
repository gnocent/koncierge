package clusters

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type namedRow struct {
	Name   string   `json:"name"`
	Topics []string `json:"topics"`
}

type namedPage struct {
	Total int        `json:"total"`
	Items []namedRow `json:"items"`
}

func (p namedPage) names() (out []string) {
	for _, it := range p.Items {
		out = append(out, it.Name)
	}
	return out
}

func TestTopicsOfAGroupAndOfBrokers(t *testing.T) {
	r := newRig(t)
	r.run(13)
	const base = "/api/v1/clusters/demo/topics?nature=all&limit=1000"
	var all, of, none namedPage
	r.get(base, &all)
	var groups namedPage
	r.get("/api/v1/clusters/demo/groups", &groups)
	g := groups.Items[0]
	r.get(base+"&group="+g.Name, &of)
	got, want := of.names(), slices.Clone(g.Topics)
	slices.Sort(want)
	if !slices.Equal(got, want) || of.Total != len(want) || len(want) == 0 || len(want) == all.Total {
		t.Errorf("group %s reads %v, listed %v (total %d of %d)", g.Name, want, got, of.Total, all.Total)
	}
	r.get(base+"&group="+g.Name+"&q="+want[0], &of)
	if !slices.Contains(of.names(), want[0]) || of.Total != len(of.Items) {
		t.Errorf("with q: %v (total %d)", of.names(), of.Total)
	}
	if status := r.get(base+"&group=nobody", &none); status != 200 || none.Total != 0 || len(none.Items) != 0 {
		t.Errorf("an unknown group: %d, %+v", status, none)
	}

	// Two brokers, by the replicas: every topic kept has one, every topic left out has none.
	var onBrokers namedPage
	r.get(base+"&broker=1", &onBrokers)
	var rows struct {
		Items []struct {
			Name    string  `json:"name"`
			Brokers []int32 `json:"brokers"`
		} `json:"items"`
	}
	r.get(base, &rows)
	on := func(ids ...int32) (out []string) {
		for _, it := range rows.Items {
			if slices.ContainsFunc(it.Brokers, func(id int32) bool { return slices.Contains(ids, id) }) {
				out = append(out, it.Name)
			}
		}
		return out
	}
	if !slices.Equal(onBrokers.names(), on(1)) || onBrokers.Total != len(on(1)) || onBrokers.Total == 0 {
		t.Errorf("broker 1: %v, expected %v", onBrokers.names(), on(1))
	}
	r.get(base+"&broker=1,2", &onBrokers)
	if !slices.Equal(onBrokers.names(), on(1, 2)) {
		t.Errorf("brokers 1 and 2: %v, expected %v", onBrokers.names(), on(1, 2))
	}
	r.get(base+"&broker=99", &none)
	if none.Total != 0 {
		t.Errorf("an unknown broker: %+v", none)
	}
	if status := r.get(base+"&broker=x", &none); status != 400 {
		t.Errorf("broker=x: %d", status)
	}
}

// The curves and the partitioning of the list keep the same topics as the list under the same filter.
func TestTopicsOfAnObjectInTheOtherViewsOfTheList(t *testing.T) {
	r := newRig(t)
	r.run(13)
	const base = "/api/v1/clusters/demo"
	var groups namedPage
	r.get(base+"/groups", &groups)
	to := r.clk.Now().UnixMilli()
	window := "&from=" + strconv.FormatInt(to-3_600_000, 10) + "&to=" + strconv.FormatInt(to, 10)
	for _, filter := range []string{"broker=1", "broker=1,2", "group=" + groups.Items[0].Name, "group=" + groups.Items[0].Name + "&broker=1", "group=nobody", "broker=99"} {
		var list namedPage
		r.get(base+"/topics?limit=1000&nature=all&"+filter, &list)
		var heat struct {
			Rows []namedRow `json:"rows"`
		}
		if status := r.get(base+"/org-heat?of=topics&by=size&cols=12&rows=200&"+filter+window, &heat); status != 200 {
			t.Fatalf("%s: org-heat %d", filter, status)
		}
		var drawn namedPage
		for _, h := range heat.Rows {
			drawn.Items = append(drawn.Items, h)
			if !slices.Contains(list.names(), h.Name) {
				t.Errorf("%s: the curves tell %s, which the list leaves out", filter, h.Name)
			}
		}
		// The curves leave out the internal topics, whatever the nature asked.
		for _, n := range list.names() {
			if !strings.HasPrefix(n, "__") && !slices.Contains(drawn.names(), n) {
				t.Errorf("%s: no curve of %s", filter, n)
			}
		}
		var parts partitioningView
		if status := r.get(base+"/partitioning?nature=all&"+filter, &parts); status != 200 {
			t.Fatalf("%s: partitioning %d", filter, status)
		}
		for _, h := range append(append(parts.Heaviest.Size, parts.Heaviest.Produced...), parts.Heaviest.Read...) {
			if !slices.Contains(list.names(), h.Topic) {
				t.Errorf("%s: the heaviest partitions name %s, which the list leaves out", filter, h.Topic)
			}
		}
		if (list.Total > 0) != (len(parts.Heaviest.Size) > 0) {
			t.Errorf("%s: %d topics listed, %d heavy partitions", filter, list.Total, len(parts.Heaviest.Size))
		}
	}
	var none namedPage
	for _, path := range []string{"/org-heat?of=topics&by=size&cols=12&broker=x" + window, "/partitioning?broker=x"} {
		if status := r.get(base+path, &none); status != 400 {
			t.Errorf("%s: %d", path, status)
		}
	}
}

func TestGroupsOfATopicFamily(t *testing.T) {
	r := newRig(t)
	r.run(13)
	const base = "/api/v1/clusters/demo/groups?limit=1000"
	families := model.NewFamilies(r.c.Cfg.Families)
	var all, of, none namedPage
	r.get(base, &all)
	reads := func(g namedRow, fam string) bool {
		return slices.ContainsFunc(g.Topics, func(t string) bool { return families.Topic(t) == fam })
	}
	var fam string
	var want []string
	for _, g := range all.Items {
		for _, topic := range g.Topics {
			fam, want = families.Topic(topic), nil
			for _, other := range all.Items {
				if reads(other, fam) {
					want = append(want, other.Name)
				}
			}
			if len(want) < all.Total {
				break
			}
		}
		if len(want) < all.Total {
			break
		}
	}
	r.get(base+"&topic_family="+fam, &of)
	if !slices.Equal(of.names(), want) || of.Total != len(want) || len(want) == 0 || len(want) == all.Total {
		t.Errorf("family %s: %v, expected %v of %d", fam, of.names(), want, all.Total)
	}
	r.get(base+"&topic_family="+fam+"&q="+want[0], &of)
	if !slices.Contains(of.names(), want[0]) || of.Total != len(of.Items) {
		t.Errorf("with q: %v (total %d)", of.names(), of.Total)
	}
	if status := r.get(base+"&topic_family=nothing", &none); status != 200 || none.Total != 0 {
		t.Errorf("an unknown family: %d, %+v", status, none)
	}
}

func TestFlowOfOneBrokerIsReducedToIt(t *testing.T) {
	r := newRig(t)
	r.run(13)
	const base = "/api/v1/clusters/demo/flow?view=physical&level=topics"
	var all, one, copies, none diag.Flow
	r.get(base, &all)
	r.get(base+"&broker=1", &one)
	r.get(base+"&broker=1&replication=1", &copies)
	self := "b:1"
	if len(one.Brokers) != 1 || one.Brokers[0].ID != self || len(one.BrokerLoad) != 1 || one.BrokerMedian != nil {
		t.Fatalf("brokers: %+v, loads %+v", one.Brokers, one.BrokerLoad)
	}
	// Its figures are those of the whole flow, what it coordinates and copies included.
	i := slices.IndexFunc(all.BrokerLoad, func(b diag.BrokerLoad) bool { return b.ID == 1 })
	if got, want := one.BrokerLoad[0], all.BrokerLoad[i]; !reflect.DeepEqual(got, want) {
		t.Errorf("the load changed: %+v, whole %+v", got, want)
	}
	readers, leads := map[string]bool{}, map[string]bool{}
	for _, l := range one.Links {
		switch l.Kind {
		case diag.LinkLeader:
			leads[l.Source] = true
			if l.Target != self {
				t.Errorf("a topic led elsewhere: %+v", l)
			}
		case diag.LinkRead:
			readers[l.Target] = true
			if l.Source != self {
				t.Errorf("a read from elsewhere: %+v", l)
			}
			for _, topic := range l.Topics {
				leads[topic] = true
			}
		}
	}
	for _, g := range one.Groups {
		if !readers[g.ID] {
			t.Errorf("a group that does not read from it: %s", g.ID)
		}
	}
	for _, tp := range one.Topics {
		if !strings.HasPrefix(tp.ID, "others:") && !leads[tp.ID] {
			t.Errorf("a topic it neither leads nor serves: %s", tp.ID)
		}
	}
	if len(one.Groups) == 0 || len(one.Topics) == 0 || one.GroupsTotal != len(readers) && len(one.Groups) == len(readers) {
		t.Errorf("%d topics, %d groups of %d", len(one.Topics), len(one.Groups), one.GroupsTotal)
	}
	ids := map[string]bool{}
	for _, n := range copies.Brokers {
		ids[n.ID] = true
	}
	for _, l := range copies.Links {
		if l.Kind == diag.LinkReplica && (l.Source != self && l.Target != self || !ids[l.Source] || !ids[l.Target]) {
			t.Errorf("replica link %+v among %v", l, ids)
		}
	}
	if len(ids) < 2 {
		t.Errorf("no other end of a copy: %v", ids)
	}
	for _, bad := range []string{"99", "x", strconv.Itoa(-1)} {
		if status := r.get(base+"&broker="+bad, &none); status != 200 || len(none.Topics) != 0 || len(none.Groups) != 0 || len(none.Brokers) != 0 {
			t.Errorf("broker=%s: %d, %+v", bad, status, none)
		}
		none = diag.Flow{}
	}
}

// A consumer group that has a member and no position yet reads its topics, the technical ones too: the list of its topics is that of
// its row.
func TestTopicsOfAGroupWithoutPositionAndItsTechnicalOnes(t *testing.T) {
	r := newRig(t)
	r.run(5)
	for _, name := range []string{"fresh", "app-store-repartition"} {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: name, Partitions: 2, RF: 3}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "app", Topics: []string{"fresh", "app-store-repartition"}, Members: 1}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	var of namedPage
	r.get("/api/v1/clusters/demo/topics?group=app", &of)
	if want := []string{"app-store-repartition", "fresh"}; !slices.Equal(of.names(), want) || of.Total != 2 {
		t.Errorf("the topics of app: %v (%d)", of.names(), of.Total)
	}
}

func TestComparingTheFlowOfABrokerKeepsATopicThatChangedOfLeader(t *testing.T) {
	r, early, late := compareRig(t)
	old, err := r.c.pastView(r.ctx, early.UnixMilli())
	if err != nil || old == nil {
		t.Fatal(err)
	}
	now, err := r.c.pastView(r.ctx, late.UnixMilli())
	if err != nil || now == nil {
		t.Fatal(err)
	}
	// Broker 1 gives away every partition of one topic between the two dates.
	topo := *now.Topology
	topo.Topics = slices.Clone(topo.Topics)
	i := slices.IndexFunc(topo.Topics, func(tp source.Topic) bool {
		return !strings.HasPrefix(tp.Name, "_") && !strings.HasPrefix(tp.Name, "fresh") &&
			slices.ContainsFunc(tp.Partitions, func(p source.Partition) bool { return p.Leader == 1 })
	})
	moved := topo.Topics[i].Name
	topo.Topics[i].Partitions = slices.Clone(topo.Topics[i].Partitions)
	for j := range topo.Topics[i].Partitions {
		topo.Topics[i].Partitions[j].Leader = 2
	}
	now.Topology = &topo
	in, err := r.c.input(r.ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	q := diag.FlowQuery{View: diag.ViewPhysical, Level: diag.LevelTopics, Broker: "1"}
	f := diag.BuildFlow(in, model.NewFamilies(r.c.Cfg.Families), q)
	cmp := &flowCompare{vs: early.UnixMilli(), old: old}
	out, err := cmp.out(r.ctx, r.c, now, in, f, q)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range out.Nodes {
		if ch.ID == "t:"+moved {
			t.Errorf("%s changed of leader only: %+v", moved, ch)
		}
	}
}
