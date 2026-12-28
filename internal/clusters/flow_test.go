package clusters

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/connect"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

func TestFlowRoute(t *testing.T) {
	r := newRig(t)
	r.run(13)
	var f diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow", &f); status != 200 {
		t.Fatalf("flow: %d", status)
	}
	byID := map[string]diag.FlowNode{}
	for _, n := range append(append([]diag.FlowNode{}, f.Topics...), f.Groups...) {
		byID[n.ID] = n
	}
	click := byID["f:clickstream"]
	if math.Abs(click.Rate-60) > 6 || click.Readers != 1 {
		t.Errorf("clickstream: %+v", click)
	}
	if a := byID["f:audit-log"]; a.Readers != 0 || a.Count != 1 {
		t.Errorf("audit-log alone: %+v", a)
	}
	if g := byID["gf:clickstream"]; g.State != diag.StateWarn {
		t.Errorf("clickstream-agg, whose lag grows for less than five minutes: %+v", g)
	}
	if g := byID["gf:billing"]; g.State != diag.StateOK || g.Members != 2 {
		t.Errorf("billing: %+v", g)
	}
	if g := byID["gf:analytics"]; g.State != diag.StateWarn || g.Delay == nil {
		t.Errorf("analytics, stopped, with the age of its oldest unread message: %+v", g)
	}
	var topic diag.Flow
	r.get("/api/v1/clusters/demo/flow?topic=orders", &topic)
	if topic.Level != diag.LevelTopic || len(topic.Topics) != 1 || len(topic.Groups) != 2 {
		t.Errorf("topic: %+v", topic)
	}
	var group diag.Flow
	r.get("/api/v1/clusters/demo/flow?group=billing", &group)
	if group.Level != diag.LevelGroup || len(group.Topics) != 1 {
		t.Errorf("group: %+v", group)
	}
	var families struct {
		Total int               `json:"total"`
		Items []diag.FamilyView `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/families", &families); status != 200 || families.Total < 6 || families.Items[0].Name != "clickstream" {
		t.Errorf("families: %d %+v", status, families)
	}
}

// What is read of a family of topics and of a topic is what their groups read,
// added up, told apart from what is produced into them.
func TestReadRates(t *testing.T) {
	r := newRig(t)
	r.run(13)
	var families struct {
		Items []diag.FamilyView `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/families?sort=read&desc=true", &families); status != 200 || len(families.Items) == 0 {
		t.Fatalf("families by read: %d %+v", status, families)
	}
	// clickstream-agg reads at half the speed clickstream is produced.
	if c := families.Items[0]; c.Name != "clickstream" || math.Abs(c.Rate-60) > 6 || math.Abs(c.Read-30) > 6 || c.Groups != 1 {
		t.Errorf("clickstream: %+v", c)
	}
	var topics struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?sort=read&desc=true", &topics); status != 200 || len(topics.Items) == 0 {
		t.Fatalf("topics by read: %d %+v", status, topics)
	}
	byName := map[string]topicOut{}
	for _, tp := range topics.Items {
		byName[tp.Name] = tp
	}
	if c := topics.Items[0]; c.Name != "clickstream" || c.Rate == nil || math.Abs(*c.Rate-60) > 6 || c.Read == nil || math.Abs(*c.Read-30) > 6 || c.Readers != 1 {
		t.Errorf("clickstream: %+v", c)
	}
	// Read by billing, up to date, and by analytics, stopped: two readers, nothing read.
	if o := byName["orders"]; o.Read == nil || *o.Read != 0 || o.Readers != 2 {
		t.Errorf("orders: %+v", o)
	}
	// Its groups and its members were read and none is on it: that is a measured 0, not an unknown.
	if a := byName["audit-log"]; a.Read == nil || *a.Read != 0 || a.Readers != 0 {
		t.Errorf("audit-log, read by nobody: %+v", a)
	}
}

// With one sample no speed is known: the groups that consume must not look
// stuck, and the flow must not open red after each restart.
func TestFirstSampleIsNoAlarm(t *testing.T) {
	r := newRig(t)
	r.run(1)
	var f diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow", &f); status != 200 {
		t.Fatalf("flow: %d", status)
	}
	for _, n := range f.Groups {
		if n.Name == "analytics" {
			if n.State != diag.StateWarn {
				t.Errorf("a stopped group with a lag stays to watch: %+v", n)
			}
		} else if n.State == diag.StateBad {
			t.Errorf("%s in trouble at the first sample: %+v", n.Name, n)
		}
	}
}

func TestListsFilterAndSort(t *testing.T) {
	r := newRig(t)
	r.run(5)
	var topics struct {
		Total int        `json:"total"`
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?sort=rate&desc=true", &topics); status != 200 || topics.Items[0].Name != "clickstream" {
		t.Errorf("topics by rate: %d %+v", status, topics.Items)
	}
	r.get("/api/v1/clusters/demo/topics?family=audit-log", &topics)
	if topics.Total != 1 || topics.Items[0].Name != "audit-log" {
		t.Errorf("family: %+v", topics)
	}
	if status := r.get("/api/v1/clusters/demo/topics?sort=nope", nil); status != 400 {
		t.Errorf("bad sort: %d", status)
	}
	var groups struct {
		Total int        `json:"total"`
		Items []groupOut `json:"items"`
	}
	r.get("/api/v1/clusters/demo/groups?sort=members&desc=true", &groups)
	if groups.Items[0].Name != "billing" {
		t.Errorf("groups by members: %+v", groups.Items)
	}
	r.get("/api/v1/clusters/demo/groups?family=clickstream", &groups)
	if groups.Total != 1 || groups.Items[0].Name != "clickstream-agg" {
		t.Errorf("group family: %+v", groups)
	}
}

func TestFlowAtADate(t *testing.T) {
	r := newRig(t)
	r.run(49) // two aggregates at least
	at := r.clk.Now().Add(-time.Minute)
	r.run(45)
	var f struct {
		Live bool `json:"live"`
		diag.Flow
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?at=%d", at.UnixMilli()), &f); status != 200 || f.Live {
		t.Fatalf("flow at a date: %d %+v", status, f)
	}
	var click, billing *diag.FlowNode
	for i := range f.Topics {
		if f.Topics[i].ID == "f:clickstream" {
			click = &f.Topics[i]
		}
	}
	for i := range f.Groups {
		if f.Groups[i].ID == "gf:billing" {
			billing = &f.Groups[i]
		}
	}
	if click == nil || math.Abs(click.Rate-60) > 12 {
		t.Errorf("clickstream at that date: %+v", click)
	}
	if billing == nil || billing.State != diag.StateOK {
		t.Errorf("billing at that date: %+v", billing)
	}
	// Nothing keeps the producers: at a date they are not counted.
	for _, p := range f.Producers {
		if !p.Uncounted {
			t.Errorf("producers at a date: %+v", p)
		}
	}
	// The same date comes from the cache and says the same.
	var again struct{ diag.Flow }
	r.get(fmt.Sprintf("/api/v1/clusters/demo/flow?at=%d", at.UnixMilli()), &again)
	if len(again.Links) != len(f.Links) {
		t.Errorf("%d links, then %d", len(f.Links), len(again.Links))
	}
}

// The groups of a topic, none folded, the stopped one first; at a date too.
func TestTopicGroupsRoute(t *testing.T) {
	r := newRig(t)
	r.run(49)
	at := r.clk.Now().Add(-time.Minute)
	r.run(13)
	type out struct {
		Live  bool               `json:"live"`
		Items []diag.TopicReader `json:"items"`
	}
	var live out
	if status := r.get("/api/v1/clusters/demo/topics/orders/groups", &live); status != 200 || !live.Live || len(live.Items) != 2 {
		t.Fatalf("orders: %d %+v", status, live)
	}
	a, b := live.Items[0], live.Items[1]
	if a.Group != "analytics" || a.Health != diag.StateBad || a.State != "Empty" || a.Members != 0 || a.Lag == nil || *a.Lag <= 0 {
		t.Errorf("analytics, stopped, first: %+v", a)
	}
	if b.Group != "billing" || b.Health != diag.StateOK || b.Members != 2 || b.Behind == nil {
		t.Errorf("billing, up to date, its true delay known live: %+v", b)
	}
	var click out
	r.get("/api/v1/clusters/demo/topics/clickstream/groups", &click)
	if len(click.Items) != 1 || click.Items[0].Group != "clickstream-agg" || math.Abs(click.Items[0].Rate-30) > 6 {
		t.Errorf("clickstream: %+v", click.Items)
	}
	var none out
	if status := r.get("/api/v1/clusters/demo/topics/audit-log/groups", &none); status != 200 || none.Items == nil || len(none.Items) != 0 {
		t.Errorf("audit-log, read by nobody: %d %+v", status, none)
	}
	var dated out
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/groups?at=%d", at.UnixMilli()), &dated); status != 200 || dated.Live || len(dated.Items) != 2 || dated.Items[0].Group != "analytics" {
		t.Errorf("orders at a date: %d %+v", status, dated)
	}
	if status := r.get("/api/v1/clusters/demo/topics/nope/groups", nil); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}

func TestSearchRoute(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var out struct {
		Items []searchHit `json:"items"`
	}
	if status := r.get("/api/v1/search?q=ORD", &out); status != 200 || len(out.Items) == 0 || out.Items[0].Kind != "topic" || out.Items[0].Value != "orders" || out.Items[0].Cluster != "demo" {
		t.Errorf("search: %d %+v", status, out)
	}
	r.get("/api/v1/search?q=kafka-b&cluster=demo", &out)
	if len(out.Items) != 1 || out.Items[0].Kind != "machine" {
		t.Errorf("machine: %+v", out.Items)
	}
	r.get("/api/v1/search?q=billing", &out)
	if len(out.Items) != 1 || out.Items[0].Kind != "group" {
		t.Errorf("group: %+v", out.Items)
	}
	r.get("/api/v1/search?q=7", &out)
	found := false
	for _, it := range out.Items {
		found = found || (it.Kind == "broker" && it.Value == "7")
	}
	if !found {
		t.Errorf("broker 7: %+v", out.Items)
	}
	if status := r.get("/api/v1/search", nil); status != 400 {
		t.Errorf("no text: %d", status)
	}
	r.get("/api/v1/search?q=orders&cluster=nope", &out)
	if len(out.Items) != 0 {
		t.Errorf("unknown cluster: %+v", out.Items)
	}
}

// The physical flow goes through the brokers, by rack at the level of the cluster: what
// each topic produces reaches its brokers, what a group reads comes from them.
// The producers of what is shown are counted live, from a cache that spares
// the leaders; the search and the view are in the query.
func TestFlowThroughTheBrokersRoute(t *testing.T) {
	r := newRig(t)
	r.run(13)
	type flowOut struct {
		Live bool `json:"live"`
		diag.Flow
		ProducerWindow int64 `json:"producer_window"`
	}
	var f flowOut
	if status := r.get("/api/v1/clusters/demo/flow?view=physical", &f); status != 200 || !f.Live {
		t.Fatalf("flow: %d", status)
	}
	if len(f.Brokers) != 3 || f.Brokers[0].Kind != diag.NodeRack || f.BrokersTotal != 12 || f.ProducerWindow != 900 {
		t.Errorf("racks: %+v, %d brokers, window %d", f.Brokers, f.BrokersTotal, f.ProducerWindow)
	}
	in, out := map[string]float64{}, map[string]float64{}
	for _, l := range f.Links {
		in[l.Target] += l.Rate
		out[l.Source] += l.Rate
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6*math.Max(1, b) }
	for _, n := range f.Topics {
		if !near(out[n.ID], n.Rate) {
			t.Errorf("%s produces %v, %v to its brokers", n.ID, n.Rate, out[n.ID])
		}
	}
	for _, n := range f.Groups {
		if !near(in[n.ID], n.Rate) {
			t.Errorf("%s reads %v, %v from the brokers", n.ID, n.Rate, in[n.ID])
		}
	}
	byID := map[string]diag.FlowNode{}
	for _, n := range f.Producers {
		byID[n.ID] = n
	}
	if p := byID["p:f:clickstream"]; p.Uncounted || p.Count != 4 || math.Abs(p.Rate-60) > 6 {
		t.Errorf("producers of clickstream: %+v", p)
	}
	asks := func() int {
		r.c.producers.mu.Lock()
		defer r.c.producers.mu.Unlock()
		return r.c.producers.asks
	}
	first := asks()
	r.get("/api/v1/clusters/demo/flow", &f)
	if asks() != first {
		t.Errorf("asked the leaders again within a minute: %d, then %d", first, asks())
	}
	r.clk.Advance(time.Minute)
	r.get("/api/v1/clusters/demo/flow", &f)
	if asks() != first+1 {
		t.Errorf("a minute later: %d, then %d", first, asks())
	}

	var found flowOut
	r.get("/api/v1/clusters/demo/flow?q=billing", &found)
	if len(found.Topics) != 1 || found.Topics[0].ID != "f:orders" || len(found.Groups) != 1 || found.Groups[0].ID != "gf:billing" {
		t.Errorf("search: %+v %+v", found.Topics, found.Groups)
	}
	var physical flowOut
	r.get("/api/v1/clusters/demo/flow?topic=orders&view=physical&members=1", &physical)
	kinds := map[string]int{}
	for _, n := range physical.Members {
		if n.Count == 0 {
			kinds[diag.NodeGroup]++ // what no member holds: a stopped group
		} else {
			kinds[n.Kind]++
		}
	}
	if physical.View != diag.ViewPhysical || kinds[diag.NodeMember] != 2 || kinds[diag.NodeGroup] != 1 || physical.Brokers[0].Kind != diag.NodeBroker {
		t.Errorf("physical: %s %v %+v", physical.View, kinds, physical.Brokers)
	}
	if status := r.get("/api/v1/clusters/demo/flow?view=nope", nil); status != 400 {
		t.Errorf("unknown view: %d", status)
	}
}

// The partitions of a topic zoomed, live, share its rate as they measured it, and the members come with their
// switch.
func TestFlowPartitionsRoute(t *testing.T) {
	r := newRig(t)
	r.run(13)
	var f diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?topic=orders&members=1", &f); status != 200 {
		t.Fatalf("flow: %d", status)
	}
	var sum float64
	for _, n := range f.Brokers {
		if n.Kind != diag.NodePartition {
			t.Errorf("the middle stage of a topic is its partitions: %+v", n)
		}
		sum += n.Rate
	}
	if len(f.Brokers) == 0 || len(f.Brokers) != f.Topics[0].Partitions || math.Abs(sum-f.Topics[0].Rate) > 1e-6*math.Max(1, sum) {
		t.Errorf("%d partitions give %v of %v", len(f.Brokers), sum, f.Topics[0].Rate)
	}
	if len(f.Members) == 0 {
		t.Error("members=1 gives no member")
	}
	var plain diag.Flow
	r.get("/api/v1/clusters/demo/flow?topic=orders&members=0", &plain)
	if len(plain.Members) != 0 {
		t.Errorf("members=0: %d members", len(plain.Members))
	}
}

// The cluster is seen by families, or by topics and groups: the level is in the
// query, the brokers of the physical view stay by rack.
func TestFlowLevelRoute(t *testing.T) {
	r := newRig(t)
	r.run(13)
	var f diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?level=topics&view=physical", &f); status != 200 || f.Level != diag.LevelTopics {
		t.Fatalf("by topics: %d %s", status, f.Level)
	}
	if f.Topics[0].Kind != diag.NodeTopic || f.Groups[0].Kind != diag.NodeGroup || f.Brokers[0].Kind != diag.NodeRack {
		t.Errorf("by topics: %+v %+v %+v", f.Topics[0], f.Groups[0], f.Brokers[0])
	}
	if status := r.get("/api/v1/clusters/demo/flow?level=families", &f); status != 200 || f.Level != diag.LevelFamilies || f.Topics[0].Kind != diag.NodeFamily {
		t.Errorf("by families: %d %s", status, f.Level)
	}
	if status := r.get("/api/v1/clusters/demo/flow?level=nope", nil); status != 400 {
		t.Errorf("unknown level: %d", status)
	}
}

// stubProducers answers one producer per topic: the topic "slow" once released,
// none when it fails.
type stubProducers struct {
	source.Source
	release chan struct{}
	fail    bool
	mu      sync.Mutex
	asked   [][]string
}

func (s *stubProducers) Producers(ctx context.Context, topics []string) (map[string]map[int32]source.PartitionProducers, error) {
	s.mu.Lock()
	s.asked = append(s.asked, topics)
	s.mu.Unlock()
	if slices.Contains(topics, "slow") {
		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if s.fail {
		return nil, errors.New("no answer")
	}
	out := map[string]map[int32]source.PartitionProducers{}
	for _, t := range topics {
		out[t] = map[int32]source.PartitionProducers{0: {Active: []int64{1}, OpenTxn: -1}}
	}
	return out, nil
}

func (s *stubProducers) requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.asked)
}

// A flow waiting for a slow leader holds up no other: a topic in the cache comes
// at once, one being asked is not counted yet, and nobody asks it twice.
func TestASlowLeaderHoldsUpNoOtherFlow(t *testing.T) {
	pc := &producerCache{clk: clock.NewManual(t0).Now}
	src := &stubProducers{release: make(chan struct{})}
	ctx := context.Background()
	if got := pc.get(ctx, src, []string{"orders"}); len(got["orders"]) != 1 {
		t.Fatalf("orders: %v", got)
	}
	slow := make(chan map[string]map[int32]source.PartitionProducers)
	go func() { slow <- pc.get(ctx, src, []string{"slow", "orders"}) }()
	for src.requests() < 2 {
		time.Sleep(time.Millisecond)
	}
	quick := make(chan map[string]map[int32]source.PartitionProducers)
	go func() { quick <- pc.get(ctx, src, []string{"orders", "slow"}) }()
	select {
	case got := <-quick:
		if _, counted := got["slow"]; len(got["orders"]) != 1 || counted {
			t.Errorf("beside a slow request: %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a flow served by the cache waits behind a slow request")
	}
	close(src.release)
	if got := <-slow; len(got["slow"]) != 1 || len(got["orders"]) != 1 {
		t.Errorf("the slow request: %v", got)
	}
	if n := src.requests(); n != 2 {
		t.Errorf("%d requests: %v", n, src.asked)
	}
}

// A request that fails is not sent again within the minute, at every poll.
func TestAFailedRequestWaitsAMinute(t *testing.T) {
	clk := clock.NewManual(t0)
	pc := &producerCache{clk: clk.Now}
	src := &stubProducers{fail: true}
	ctx := context.Background()
	for range 3 {
		if got := pc.get(ctx, src, []string{"orders"}); len(got) != 0 {
			t.Errorf("counted without an answer: %v", got)
		}
		clk.Advance(10 * time.Second)
	}
	if n := src.requests(); n != 1 {
		t.Errorf("%d requests within a minute", n)
	}
	clk.Advance(time.Minute)
	pc.get(ctx, src, []string{"orders"})
	if n := src.requests(); n != 2 {
		t.Errorf("%d requests a minute later", n)
	}
}

// The links of replication are asked for (replication=1), in the physical view only; without them the answer holds none, and
// the same links as before.
func TestFlowReplicationRoute(t *testing.T) {
	r := newRig(t)
	r.run(13)
	var plain, racks, one diag.Flow
	r.get("/api/v1/clusters/demo/flow?view=physical", &plain)
	r.get("/api/v1/clusters/demo/flow?view=physical&replication=1", &racks)
	r.get("/api/v1/clusters/demo/flow?view=physical&replication=1&broker=1", &one)
	count := func(f diag.Flow, prefix string) (n int) {
		for _, l := range f.Links {
			if l.Kind == diag.LinkReplica && strings.HasPrefix(l.Source, prefix) && l.Replica != nil && l.Replica.Partitions > 0 {
				n++
			}
		}
		return n
	}
	if count(plain, "") != 0 || len(racks.Links) <= len(plain.Links) {
		t.Fatalf("without replication: %d replica links, %d links against %d", count(plain, ""), len(plain.Links), len(racks.Links))
	}
	if count(racks, "r:") == 0 || count(racks, "b:") != 0 {
		t.Errorf("the cluster is by rack: %d rack links, %d broker links", count(racks, "r:"), count(racks, "b:"))
	}
	if count(one, "b:") == 0 || count(one, "r:") != 0 {
		t.Fatalf("one broker is by broker: %d broker links, %d rack links", count(one, "b:"), count(one, "r:"))
	}
	for _, l := range one.Links {
		if l.Kind == diag.LinkReplica && l.Source != "b:1" && l.Target != "b:1" {
			t.Errorf("a link that does not touch broker 1: %+v", l)
		}
	}
	var logical diag.Flow
	r.get("/api/v1/clusters/demo/flow?replication=1", &logical)
	if count(logical, "") != 0 {
		t.Errorf("the logical view has no replica link")
	}
}

// With paths, the route gives the chains of the reads in the physical view, which add up to the read links; elsewhere it refuses.
func TestFlowPathsRoute(t *testing.T) {
	r := newRig(t)
	r.run(13)
	var f diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?view=physical&paths=1", &f); status != 200 || len(f.Paths) == 0 {
		t.Fatalf("paths: %d, %d paths", status, len(f.Paths))
	}
	read := map[[2]string]float64{}
	for _, p := range f.Paths {
		if p.Topic == "" || p.Place == "" || p.Group == "" {
			t.Errorf("path: %+v", p)
		}
		target := p.Group
		if p.Member != "" {
			target = p.Member
		}
		read[[2]string{p.Place, target}] += p.Rate
	}
	for _, l := range f.Links {
		if l.Kind == diag.LinkRead && math.Abs(read[[2]string{l.Source, l.Target}]-l.Rate) > 1e-6*math.Max(1, l.Rate) {
			t.Errorf("link %s -> %s: rate %v, its paths %v", l.Source, l.Target, l.Rate, read[[2]string{l.Source, l.Target}])
		}
	}
	for _, path := range []string{"paths=1", "paths=1&view=logical", "paths=1&topic=orders"} {
		var e map[string]any
		if status := r.get("/api/v1/clusters/demo/flow?"+path, &e); status != 400 {
			t.Errorf("%s: %d, want 400", path, status)
		}
	}
	var plain diag.Flow
	r.get("/api/v1/clusters/demo/flow?view=physical", &plain)
	if plain.Paths != nil {
		t.Errorf("%d paths that nobody asked for", len(plain.Paths))
	}
}

// The free text and the member of the route reduce the physical flow: a rack, a consumer, a text that answers nothing, level=auto.
func TestFlowSearchRoute(t *testing.T) {
	r := newRig(t)
	r.run(13)
	var all diag.Flow
	r.get("/api/v1/clusters/demo/flow?view=physical&paths=1&level=topics", &all)
	if len(all.Topics) == 0 || len(all.Groups) == 0 {
		t.Fatalf("the flow is empty: %d topics, %d groups", len(all.Topics), len(all.Groups))
	}
	rack := all.Brokers[0].Name
	var byRack diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?view=physical&paths=1&q="+url.QueryEscape(rack), &byRack); status != 200 || byRack.Search == nil || len(byRack.Search.Brokers) == 0 || len(byRack.Paths) == 0 {
		t.Errorf("rack %q: %d, %+v", rack, status, byRack.Search)
	}
	var none diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?view=physical&paths=1&q=zzzqx", &none); status != 200 || len(none.Topics) != 0 || none.Search == nil || len(none.Search.Unknown) != 1 {
		t.Errorf("an unknown word: %d, %d topics, %+v", status, len(none.Topics), none.Search)
	}
	// A member that holds partitions, by member=.
	var member string
	for _, n := range all.Members {
		if n.Count == 1 && member == "" {
			member = strings.TrimPrefix(n.ID, "m:")
		}
	}
	var one diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?view=physical&paths=1&member="+url.QueryEscape(member), &one); status != 200 || member == "" || one.ConsumersTotal != 1 || len(one.Paths) == 0 {
		t.Errorf("member %q: %d, %d consumers, %d paths", member, status, one.ConsumersTotal, len(one.Paths))
	}
	var auto diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?level=auto", &auto); status != 200 || (auto.Level != diag.LevelTopics && auto.Level != diag.LevelFamilies) {
		t.Errorf("level=auto: %d, %q", status, auto.Level)
	}
	if status := r.get("/api/v1/clusters/demo/flow?member=g/m", &none); status != 400 {
		t.Errorf("member without the physical view: %d", status)
	}
}

// The producers node of a topic names the source connectors that write into it, five at most and how many there are; a sink
// is not one, and a Connect that was never read names none.
func TestFlowNamesTheSourceConnectors(t *testing.T) {
	in := diag.Input{Topology: &source.Topology{Topics: []source.Topic{
		{Name: "orders", Partitions: make([]source.Partition, 1)},
		{Name: "audit", Partitions: make([]source.Partition, 1)},
		{Name: "clicks", Partitions: make([]source.Partition, 1)},
	}}}
	src := func(name, topic string) connect.Connector {
		return connect.Connector{Name: name, Type: connect.Source, Config: map[string]string{"topic": topic}}
	}
	list := []connect.Connector{{Name: "to-s3", Type: connect.Sink, Config: map[string]string{"topics": "audit"}}}
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		list = append(list, src("src-"+n, "orders"))
	}
	c := &Cluster{connects: []*connectCluster{
		{cfg: config.Connect{Name: "main"}, last: connectReading{tried: true, ok: true, list: list, topics: map[string][]string{"src-a": {"clicks"}}}},
		{cfg: config.Connect{Name: "silent"}},
	}}
	f := diag.BuildFlow(in, model.NewFamilies(config.Families{}), diag.FlowQuery{Level: diag.LevelTopics})
	f.NameWriters(c.connectWriters())
	got := map[string]*diag.FlowWriters{}
	for _, p := range f.Producers {
		got[p.Name] = p.Writers
	}
	if w := got["orders"]; w == nil || w.Count != 6 || len(w.Items) != 5 || w.Items[0] != (diag.FlowWriter{Connect: "main", Name: "src-a"}) {
		t.Errorf("orders: %+v", w)
	}
	if w := got["clicks"]; w == nil || w.Count != 1 || w.Items[0].Name != "src-a" {
		t.Errorf("clicks, which Connect says a source works on: %+v", w)
	}
	if got["audit"] != nil {
		t.Errorf("audit, which only a sink reads: %+v", got["audit"])
	}
	mute := &Cluster{connects: []*connectCluster{{cfg: config.Connect{Name: "silent"}}}}
	f = diag.BuildFlow(in, model.NewFamilies(config.Families{}), diag.FlowQuery{Level: diag.LevelTopics})
	f.NameWriters(mute.connectWriters())
	for _, p := range f.Producers {
		if p.Writers != nil {
			t.Errorf("%s: %+v from a Connect that was never read", p.Name, p.Writers)
		}
	}
}
