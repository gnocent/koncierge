package diag

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// exchangeTopology gives 4 brokers on 2 racks and, for each name, a topic of 4 partitions led in turn, each copied to
// the next broker.
func exchangeTopology(names ...string) *source.Topology {
	t := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}, {ID: 3, Rack: "a"}, {ID: 4, Rack: "b"}}}
	for _, name := range names {
		tp := source.Topic{Name: name}
		for p := range int32(4) {
			r := []int32{p%4 + 1, (p+1)%4 + 1}
			tp.Partitions = append(tp.Partitions, source.Partition{ID: p, Leader: r[0], Replicas: r, ISR: r})
		}
		t.Topics = append(t.Topics, tp)
	}
	return t
}

func exchangeSum[T any](s []T, rate func(T) *float64) float64 {
	n := 0.0
	for _, v := range s {
		if r := rate(v); r != nil {
			n += *r
		}
	}
	return n
}

func exchangeSame(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("%s: %g, want %g", what, got, want)
	}
}

func TestExchanges(t *testing.T) {
	var names []string
	for i := range 15 {
		names = append(names, fmt.Sprintf("f%02d.t", i))
	}
	topo := exchangeTopology(names...)
	// The partition 0 of every topic is loaded, so broker 1 leads ten times what the others do.
	produced := func(_ string, p int32) (float64, bool) {
		if p == 0 {
			return 100, true
		}
		return 10, true
	}
	var reads []ExchangeRead
	for i := range 14 {
		rate := float64(i + 1)
		reads = append(reads, ExchangeRead{Group: fmt.Sprintf("g%02d", i), Topic: "f00.t", Partition: int32(i % 4), Rate: &rate})
	}
	reads = append(reads, ExchangeRead{Group: "unmeasured", Topic: "f00.t"})
	got := Exchanges(ExchangeInput{
		Topology: topo, Produced: produced, Reads: reads,
		Family: func(topic string) string { return topic[:3] },
		State:  func(string) string { return ExchangeOK },
	})

	const total = 15 * 130.0
	exchangeSame(t, "total in", *got.Total.In, total)
	exchangeSame(t, "total read", *got.Total.Read, 105)

	if len(got.Families) != 13 || !got.Families[12].Others || got.Families[12].Topics != 3 {
		t.Fatalf("families: %+v", got.Families)
	}
	exchangeSame(t, "families", exchangeSum(got.Families, func(f ExchangeFamily) *float64 { return f.Rate }), total)
	// 15 groups: 12 named, the three others counted, the unmeasured one among them.
	if len(got.Groups) != 13 || !got.Groups[12].Others || got.Groups[12].Groups != 3 || got.Groups[0].Name != "g13" {
		t.Fatalf("groups: %+v", got.Groups)
	}
	exchangeSame(t, "groups", exchangeSum(got.Groups, func(g ExchangeGroup) *float64 { return g.Rate }), 105)

	exchangeSame(t, "racks", exchangeSum(got.Racks, func(r ExchangeRack) *float64 { return r.Rate }), total)
	for _, r := range got.Racks {
		exchangeSame(t, "rack "+r.Name, *r.Rate, exchangeSum(r.Brokers, func(b ExchangeBroker) *float64 { return b.Rate }))
	}
	exchangeSame(t, "broker 1", *got.Racks[0].Brokers[0].Rate, 1500)
	exchangeSame(t, "to_rack", exchangeSum(got.ToRack, func(f ExchangeFlow) *float64 { return &f.Rate }), total)
	exchangeSame(t, "from_rack", exchangeSum(got.FromRack, func(f ExchangeFlow) *float64 { return &f.Rate }), 105)
	// One follower a partition, always in the other rack.
	exchangeSame(t, "copies", exchangeSum(got.Copies, func(c ExchangeCopy) *float64 { return c.Rate }), total)
	for _, c := range got.Copies {
		if c.From == c.To {
			t.Errorf("copy inside a rack: %+v", c)
		}
	}
}

func TestExchangesUnmeasured(t *testing.T) {
	topo := exchangeTopology("a.x", "b.x")
	got := Exchanges(ExchangeInput{
		Topology: topo,
		Produced: func(string, int32) (float64, bool) { return 5, true },
		// b.x has no size of message: in bytes it is not measured.
		PerMsg: func(topic string) (float64, bool) { return 100, topic == "a.x" },
		Reads:  []ExchangeRead{{Group: "g", Topic: "a.x"}},
		Family: func(topic string) string { return topic },
		State:  func(string) string { return ExchangeStopped },
	})
	exchangeSame(t, "bytes in", *got.Total.In, 2000)
	if got.Total.Read != nil || got.Groups[0].Rate != nil || got.Groups[0].State != ExchangeStopped {
		t.Errorf("read: %+v %+v", got.Total, got.Groups)
	}
	if got.Families[1].Name != "b.x" || got.Families[1].Rate != nil {
		t.Errorf("families: %+v", got.Families)
	}
	// Each sum says how many of the partitions it should hold are not in it.
	led, partitions := 0, len(topo.Topics[1].Partitions)
	for _, rack := range got.Racks {
		n := 0
		for _, b := range rack.Brokers {
			n += b.Unmeasured
		}
		if n != rack.Unmeasured {
			t.Errorf("rack %s: %d, its brokers %d", rack.Name, rack.Unmeasured, n)
		}
		led += n
	}
	if got.Total.InUnmeasured != partitions || got.Families[1].Unmeasured != partitions || got.Families[0].Unmeasured != 0 || led != partitions {
		t.Errorf("not counted: %+v %+v %d", got.Total, got.Families, led)
	}
	if got.Total.ReadUnmeasured != 1 || got.Groups[0].Unmeasured != 1 {
		t.Errorf("reads not counted: %+v %+v", got.Total, got.Groups)
	}

	none := Exchanges(ExchangeInput{
		Topology: topo,
		Produced: func(string, int32) (float64, bool) { return 0, false },
		Family:   func(topic string) string { return topic },
	})
	if none.Total.In != nil || none.Racks[0].Rate != nil || none.Racks[0].Brokers[0].Rate != nil || len(none.ToRack) != 0 {
		t.Errorf("nothing measured: %+v", none)
	}
	// The links of copies are still served, counted and with no rate: a rate that is not measured is not 0.
	for _, c := range none.Copies {
		if c.Rate != nil || c.Copies == 0 {
			t.Errorf("copy of nothing measured: %+v", c)
		}
	}
}

// The size of the preset large: 36 brokers, 25,000 topics of 4 partitions, 2,000 groups of 25 topics.
func BenchmarkExchanges(b *testing.B) {
	topo := &source.Topology{}
	for id := range int32(36) {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id + 1, Rack: fmt.Sprint("r", id%3)})
	}
	for i := range 25_000 {
		tp := source.Topic{Name: fmt.Sprintf("domain%d.entity.%05d", i%40, i)}
		for p := range int32(4) {
			r := []int32{int32(i+int(p))%36 + 1, int32(i+int(p)+1)%36 + 1, int32(i+int(p)+2)%36 + 1}
			tp.Partitions = append(tp.Partitions, source.Partition{ID: p, Leader: r[0], Replicas: r, ISR: r})
		}
		topo.Topics = append(topo.Topics, tp)
	}
	rate := 3.0
	var reads []ExchangeRead
	for g := range 2_000 {
		for t := range 25 {
			for p := range int32(4) {
				reads = append(reads, ExchangeRead{Group: fmt.Sprint("group-", g), Topic: topo.Topics[(g*25+t)%25_000].Name, Partition: p, Rate: &rate})
			}
		}
	}
	in := ExchangeInput{
		Topology: topo, Reads: reads,
		Produced: func(string, int32) (float64, bool) { return 10, true },
		PerMsg:   func(string) (float64, bool) { return 500, true },
		Family:   func(topic string) string { return topic[:8] },
		State:    func(string) string { return ExchangeOK },
	}
	for b.Loop() {
		Exchanges(in)
	}
}

// A copy that is out of the ISR, or being added, still reads from the leader: the exchanges between racks count every replica
// that is online, as the replication of the flow does.
func TestExchangesCountEveryOnlineCopy(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}, {ID: 3, Rack: "c"}, {ID: 4, Rack: "c"}}}
	topo.Topics = []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3, 4}, ISR: []int32{1}, Offline: []int32{4}},
	}}}
	got := Exchanges(ExchangeInput{Topology: topo, Produced: func(string, int32) (float64, bool) { return 10, true }, Family: func(string) string { return "f" }, State: func(string) string { return "" }})
	to := map[string]float64{}
	for _, c := range got.Copies {
		to[c.From+">"+c.To] += *c.Rate
	}
	if len(to) != 2 || to["a>b"] != 10 || to["a>c"] != 10 {
		t.Errorf("copies: %v, want a>b and a>c at 10 (the copy out of the ISR counts, the offline one does not)", to)
	}
}

// On brokers that let consumers read the copy of their rack, the exchanges put the read where the flow does.
func TestExchangesReadTheCopyOfTheRack(t *testing.T) {
	selector := map[string]string{"replica.selector.class": source.RackAwareSelector}
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a", Config: selector}, {ID: 2, Rack: "b", Config: selector}}}
	topo.Topics = []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
		{ID: 1, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
	}}}
	topo.Groups = []source.Group{
		{Name: "classic", Members: []source.Member{{ID: "m", Rack: "b", Assigned: map[string][]int32{"t": {0}}}}},
		{Name: "share", Type: "share", Members: []source.Member{{ID: "m", Rack: "b", Assigned: map[string][]int32{"t": {0, 1}}}}},
	}
	rate := 6.0
	read := func(group string, p int32) ExchangeRead {
		return ExchangeRead{Group: group, Topic: "t", Partition: p, Rate: &rate}
	}
	got := Exchanges(ExchangeInput{Topology: topo, Produced: func(string, int32) (float64, bool) { return 1, true }, Family: func(string) string { return "f" }, State: func(string) string { return "" },
		// classic holds the partition 0 from the rack b; its partition 1 has no holder, so the leader serves it.
		Reads: []ExchangeRead{read("classic", 0), read("classic", 1), read("share", 0)}})
	from := map[string]map[string]float64{}
	for _, f := range got.FromRack {
		if from[f.Group] == nil {
			from[f.Group] = map[string]float64{}
		}
		from[f.Group][f.Rack] += f.Rate
	}
	if from["classic"]["b"] != 6 || from["classic"]["a"] != 6 || from["share"]["a"] != 6 || from["share"]["b"] != 0 || !got.Total.ReadDeduced {
		t.Errorf("from racks: %v, deduced %v", from, got.Total.ReadDeduced)
	}
}

// The same reads, by rack, in the physical flow and in the exchanges.
func TestExchangesReadByRackAsTheFlow(t *testing.T) {
	in, _ := simInput(t, "showcase3")
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{View: ViewPhysical})
	rackOf := map[int32]string{}
	for _, b := range in.Topology.Brokers {
		rackOf[b.ID] = b.Rack
	}
	flow := map[string]float64{}
	for _, b := range fl.Brokers {
		rack := b.Name
		if id, err := strconv.Atoi(strings.TrimPrefix(b.ID, "b:")); err == nil && strings.HasPrefix(b.ID, "b:") {
			rack = rackOf[int32(id)]
		}
		flow[rack] += b.Read
	}
	var reads []ExchangeRead
	for _, g := range in.Lags {
		tp := in.Topology.Topic(g.Topic)
		if tp == nil || g.RateUnknown {
			continue
		}
		for _, p := range tp.Partitions {
			if p.Leader < 0 {
				continue
			}
			rate := g.Rate / float64(online(tp))
			reads = append(reads, ExchangeRead{Group: g.Group, Topic: g.Topic, Partition: p.ID, Rate: &rate})
		}
	}
	slices.SortStableFunc(reads, func(a, b ExchangeRead) int {
		return cmp.Or(strings.Compare(a.Group, b.Group), strings.Compare(a.Topic, b.Topic))
	})
	got := Exchanges(ExchangeInput{Topology: in.Topology, Produced: func(string, int32) (float64, bool) { return 1, true }, Family: func(string) string { return "f" }, State: func(string) string { return "" }, Reads: reads})
	exch := map[string]float64{}
	for _, f := range got.FromRack {
		exch[f.Rack] += f.Rate
	}
	if len(flow) == 0 {
		t.Fatalf("no read in the flow")
	}
	for rack, want := range flow {
		if math.Abs(exch[rack]-want) > 1e-6*max(1, want) {
			t.Errorf("rack %q: %g in the exchanges, %g in the flow", rack, exch[rack], want)
		}
	}
}

// A share group has no commit: the exchanges name it and count its partitions as not measured, and the flow gives its node no rate.
func TestShareGroupIsNotMeasured(t *testing.T) {
	topo := exchangeTopology("t")
	topo.Groups = []source.Group{{Name: "queue", Type: "share", Members: []source.Member{{ID: "m", Assigned: map[string][]int32{"t": {0, 1, 2, 3}}}}}}
	reads := ShareReads(topo)
	got := Exchanges(ExchangeInput{Topology: topo, Produced: func(string, int32) (float64, bool) { return 5, true }, Family: func(string) string { return "f" }, State: func(string) string { return "" }, Reads: reads})
	if len(got.Groups) != 1 || got.Groups[0].Name != "queue" || got.Groups[0].Rate != nil || got.Groups[0].Unmeasured != 4 || got.Total.Read != nil || got.Total.ReadUnmeasured != 4 {
		t.Errorf("share group: %+v %+v", got.Groups, got.Total)
	}

	in := flowInput()
	for i := range in.Lags {
		if in.Lags[i].Group == "billing" {
			in.Lags[i].RateUnknown, in.Lags[i].Rate = true, 0
		}
	}
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	billing, other := node(fl.Groups, "gf:billing"), node(fl.Groups, "gf:agg")
	if billing == nil || !billing.RateUnknown || !billing.RatePartial || other == nil || other.RateUnknown {
		t.Errorf("nodes: %+v %+v", billing, other)
	}
}

// Each link of the copies says how many replicas it carries and how many are out of the ISR, as the flow by rack does.
func TestExchangesCountCopiesOutOfSync(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}, {ID: 3, Rack: "c"}}}
	topo.Topics = []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2}},
		{ID: 1, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
	}}}
	got := Exchanges(ExchangeInput{Topology: topo, Produced: func(string, int32) (float64, bool) { return 10, true }, Family: func(string) string { return "f" }, State: func(string) string { return "" }})
	type n struct{ copies, late int }
	by := map[string]n{}
	for _, c := range got.Copies {
		by[c.From+">"+c.To] = n{c.Copies, c.OutOfSync}
	}
	flow := ReplicaLinks([]*source.Topic{&topo.Topics[0]}, func(string) (float64, bool) { return 0, false }, map[int32]string{1: "a", 2: "b", 3: "c"})
	for _, l := range flow.Racks {
		if by[l.From+">"+l.To] != (n{l.Partitions, l.OutOfSync}) {
			t.Errorf("%s>%s: %v, the flow says %d/%d", l.From, l.To, by[l.From+">"+l.To], l.Partitions, l.OutOfSync)
		}
	}
	if by["a>b"] != (n{2, 1}) || by["a>c"] != (n{1, 1}) {
		t.Errorf("copies: %v, want a>b 2 copies 1 late and a>c 1 copy 1 late", by)
	}
}

// Narrowed to a family or a topic, a group that reads none of it has no line: « read by 11 groups » was said of a topic that two read.
func TestExchangesNarrowedKeepTheirReaders(t *testing.T) {
	five := 5.0
	in := ExchangeInput{
		Topology: exchangeTopology("a.one", "a.two", "b.one"),
		Produced: func(string, int32) (float64, bool) { return 10, true },
		Reads: []ExchangeRead{
			{Group: "both", Topic: "a.one", Rate: &five}, {Group: "both", Topic: "b.one", Rate: &five},
			{Group: "late", Topic: "a.two"}, {Group: "other", Topic: "b.one", Rate: &five},
		},
		Family: func(topic string) string { return topic[:1] },
		State:  func(string) string { return ExchangeOK },
	}
	for want, only := range map[string]ExchangeOnly{
		"both late other": {}, "both late": {Family: "a"}, "both other": {Family: "b"}, "late": {Topic: "a.two"}, "other": {Group: "other"},
	} {
		in.Only = only
		var got []string
		for _, g := range Exchanges(in).Groups {
			got = append(got, g.Name)
		}
		slices.Sort(got)
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%+v: read by %q, want %q", only, s, want)
		}
	}
}
