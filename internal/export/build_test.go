package export

import (
	"context"
	"maps"
	"math/rand"
	"slices"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

var at0 = time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)

// fixture is a small cluster whose figures are worked out by hand: 3 brokers
// listed and a fourth that a replica still names, 3 topics of 6 partitions in
// all, 2 groups.
//
// Series: 1 cluster + 4 brokers + 3 topics + 2 groups + 3 pairs + 14 for the
// partitions (dead/0 has 1 replica, events 2 each, orders 3 each) + 9 positions.
func fixture() Input {
	ms := at0.UnixMilli()
	topo := &source.Topology{
		At:        ms - 5000,
		ClusterID: "kid",
		Brokers: []source.Broker{
			{ID: 1, Host: "h1", Port: 9092, Rack: "a"},
			{ID: 2, Host: "h2", Port: 9092, Rack: "b"},
			{ID: 3, Host: "h3", Port: 9092, Rack: "c"},
		},
		Topics: []source.Topic{
			{Name: "dead", Partitions: []source.Partition{{ID: 0, Leader: -1, Replicas: []int32{3}}}},
			{Name: "events", Partitions: []source.Partition{
				{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
				{ID: 1, Leader: 2, Replicas: []int32{2, 4}, ISR: []int32{2}},
			}},
			{Name: "orders", Partitions: []source.Partition{
				{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}},
				{ID: 1, Leader: 2, Replicas: []int32{2, 3, 1}, ISR: []int32{2, 3, 1}},
				{ID: 2, Leader: 3, Replicas: []int32{3, 1, 2}, ISR: []int32{3, 1, 2}},
			}},
		},
		Groups: []source.Group{
			{Name: "g1", State: "Stable", Members: []source.Member{{ID: "m1"}, {ID: "m2"}}},
			{Name: "g2", State: "Empty"},
		},
		LogDirs: []source.LogDir{
			{Broker: 1, Dir: "/d1", Total: 1000, Usable: 400},
			{Broker: 2, Dir: "/d1", Total: 1000, Usable: 900},
			{Broker: 2, Dir: "/d2", Total: 1000, Usable: 700},
			{Broker: 3, Dir: "/d", Total: -1, Usable: -1, Err: "not available"},
		},
		ReplicaSizes: []source.ReplicaSize{
			{Topic: "dead", Partition: 0, Broker: 3, Size: 5},
			{Topic: "events", Partition: 0, Broker: 1, Size: 10},
			{Topic: "events", Partition: 0, Broker: 2, Size: 10},
			{Topic: "events", Partition: 1, Broker: 2, Size: 30},
			{Topic: "events", Partition: 1, Broker: 4, Size: 30},
			{Topic: "orders", Partition: 0, Broker: 1, Size: 100},
			{Topic: "orders", Partition: 0, Broker: 2, Size: 100},
			{Topic: "orders", Partition: 0, Broker: 3, Size: 100},
			{Topic: "orders", Partition: 1, Broker: 1, Size: 200},
			{Topic: "orders", Partition: 1, Broker: 2, Size: 200},
			{Topic: "orders", Partition: 1, Broker: 3, Size: 200},
			{Topic: "orders", Partition: 2, Broker: 1, Size: 50},
			{Topic: "orders", Partition: 2, Broker: 2, Size: 50},
			{Topic: "orders", Partition: 2, Broker: 3, Size: 50},
		},
	}
	offsets := &source.OffsetsSample{
		At:    ms,
		End:   map[string]map[int32]int64{"dead": {0: 0}, "events": {0: 10, 1: 20}, "orders": {0: 1000, 1: 2000, 2: 500}},
		Start: map[string]map[int32]int64{"dead": {0: 0}, "events": {0: 0, 1: 0}, "orders": {0: 0, 1: 100, 2: 0}},
		Commits: map[string]map[string]map[int32]int64{
			"g1": {"orders": {0: 900, 1: 1800, 2: 500}, "events": {0: 10, 1: 20}},
			"g2": {"orders": {0: 1000, 1: 1000, 2: 0}, "ghost": {0: 5}},
		},
	}
	previous := &source.OffsetsSample{
		At:  ms - 15000,
		End: map[string]map[int32]int64{"events": {0: 10, 1: 5}, "orders": {0: 850, 1: 1850, 2: 500}},
	}
	return Input{
		Cluster:  "prod",
		Name:     "Production",
		Snapshot: collector.Snapshot{Topology: topo, Offsets: offsets, Previous: previous},
		Lags: []diag.GroupLag{
			{Group: "g1", Topic: "events", Lag: 0},
			{Group: "g1", Topic: "orders", Lag: 300, Rate: 8, Behind: &diag.Behind{Lo: 1000, Hi: 2000}},
			{Group: "g2", Topic: "orders", Lag: 1500, Behind: &diag.Behind{Lo: 5000, Hi: 6000, Open: true}, Lost: true, Retention: 3600000},
		},
		Rates: map[string]float64{"dead": 0.5},
		Known: map[int32]source.Broker{4: {ID: 4, Host: "h4", Port: 9093, Rack: "d"}},
		Issues: []diag.Issue{
			{ID: "broker_lost:4", Kind: diag.KindBrokerLost, Severity: diag.Severe, Subject: "4", Total: 1, Since: ms - 60000},
			{ID: "a", Kind: diag.KindOutOfISR, Severity: diag.Warn, Total: 1},
			{ID: "b", Kind: diag.KindGrowingLag, Severity: diag.Warn, Subject: "g1", Total: 1},
			{ID: "c", Kind: diag.KindNoReader, Severity: diag.Info, Subject: "dead", Total: 1},
		},
	}
}

const fixtureSeries = 1 + 4 + 3 + 2 + 3 + 14 + 9

func TestBuildFigures(t *testing.T) {
	f := Build(fixture(), 1_000_000)
	if f.Cluster != "prod" || f.Name != "Production" || f.KafkaID != "kid" || !f.At.Equal(at0) {
		t.Errorf("identity: %+v", f)
	}
	if f.Series != fixtureSeries || f.Dropped != 0 || f.Cut != "" {
		t.Errorf("series %d, dropped %d, cut %q", f.Series, f.Dropped, f.Cut)
	}
	if want := (Totals{BrokersOnline: 3, BrokersLost: 1, Topics: 3, Partitions: 6, Groups: 2, Severe: 1, Warn: 2, Info: 1}); f.Totals != want {
		t.Errorf("totals: %+v, want %+v", f.Totals, want)
	}

	brokers := map[int32]Broker{}
	for _, b := range f.Brokers {
		brokers[b.ID] = b
	}
	want := map[int32]Broker{
		1: {ID: 1, Rack: "a", Host: "h1", Port: 9092, Online: true, DiskUsed: 600, DiskTotal: 1000, Partitions: 4, Leaders: 2},
		2: {ID: 2, Rack: "b", Host: "h2", Port: 9092, Online: true, DiskUsed: 400, DiskTotal: 2000, Partitions: 5, Leaders: 2},
		3: {ID: 3, Rack: "c", Host: "h3", Port: 9092, Online: true, DiskUsed: Unknown, DiskTotal: Unknown, Partitions: 4, Leaders: 1},
		4: {ID: 4, Rack: "d", Host: "h4", Port: 9093, DiskUsed: Unknown, DiskTotal: Unknown, Partitions: 1},
	}
	if len(brokers) != 4 {
		t.Fatalf("brokers: %+v", f.Brokers)
	}
	for id, w := range want {
		if brokers[id] != w {
			t.Errorf("broker %d: %+v, want %+v", id, brokers[id], w)
		}
	}

	topics := map[string]Topic{}
	for _, tp := range f.Topics {
		topics[tp.Name] = tp
	}
	wantTopics := map[string]Topic{
		// Its rate is that of its end offsets, no partition being rated.
		"dead":   {Name: "dead", Partitions: 1, Bytes: 5, Rate: 0.5},
		"events": {Name: "events", Partitions: 2, Bytes: 80, Rate: 1, UnderReplicated: 1},
		"orders": {Name: "orders", Partitions: 3, Bytes: 1050, Rate: 20},
	}
	for name, w := range wantTopics {
		if topics[name] != w {
			t.Errorf("topic %s: %+v, want %+v", name, topics[name], w)
		}
	}

	parts := map[string]Partition{}
	for _, p := range f.Partitions {
		parts[source.PartitionKey(p.Topic, p.ID)] = p
	}
	if len(parts) != 6 {
		t.Fatalf("partitions: %d", len(f.Partitions))
	}
	if p := parts["orders/1"]; p.Leader != 2 || !slices.Equal(p.Replicas, []int32{2, 3, 1}) || !slices.Equal(p.ISR, []int32{2, 3, 1}) || p.Bytes != 600 || p.Newest != 2000 || p.Oldest != 100 || p.Rate != 10 {
		t.Errorf("orders/1: %+v", p)
	}
	if p := parts["events/1"]; p.Bytes != 60 || p.Rate != 1 || !slices.Equal(p.ISR, []int32{2}) {
		t.Errorf("events/1: %+v", p)
	}
	if p := parts["dead/0"]; p.Leader != -1 || p.Bytes != 5 || p.Newest != 0 || p.Oldest != 0 || p.Rate != Unknown {
		t.Errorf("dead/0: %+v", p)
	}

	groups := map[string]Group{}
	for _, g := range f.Groups {
		groups[g.ID] = g
	}
	if g := groups["g1"]; g.State != "Stable" || g.Members != 2 || g.Lag != 300 || g.Read != 8 || g.Behind == nil || *g.Behind != (Behind{Lo: 1000, Hi: 2000}) {
		t.Errorf("g1: %+v", g)
	}
	// The commit on a topic that is not read does not count, a lag being from the end.
	if g := groups["g2"]; g.State != "Empty" || g.Members != 0 || g.Lag != 1500 || g.Read != 0 || g.Behind == nil || *g.Behind != (Behind{Lo: 5000, Hi: 6000, Open: true}) {
		t.Errorf("g2: %+v", g)
	}

	pairs := map[string]Pair{}
	for _, p := range f.Pairs {
		pairs[p.Group+"|"+p.Topic] = p
	}
	if p := pairs["g2|orders"]; p.Lag != 1500 || !p.Lost || p.Retention != 3600000 || p.Behind == nil || !p.Behind.Open {
		t.Errorf("g2|orders: %+v", p)
	}
	if p := pairs["g1|events"]; p.Lag != 0 || p.Behind != nil {
		t.Errorf("g1|events: %+v", p)
	}

	positions := map[string]Position{}
	for _, p := range f.Positions {
		positions[p.Group+"|"+source.PartitionKey(p.Topic, p.Partition)] = p
	}
	if len(positions) != 9 {
		t.Fatalf("positions: %d", len(f.Positions))
	}
	if p := positions["g2|orders/1"]; p.Committed != 1000 || p.Lag != 1000 {
		t.Errorf("g2 on orders/1: %+v", p)
	}
	// A commit past the end is no lag; one with no end is not known.
	if p := positions["g1|orders/2"]; p.Committed != 500 || p.Lag != 0 {
		t.Errorf("g1 on orders/2: %+v", p)
	}
	if p := positions["g2|ghost/0"]; p.Committed != 5 || p.Lag != Unknown {
		t.Errorf("g2 on ghost/0: %+v", p)
	}

	if len(f.Problems) != 4 || f.Problems[0].ID != "broker_lost:4" || !f.Problems[0].Since.Equal(at0.Add(-time.Minute)) || !f.Problems[1].Since.IsZero() {
		t.Errorf("problems: %+v", f.Problems)
	}
}

// Before the first reading of the offsets, what comes from the topology is
// there and what comes from the offsets is not known.
func TestBuildBeforeTheOffsets(t *testing.T) {
	in := fixture()
	in.Snapshot.Offsets, in.Snapshot.Previous, in.Lags, in.Rates = nil, nil, nil, nil
	f := Build(in, 1_000_000)
	if !f.At.Equal(at0.Add(-5 * time.Second)) {
		t.Errorf("the date is that of the topology: %v", f.At)
	}
	if len(f.Positions) != 0 || len(f.Pairs) != 0 {
		t.Errorf("positions %d, pairs %d", len(f.Positions), len(f.Pairs))
	}
	for _, g := range f.Groups {
		if g.Lag != Unknown || g.Behind != nil {
			t.Errorf("group %+v", g)
		}
	}
	for _, tp := range f.Topics {
		if tp.Rate != Unknown || tp.Bytes == 0 {
			t.Errorf("topic %+v", tp)
		}
	}
	for _, p := range f.Partitions {
		if p.Newest != Unknown || p.Oldest != Unknown || p.Rate != Unknown {
			t.Errorf("partition %+v", p)
		}
	}
}

// Each level counts its objects, the partitions their replicas, and the levels
// are taken from the cluster down: the first that does not fit keeps its most
// important objects, the next ones are dropped whole, and every series is
// counted either kept or dropped.
func TestTheCapTakesTheLevelsInOrder(t *testing.T) {
	type level struct {
		brokers, topics, groups, pairs, partitions, positions int
	}
	for _, tc := range []struct {
		max     int
		cut     Level
		series  int
		kept    level
		dropped int
	}{
		{fixtureSeries, "", fixtureSeries, level{4, 3, 2, 3, 6, 9}, 0},
		{1000, "", fixtureSeries, level{4, 3, 2, 3, 6, 9}, 0},
		// One position too many: the one with no end, the least important.
		{fixtureSeries - 1, LevelPosition, fixtureSeries - 1, level{4, 3, 2, 3, 6, 8}, 1},
		// The most behind come first.
		{fixtureSeries - 5, LevelPosition, fixtureSeries - 5, level{4, 3, 2, 3, 6, 4}, 5},
		// Everything above them fits to the series, they have no room at all.
		{fixtureSeries - 9, LevelPosition, fixtureSeries - 9, level{4, 3, 2, 3, 6, 0}, 9},
		// Room for 7 series of 14: the biggest partitions (orders/1, orders/0)
		// take 6, and the next one, of 3, does not fit: it ends the list.
		{13 + 7, LevelPartition, 13 + 6, level{4, 3, 2, 3, 2, 0}, 8 + 9},
		{12, LevelPair, 12, level{4, 3, 2, 2, 0, 0}, 1 + 14 + 9},
		{9, LevelGroup, 9, level{4, 3, 1, 0, 0, 0}, 1 + 3 + 14 + 9},
		{6, LevelTopic, 6, level{4, 1, 0, 0, 0, 0}, 2 + 2 + 3 + 14 + 9},
		// The online brokers come first.
		{3, LevelBroker, 3, level{2, 0, 0, 0, 0, 0}, 2 + 3 + 2 + 3 + 14 + 9},
		{1, LevelBroker, 1, level{0, 0, 0, 0, 0, 0}, 4 + 3 + 2 + 3 + 14 + 9},
	} {
		f := Build(fixture(), tc.max)
		got := level{len(f.Brokers), len(f.Topics), len(f.Groups), len(f.Pairs), len(f.Partitions), len(f.Positions)}
		if got != tc.kept || f.Cut != tc.cut || f.Series != tc.series || f.Dropped != tc.dropped {
			t.Errorf("max %d: kept %+v, cut %q, series %d, dropped %d; want %+v, %q, %d, %d", tc.max, got, f.Cut, f.Series, f.Dropped, tc.kept, tc.cut, tc.series, tc.dropped)
		}
		if f.Series+f.Dropped != fixtureSeries {
			t.Errorf("max %d: %d kept and %d dropped are not the %d series of the cluster", tc.max, f.Series, f.Dropped, fixtureSeries)
		}
		if f.Series > max(tc.max, 1) {
			t.Errorf("max %d: %d series", tc.max, f.Series)
		}
		// What the cap cuts, the totals still count; the problems are never cut.
		if f.Totals.Partitions != 6 || f.Totals.Topics != 3 || len(f.Problems) != 4 {
			t.Errorf("max %d: totals %+v, problems %d", tc.max, f.Totals, len(f.Problems))
		}
	}

	f := Build(fixture(), fixtureSeries-5)
	var lags []int64
	for _, p := range f.Positions {
		lags = append(lags, p.Lag)
	}
	slices.Sort(lags)
	if !slices.Equal(lags, []int64{100, 200, 500, 1000}) {
		t.Errorf("positions kept: %v", lags)
	}
	f = Build(fixture(), 13+7)
	got := map[string]bool{}
	for _, p := range f.Partitions {
		got[source.PartitionKey(p.Topic, p.ID)] = true
	}
	if !got["orders/0"] || !got["orders/1"] || len(got) != 2 {
		t.Errorf("partitions kept: %v", got)
	}
	f = Build(fixture(), 3)
	for _, b := range f.Brokers {
		if !b.Online {
			t.Errorf("a lost broker kept before the online ones: %+v", f.Brokers)
		}
	}
}

// What the cap keeps does not depend on the order in which the maps give it.
func TestTheCapKeepsTheSameThingsEachTime(t *testing.T) {
	in := fixture()
	// All the positions at the same lag, none: only the names tell them apart.
	o := in.Snapshot.Offsets
	for _, topics := range o.Commits {
		for topic, parts := range topics {
			for p := range parts {
				if end, ok := o.End[topic][p]; ok {
					parts[p] = end
				}
			}
		}
	}
	key := func(f Frame) []string {
		var out []string
		for _, p := range f.Positions {
			out = append(out, p.Group+"|"+source.PartitionKey(p.Topic, p.Partition))
		}
		slices.Sort(out)
		return out
	}
	first := key(Build(in, fixtureSeries-4))
	// The smaller names first: all the positions of g1.
	if want := []string{"g1|events/0", "g1|events/1", "g1|orders/0", "g1|orders/1", "g1|orders/2"}; !slices.Equal(first, want) {
		t.Fatalf("%v, want %v", first, want)
	}
	for range 20 {
		if got := key(Build(in, fixtureSeries-4)); !slices.Equal(got, first) {
			t.Fatalf("%v, then %v", first, got)
		}
	}
}

func TestTopK(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	less := func(a, b *int) bool { return *a < *b }
	for _, k := range []int{0, 1, 5, 100, 1000} {
		values := make([]int, 500)
		for i := range values {
			values[i] = rnd.Intn(300)
		}
		best := newTopK(k, less)
		for _, v := range values {
			best.push(v)
		}
		slices.SortFunc(values, func(a, b int) int { return b - a })
		want := values[:min(k, len(values))]
		got := slices.Clone(best.heap)
		slices.SortFunc(got, func(a, b int) int { return b - a })
		if !slices.Equal(got, want) {
			t.Errorf("k=%d: %v, want %v", k, got, want)
		}
	}
}

// A rate that could not be measured yet (a group seen once) is not a group that
// reads nothing: the pair has none, and so has a group none of whose topics has
// one. A group with a rate of 0 does read nothing, and a group with no pair has
// nothing to read.
func TestAnUnmeasuredReadRateIsUnknownNotZero(t *testing.T) {
	in := fixture()
	in.Snapshot.Topology.Groups = append(in.Snapshot.Topology.Groups, source.Group{Name: "g3", State: "Empty"}, source.Group{Name: "g4", State: "Stable"})
	in.Lags = []diag.GroupLag{
		{Group: "g1", Topic: "events", Lag: 0, RateUnknown: true},
		{Group: "g1", Topic: "orders", Lag: 300, Rate: 8},
		{Group: "g2", Topic: "orders", Lag: 1500, RateUnknown: true},
		{Group: "g2", Topic: "ghost", Lag: 5, RateUnknown: true},
		{Group: "g4", Topic: "orders", Lag: 10, Rate: 0},
	}
	f := Build(in, 1_000_000)
	read := map[[2]string]float64{}
	for _, p := range f.Pairs {
		read[[2]string{p.Group, p.Topic}] = p.Read
	}
	want := map[[2]string]float64{{"g1", "events"}: Unknown, {"g1", "orders"}: 8, {"g2", "orders"}: Unknown, {"g2", "ghost"}: Unknown, {"g4", "orders"}: 0}
	if !maps.Equal(read, want) {
		t.Errorf("pairs: %v, want %v", read, want)
	}
	groups := map[string]float64{}
	for _, g := range f.Groups {
		groups[g.ID] = g.Read
	}
	// g1: the unknown one adds nothing; g2: none known; g3: no pair; g4: a standstill.
	if wantGroups := map[string]float64{"g1": 8, "g2": Unknown, "g3": 0, "g4": 0}; !maps.Equal(groups, wantGroups) {
		t.Errorf("groups: %v, want %v", groups, wantGroups)
	}

	// The two outputs leave out what is Unknown, rate and delay, and keep the zero.
	docs := collectDocs(t, f)
	g2 := only(t, "g2", pick(byDataset(docs, "koncierge.group"), "koncierge.group", "kafka.consumergroup.id", "g2"))
	expect(t, "g2", g2, map[string]any{"kafka.consumergroup.consume_rate": nil})
	g4 := only(t, "g4", pick(byDataset(docs, "koncierge.group"), "koncierge.group", "kafka.consumergroup.id", "g4"))
	expect(t, "g4", g4, map[string]any{"kafka.consumergroup.consume_rate": 0})
	for _, l := range byDataset(docs, "koncierge.lag") {
		topic, _ := at(l.Doc, "kafka.topic.name")
		group, _ := at(l.Doc, "kafka.consumergroup.id")
		_, has := at(l.Doc, "kafka.lag.consume_rate")
		if wantRate := want[[2]string{group.(string), topic.(string)}] != Unknown; has != wantRate {
			t.Errorf("lag %v/%v: consume_rate present is %v, want %v", group, topic, has, wantRate)
		}
	}

	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	if err := s.SendMetrics(context.Background(), []Frame{f}); err != nil {
		t.Fatal(err)
	}
	v := rc.metricsOf("Production")
	for _, c := range []struct {
		name, key string
		present   bool
		value     float64
	}{
		{"kafka.consumer_group.read_rate", pk("group", "g1"), true, 8},
		{"kafka.consumer_group.read_rate", pk("group", "g2"), false, 0},
		{"kafka.consumer_group.read_rate", pk("group", "g4"), true, 0},
		{"kafka.consumer_group.topic.read_rate", pk("group", "g1", "topic", "events"), false, 0},
		{"kafka.consumer_group.topic.read_rate", pk("group", "g1", "topic", "orders"), true, 8},
		{"kafka.consumer_group.topic.read_rate", pk("group", "g2", "topic", "orders"), false, 0},
		{"kafka.consumer_group.topic.read_rate", pk("group", "g4", "topic", "orders"), true, 0},
	} {
		got, ok := v.value(c.name, c.key)
		if ok != c.present || (ok && got != c.value) {
			t.Errorf("%s{%s}: %v %v, want present %v at %v", c.name, c.key, got, ok, c.present, c.value)
		}
	}
}

// A cluster that was never read gives the frame of its problems alone.
func TestUnreadFrame(t *testing.T) {
	f := Unread("prod", "Production", []diag.Issue{
		{ID: diag.KindCollectionFailed, Kind: diag.KindCollectionFailed, Severity: diag.Severe, Subject: "deadline", Since: at0.UnixMilli()},
		{ID: "x", Kind: diag.KindStorageFailed, Severity: diag.Severe},
		{ID: "y", Kind: diag.KindCollectionPartial, Severity: diag.Info},
	})
	if f.Cluster != "prod" || f.Name != "Production" || !f.Light || !f.Failing || f.Series != 1 || !f.At.IsZero() {
		t.Errorf("frame: %+v", f)
	}
	if f.Totals != (Totals{BrokersOnline: Unknown, BrokersLost: Unknown, Topics: Unknown, Partitions: Unknown, Groups: Unknown, Severe: 2, Info: 1}) {
		t.Errorf("totals: %+v", f.Totals)
	}
	if len(f.Problems) != 3 || len(f.Brokers) != 0 || len(f.Topics) != 0 || len(f.Positions) != 0 {
		t.Errorf("levels: %+v", f)
	}
	// Without the failure of the collection, it does not say that it fails.
	if g := Unread("prod", "", []diag.Issue{{ID: "y", Kind: diag.KindCollectionPartial, Severity: diag.Info}}); g.Failing {
		t.Errorf("failing without a failure: %+v", g)
	}

	// A frame that was read says that the collection fails when a problem says so.
	in := fixture()
	if Build(in, 1_000_000).Failing {
		t.Error("the fixture does not fail")
	}
	in.Issues = append(in.Issues, diag.Issue{ID: diag.KindCollectionFailed + ":offsets", Kind: diag.KindCollectionFailed, Severity: diag.Severe})
	if !Build(in, 1_000_000).Failing {
		t.Error("a collection that fails is not told")
	}
}

// A voter that the history never saw as a broker is a dedicated controller: no broker of the
// frame, lost or not. One it saw, absent from the listing, is lost.
func TestADedicatedControllerIsNoBrokerOfTheFrame(t *testing.T) {
	in := fixture()
	in.Snapshot.Topology.Quorum = &source.Quorum{LeaderID: 3000, Voters: []int32{3000, 4}}
	f := Build(in, 1_000_000)
	var ids []int32
	for _, b := range f.Brokers {
		ids = append(ids, b.ID)
	}
	if !slices.Equal(ids, []int32{1, 2, 3, 4}) {
		t.Errorf("brokers of the frame: %v", ids)
	}
	if b := f.Brokers[3]; b.Online || b.Host != "h4" {
		t.Errorf("broker 4 is lost and known: %+v", b)
	}
}

// A dedicated controller whose last fetch is old is no broker of the frame, lost or not: it is the
// problem controller_lost, which the frame carries with the others. One that fetches is none either.
func TestAMuteControllerIsAProblemOfTheFrameNotALostBroker(t *testing.T) {
	in := fixture()
	at := in.Snapshot.Topology.At
	in.Snapshot.Topology.Quorum = &source.Quorum{LeaderID: 3000, Voters: []int32{3000, 3001, 3002},
		LastFetch: map[int32]int64{3001: at - 1000, 3002: at - 60_000}}
	before := Build(in, 1_000_000).Totals.BrokersLost
	issues := diag.Issues(diag.Input{Topology: in.Snapshot.Topology, Known: in.Known})
	var lost *diag.Issue
	for i := range issues {
		if issues[i].Kind == diag.KindControllerLost {
			lost = &issues[i]
		}
	}
	if lost == nil {
		t.Fatalf("no controller_lost: %+v", issues)
	}
	in.Issues = append(in.Issues, *lost)
	f := Build(in, 1_000_000)
	var ids []int32
	for _, b := range f.Brokers {
		ids = append(ids, b.ID)
	}
	if !slices.Equal(ids, []int32{1, 2, 3, 4}) || f.Totals.BrokersLost != before {
		t.Errorf("brokers of the frame: %v, %d lost (was %d)", ids, f.Totals.BrokersLost, before)
	}
	if !slices.ContainsFunc(f.Problems, func(p Problem) bool { return p.Kind == diag.KindControllerLost && p.Severity == diag.Warn }) {
		t.Errorf("problems of the frame: %+v", f.Problems)
	}
}

// A voter of a combined quorum (some voters are listed brokers) that does not fetch stays a lost
// broker of the frame, as before.
func TestAMuteCombinedVoterIsStillALostBrokerOfTheFrame(t *testing.T) {
	in := fixture()
	at := in.Snapshot.Topology.At
	in.Snapshot.Topology.Quorum = &source.Quorum{LeaderID: 1, Voters: []int32{1, 2, 5},
		LastFetch: map[int32]int64{2: at - 1000}}
	f := Build(in, 1_000_000)
	var ids []int32
	for _, b := range f.Brokers {
		ids = append(ids, b.ID)
	}
	if !slices.Equal(ids, []int32{1, 2, 3, 4, 5}) {
		t.Errorf("brokers of the frame: %v", ids)
	}
}

// An isolated broker (the listing leaves it out, it answers) is no lost broker of the frame: the
// totals do not count it lost, it stays in the list of brokers, not online, and it is told by its
// problem broker_fenced, which goes through the generic list of problems.
func TestAFencedBrokerIsNotCountedLostAndIsAProblemOfTheFrame(t *testing.T) {
	in := fixture()
	lost := Build(in, 1_000_000).Totals.BrokersLost // broker 4
	if lost != 1 {
		t.Fatalf("lost before: %d", lost)
	}
	in.Snapshot.Topology.Fenced = []source.Fenced{{ID: 4, Host: "h4", Port: 9092, Since: at0.UnixMilli() - 9000}}
	issues := diag.Issues(diag.Input{Topology: in.Snapshot.Topology, Known: in.Known})
	var fenced *diag.Issue
	for i := range issues {
		if issues[i].Kind == diag.KindBrokerLost {
			t.Errorf("broker_lost for a fenced broker: %+v", issues[i])
		}
		if issues[i].Kind == diag.KindBrokerFenced {
			fenced = &issues[i]
		}
	}
	if fenced == nil {
		t.Fatalf("no broker_fenced: %+v", issues)
	}
	in.Issues = append(in.Issues, *fenced)
	f := Build(in, 1_000_000)
	if f.Totals.BrokersLost != 0 || f.Totals.BrokersOnline != 3 {
		t.Errorf("totals: %d online, %d lost", f.Totals.BrokersOnline, f.Totals.BrokersLost)
	}
	if b := f.Brokers[3]; b.ID != 4 || b.Online {
		t.Errorf("broker 4 is listed, not online: %+v", f.Brokers)
	}
	if !slices.ContainsFunc(f.Problems, func(p Problem) bool {
		return p.Kind == diag.KindBrokerFenced && p.Severity == diag.Warn && p.ID == "broker_fenced:4" && !p.Since.IsZero()
	}) {
		t.Errorf("problems of the frame: %+v", f.Problems)
	}
}

// A cluster whose address answers for another cluster than the one the history keeps is told failing as well: the
// figures are those of the last reading of the first cluster, and only its problems are current.
func TestClusterChangedIsFailing(t *testing.T) {
	f := Unread("prod", "Production", []diag.Issue{diag.ClusterChangedIssue("first", "second", at0.UnixMilli())})
	if !f.Failing || f.Totals.Severe != 1 || f.Totals.Topics != Unknown {
		t.Errorf("unread: %+v", f)
	}
	in := fixture()
	in.Issues = append(in.Issues, diag.ClusterChangedIssue("first", "second", at0.UnixMilli()))
	if !Build(in, 1_000_000).Failing {
		t.Error("a cluster changed is not told failing")
	}
}
