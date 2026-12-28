package sim

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

var t0 = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

func preset(t *testing.T, name string) (*Cluster, *clock.Manual) {
	t.Helper()
	clk := clock.NewManual(t0)
	c, err := New(name, clk)
	if err != nil {
		t.Fatal(err)
	}
	return c, clk
}

func read(t *testing.T, c *Cluster) *source.Topology {
	t.Helper()
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return topo
}

func sample(t *testing.T, c *Cluster) *source.OffsetsSample {
	t.Helper()
	s, err := c.Offsets(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func mustFail(t *testing.T, err error, what string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error", what)
	}
}

// sumEnd adds the end offsets of a topic.
func sumEnd(s *source.OffsetsSample, topic string) int64 {
	var sum int64
	for _, v := range s.End[topic] {
		sum += v
	}
	return sum
}

// lag adds the lag of a group on a topic.
func lag(s *source.OffsetsSample, group, topic string) int64 {
	var sum int64
	for p, v := range s.Commits[group][topic] {
		sum += s.End[topic][p] - v
	}
	return sum
}

// checkISRInvariants checks what holds in any state of a topology.
func checkISRInvariants(t *testing.T, topo *source.Topology) {
	t.Helper()
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			last := -1
			for _, b := range p.ISR {
				i := slices.Index(p.Replicas, b)
				if i <= last {
					t.Errorf("%s/%d: ISR %v not in the order of the replicas %v", tp.Name, p.ID, p.ISR, p.Replicas)
				}
				last = i
				if topo.Broker(b) == nil {
					t.Errorf("%s/%d: broker %d is down but in the ISR", tp.Name, p.ID, b)
				}
			}
			if p.Leader >= 0 && !slices.Contains(p.ISR, p.Leader) {
				t.Errorf("%s/%d: leader %d out of the ISR %v", tp.Name, p.ID, p.Leader, p.ISR)
			}
		}
	}
}

func TestSmallPresetIsTheBench(t *testing.T) {
	c, clk := preset(t, "small")
	topo := read(t, c)
	if topo.At != clk.Now().UnixMilli() || topo.ClusterID != c.id || len(topo.ClusterID) != 22 {
		t.Errorf("header: at %d, id %q", topo.At, topo.ClusterID)
	}
	if len(topo.Brokers) != 12 {
		t.Fatalf("brokers: %d", len(topo.Brokers))
	}
	for i, b := range topo.Brokers {
		letter := string(rune('a' + i/4))
		if b.ID != int32(i+1) || b.Host != "kafka-"+letter || b.Port != int32(9092+i%4) || b.Rack != "dc-"+letter {
			t.Errorf("broker %d: %+v", i, b)
		}
		if b.Config["min.insync.replicas"] != "2" || b.Config["default.replication.factor"] != "3" {
			t.Errorf("broker %d config: %v", b.ID, b.Config)
		}
	}
	if q := topo.Quorum; q == nil || !slices.Equal(q.Voters, []int32{1, 5, 9}) || q.LeaderID != 1 || q.LeaderEpoch != 1 || len(q.Observers) != 9 {
		t.Errorf("quorum: %+v", topo.Quorum)
	}
	if got, want := topo.Counts(), (source.Counts{Brokers: 12, Topics: 8, Partitions: 130, Replicas: 386, Groups: 4}); got != want {
		t.Errorf("counts: %+v, want %+v", got, want)
	}
	if !slices.IsSorted(topo.TopicNames()) || !slices.IsSorted(topo.GroupNames()) {
		t.Error("topics or groups are not sorted")
	}
	if len(topo.Errors) != 0 || topo.GroupsIncomplete {
		t.Errorf("errors: %v, incomplete %v", topo.Errors, topo.GroupsIncomplete)
	}
	for _, tp := range []struct {
		name       string
		partitions int
		rf         int
		minISR     int32
		config     string
		internal   bool
	}{
		{"orders", 6, 3, 2, "", false},
		{"clickstream", 12, 3, 2, "", false},
		{"payments", 3, 3, 2, "", false},
		{"audit-log", 4, 3, 2, "cleanup.policy", false},
		{"legacy-events", 2, 1, 1, "min.insync.replicas", false},
		{"hot-events", 3, 3, 2, "", false},
		{"__consumer_offsets", 50, 3, 2, "cleanup.policy", true},
	} {
		got := topo.Topic(tp.name)
		if got == nil {
			t.Errorf("no topic %s", tp.name)
			continue
		}
		if len(got.Partitions) != tp.partitions || len(got.Partitions[0].Replicas) != tp.rf || got.MinISR != tp.minISR || got.Internal != tp.internal {
			t.Errorf("%s: %d partitions, %d replicas, min ISR %d, internal %v", tp.name, len(got.Partitions), len(got.Partitions[0].Replicas), got.MinISR, got.Internal)
		}
		if _, ok := got.Config[tp.config]; (tp.config != "") != ok || (tp.config == "" && got.Config != nil) {
			t.Errorf("%s config: %v", tp.name, got.Config)
		}
	}
	if len(topo.LogDirs) != 12 || len(topo.ReplicaSizes) != 386 {
		t.Errorf("%d log dirs, %d replica sizes", len(topo.LogDirs), len(topo.ReplicaSizes))
	}
	checkISRInvariants(t, topo)
}

func TestSmallPresetGroups(t *testing.T) {
	c, _ := preset(t, "small")
	topo := read(t, c)
	billing := topo.Group("billing")
	if billing == nil || billing.State != "Stable" || len(billing.Members) != 2 || billing.ProtocolType != "consumer" || billing.Coordinator < 1 {
		t.Fatalf("billing: %+v", billing)
	}
	var seen []int32
	for _, m := range billing.Members {
		if len(m.Assigned["orders"]) != 3 || m.ID == "" || m.ClientID == "" || m.ClientHost == "" {
			t.Errorf("billing member: %+v", m)
		}
		seen = append(seen, m.Assigned["orders"]...)
	}
	slices.Sort(seen)
	if !slices.Equal(seen, []int32{0, 1, 2, 3, 4, 5}) {
		t.Errorf("billing assignments: %v", seen)
	}
	if !slices.Equal(billing.Members[0].Assigned["orders"], []int32{0, 2, 4}) {
		t.Errorf("not round-robin: %v", billing.Members[0].Assigned)
	}
	analytics := topo.Group("analytics")
	if analytics == nil || analytics.State != "Empty" || len(analytics.Members) != 0 {
		t.Errorf("analytics: %+v", analytics)
	}
	for _, name := range []string{"clickstream-agg", "payments-svc"} {
		if g := topo.Group(name); g == nil || g.State != "Stable" || len(g.Members) != 1 {
			t.Errorf("%s: %+v", name, g)
		}
	}
	for _, g := range topo.Groups {
		for _, m := range g.Members {
			if _, ok := m.Assigned["audit-log"]; ok {
				t.Errorf("%s reads audit-log", g.Name)
			}
		}
	}
	s := sample(t, c)
	if l := lag(s, "analytics", "orders"); l != 1998 {
		t.Errorf("analytics lag: %d", l)
	}
	if l := lag(s, "billing", "orders"); l != 0 {
		t.Errorf("billing lag: %d", l)
	}
	if l := lag(s, "clickstream-agg", "clickstream"); l != 6000 {
		t.Errorf("clickstream-agg starting lag: %d", l)
	}
	if _, ok := s.Commits["audit-log"]; ok || len(s.Commits) != 4 {
		t.Errorf("commits of %d groups", len(s.Commits))
	}
	if got := sumEnd(s, "orders"); got != 3000 {
		t.Errorf("orders end: %d", got)
	}
	if got := sumEnd(s, "payments"); got != 600 {
		t.Errorf("payments end: %d", got)
	}
}

func TestPresets(t *testing.T) {
	if _, err := New("nope", nil); err == nil {
		t.Error("unknown preset accepted")
	}
	c, _ := preset(t, "demo")
	if len(c.script) != 4 {
		t.Errorf("demo script: %d steps", len(c.script))
	}
	s, _ := preset(t, "small")
	if len(s.script) != 0 {
		t.Errorf("small script: %d steps", len(s.script))
	}
	if a, b := read(t, c).Counts(), read(t, s).Counts(); a != b {
		t.Errorf("demo differs from small: %+v, %+v", a, b)
	}
}

// The preset cleanup is the demo plus four topics and a group that no longer serve, and one more step of the script.
func TestCleanupPreset(t *testing.T) {
	c, _ := preset(t, "cleanup")
	d, _ := preset(t, "demo")
	if len(c.script) != len(d.script)+1 {
		t.Errorf("cleanup script: %d steps, demo %d", len(c.script), len(d.script))
	}
	if a, b := read(t, c).Counts(), read(t, d).Counts(); a.Topics != b.Topics+4 || a.Groups != b.Groups+1 || a.Brokers != b.Brokers {
		t.Errorf("cleanup: %+v, demo: %+v", a, b)
	}
}

// The preset checks is small with a family of six topics (one keeps a day instead of a week) and a broker that keeps its
// logs 3 days; the retention of every topic is read.
func TestPresetChecks(t *testing.T) {
	c, _ := preset(t, "checks")
	topo := read(t, c)
	if n := len(topo.Topics); n != 14 {
		t.Errorf("%d topics", n)
	}
	if tp := topo.Topic("metrics.eu.f"); !tp.RetentionRead || tp.RetentionMs != 24*3600*1000 {
		t.Errorf("metrics.eu.f: %+v", tp.RetentionMs)
	}
	if tp := topo.Topic("metrics.eu.a"); !tp.RetentionRead || tp.RetentionMs != 7*24*3600*1000 {
		t.Errorf("metrics.eu.a: %+v", tp.RetentionMs)
	}
	for _, b := range topo.Brokers {
		want := "168"
		if b.ID == 7 {
			want = "72"
		}
		if got := b.Config["log.retention.hours"]; got != want {
			t.Errorf("broker %d: log.retention.hours=%q, want %s", b.ID, got, want)
		}
	}
}

// The preset wide: a group that reads 2,000 topics, with members, and two
// others beside it.
func TestWidePreset(t *testing.T) {
	c, _ := preset(t, "wide")
	topo := read(t, c)
	if n := len(topo.TopicNames()); n != WideTopics {
		t.Fatalf("%d topics", n)
	}
	ingest := topo.Group("ingest")
	if ingest == nil || ingest.State != "Stable" || len(ingest.Members) != 3 {
		t.Fatalf("ingest: %+v", ingest)
	}
	if g := topo.Group("archive"); g == nil || len(g.Members) != 0 {
		t.Errorf("archive: %+v", g)
	}
	s := sample(t, c)
	for name, want := range map[string]int{"ingest": WideTopics, "archive": WideTopics, "audit": WideTopics / 2} {
		if got := len(s.Commits[name]); got != want {
			t.Errorf("%s reads %d topics, want %d", name, got, want)
		}
	}
	if l := lag(s, "archive", "ingest.orders.0000"); l <= 0 {
		t.Errorf("archive is not behind: %d", l)
	}
}

func TestInvalidSpecs(t *testing.T) {
	for name, spec := range map[string]Spec{
		"racks":          {Racks: []string{"a", "a"}},
		"machines":       {MachinesPerRack: -1},
		"topic":          {Topics: []TopicSpec{{Name: "t"}}},
		"name":           {Topics: []TopicSpec{{Partitions: 1}}},
		"duplicate":      {Topics: []TopicSpec{{Name: "t", Partitions: 1}, {Name: "t", Partitions: 1}}},
		"rf":             {Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 13}}},
		"assignment":     {Topics: []TopicSpec{{Name: "t", Assignment: [][]int32{{99}}}}},
		"group topic":    {Groups: []GroupSpec{{Name: "g", Topics: []string{"nope"}}}},
		"behaviour":      {Groups: []GroupSpec{{Name: "g", Behaviour: "nope"}}},
		"script":         {Script: Script{{After: time.Second}}},
		"generator":      {Generate: &Generator{TopicCount: -1}},
		"swing":          {Swing: 1},
		"topic rate":     {Topics: []TopicSpec{{Name: "t", Partitions: 1, RateMsgsPerSec: -1}}},
		"messages":       {Topics: []TopicSpec{{Name: "t", Partitions: 1, Messages: -1}}},
		"generator rate": {Generate: &Generator{RateMsgsPerSec: -1}},
		"partition rate": {Generate: &Generator{MinPartitionRate: -1}},
	} {
		if _, err := build(spec, clock.NewManual(t0)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("NewSpec did not panic")
		}
	}()
	NewSpec(Spec{MachinesPerRack: -1}, nil)
}

func TestPlacementIsRackAware(t *testing.T) {
	c, _ := preset(t, "small")
	topo := read(t, c)
	load := map[int32]int{}
	for _, tp := range topo.Topics {
		if tp.Name == "legacy-events" || tp.Name == "hot-events" {
			continue
		}
		for _, p := range tp.Partitions {
			racks := map[string]bool{}
			for _, r := range p.Replicas {
				racks[topo.Broker(r).Rack] = true
				load[r]++
			}
			if len(racks) != 3 || p.Leader != p.Replicas[0] {
				t.Errorf("%s/%d: replicas %v, leader %d", tp.Name, p.ID, p.Replicas, p.Leader)
			}
		}
	}
	lo, hi := math.MaxInt, 0
	for _, n := range load {
		lo, hi = min(lo, n), max(hi, n)
	}
	if len(load) != 12 || hi > 2*lo {
		t.Errorf("replicas per broker: %v", load)
	}
	leaders := map[int32]bool{}
	for _, p := range topo.Topic("clickstream").Partitions {
		leaders[p.Leader] = true
	}
	if len(leaders) != 12 {
		t.Errorf("clickstream leaders: %v", leaders)
	}
}

func TestHotAndLegacyPlacement(t *testing.T) {
	c, _ := preset(t, "small")
	topo := read(t, c)
	for i, p := range topo.Topic("hot-events").Partitions {
		if p.Leader != int32(i+1) || len(p.Replicas) != 3 {
			t.Errorf("hot-events/%d: %+v", i, p)
		}
		for _, r := range p.Replicas {
			if topo.Broker(r).Host != "kafka-a" {
				t.Errorf("hot-events/%d on broker %d", i, r)
			}
		}
	}
	for i, p := range topo.Topic("legacy-events").Partitions {
		if p.Leader != 1 || !slices.Equal(p.Replicas, []int32{1}) {
			t.Errorf("legacy-events/%d: %+v", i, p)
		}
	}
}

func TestBrokerDown(t *testing.T) {
	c, _ := preset(t, "small")
	before := read(t, c)
	must(t, c.BrokerDown(6))
	must(t, c.BrokerDown(6)) // twice is nothing
	mustFail(t, c.BrokerDown(99), "unknown broker")
	topo := read(t, c)
	if len(topo.Brokers) != 11 || topo.Broker(6) != nil {
		t.Fatalf("brokers: %d", len(topo.Brokers))
	}
	if len(topo.Errors) != 1 {
		t.Errorf("errors: %v", topo.Errors)
	}
	if len(topo.LogDirs) != 12 {
		t.Fatalf("log dirs: %d", len(topo.LogDirs))
	}
	for _, d := range topo.LogDirs {
		if (d.Broker == 6) != (d.Err != "") || (d.Broker == 6 && d.Total != -1) {
			t.Errorf("log dir: %+v", d)
		}
	}
	for _, r := range topo.ReplicaSizes {
		if r.Broker == 6 {
			t.Errorf("replica size on the broker that is down: %+v", r)
		}
	}
	moved := 0
	for _, tp := range before.Topics {
		for _, was := range tp.Partitions {
			now := topo.Topic(tp.Name).Partitions[was.ID]
			if !slices.Contains(was.Replicas, 6) {
				if !reflect.DeepEqual(was, now) {
					t.Errorf("%s/%d changed: %+v, %+v", tp.Name, was.ID, was, now)
				}
				continue
			}
			if !slices.Equal(now.Offline, []int32{6}) || !slices.Equal(now.Replicas, was.Replicas) || len(now.ISR) != len(was.ISR)-1 {
				t.Errorf("%s/%d: %+v", tp.Name, was.ID, now)
			}
			switch {
			case was.Leader != 6 && (now.Leader != was.Leader || now.LeaderEpoch != was.LeaderEpoch):
				t.Errorf("%s/%d: leader moved: %+v", tp.Name, was.ID, now)
			case was.Leader == 6 && (now.Leader != now.ISR[0] || now.LeaderEpoch != was.LeaderEpoch+1):
				t.Errorf("%s/%d: no election: %+v", tp.Name, was.ID, now)
			case was.Leader == 6:
				moved++
			}
		}
	}
	if moved == 0 {
		t.Error("broker 6 led nothing")
	}
	checkISRInvariants(t, topo)
}

func TestMachineDown(t *testing.T) {
	c, _ := preset(t, "small")
	must(t, c.MachineDown("kafka-b"))
	mustFail(t, c.MachineDown("kafka-z"), "unknown machine")
	topo := read(t, c)
	counts := topo.Counts()
	if counts.Brokers != 8 || len(topo.Errors) != 4 {
		t.Errorf("%+v, errors %v", counts, topo.Errors)
	}
	if counts.Offline != 0 || counts.UnderReplicated != 125 || counts.UnderMinISR != 0 {
		t.Errorf("counts: %+v", counts)
	}
	if topo.Quorum.LeaderID != 1 || topo.Quorum.LeaderEpoch != 1 || len(topo.Quorum.Observers) != 6 {
		t.Errorf("quorum: %+v", topo.Quorum)
	}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if p.Leader >= 5 && p.Leader <= 8 {
				t.Errorf("%s/%d led by %d", tp.Name, p.ID, p.Leader)
			}
		}
	}
	checkISRInvariants(t, topo)
}

func TestRackDownMovesTheQuorumAndTakesPartitionsOffline(t *testing.T) {
	c, _ := preset(t, "small")
	must(t, c.RackDown("dc-a"))
	mustFail(t, c.RackDown("dc-z"), "unknown rack")
	topo := read(t, c)
	counts := topo.Counts()
	if counts.Brokers != 8 || counts.Offline != 5 {
		t.Errorf("counts: %+v", counts)
	}
	if topo.Quorum.LeaderID != 5 || topo.Quorum.LeaderEpoch != 2 {
		t.Errorf("quorum: %+v", topo.Quorum)
	}
	hot := topo.Topic("hot-events").Partitions[0]
	if hot.Leader != -1 || len(hot.ISR) != 0 || !slices.Equal(hot.Offline, hot.Replicas) {
		t.Errorf("hot-events/0: %+v", hot)
	}
	must(t, c.RackUp("dc-a"))
	topo = read(t, c)
	if topo.Quorum.LeaderID != 1 || topo.Quorum.LeaderEpoch != 3 || len(topo.Brokers) != 12 {
		t.Errorf("after the return: %+v, %d brokers", topo.Quorum, len(topo.Brokers))
	}
}

func TestOfflinePartitionHasNoOffsets(t *testing.T) {
	c, _ := preset(t, "small")
	before := sample(t, c)
	if len(before.Errors) != 0 {
		t.Errorf("errors: %v", before.Errors)
	}
	must(t, c.BrokerDown(1))
	topo := read(t, c)
	if counts := topo.Counts(); counts.Offline != 2 {
		t.Errorf("counts: %+v", counts)
	}
	for _, p := range topo.Topic("legacy-events").Partitions {
		if p.Leader != -1 || len(p.ISR) != 0 || !slices.Equal(p.Offline, []int32{1}) {
			t.Errorf("legacy-events/%d: %+v", p.ID, p)
		}
	}
	s := sample(t, c)
	if len(s.End["legacy-events"]) != 0 || len(s.Start["legacy-events"]) != 0 {
		t.Errorf("offsets of an offline partition: %v %v", s.End["legacy-events"], s.Start["legacy-events"])
	}
	if len(s.Errors) != 1 {
		t.Errorf("errors: %v", s.Errors)
	}
	if len(s.End["orders"]) != 6 {
		t.Errorf("orders: %v", s.End["orders"])
	}
}

func TestReturnRejoinsTheISRAfterADelay(t *testing.T) {
	c, clk := preset(t, "small")
	before := read(t, c)
	must(t, c.MachineDown("kafka-b"))
	clk.Advance(5 * time.Minute)
	down := read(t, c)
	must(t, c.MachineUp("kafka-b"))
	clk.Advance(defaultMinRejoin - time.Second)
	topo := read(t, c)
	if len(topo.Brokers) != 12 || len(topo.Errors) != 0 {
		t.Errorf("%d brokers, errors %v", len(topo.Brokers), topo.Errors)
	}
	if c := topo.Counts(); c.UnderReplicated != 125 {
		t.Errorf("rejoined too early: %+v", c)
	}
	for _, p := range topo.Topic("orders").Partitions {
		if len(p.Offline) != 0 {
			t.Errorf("orders/%d still offline: %+v", p.ID, p)
		}
	}
	clk.Advance(time.Second)
	topo = read(t, c)
	if c := topo.Counts(); c.UnderReplicated != 0 || c.Offline != 0 {
		t.Errorf("not rejoined: %+v", c)
	}
	checkISRInvariants(t, topo)
	for _, tp := range before.Topics {
		for _, was := range tp.Partitions {
			now := topo.Topic(tp.Name).Partitions[was.ID]
			if !slices.Equal(now.ISR, was.Replicas) {
				t.Errorf("%s/%d: ISR %v", tp.Name, was.ID, now.ISR)
			}
			// No automatic election: the leader stays where the loss put it.
			if lost := down.Topic(tp.Name).Partitions[was.ID]; now.Leader != lost.Leader || now.LeaderEpoch != lost.LeaderEpoch {
				t.Errorf("%s/%d: leader moved on the return: %+v, %+v", tp.Name, was.ID, lost, now)
			}
		}
	}
}

func TestOfflinePartitionComesBackWithItsFirstReplica(t *testing.T) {
	c, clk := preset(t, "small")
	before := read(t, c).Topic("hot-events").Partitions[0]
	must(t, c.MachineDown("kafka-a"))
	clk.Advance(time.Minute)
	must(t, c.MachineUp("kafka-a"))
	topo := read(t, c)
	if counts := topo.Counts(); counts.Offline != 0 {
		t.Errorf("counts: %+v", counts)
	}
	p := topo.Topic("hot-events").Partitions[0]
	if p.Leader != 1 || !slices.Equal(p.ISR, []int32{1}) || p.LeaderEpoch != before.LeaderEpoch+2 {
		t.Errorf("hot-events/0: %+v", p)
	}
	clk.Advance(defaultMinRejoin)
	p = read(t, c).Topic("hot-events").Partitions[0]
	if !slices.Equal(p.ISR, []int32{1, 2, 3}) {
		t.Errorf("hot-events/0: %+v", p)
	}
}

func TestReassign(t *testing.T) {
	c, clk := preset(t, "small")
	before := read(t, c).Topic("orders").Partitions[0]
	var target []int32
	for _, b := range []int32{1, 2, 3, 4} { // one more on dc-a, then back to the others
		if !slices.Contains(before.Replicas, b) {
			target = append(target, b)
			break
		}
	}
	target = append(target, before.Replicas[1], before.Replicas[2])
	must(t, c.Reassign("orders", 0, target))
	p := read(t, c).Topic("orders").Partitions[0]
	if !slices.Equal(p.Replicas, []int32{target[0], target[1], target[2], before.Replicas[0]}) {
		t.Errorf("during the move: replicas %v", p.Replicas)
	}
	if !slices.Equal(p.ISR, []int32{target[1], target[2], before.Replicas[0]}) || p.Leader != before.Replicas[0] {
		t.Errorf("during the move: %+v", p)
	}
	// The replica being added is out of the ISR but not a missing copy: the old ones are all there.
	if c := read(t, c).Counts(); c.UnderReplicated != 0 || c.Replicas != 387 {
		t.Errorf("counts: %+v", c)
	}
	mustFail(t, c.Reassign("orders", 0, []int32{1, 5, 9}), "second move of a partition")

	clk.Advance(defaultMinRejoin / 2)
	topo := read(t, c)
	var full, arriving int64
	for _, r := range topo.ReplicaSizes {
		if r.Topic == "orders" && r.Partition == 0 {
			if r.Broker == target[0] {
				arriving = r.Size
			} else {
				full = r.Size
			}
		}
	}
	if full == 0 || arriving != full/2 {
		t.Errorf("new replica half-way: %d of %d", arriving, full)
	}

	clk.Advance(defaultMinRejoin / 2)
	p = read(t, c).Topic("orders").Partitions[0]
	if !slices.Equal(p.Replicas, target) || !slices.Equal(p.ISR, target) {
		t.Errorf("after the move: %+v", p)
	}
	if p.Leader != target[0] || p.LeaderEpoch <= before.LeaderEpoch {
		t.Errorf("after the move: leader %d epoch %d", p.Leader, p.LeaderEpoch)
	}
}

func TestReassignRejects(t *testing.T) {
	c, _ := preset(t, "small")
	must(t, c.BrokerDown(12))
	mustFail(t, c.Reassign("nope", 0, []int32{1}), "unknown topic")
	mustFail(t, c.Reassign("orders", 9, []int32{1}), "unknown partition")
	mustFail(t, c.Reassign("orders", 0, nil), "no replicas")
	mustFail(t, c.Reassign("orders", 0, []int32{99}), "unknown broker")
	mustFail(t, c.Reassign("orders", 0, []int32{12}), "broker down")
	mustFail(t, c.Reassign("orders", 0, []int32{1, 1}), "broker given twice")
}

func TestReassignReorderOrShrinkEndsAtOnce(t *testing.T) {
	c, _ := preset(t, "small")
	p := read(t, c).Topic("hot-events").Partitions[0]
	must(t, c.Reassign("hot-events", 0, []int32{3, 1}))
	got := read(t, c).Topic("hot-events").Partitions[0]
	if !slices.Equal(got.Replicas, []int32{3, 1}) || !slices.Equal(got.ISR, []int32{3, 1}) || got.Leader != p.Leader {
		t.Errorf("after the move: %+v", got)
	}
}

func TestReassignWaitsForATargetBrokerThatGoesDown(t *testing.T) {
	c, clk := preset(t, "small")
	must(t, c.Reassign("legacy-events", 0, []int32{5, 9}))
	must(t, c.BrokerDown(9))
	clk.Advance(10 * time.Minute)
	p := read(t, c).Topic("legacy-events").Partitions[0]
	if !slices.Equal(p.Replicas, []int32{5, 9, 1}) || !slices.Equal(p.ISR, []int32{5, 1}) || !slices.Equal(p.Offline, []int32{9}) {
		t.Errorf("held move: %+v", p)
	}
	must(t, c.BrokerUp(9))
	clk.Advance(defaultMinRejoin)
	p = read(t, c).Topic("legacy-events").Partitions[0]
	if !slices.Equal(p.Replicas, []int32{5, 9}) || !slices.Equal(p.ISR, []int32{5, 9}) || p.Leader != 5 {
		t.Errorf("finished move: %+v", p)
	}
}

func TestOffsetsAdvanceAtTheRate(t *testing.T) {
	c, clk := preset(t, "small")
	first := sample(t, c)
	prev := first
	for i := 0; i < 40; i++ {
		clk.Advance(15 * time.Second)
		s := sample(t, c)
		for topic, parts := range s.End {
			for p, end := range parts {
				if end < prev.End[topic][p] {
					t.Fatalf("%s/%d: end went back: %d to %d", topic, p, prev.End[topic][p], end)
				}
				if st := s.Start[topic][p]; st < prev.Start[topic][p] || st > end {
					t.Fatalf("%s/%d: start %d, end %d", topic, p, st, end)
				}
			}
		}
		for g, topics := range s.Commits {
			for topic, parts := range topics {
				for p, commit := range parts {
					if commit < prev.Commits[g][topic][p] || commit > s.End[topic][p] {
						t.Fatalf("%s %s/%d: commit %d after %d, end %d", g, topic, p, commit, prev.Commits[g][topic][p], s.End[topic][p])
					}
				}
			}
		}
		rate := float64(sumEnd(s, "clickstream")-sumEnd(prev, "clickstream")) / 15
		if rate < 54 || rate > 66 {
			t.Errorf("clickstream at %.1f msg/s", rate)
		}
		prev = s
	}
	if rate := float64(sumEnd(prev, "clickstream")-sumEnd(first, "clickstream")) / 600; math.Abs(rate-60) > 1 {
		t.Errorf("clickstream over 10 minutes: %.2f msg/s", rate)
	}
}

func TestRetentionAndSizes(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{Seed: 3, Topics: []TopicSpec{
		{Name: "kept", Partitions: 1, RF: 1, RateMsgsPerSec: 10, MsgBytes: 100, Retention: time.Hour},
		{Name: "compacted", Partitions: 1, RF: 1, RateMsgsPerSec: 10, Compact: true},
		{Name: "floored", Partitions: 1, RF: 1, RateMsgsPerSec: 10, Retention: time.Second},
	}}, clk)
	s := sample(t, c)
	end, start := s.End["kept"][0], s.Start["kept"][0]
	if d := float64(end - start); math.Abs(d-36000) > 100 {
		t.Errorf("an hour of a retained topic: %d to %d", start, end)
	}
	if s.Start["compacted"][0] != 0 {
		t.Errorf("compacted start: %d", s.Start["compacted"][0])
	}
	if d := s.End["floored"][0] - s.Start["floored"][0]; d < 500 || d > 700 {
		t.Errorf("minimum retention: %d messages", d)
	}
	topo := read(t, c)
	if got := topo.Topic("kept").Config["retention.ms"]; got != "3600000" {
		t.Errorf("config: %v", topo.Topic("kept").Config)
	}
	for _, r := range topo.ReplicaSizes {
		if r.Topic == "kept" && r.Size != (end-start)*100 {
			t.Errorf("size: %d for %d messages", r.Size, end-start)
		}
	}
	clk.Advance(10 * time.Minute)
	if got := sample(t, c).Start["kept"][0]; got <= start {
		t.Errorf("start did not move: %d, %d", start, got)
	}
}

func TestLogDirs(t *testing.T) {
	c, clk := preset(t, "small")
	before := read(t, c)
	clk.Advance(time.Hour)
	topo := read(t, c)
	used := map[int32]int64{}
	for _, r := range topo.ReplicaSizes {
		used[r.Broker] += r.Size
	}
	for i, d := range topo.LogDirs {
		if d.Total != defaultDisk || d.Dir != defaultLogDir || d.Total != before.LogDirs[i].Total {
			t.Errorf("log dir: %+v", d)
		}
		if d.Usable != d.Total-used[d.Broker] || d.Usable >= before.LogDirs[i].Usable {
			t.Errorf("broker %d: usable %d, was %d, used %d", d.Broker, d.Usable, before.LogDirs[i].Usable, used[d.Broker])
		}
	}
}

func TestGroupBehaviours(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{Seed: 4, Topics: []TopicSpec{{Name: "t", Partitions: 4, RateMsgsPerSec: 100}}, Groups: []GroupSpec{
		{Name: "caught", Topics: []string{"t"}, Behaviour: CaughtUp},
		{Name: "behind", Topics: []string{"t"}, Behaviour: Lagging, Lag: 50},
		{Name: "default-lag", Topics: []string{"t"}, Behaviour: Lagging},
		{Name: "slow", Topics: []string{"t"}, Behaviour: Growing, RateMsgsPerSec: 40},
		{Name: "half", Topics: []string{"t"}, Behaviour: Growing},
		{Name: "gone", Topics: []string{"t"}, Behaviour: Stopped, Lag: 20},
	}}, clk)
	clk.Advance(10 * time.Minute)
	s := sample(t, c)
	if l := lag(s, "caught", "t"); l < 0 || l > 300 {
		t.Errorf("caught_up lag: %d", l)
	}
	if l := lag(s, "behind", "t"); l != 200 {
		t.Errorf("lagging lag: %d", l)
	}
	if l := lag(s, "default-lag", "t"); math.Abs(float64(l)-6000) > 50 {
		t.Errorf("default lag: %d", l)
	}
	if l := lag(s, "slow", "t"); math.Abs(float64(l)-36000) > 500 {
		t.Errorf("growing lag: %d", l)
	}
	if l := lag(s, "half", "t"); math.Abs(float64(l)-30000) > 500 {
		t.Errorf("default growing lag: %d", l)
	}
	if l := lag(s, "gone", "t"); math.Abs(float64(l)-60080) > 500 {
		t.Errorf("stopped lag: %d", l)
	}
}

func TestSetGroupBehaviour(t *testing.T) {
	c, clk := preset(t, "small")
	before := sample(t, c).Commits["analytics"]["orders"][0]
	clk.Advance(time.Minute)
	if got := sample(t, c).Commits["analytics"]["orders"][0]; got != before {
		t.Errorf("a stopped group moved: %d to %d", before, got)
	}
	must(t, c.SetGroupBehaviour("analytics", CaughtUp))
	mustFail(t, c.SetGroupBehaviour("analytics", "nope"), "unknown behaviour")
	mustFail(t, c.SetGroupBehaviour("nope", CaughtUp), "unknown group")
	clk.Advance(time.Second)
	s := sample(t, c)
	if l := lag(s, "analytics", "orders"); l != 0 {
		t.Errorf("resumed lag: %d", l)
	}
	if g := read(t, c).Group("analytics"); g.State != "Stable" || len(g.Members) != 1 {
		t.Errorf("resumed: %+v", g)
	}
	// clickstream-agg stops: no jump, then frozen.
	lagBefore := lag(s, "clickstream-agg", "clickstream")
	must(t, c.SetGroupBehaviour("clickstream-agg", Stopped))
	frozen := sample(t, c).Commits["clickstream-agg"]["clickstream"]
	if g := read(t, c).Group("clickstream-agg"); g.State != "Empty" || len(g.Members) != 0 {
		t.Errorf("stopped: %+v", g)
	}
	clk.Advance(time.Minute)
	s = sample(t, c)
	if !reflect.DeepEqual(s.Commits["clickstream-agg"]["clickstream"], frozen) {
		t.Error("stopped group moved")
	}
	if l := lag(s, "clickstream-agg", "clickstream"); l <= lagBefore {
		t.Errorf("lag: %d then %d", lagBefore, l)
	}
	// A caught-up group that starts to lag waits for the end to get away.
	must(t, c.SetGroupBehaviour("billing", Lagging))
	if l := lag(sample(t, c), "billing", "orders"); l != 0 {
		t.Errorf("lagging from caught up: %d", l)
	}
}

func TestCoordinatorDown(t *testing.T) {
	c, _ := preset(t, "small")
	coord := read(t, c).Group("billing").Coordinator
	must(t, c.BrokerDown(coord))
	// Before a reading of the topology, the coordinator is not reassigned.
	if s := sample(t, c); s.GroupErrors["billing"] == "" || s.Commits["billing"] != nil {
		t.Errorf("commits through a dead coordinator: %+v", s.GroupErrors)
	}
	first := read(t, c)
	if !first.GroupsIncomplete || first.Group("billing") != nil || first.Broker(coord) != nil {
		t.Errorf("first reading: incomplete %v, billing %+v", first.GroupsIncomplete, first.Group("billing"))
	}
	if first.Group("payments-svc") == nil && first.Group("clickstream-agg") == nil && first.Group("analytics") == nil {
		t.Error("every group was lost with one coordinator")
	}
	second := read(t, c)
	billing := second.Group("billing")
	if second.GroupsIncomplete || billing == nil || billing.Coordinator == coord || second.Broker(billing.Coordinator) == nil {
		t.Fatalf("second reading: incomplete %v, billing %+v", second.GroupsIncomplete, billing)
	}
	if len(billing.Members) != 2 || billing.State != "Stable" {
		t.Errorf("billing: %+v", billing)
	}
	if s := sample(t, c); len(s.GroupErrors) != 0 || len(s.Commits["billing"]["orders"]) != 6 {
		t.Errorf("commits: %+v", s)
	}
	// Coming back changes nothing.
	must(t, c.BrokerUp(coord))
	if again := read(t, c); again.GroupsIncomplete || again.Group("billing").Coordinator != billing.Coordinator {
		t.Errorf("after the return: %+v", again.Group("billing"))
	}
}

func TestAllBrokersDown(t *testing.T) {
	c, _ := preset(t, "small")
	for _, rack := range []string{"dc-a", "dc-b", "dc-c"} {
		must(t, c.RackDown(rack))
	}
	if _, err := c.Topology(context.Background()); !errors.Is(err, errNoBroker) {
		t.Errorf("topology: %v", err)
	}
	if _, err := c.Offsets(context.Background(), nil, nil); !errors.Is(err, errNoBroker) {
		t.Errorf("offsets: %v", err)
	}
	must(t, c.BrokerUp(9))
	topo := read(t, c)
	if len(topo.Brokers) != 1 || topo.Quorum.LeaderID != 9 {
		t.Errorf("one broker back: %d, %+v", len(topo.Brokers), topo.Quorum)
	}
	if read(t, c).GroupsIncomplete {
		t.Error("groups still on dead coordinators")
	}
}

func TestReadingsStopWithTheContext(t *testing.T) {
	c, _ := preset(t, "small")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Topology(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("topology: %v", err)
	}
	if _, err := c.Offsets(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("offsets: %v", err)
	}
	c.Close()
}

func TestOffsetsSelection(t *testing.T) {
	c, _ := preset(t, "small")
	s, err := c.Offsets(context.Background(), []string{"orders", "nope"}, []string{"billing", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.End) != 1 || len(s.Start) != 1 || len(s.End["orders"]) != 6 {
		t.Errorf("topics: %v", s.End)
	}
	if len(s.Commits) != 1 || len(s.Commits["billing"]["orders"]) != 6 {
		t.Errorf("groups: %v", s.Commits)
	}
	s, err = c.Offsets(context.Background(), []string{}, []string{})
	if err != nil || len(s.End) != 0 || len(s.Commits) != 0 {
		t.Errorf("nothing asked: %+v, %v", s, err)
	}
	if s := sample(t, c); len(s.End) != 8 || len(s.Commits) != 4 {
		t.Errorf("nil means all: %d topics, %d groups", len(s.End), len(s.Commits))
	}
}

func TestCreateTopic(t *testing.T) {
	c, clk := preset(t, "small")
	must(t, c.CreateTopic(TopicSpec{Name: "a-new", Partitions: 3, RF: 3, RateMsgsPerSec: 30}))
	mustFail(t, c.CreateTopic(TopicSpec{Name: "a-new", Partitions: 3}), "duplicate topic")
	mustFail(t, c.CreateTopic(TopicSpec{Name: "big", Partitions: 3, RF: 13}), "replication factor")
	topo := read(t, c)
	if !slices.IsSorted(topo.TopicNames()) || topo.Topic("a-new") == nil {
		t.Fatalf("topics: %v", topo.TopicNames())
	}
	if got := sumEnd(sample(t, c), "a-new"); got != 0 {
		t.Errorf("new topic at %d", got)
	}
	clk.Advance(time.Minute)
	if got := sumEnd(sample(t, c), "a-new"); math.Abs(float64(got)-1800) > 100 {
		t.Errorf("new topic after a minute: %d", got)
	}
	// Over the live brokers only.
	must(t, c.MachineDown("kafka-c"))
	must(t, c.CreateTopic(TopicSpec{Name: "b-new", Partitions: 12, RF: 3}))
	for _, p := range read(t, c).Topic("b-new").Partitions {
		if len(p.Offline) != 0 || len(p.ISR) != 3 {
			t.Errorf("b-new/%d: %+v", p.ID, p)
		}
	}
}

func TestDeleteTopic(t *testing.T) {
	c, _ := preset(t, "small")
	must(t, c.DeleteTopic("orders"))
	mustFail(t, c.DeleteTopic("orders"), "unknown topic")
	topo := read(t, c)
	if topo.Topic("orders") != nil || topo.Counts().Topics != 7 {
		t.Errorf("topics: %v", topo.TopicNames())
	}
	billing := topo.Group("billing")
	if billing == nil || billing.State != "Stable" || len(billing.Members[0].Assigned) != 0 {
		t.Errorf("billing: %+v", billing)
	}
	s := sample(t, c)
	if _, ok := s.End["orders"]; ok || len(s.Commits["billing"]) != 0 {
		t.Errorf("offsets of a deleted topic: %v", s.Commits["billing"])
	}
	must(t, c.CreateTopic(TopicSpec{Name: "orders", Partitions: 1, RF: 1}))
	if got := sumEnd(sample(t, c), "orders"); got != 0 {
		t.Errorf("recreated topic at %d", got)
	}
}

func TestAddPartitions(t *testing.T) {
	c, clk := preset(t, "small")
	before := sample(t, c)
	must(t, c.AddPartitions("clickstream", 6))
	mustFail(t, c.AddPartitions("nope", 1), "unknown topic")
	mustFail(t, c.AddPartitions("clickstream", 0), "nothing to add")
	topo := read(t, c)
	parts := topo.Topic("clickstream").Partitions
	if len(parts) != 18 {
		t.Fatalf("partitions: %d", len(parts))
	}
	for _, p := range parts[12:] {
		racks := map[string]bool{}
		for _, r := range p.Replicas {
			racks[topo.Broker(r).Rack] = true
		}
		if len(racks) != 3 || p.Leader != p.Replicas[0] {
			t.Errorf("clickstream/%d: %+v", p.ID, p)
		}
	}
	if n := len(topo.Group("clickstream-agg").Members[0].Assigned["clickstream"]); n != 18 {
		t.Errorf("assigned: %d", n)
	}
	s := sample(t, c)
	for p, old := range before.Commits["clickstream-agg"]["clickstream"] {
		if s.Commits["clickstream-agg"]["clickstream"][p] < old {
			t.Errorf("commit of partition %d went back", p)
		}
	}
	if s.End["clickstream"][12] != 0 || s.Commits["billing"] == nil {
		t.Errorf("new partition at %d", s.End["clickstream"][12])
	}
	clk.Advance(time.Minute)
	s = sample(t, c)
	// Half as much again: each new partition carries the mean rate.
	if rate := float64(sumEnd(s, "clickstream") - sumEnd(before, "clickstream")); math.Abs(rate/60-90) > 9 {
		t.Errorf("rate after adding partitions: %.1f", rate/60)
	}
	if got := s.Commits["clickstream-agg"]["clickstream"][12]; got > s.End["clickstream"][12] || got <= 0 {
		t.Errorf("commit on a new partition: %d of %d", got, s.End["clickstream"][12])
	}
	// During a loss, a replication factor the live brokers cannot give fails.
	must(t, c.RackDown("dc-a"))
	must(t, c.RackDown("dc-b"))
	must(t, c.MachineDown("kafka-c"))
	must(t, c.BrokerUp(9))
	mustFail(t, c.AddPartitions("clickstream", 1), "replication factor")
}

func TestReadingsAreCopies(t *testing.T) {
	c, _ := preset(t, "small")
	want := read(t, c)
	got := read(t, c)
	p := &got.Topic("orders").Partitions[0]
	p.Replicas[0], p.ISR[0] = -5, -5
	_ = append(p.Replicas, -5)
	got.Topic("orders").Partitions[1].Leader = -5
	got.Brokers[0].ID = -5
	if again := read(t, c); !reflect.DeepEqual(again.Topic("orders"), want.Topic("orders")) || again.Brokers[0].ID != 1 {
		t.Error("a change to a reading reached the simulator")
	}
}

func TestDemoScenario(t *testing.T) {
	c, clk := preset(t, "demo")
	at := func(d time.Duration) *source.Topology {
		t.Helper()
		clk.Set(t0.Add(d))
		return read(t, c)
	}
	s := sample(t, c)
	if l := lag(s, "clickstream-agg", "clickstream"); l <= 0 {
		t.Errorf("clickstream-agg lag at the start: %d", l)
	}
	if topo := at(2*time.Minute - time.Second); len(topo.Brokers) != 12 {
		t.Errorf("before the loss: %d brokers", len(topo.Brokers))
	}
	lost := at(2 * time.Minute)
	if len(lost.Brokers) != 8 || lost.Counts().UnderReplicated != 125 || lost.Counts().Offline != 0 {
		t.Errorf("loss: %+v", lost.Counts())
	}
	if topo := at(7*time.Minute - time.Second); len(topo.Brokers) != 8 {
		t.Errorf("before the return: %d brokers", len(topo.Brokers))
	}
	back := at(7 * time.Minute)
	if len(back.Brokers) != 12 || back.Counts().UnderReplicated != 125 {
		t.Errorf("return: %+v", back.Counts())
	}
	if topo := at(7*time.Minute + defaultMinRejoin); topo.Counts().UnderReplicated != 0 {
		t.Errorf("after the return: %+v", topo.Counts())
	}
	if p := at(10*time.Minute - time.Second).Topic("legacy-events").Partitions[0]; len(p.Replicas) != 1 {
		t.Errorf("before the reassignment: %+v", p)
	}
	moving := at(10 * time.Minute)
	if p := moving.Topic("legacy-events").Partitions[1]; !slices.Equal(p.Replicas, []int32{1, 6, 10}) || !slices.Equal(p.ISR, []int32{1}) {
		t.Errorf("reassignment: %+v", p)
	}
	moved := at(10*time.Minute + defaultMinRejoin)
	for _, p := range moved.Topic("legacy-events").Partitions {
		racks := map[string]bool{}
		for _, r := range p.ISR {
			racks[moved.Broker(r).Rack] = true
		}
		if len(racks) != 3 || len(p.Replicas) != 3 || p.Leader != 1 {
			t.Errorf("legacy-events/%d: %+v", p.ID, p)
		}
	}
	if g := at(12*time.Minute - time.Second).Group("analytics"); g.State != "Empty" {
		t.Errorf("before the resumption: %+v", g)
	}
	if g := at(12 * time.Minute).Group("analytics"); g.State != "Stable" {
		t.Errorf("resumption: %+v", g)
	}
	clk.Advance(5 * time.Second)
	if l := lag(sample(t, c), "analytics", "orders"); l != 0 {
		t.Errorf("analytics lag after the resumption: %d", l)
	}
	if len(c.script) != 0 {
		t.Errorf("steps left: %d", len(c.script))
	}
}

// A clock that jumps over the steps gives the same result as one that stops
// at each of them, offsets aside.
func TestScriptIsPlayedAtItsOwnTimes(t *testing.T) {
	jumped, clk := preset(t, "demo")
	clk.Set(t0.Add(15 * time.Minute))
	topo := read(t, jumped)

	stepped, clk2 := preset(t, "demo")
	for clk2.Now().Before(t0.Add(15 * time.Minute)) {
		clk2.Advance(15 * time.Second)
		read(t, stepped)
	}
	got := read(t, stepped)
	if !reflect.DeepEqual(topo.Topics, got.Topics) {
		t.Errorf("topics differ")
	}
	if c := topo.Counts(); c.Brokers != 12 || c.UnderReplicated != 0 || c.Offline != 0 {
		t.Errorf("counts: %+v", c)
	}
}

func TestStepsApplyBeforeAnAction(t *testing.T) {
	c, clk := preset(t, "demo")
	clk.Set(t0.Add(3 * time.Minute))
	must(t, c.BrokerDown(1)) // after the loss of kafka-b, played first
	if topo := read(t, c); len(topo.Brokers) != 7 {
		t.Errorf("brokers: %d", len(topo.Brokers))
	}
}

func TestDeterminism(t *testing.T) {
	run := func(seed int64) (*source.Topology, *source.OffsetsSample) {
		spec, err := Preset("demo")
		if err != nil {
			t.Fatal(err)
		}
		spec.Seed = seed
		clk := clock.NewManual(t0)
		c := NewSpec(spec, clk)
		must(t, c.CreateTopic(TopicSpec{Name: "extra", Partitions: 8, RF: 3, RateMsgsPerSec: 5}))
		must(t, c.AddPartitions("orders", 2))
		for i := 0; i < 60; i++ {
			clk.Advance(15 * time.Second)
			read(t, c)
		}
		return read(t, c), sample(t, c)
	}
	t1, s1 := run(7)
	t2, s2 := run(7)
	if !reflect.DeepEqual(t1, t2) || !reflect.DeepEqual(s1, s2) {
		t.Error("the same seed gave two clusters")
	}
	t3, _ := run(8)
	if reflect.DeepEqual(t1.Topics, t3.Topics) || t1.ClusterID == t3.ClusterID {
		t.Error("two seeds gave the same cluster")
	}
}

// With the race detector: actions, readings, the script and the clock at once.
func TestConcurrentUse(t *testing.T) {
	c, clk := preset(t, "demo")
	var wg sync.WaitGroup
	loop := func(f func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 100 {
				f(i)
			}
		}()
	}
	ctx := context.Background()
	loop(func(int) { clk.Advance(15 * time.Second) })
	loop(func(int) {
		if _, err := c.Topology(ctx); err != nil {
			t.Error(err)
		}
	})
	loop(func(int) {
		if _, err := c.Offsets(ctx, nil, nil); err != nil {
			t.Error(err)
		}
	})
	loop(func(i int) {
		c.BrokerDown(int32(1 + i%12))
		c.BrokerUp(int32(1 + i%12))
	})
	loop(func(int) {
		c.MachineDown("kafka-c")
		c.MachineUp("kafka-c")
	})
	loop(func(i int) {
		c.Reassign("clickstream", int32(i%12), []int32{2, 6, 10})
		c.SetGroupBehaviour("billing", []Behaviour{Lagging, Growing, Stopped, CaughtUp}[i%4])
	})
	loop(func(i int) {
		c.CreateTopic(TopicSpec{Name: "t", Partitions: 2, RF: 3})
		c.AddPartitions("t", 1)
		c.DeleteTopic("t")
	})
	wg.Wait()
	checkISRInvariants(t, read(t, c))
}

// An offline partition is led again only by a replica of its last ISR, as
// Kafka without unclean elections: the others, back or caught up first,
// wait for it and then copy from it.
func TestOfflinePartitionWaitsForItsLastISR(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{Racks: []string{"a", "b", "c"}, BrokersPerMachine: 1, Topics: []TopicSpec{{Name: "t", Partitions: 1, RF: 3, RateMsgsPerSec: 10}}}, clk)
	r := read(t, c).Topic("t").Partitions[0].Replicas
	part := func() source.Partition { return read(t, c).Topic("t").Partitions[0] }

	// The followers go, then the leader: back first, a follower cannot lead.
	must(t, c.BrokerDown(r[1]))
	must(t, c.BrokerDown(r[2]))
	must(t, c.BrokerDown(r[0]))
	clk.Advance(time.Minute)
	must(t, c.BrokerUp(r[1]))
	clk.Advance(time.Minute)
	if p := part(); p.Leader != -1 || len(p.ISR) != 0 {
		t.Fatalf("led by a replica out of the last ISR: %+v", p)
	}
	must(t, c.BrokerUp(r[0]))
	if p := part(); p.Leader != r[0] || !slices.Equal(p.ISR, r[:1]) {
		t.Fatalf("back with its last ISR: %+v", p)
	}
	clk.Advance(defaultMinRejoin)
	if p := part(); !slices.Equal(p.ISR, r[:2]) {
		t.Fatalf("the follower did not catch up: %+v", p)
	}

	// A follower still copying when the ISR empties does not lead once done.
	must(t, c.BrokerUp(r[2]))
	must(t, c.BrokerDown(r[0]))
	must(t, c.BrokerDown(r[1]))
	clk.Advance(time.Hour)
	if p := part(); p.Leader != -1 || len(p.ISR) != 0 {
		t.Fatalf("led by a replica that was copying: %+v", p)
	}
	must(t, c.BrokerUp(r[1]))
	if p := part(); p.Leader != r[1] || !slices.Equal(p.ISR, []int32{r[1]}) {
		t.Fatalf("back with its last ISR: %+v", p)
	}
	clk.Advance(defaultMinRejoin)
	if p := part(); !slices.Equal(p.ISR, r[1:]) {
		t.Errorf("the copy did not resume: %+v", p)
	}
}

// A stopped group has no offset on the partitions added after it stopped,
// an active one starts them at 0.
func TestStoppedGroupHasNoOffsetOnNewPartitions(t *testing.T) {
	c := NewSpec(Spec{
		Topics: []TopicSpec{{Name: "t", Partitions: 2, RateMsgsPerSec: 10}},
		Groups: []GroupSpec{{Name: "s", Topics: []string{"t"}, Behaviour: Stopped}, {Name: "a", Topics: []string{"t"}}},
	}, clock.NewManual(t0))
	must(t, c.AddPartitions("t", 2))
	s := sample(t, c)
	if got := s.Commits["s"]["t"]; len(got) != 2 {
		t.Errorf("stopped group: %v", got)
	}
	if got := s.Commits["a"]["t"]; len(got) != 4 {
		t.Errorf("active group: %v", got)
	}
}

// A group that declares machines spreads its members over that many addresses, round-robin, the first being its own; one that
// declares none keeps every member on its address.
func TestGroupHostsSpreadTheMembers(t *testing.T) {
	c, _ := preset(t, "small")
	if err := c.CreateGroup(GroupSpec{Name: "spread", Topics: []string{"orders"}, Members: 4, Hosts: 2}); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateGroup(GroupSpec{Name: "together", Topics: []string{"orders"}, Members: 4}); err != nil {
		t.Fatal(err)
	}
	topo := read(t, c)
	hosts := func(name string) []string {
		var out []string
		for _, m := range topo.Group(name).Members {
			out = append(out, m.ClientHost)
		}
		return out
	}
	s := hosts("spread")
	if len(s) != 4 || s[0] != s[2] || s[1] != s[3] || s[0] == s[1] {
		t.Errorf("two machines, round-robin: %v", s)
	}
	for _, h := range hosts("together") {
		if h != hosts("together")[0] {
			t.Errorf("one machine: %v", hosts("together"))
		}
	}
}

// A group that declares instances has static members, by rank; the instance stays when the members come back under new ids.
func TestGroupInstancesMakeStaticMembers(t *testing.T) {
	c, _ := preset(t, "small")
	if err := c.CreateGroup(GroupSpec{Name: "pinned", Topics: []string{"orders"}, Members: 3, Instances: []string{"", "pod-b"}}); err != nil {
		t.Fatal(err)
	}
	instances := func() []string {
		var out []string
		for _, m := range read(t, c).Group("pinned").Members {
			out = append(out, m.InstanceID)
		}
		return out
	}
	first := read(t, c).Group("pinned").Members
	if got := instances(); len(got) != 3 || got[0] != "" || got[1] != "pod-b" || got[2] != "" {
		t.Errorf("instances by rank: %v", got)
	}
	must(t, c.SetGroupMembers("pinned", 3))
	again := read(t, c).Group("pinned").Members
	if again[1].InstanceID != "pod-b" || again[1].ID == first[1].ID {
		t.Errorf("a static member comes back under a new id and keeps its instance: %+v then %+v", first[1], again[1])
	}
}

func TestSimBrokersAnnounceListeners(t *testing.T) {
	c, _ := preset(t, "agents")
	topo := read(t, c)
	for _, b := range topo.Brokers {
		for _, k := range []string{"listeners", "advertised.listeners", "listener.security.protocol.map", "inter.broker.listener.name"} {
			if b.Config[k] == "" {
				t.Errorf("broker %d: %s is not set", b.ID, k)
			}
		}
		ip := strings.Contains(b.Config["advertised.listeners"], "REPLICATION://10.")
		if ip != (b.ID == 3) {
			t.Errorf("broker %d: advertised %q, only broker 3 announces its replication listener by an address", b.ID, b.Config["advertised.listeners"])
		}
	}
}

// A replica that comes back after a stop reports a size that climbs back toward the leader's, as Kafka's follower does while it copies
// what it missed.
func TestSimReturningReplicaGrows(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{Seed: 5, Topics: []TopicSpec{{Name: "orders", Partitions: 6, RateMsgsPerSec: 200}}}, clk)
	clk.Advance(time.Minute)
	topo := read(t, c)
	var topic string
	var part int32
	var follower, leader int32
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if len(p.Replicas) >= 2 && p.Leader >= 0 && tp.Name == "orders" {
				topic, part, leader, follower = tp.Name, p.ID, p.Leader, p.Replicas[0]
				if follower == leader {
					follower = p.Replicas[1]
				}
				break
			}
		}
		if topic != "" {
			break
		}
	}
	sizeOf := func(t *source.Topology, b int32) int64 {
		for _, r := range t.ReplicaSizes {
			if r.Topic == topic && r.Partition == part && r.Broker == b {
				return r.Size
			}
		}
		return -1
	}
	must(t, c.BrokerDown(follower))
	clk.Advance(2 * time.Minute)
	must(t, c.BrokerUp(follower))
	var gaps []int64
	for range 6 {
		clk.Advance(20 * time.Second)
		tp := read(t, c)
		gaps = append(gaps, sizeOf(tp, leader)-sizeOf(tp, follower))
	}
	if gaps[0] <= 0 {
		t.Fatalf("the follower that came back holds as much as the leader at once: %v", gaps)
	}
	for i := 1; i < len(gaps); i++ {
		if gaps[i] > gaps[i-1] && gaps[i-1] > 0 {
			t.Errorf("the gap does not close: %v", gaps)
		}
	}
	if gaps[len(gaps)-1] >= gaps[0] {
		t.Errorf("the gap did not shrink: %v", gaps)
	}
}
