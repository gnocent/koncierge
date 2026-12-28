package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/source"
)

// hist0 is a Friday of ISO week 2026-W44.
var hist0 = time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)

var testRetention = config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}

type henv struct {
	t   *testing.T
	ctx context.Context
	dir string
	clk *clock.Manual
	h   *History
}

func newHEnv(t *testing.T) *henv {
	t.Helper()
	e := &henv{t: t, ctx: context.Background(), dir: t.TempDir(), clk: clock.NewManual(hist0)}
	e.open()
	t.Cleanup(func() { e.h.Close() })
	return e
}

func (e *henv) open() {
	e.t.Helper()
	h, err := OpenHistory(e.ctx, e.dir, "c1", e.clk, testRetention)
	if err != nil {
		e.t.Fatal(err)
	}
	e.h = h
}

// reopen simulates a restart: a new run, later, reading the files.
func (e *henv) reopen() {
	e.t.Helper()
	if err := e.h.Close(); err != nil {
		e.t.Fatal(err)
	}
	e.clk.Advance(time.Millisecond)
	e.open()
}

func (e *henv) ingest(topo *source.Topology, status string) (Capture, []Event) {
	e.t.Helper()
	c, evs, err := e.h.Ingest(e.ctx, topo, status, 250*time.Millisecond)
	if err != nil {
		e.t.Fatalf("ingest at %d: %v", topo.At, err)
	}
	return c, evs
}

// count runs a count(*) query on the file of the week of ms.
func (e *henv) count(ms int64, query string, args ...any) int {
	e.t.Helper()
	d, err := e.h.week(e.ctx, WeekOf(ms), false)
	if err != nil || d == nil {
		e.t.Fatalf("week of %d: %v", ms, err)
	}
	var n int
	if err := d.r.QueryRowContext(e.ctx, query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// clone copies a topology deeply.
func clone(t *source.Topology) *source.Topology {
	b, err := json.Marshal(t)
	if err != nil {
		panic(err)
	}
	var c source.Topology
	if err := json.Unmarshal(b, &c); err != nil {
		panic(err)
	}
	return &c
}

// next copies a topology to the date of the next capture.
func next(t *source.Topology, d time.Duration) *source.Topology {
	c := clone(t)
	c.At += d.Milliseconds()
	return c
}

// baseTopo is 3 racks of 2 brokers (ids 1-6), four topics, two groups.
func baseTopo(at int64) *source.Topology {
	t := &source.Topology{At: at, ClusterID: "kafka-id-1", Quorum: &source.Quorum{LeaderID: 1, LeaderEpoch: 3, Voters: []int32{1, 3, 5}, Observers: []int32{2, 4, 6}}}
	for i := int32(1); i <= 6; i++ {
		letter := string(rune('a' + (i-1)/2))
		t.Brokers = append(t.Brokers, source.Broker{ID: i, Host: "kafka-" + letter, Port: 9091 + (i-1)%2, Rack: "dc-" + letter, Config: map[string]string{"log.dirs": "/data"}})
		t.LogDirs = append(t.LogDirs, source.LogDir{Broker: i, Dir: "/data", Total: 1 << 40, Usable: 1 << 39})
	}
	addTopic(t, "audit-log", "id-audit", 2, nil)
	addTopic(t, "clickstream", "id-click", 4, map[string]string{"retention.ms": "3600000"})
	addTopic(t, "orders", "id-orders", 3, nil)
	t.Topics = append(t.Topics, source.Topic{Name: "__consumer_offsets", ID: "id-co", Internal: true, MinISR: 2,
		Partitions: []source.Partition{{ID: 0, Leader: 2, LeaderEpoch: 1, Replicas: []int32{2, 4, 6}, ISR: []int32{2, 4, 6}}}})
	t.Groups = []source.Group{
		{Name: "billing", State: "Stable", Type: "classic", ProtocolType: "consumer", Protocol: "range", Coordinator: 1,
			Members: []source.Member{{ID: "m1", ClientID: "c", ClientHost: "/10.0.0.1", Assigned: map[string][]int32{"orders": {0, 1}}},
				{ID: "m2", ClientID: "c", ClientHost: "/10.0.0.2", Assigned: map[string][]int32{"orders": {2}}}}},
		{Name: "analytics", State: "Empty", Type: "classic", ProtocolType: "consumer", Coordinator: 3},
	}
	t.Sort()
	fillSizes(t, 1<<30)
	return t
}

func addTopic(t *source.Topology, name, id string, partitions int32, cfg map[string]string) {
	tp := source.Topic{Name: name, ID: id, MinISR: 2, Config: cfg}
	for p := range partitions {
		a := 1 + (p % 6)
		rep := []int32{a, 1 + (a+1)%6, 1 + (a+3)%6}
		tp.Partitions = append(tp.Partitions, source.Partition{ID: p, Leader: a, LeaderEpoch: 1, Replicas: rep, ISR: slices.Clone(rep)})
	}
	t.Topics = append(t.Topics, tp)
}

// fillSizes sets the size of every replica of the topology.
func fillSizes(t *source.Topology, size int64) {
	t.ReplicaSizes = nil
	for _, tp := range t.Topics {
		for _, p := range tp.Partitions {
			for _, b := range p.Replicas {
				t.ReplicaSizes = append(t.ReplicaSizes, source.ReplicaSize{Topic: tp.Name, Partition: p.ID, Broker: b, Size: size})
			}
		}
	}
	t.Sort()
}

// canon gives the part of a topology StateAt must restore exactly.
func canon(t *source.Topology) string {
	c := clone(t)
	c.ReplicaSizes = nil
	c.GroupsIncomplete = false
	c.Sort()
	for i := range c.Topics {
		for j := range c.Topics[i].Partitions {
			p := &c.Topics[i].Partitions[j]
			p.ISR, p.Replicas = orEmpty(p.ISR), orEmpty(p.Replicas)
		}
	}
	c.Brokers, c.Topics, c.Groups, c.LogDirs = emptyToNil(c.Brokers), emptyToNil(c.Topics), emptyToNil(c.Groups), emptyToNil(c.LogDirs)
	b, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		panic(err)
	}
	return string(b)
}

func emptyToNil[T any](v []T) []T {
	if len(v) == 0 {
		return nil
	}
	return v
}

// firstDiff shows where two texts part.
func firstDiff(a, b string) string {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(la) && i < len(lb); i++ {
		if la[i] != lb[i] {
			return fmt.Sprintf("line %d: got %q, want %q", i+1, la[i], lb[i])
		}
	}
	return fmt.Sprintf("lengths %d and %d", len(la), len(lb))
}

// assertState checks that the state at the date of want is want.
func (e *henv) assertState(want *source.Topology) {
	e.t.Helper()
	got, c, err := e.h.StateAt(e.ctx, want.At)
	if err != nil {
		e.t.Fatal(err)
	}
	if got == nil || c == nil {
		e.t.Fatalf("no state at %d", want.At)
	}
	if c.TS != want.At {
		e.t.Fatalf("capture at %d, want %d", c.TS, want.At)
	}
	if a, b := canon(got), canon(want); a != b {
		e.t.Fatalf("state at %d differs: %s", want.At, firstDiff(a, b))
	}
}

func eventTypes(evs []Event) []string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		out = append(out, ev.Type)
	}
	slices.Sort(out)
	return out
}

func wantEvents(t *testing.T, evs []Event, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := eventTypes(evs); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

func eventOf(t *testing.T, evs []Event, typ string) Event {
	t.Helper()
	for _, ev := range evs {
		if ev.Type == typ {
			return ev
		}
	}
	t.Fatalf("no %s in %v", typ, eventTypes(evs))
	return Event{}
}

func TestWeeks(t *testing.T) {
	for _, c := range []struct {
		at   time.Time
		key  string
		from time.Time
	}{
		{hist0, "2026-W44", time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)},
		{time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC), "2026-W44", time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)},
		{time.Date(2026, 10, 25, 23, 59, 59, 0, time.UTC), "2026-W43", time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)},
		{time.Date(2024, 12, 31, 12, 0, 0, 0, time.UTC), "2025-W01", time.Date(2024, 12, 30, 0, 0, 0, 0, time.UTC)},
		{time.Date(2027, 1, 3, 12, 0, 0, 0, time.UTC), "2026-W53", time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)},
	} {
		wk := WeekOf(c.at.UnixMilli())
		if wk.Key != c.key || wk.FromMs != c.from.UnixMilli() || wk.ToMs != c.from.AddDate(0, 0, 7).UnixMilli() {
			t.Errorf("WeekOf(%s) = %+v, want %s from %s", c.at, wk, c.key, c.from)
		}
		var y, w int
		fmt.Sscanf(c.key, "%d-W%d", &y, &w)
		if got := weekOfYear(y, w); got != wk {
			t.Errorf("weekOfYear(%d, %d) = %+v, want %+v", y, w, got, wk)
		}
	}
}

func TestOpenRefusesBadIDs(t *testing.T) {
	for _, id := range []string{"", ".", "..", "a/b", `a\b`} {
		if _, err := OpenHistory(context.Background(), t.TempDir(), id, clock.NewManual(hist0), testRetention); err == nil {
			t.Errorf("id %q accepted", id)
		}
	}
}

func TestFirstCapture(t *testing.T) {
	e := newHEnv(t)
	if topo, c, err := e.h.StateAt(e.ctx, hist0.UnixMilli()); topo != nil || c != nil || err != nil {
		t.Fatalf("empty history: %v %v %v", topo, c, err)
	}
	if c, err := e.h.LastCapture(e.ctx); c != nil || err != nil {
		t.Fatalf("empty history: %v %v", c, err)
	}
	topo := baseTopo(hist0.UnixMilli())
	c, evs := e.ingest(topo, CaptureOK)
	wantEvents(t, evs) // nothing to compare with
	n := topo.Counts()
	if c.ID == 0 || c.TS != topo.At || c.Kind != CaptureFull || c.Status != CaptureOK || c.DurationMs != 250 || c.Brokers != n.Brokers ||
		c.Topics != n.Topics || c.Partitions != n.Partitions || c.Replicas != n.Replicas || c.Groups != n.Groups {
		t.Fatalf("capture %+v, counts %+v", c, n)
	}
	e.assertState(topo)
	path := filepath.Join(e.dir, "clusters", "c1", "2026-W44.db")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	last, err := e.h.LastCapture(e.ctx)
	if err != nil || last == nil || *last != c {
		t.Fatalf("last capture %+v, %v, want %+v", last, err, c)
	}
	if w := e.h.Weeks(); len(w) != 1 || w[0].Key != "2026-W44" || w[0].SizeBytes == 0 {
		t.Fatalf("weeks %+v", w)
	}
}

func TestNoChangeWritesOnlyTheCapture(t *testing.T) {
	e := newHEnv(t)
	topo := baseTopo(hist0.UnixMilli())
	e.ingest(topo, CaptureOK)
	tables := func() map[string]int {
		out := map[string]int{}
		for _, tb := range []string{"broker_iv", "quorum_iv", "topic_iv", "partition_iv", "group_iv", "logdir_metric", "event"} {
			out[tb] = e.count(topo.At, `SELECT count(*) FROM `+tb)
		}
		return out
	}
	before := tables()
	cur := next(topo, 30*time.Second)
	c, evs := e.ingest(cur, CaptureOK)
	wantEvents(t, evs)
	if c.Kind != CaptureProbe {
		t.Fatalf("kind %s", c.Kind)
	}
	for tb, n := range tables() {
		if n != before[tb] {
			t.Errorf("%s: %d rows, was %d", tb, n, before[tb])
		}
	}
	if n := e.count(topo.At, `SELECT count(*) FROM capture`); n != 2 {
		t.Fatalf("%d captures", n)
	}
	e.assertState(cur)
	e.assertState(topo)
}

func TestFirstCaptureOfTheHourIsFull(t *testing.T) {
	e := newHEnv(t)
	topo := baseTopo(hist0.UnixMilli())
	topo.LogDirs, topo.ReplicaSizes = nil, nil // no hourly metric either
	e.ingest(topo, CaptureOK)
	topo = next(topo, 30*time.Second)
	if c, _ := e.ingest(topo, CaptureOK); c.Kind != CaptureProbe {
		t.Fatalf("kind %s", c.Kind)
	}
	topo = next(topo, time.Hour)
	if c, _ := e.ingest(topo, CaptureOK); c.Kind != CaptureFull {
		t.Fatalf("kind %s", c.Kind)
	}
}

// wantCounts checks that a capture reports the counters of the topology.
func wantCounts(t *testing.T, c Capture, topo *source.Topology) {
	t.Helper()
	n := topo.Counts()
	if c.Brokers != n.Brokers || c.Topics != n.Topics || c.Partitions != n.Partitions || c.Replicas != n.Replicas || c.Offline != n.Offline ||
		c.UnderReplicated != n.UnderReplicated || c.UnderMinISR != n.UnderMinISR || c.Groups != n.Groups {
		t.Fatalf("capture %+v, counts %+v", c, n)
	}
}

func TestChanges(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	seen := []*source.Topology{cur}
	step := func(change func(t *source.Topology), want ...string) []Event {
		t.Helper()
		prev := cur.At
		cur = next(cur, 30*time.Second)
		change(cur)
		cur.Sort()
		fillSizes(cur, 1<<30)
		c, evs := e.ingest(cur, CaptureOK)
		wantCounts(t, c, cur)
		wantEvents(t, evs, want...)
		for _, ev := range evs {
			if ev.ID == 0 || ev.TsLo != prev || ev.TsHi != cur.At || len(ev.Details) == 0 || ev.Subject == "" {
				t.Fatalf("event %+v", ev)
			}
		}
		e.assertState(cur)
		seen = append(seen, cur)
		return evs
	}

	// A broker leaves: leaders move, ISR shrink, then it comes back.
	var saved source.Broker
	evs := step(func(t *source.Topology) {
		saved = *t.Broker(1)
		t.Brokers = slices.DeleteFunc(t.Brokers, func(b source.Broker) bool { return b.ID == 1 })
		t.LogDirs = slices.DeleteFunc(t.LogDirs, func(d source.LogDir) bool { return d.Broker == 1 })
		o := t.Topic("orders")
		o.Partitions[0].Leader, o.Partitions[0].LeaderEpoch = 3, 2
		o.Partitions[0].ISR = []int32{3, 5}
	}, EvBrokerLeft, EvLeaderChanged, EvISRShrunk)
	if ev := eventOf(t, evs, EvBrokerLeft); ev.Subject != "1" || ev.Severity != SevWarn {
		t.Fatalf("%+v", ev)
	}
	if ev := eventOf(t, evs, EvLeaderChanged); ev.Subject != "orders/0" || string(ev.Details) != `{"epoch":2,"from":1,"to":3}` {
		t.Fatalf("%+v %s", ev, ev.Details)
	}
	if ev := eventOf(t, evs, EvISRShrunk); string(ev.Details) != `{"isr":[3,5],"removed":[1]}` {
		t.Fatalf("%s", ev.Details)
	}
	evs = step(func(t *source.Topology) {
		t.Brokers = append(t.Brokers, saved)
		t.LogDirs = append(t.LogDirs, source.LogDir{Broker: 1, Dir: "/data", Total: 1 << 40, Usable: 1 << 39})
		t.Topic("orders").Partitions[0].ISR = []int32{3, 5, 1}
	}, EvBrokerJoined, EvISRExpanded)
	if ev := eventOf(t, evs, EvBrokerJoined); ev.Subject != "1" {
		t.Fatalf("%+v", ev)
	}

	// A partition goes offline, then online.
	evs = step(func(t *source.Topology) {
		p := &t.Topic("audit-log").Partitions[1]
		p.Leader, p.ISR, p.Offline = -1, []int32{}, []int32{2, 4, 6}
	}, EvPartitionOffline, EvISRShrunk)
	if ev := eventOf(t, evs, EvPartitionOffline); ev.Severity != SevSevere || ev.Subject != "audit-log/1" {
		t.Fatalf("%+v", ev)
	}
	step(func(t *source.Topology) {
		p := &t.Topic("audit-log").Partitions[1]
		p.Leader, p.LeaderEpoch, p.ISR, p.Offline = 2, 5, []int32{2}, nil
	}, EvPartitionOnline, EvISRExpanded)

	// Topics.
	step(func(t *source.Topology) { addTopic(t, "fresh", "id-fresh", 2, nil) }, EvTopicCreated)
	step(func(t *source.Topology) {
		addPartition(t.Topic("fresh"))
	}, EvPartitionsAdded)
	evs = step(func(t *source.Topology) {
		tp := t.Topic("clickstream")
		tp.Config = map[string]string{"retention.ms": "60000", "cleanup.policy": "compact"}
		tp.MinISR = 1
	}, EvTopicConfigChanged)
	if ev := eventOf(t, evs, EvTopicConfigChanged); !strings.Contains(string(ev.Details), `"from":"3600000"`) || !strings.Contains(string(ev.Details), `"min_isr":1`) {
		t.Fatalf("%s", ev.Details)
	}
	evs = step(func(t *source.Topology) {
		t.Topics = slices.DeleteFunc(t.Topics, func(tp source.Topic) bool { return tp.Name == "fresh" })
	}, EvTopicDeleted)
	if ev := eventOf(t, evs, EvTopicDeleted); ev.Severity != SevWarn || ev.Subject != "fresh" {
		t.Fatalf("%+v", ev)
	}

	// Same name, new id: the topic was deleted and created between two captures.
	step(func(t *source.Topology) {
		tp := t.Topic("audit-log")
		tp.ID = "id-audit-2"
		tp.Partitions = tp.Partitions[:1]
		tp.Partitions[0].Leader = 3
	}, EvTopicDeleted, EvTopicCreated)

	// Reassignment.
	evs = step(func(t *source.Topology) {
		p := &t.Topic("orders").Partitions[1]
		p.Replicas = []int32{2, 4, 6, 1}
	}, EvReplicasChanged)
	if ev := eventOf(t, evs, EvReplicasChanged); ev.Subject != "orders/1" {
		t.Fatalf("%+v", ev)
	}

	// Groups.
	evs = step(func(t *source.Topology) {
		g := t.Group("billing")
		g.State = "PreparingRebalance"
		g.Members = []source.Member{g.Members[0], {ID: "m3", ClientID: "c", ClientHost: "/10.0.0.3"}}
	}, EvGroupStateChanged, EvGroupMembersChanged)
	if ev := eventOf(t, evs, EvGroupMembersChanged); string(ev.Details) != `{"from":2,"joined":["m3"],"left":["m2"],"to":2}` {
		t.Fatalf("%s", ev.Details)
	}
	step(func(t *source.Topology) { t.Group("analytics").Coordinator = 5 })
	step(func(t *source.Topology) {
		t.Groups = slices.DeleteFunc(t.Groups, func(g source.Group) bool { return g.Name == "analytics" })
	}, EvGroupDeleted)

	// Quorum.
	evs = step(func(t *source.Topology) {
		t.Quorum.LeaderID, t.Quorum.LeaderEpoch = 3, 4
	}, EvQuorumLeaderChanged)
	if ev := eventOf(t, evs, EvQuorumLeaderChanged); ev.Subject != "c1" {
		t.Fatalf("%+v", ev)
	}
	step(func(t *source.Topology) { t.Quorum = nil })

	// A broker changing its port is no event, but a new interval.
	step(func(t *source.Topology) { t.Broker(2).Port = 19092 })

	// Every past capture still gives what it read.
	for _, s := range seen {
		e.assertState(s)
	}
	// And the mirror survives a restart: nothing is found to have changed.
	e.reopen()
	e.clk.Advance(time.Minute)
	_, evs = e.ingest(next(cur, time.Minute), CaptureOK)
	wantEvents(t, evs)
	for _, s := range seen {
		e.assertState(s)
	}
}

func addPartition(tp *source.Topic) {
	p := tp.Partitions[len(tp.Partitions)-1]
	p.ID++
	p.Replicas, p.ISR = slices.Clone(p.Replicas), slices.Clone(p.ISR)
	tp.Partitions = append(tp.Partitions, p)
}

// A configuration not read is not one emptied: no event, and the last one stands.
func TestConfigNotReadIsNoChange(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	lost := next(cur, 30*time.Second)
	tp := lost.Topic("clickstream")
	tp.Config, tp.MinISR, tp.ConfigUnread = nil, 0, true
	if _, evs := e.ingest(lost, CaptureOK); len(evs) != 0 {
		t.Errorf("not read: %+v", evs)
	}
	if _, evs := e.ingest(next(cur, time.Minute), CaptureOK); len(evs) != 0 {
		t.Errorf("read again: %+v", evs)
	}
}

// Not read at its first capture, a topic gets its configuration without an event.
func TestFirstConfigOfATopicIsNoChange(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	fresh := next(cur, 30*time.Second)
	addTopic(fresh, "fresh", "id-fresh", 1, nil)
	fresh.Sort()
	read := next(fresh, 30*time.Second)
	fresh.Topic("fresh").ConfigUnread = true
	fresh.Topic("fresh").MinISR = 0
	read.Topic("fresh").MinISR = 2
	e.ingest(fresh, CaptureOK)
	if _, evs := e.ingest(read, CaptureOK); len(evs) != 0 {
		t.Errorf("first read: %+v", evs)
	}
	later := next(read, 30*time.Second)
	later.Topic("fresh").MinISR = 3
	if _, evs := e.ingest(later, CaptureOK); len(evs) != 1 || evs[0].Type != EvTopicConfigChanged {
		t.Errorf("a real change: %+v", evs)
	}
}

// The configurations are read at their own pace, 10 minutes apart at 25,000
// topics: a change is older than the last capture.
func TestConfigChangeDatesFromItsLastReading(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	cur.Config.At = cur.At
	e.ingest(cur, CaptureOK)
	e.ingest(next(cur, 30*time.Second), CaptureOK)
	changed := next(cur, time.Minute)
	changed.Config.At = changed.At
	changed.Topic("clickstream").Config["retention.ms"] = "1"
	changed.Brokers[0].Config["log.dirs"] = "/other"
	_, evs := e.ingest(changed, CaptureOK)
	if len(evs) != 2 {
		t.Fatalf("events: %+v", evs)
	}
	for _, ev := range evs {
		if ev.TsLo != cur.At {
			t.Errorf("%s from %d, read at %d", ev.Type, ev.TsLo, cur.At)
		}
	}
}

func TestFailedThenRecovery(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	failAt := cur.At + 30_000
	if err := e.h.RecordFailure(e.ctx, failAt, errors.New("metadata: no broker")); err != nil {
		t.Fatal(err)
	}
	// Nothing is closed, the state is still the last one read.
	if n := e.count(cur.At, `SELECT count(*) FROM broker_iv WHERE valid_to IS NOT NULL`); n != 0 {
		t.Fatalf("%d brokers closed", n)
	}
	got, c, err := e.h.StateAt(e.ctx, failAt+1000)
	if err != nil || c == nil || c.TS != cur.At {
		t.Fatalf("capture %+v, %v", c, err)
	}
	if a, b := canon(got), canon(cur); a != b {
		t.Fatal(firstDiff(a, b))
	}
	last, err := e.h.LastCapture(e.ctx)
	if err != nil || last.Status != CaptureFailed || last.Kind != CaptureProbe || last.Error != "metadata: no broker" {
		t.Fatalf("%+v, %v", last, err)
	}
	evs, _, err := e.h.Events(e.ctx, 0, failAt, []string{EvCaptureFailed}, 10, nil)
	if err != nil || len(evs) != 1 || evs[0].TsLo != cur.At || evs[0].Subject != "c1" {
		t.Fatalf("%+v, %v", evs, err)
	}
	// The changes found afterwards go back to the last capture that read the cluster.
	cur = next(cur, time.Minute)
	cur.Topic("orders").Partitions[0].Leader = 5
	_, got2 := e.ingest(cur, CaptureOK)
	wantEvents(t, got2, EvLeaderChanged)
	if got2[0].TsLo != cur.At-60_000 {
		t.Fatalf("ts_lo %d", got2[0].TsLo)
	}
	e.assertState(cur)
}

func TestFailureBeforeAnyCapture(t *testing.T) {
	e := newHEnv(t)
	at := hist0.UnixMilli()
	if err := e.h.RecordFailure(e.ctx, at, nil); err != nil {
		t.Fatal(err)
	}
	if topo, c, err := e.h.StateAt(e.ctx, at+1); topo != nil || c != nil || err != nil {
		t.Fatalf("%v %v %v", topo, c, err)
	}
	e.reopen()
	topo := baseTopo(at + 30_000)
	_, evs := e.ingest(topo, CaptureOK)
	wantEvents(t, evs) // still the first reading
	e.assertState(topo)
}

func TestPartialClosesBrokersNotGroups(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	cur = next(cur, 30*time.Second)
	cur.Brokers = slices.DeleteFunc(cur.Brokers, func(b source.Broker) bool { return b.ID == 6 })
	cur.Groups = cur.Groups[:0]
	cur.GroupsIncomplete = true
	cur.Errors = []string{"groups: coordinator 6 unreachable"}
	_, evs := e.ingest(cur, CapturePartial)
	wantEvents(t, evs, EvBrokerLeft, EvCapturePartial)
	got, _, err := e.h.StateAt(e.ctx, cur.At)
	if err != nil {
		t.Fatal(err)
	}
	if got.Broker(6) != nil {
		t.Fatal("broker 6 still in the state")
	}
	if got.Group("billing") == nil || got.Group("analytics") == nil {
		t.Fatalf("groups %v", got.GroupNames())
	}
}

func TestPartialRule(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)

	// A broker in less, a topic in less, a coordinator that did not answer:
	// the metadata is complete, the groups are not.
	cur = next(cur, 30*time.Second)
	cur.Brokers = slices.DeleteFunc(cur.Brokers, func(b source.Broker) bool { return b.ID == 6 })
	cur.Topics = slices.DeleteFunc(cur.Topics, func(tp source.Topic) bool { return tp.Name == "audit-log" })
	cur.Groups = nil
	cur.GroupsIncomplete = true
	cur.LogDirs = cur.LogDirs[:2]
	cur.ReplicaSizes = cur.ReplicaSizes[:3]
	cur.Quorum = nil
	cur.Errors = []string{"groups: coordinator 6 did not answer", "quorum: timeout"}
	c, evs := e.ingest(cur, CapturePartial)
	wantEvents(t, evs, EvBrokerLeft, EvTopicDeleted, EvCapturePartial)
	if ev := eventOf(t, evs, EvBrokerLeft); ev.Subject != "6" {
		t.Fatalf("%+v", ev)
	}
	if c.Status != CapturePartial || c.Brokers != 5 || c.Groups != 2 || c.Topics != 3 || c.Error == "" {
		t.Fatalf("%+v", c)
	}
	got, gc, err := e.h.StateAt(e.ctx, cur.At)
	if err != nil {
		t.Fatal(err)
	}
	if got.Broker(6) != nil || got.Topic("audit-log") != nil {
		t.Fatalf("broker or topic still there: %v", got.TopicNames())
	}
	if got.Group("billing") == nil || got.Group("analytics") == nil {
		t.Fatalf("groups %v", got.GroupNames())
	}
	if got.Quorum == nil {
		t.Fatal("quorum closed by a partial capture")
	}
	if len(got.LogDirs) != 5 { // the broker in less
		t.Fatalf("%d log dirs", len(got.LogDirs))
	}
	if !slices.Equal(got.Errors, cur.Errors) || gc.Error == "" {
		t.Fatalf("errors %v", got.Errors)
	}
	before := e.count(cur.At, `SELECT count(*) FROM replica_size`)
	if before != len(baseTopo(cur.At).ReplicaSizes) {
		t.Fatalf("%d replica sizes kept", before)
	}

	// The next complete capture settles it.
	cur = next(cur, 30*time.Second)
	cur.GroupsIncomplete = false
	cur.Errors = nil
	cur.Groups = cur.Groups[:0]
	fillSizes(cur, 1<<30)
	_, evs = e.ingest(cur, CaptureOK)
	wantEvents(t, evs, EvGroupDeleted, EvGroupDeleted)
	got, _, err = e.h.StateAt(e.ctx, cur.At)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 0 || got.Quorum != nil {
		t.Fatalf("groups %v, quorum %v", got.GroupNames(), got.Quorum)
	}
	if n := e.count(cur.At, `SELECT count(*) FROM replica_size`); n != len(cur.ReplicaSizes) {
		t.Fatalf("%d replica sizes, want %d", n, len(cur.ReplicaSizes))
	}
}

func TestPartialKeepsUnreadTopicsAndGroups(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	wantTopic := *cur.Topic("orders")

	cur = next(cur, 30*time.Second)
	tp := cur.Topic("orders")
	tp.Err, tp.Partitions = "UNKNOWN_SERVER_ERROR", nil
	g := cur.Group("billing") // listed, but its coordinator did not describe it
	g.ProtocolType, g.Protocol, g.Members = "", "", nil
	cur.GroupsIncomplete = true
	cur.Errors = []string{"members: coordinator 1"}
	_, evs := e.ingest(cur, CapturePartial)
	wantEvents(t, evs, EvCapturePartial)
	got, _, err := e.h.StateAt(e.ctx, cur.At)
	if err != nil {
		t.Fatal(err)
	}
	if tp := got.Topic("orders"); len(tp.Partitions) != len(wantTopic.Partitions) {
		t.Fatalf("orders %+v", tp)
	}
	if g := got.Group("billing"); len(g.Members) != 2 || g.Protocol != "range" {
		t.Fatalf("billing %+v", g)
	}

	// A topic in error is not deleted by an ok capture either.
	cur = next(cur, 30*time.Second)
	cur.Topic("orders").Err = "UNKNOWN_SERVER_ERROR"
	_, evs = e.ingest(cur, CaptureOK)
	wantEvents(t, evs)
}

func TestWeekChange(t *testing.T) {
	e := newHEnv(t)
	monday := time.Date(2026, 11, 2, 0, 0, 30, 0, time.UTC)
	cur := baseTopo(monday.Add(-time.Minute).UnixMilli())
	e.ingest(cur, CaptureOK)
	old := cur
	since := cur.At

	cur = next(cur, time.Minute)
	if c, evs := e.ingest(cur, CaptureOK); c.Kind != CaptureFull || len(evs) != 0 {
		t.Fatalf("%+v %v", c, evs)
	}
	if w := e.h.Weeks(); len(w) != 2 || w[1].Key != "2026-W45" {
		t.Fatalf("weeks %+v", w)
	}
	// The keyframe keeps the original starts: the file reads alone.
	if n := e.count(cur.At, `SELECT count(*) FROM partition_iv WHERE valid_from = ? AND valid_to IS NULL`, since); n != 10 {
		t.Fatalf("%d partitions in the keyframe", n)
	}
	if n := e.count(cur.At, `SELECT count(*) FROM replica_size`); n != len(cur.ReplicaSizes) {
		t.Fatalf("%d replicas in the keyframe", n)
	}
	if n := e.count(cur.At, `SELECT count(*) FROM logdir_metric`); n != 6 {
		t.Fatalf("%d log dirs in the keyframe", n)
	}
	e.assertState(old)
	e.assertState(cur)

	// A change after the keyframe closes the copy, and the old file does not move.
	cur = next(cur, 30*time.Second)
	cur.Topic("orders").Partitions[2].Leader = 5
	_, evs := e.ingest(cur, CaptureOK)
	wantEvents(t, evs, EvLeaderChanged)
	e.assertState(old)
	e.assertState(cur)
	if n := e.count(old.At, `SELECT count(*) FROM partition_iv WHERE valid_to IS NOT NULL`); n != 0 {
		t.Fatalf("%d intervals closed in the old file", n)
	}

	// The new week survives alone.
	e.reopen()
	cur = next(cur, 30*time.Second)
	_, evs = e.ingest(cur, CaptureOK)
	wantEvents(t, evs)
	if err := e.h.deleteWeek(WeekOf(old.At)); err != nil {
		t.Fatal(err)
	}
	e.h.states.clear()
	e.assertState(cur)
}

func TestWeekChangeOnAFailure(t *testing.T) {
	e := newHEnv(t)
	monday := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	cur := baseTopo(monday.Add(-time.Minute).UnixMilli())
	e.ingest(cur, CaptureOK)
	failAt := monday.Add(time.Minute).UnixMilli()
	if err := e.h.RecordFailure(e.ctx, failAt, errors.New("down")); err != nil {
		t.Fatal(err)
	}
	if n := e.count(failAt, `SELECT count(*) FROM partition_iv`); n != 10 {
		t.Fatalf("%d partitions in the keyframe", n)
	}
	// The last reading is in the week before.
	got, c, err := e.h.StateAt(e.ctx, failAt)
	if err != nil || c == nil || c.TS != cur.At {
		t.Fatalf("%+v, %v", c, err)
	}
	if a, b := canon(got), canon(cur); a != b {
		t.Fatal(firstDiff(a, b))
	}
	e.reopen()
	cur = next(cur, 5*time.Minute)
	cur.Topic("orders").Partitions[0].Leader = 5
	_, evs := e.ingest(cur, CaptureOK)
	wantEvents(t, evs, EvLeaderChanged)
	e.assertState(cur)
}

func TestKeyframeForgetsStaleLogDirs(t *testing.T) {
	e := newHEnv(t)
	monday := time.Date(2026, 11, 2, 0, 0, 30, 0, time.UTC)
	cur := baseTopo(monday.Add(-3 * time.Hour).UnixMilli())
	e.ingest(cur, CaptureOK)
	cur = next(cur, 2*time.Hour+30*time.Minute) // refreshes all but one
	cur.LogDirs = cur.LogDirs[1:]
	cur.Brokers = cur.Brokers[1:]
	cur.Topics = cur.Topics[:0]
	cur.ReplicaSizes = nil
	e.ingest(cur, CaptureOK)
	cur = next(cur, 31*time.Minute)
	e.ingest(cur, CaptureOK)
	if n := e.count(cur.At, `SELECT count(*) FROM logdir_metric WHERE broker = 1`); n != 0 {
		t.Fatalf("%d rows of the broker gone", n)
	}
	if n := e.count(cur.At, `SELECT count(*) FROM logdir_metric WHERE broker = 2`); n != 1 {
		t.Fatalf("%d rows of a live broker", n)
	}
}

func TestReplicaSizeDeadBand(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	cur.Topics = cur.Topics[:1]
	cur.Topics[0].Partitions = cur.Topics[0].Partitions[:1]
	fillSizes(cur, 1000)
	e.ingest(cur, CaptureOK)
	size := func(broker int32) (int64, int64) {
		d, _ := e.h.week(e.ctx, WeekOf(cur.At), false)
		var s, ts int64
		k := cur.ReplicaSizes[0]
		if err := d.r.QueryRowContext(e.ctx, `SELECT size, ts FROM replica_size WHERE topic = ? AND partition = ? AND broker = ?`, k.Topic, k.Partition, broker).Scan(&s, &ts); err != nil {
			t.Fatal(err)
		}
		return s, ts
	}
	b0 := cur.ReplicaSizes[0].Broker

	// Within 5 %: not rewritten, even step by step.
	first := cur.At
	for _, v := range []int64{1020, 1040, 1050} {
		cur = next(cur, 30*time.Second)
		cur.ReplicaSizes[0].Size = v
		if c, _ := e.ingest(cur, CaptureOK); c.Kind != CaptureProbe {
			t.Fatalf("%d rewritten: %+v", v, c)
		}
	}
	if s, ts := size(b0); s != 1000 || ts != first {
		t.Fatalf("size %d at %d", s, ts)
	}
	// Past 5 % of what was written, the drift is written.
	cur = next(cur, 30*time.Second)
	cur.ReplicaSizes[0].Size = 1051
	e.ingest(cur, CaptureOK)
	if s, ts := size(b0); s != 1051 || ts != cur.At {
		t.Fatalf("size %d at %d", s, ts)
	}
	// Downwards too.
	cur = next(cur, 30*time.Second)
	cur.ReplicaSizes[0].Size = 900
	e.ingest(cur, CaptureOK)
	if s, _ := size(b0); s != 900 {
		t.Fatalf("size %d", s)
	}
	// A new replica at once, one gone at once, and an empty list says nothing.
	cur = next(cur, 30*time.Second)
	cur.ReplicaSizes[1].Broker = 99
	cur.Sort()
	e.ingest(cur, CaptureOK)
	if s, _ := size(99); s != 1000 {
		t.Fatalf("size %d", s)
	}
	if n := e.count(cur.At, `SELECT count(*) FROM replica_size`); n != 3 {
		t.Fatalf("%d rows", n)
	}
	cur = next(cur, 30*time.Second)
	cur.ReplicaSizes = nil
	e.ingest(cur, CaptureOK)
	if n := e.count(cur.At, `SELECT count(*) FROM replica_size`); n != 3 {
		t.Fatalf("%d rows", n)
	}
}

func TestStateAtReplicaSizes(t *testing.T) {
	e := newHEnv(t)
	a := baseTopo(hist0.UnixMilli())
	e.ingest(a, CaptureOK)
	got, _, err := e.h.StateAt(e.ctx, a.At)
	if err != nil || len(got.ReplicaSizes) != len(a.ReplicaSizes) {
		t.Fatalf("%d sizes, %v", len(got.ReplicaSizes), err)
	}
	// After the last capture: the same state, with its sizes.
	got, c, err := e.h.StateAt(e.ctx, a.At+3600_000)
	if err != nil || c.TS != a.At || len(got.ReplicaSizes) == 0 {
		t.Fatalf("%+v, %d sizes, %v", c, len(got.ReplicaSizes), err)
	}
	b := next(a, 30*time.Second)
	e.ingest(b, CaptureOK)
	// A failed capture later on does not make the last reading any older.
	if err := e.h.RecordFailure(e.ctx, b.At+30_000, errors.New("down")); err != nil {
		t.Fatal(err)
	}
	got, _, err = e.h.StateAt(e.ctx, a.At) // cached with its sizes, no longer the latest
	if err != nil || len(got.ReplicaSizes) != 0 {
		t.Fatalf("%d sizes for an old capture, %v", len(got.ReplicaSizes), err)
	}
	got, c, err = e.h.StateAt(e.ctx, b.At+60_000)
	if err != nil || c.TS != b.At || len(got.ReplicaSizes) == 0 {
		t.Fatalf("%+v, %d sizes, %v", c, len(got.ReplicaSizes), err)
	}
	if topo, c, err := e.h.StateAt(e.ctx, a.At-1); topo != nil || c != nil || err != nil {
		t.Fatalf("before the first capture: %v %v %v", topo, c, err)
	}
}

// logDirPoint is one row of logdir_metric: -1 for what the broker does not
// report.
type logDirPoint struct {
	TS                  int64
	Dir                 string
	Total, Usable, Used int64
}

// logDirPoints reads the measures of a broker in [from, to], by date, from the
// file of the week of from.
func (e *henv) logDirPoints(broker int32, from, to int64) ([]logDirPoint, error) {
	e.t.Helper()
	d, err := e.h.week(e.ctx, WeekOf(from), false)
	if err != nil || d == nil {
		e.t.Fatalf("week of %d: %v", from, err)
	}
	var out []logDirPoint
	err = queryRows(e.ctx, d.r, `SELECT ts, dir, total, usable, used FROM logdir_metric WHERE broker = ? AND ts >= ? AND ts <= ? ORDER BY ts, dir`,
		[]any{broker, from, to}, func(r *sql.Rows) error {
			var p logDirPoint
			var total, usable, used sql.NullInt64
			if err := r.Scan(&p.TS, &p.Dir, &total, &usable, &used); err != nil {
				return err
			}
			p.Total, p.Usable, p.Used = orNeg(total), orNeg(usable), orNeg(used)
			out = append(out, p)
			return nil
		})
	return out, err
}

func TestLogDirsDeadBandAndHistory(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	t0 := cur.At
	e.ingest(cur, CaptureOK)
	used := func(t *source.Topology, v int64) {
		t.LogDirs[0].Usable = t.LogDirs[0].Total - v
	}
	base := cur.LogDirs[0].Total - cur.LogDirs[0].Usable

	// Within the dead band: nothing.
	cur = next(cur, time.Minute)
	used(cur, base+base/100)
	if c, _ := e.ingest(cur, CaptureOK); c.Kind != CaptureProbe {
		t.Fatalf("%+v", c)
	}
	// Past it: a row. Then the last measure holds, and StateAt gives it.
	cur = next(cur, time.Minute)
	used(cur, base+base/10)
	e.ingest(cur, CaptureOK)
	e.assertState(cur)
	cur = next(cur, time.Minute)
	e.ingest(cur, CaptureOK)
	e.assertState(cur)
	got, _, err := e.h.StateAt(e.ctx, t0+1000)
	if err != nil || got.LogDirs[0].Usable != got.LogDirs[0].Total-base {
		t.Fatalf("%+v, %v", got.LogDirs[0], err)
	}
	// After an hour, a row even without a change.
	cur = next(cur, time.Hour)
	e.ingest(cur, CaptureOK)
	pts, err := e.logDirPoints(1, t0, cur.At)
	if err != nil || len(pts) != 3 {
		t.Fatalf("%+v, %v", pts, err)
	}
	if pts[0].TS != t0 || pts[0].Used != base || pts[0].Dir != "/data" || pts[1].TS != t0+120_000 || pts[2].TS != cur.At {
		t.Fatalf("%+v", pts)
	}
	// Totals not reported.
	cur = next(cur, time.Minute)
	cur.LogDirs[1].Total, cur.LogDirs[1].Usable = -1, -1
	e.ingest(cur, CaptureOK)
	e.assertState(cur)
	pts, err = e.logDirPoints(2, cur.At, cur.At)
	if err != nil || len(pts) != 1 || pts[0].Total != -1 || pts[0].Used != -1 {
		t.Fatalf("%+v, %v", pts, err)
	}
}

func TestTimeline(t *testing.T) {
	e := newHEnv(t)
	from := time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC).UnixMilli()
	min10 := int64(600_000)
	cur := baseTopo(from + 1000)
	e.ingest(cur, CaptureOK) // slot 0: green

	cur = next(cur, 10*time.Minute) // slot 1: under-replicated
	cur.Topic("orders").Partitions[0].ISR = []int32{1, 3}
	e.ingest(cur, CaptureOK)

	cur = next(cur, 10*time.Minute) // slot 2: partial on an otherwise healthy cluster
	cur.Topic("orders").Partitions[0].ISR = cur.Topic("orders").Partitions[0].Replicas
	cur.Errors = []string{"log dirs"}
	e.ingest(cur, CapturePartial)

	cur = next(cur, 10*time.Minute) // slot 3: offline
	cur.Errors = nil
	p := &cur.Topic("audit-log").Partitions[0]
	p.Leader, p.ISR, p.Offline = -1, []int32{}, []int32{1}
	e.ingest(cur, CaptureOK)

	cur = next(cur, 10*time.Minute) // slot 4: back, green but for a failure in the same slot
	p = &cur.Topic("audit-log").Partitions[0]
	p.Leader, p.ISR, p.Offline = 1, p.Replicas, nil
	e.ingest(cur, CaptureOK)
	if err := e.h.RecordFailure(e.ctx, cur.At+1000, errors.New("down")); err != nil {
		t.Fatal(err)
	}

	cur = next(cur, 10*time.Minute) // slot 5: green
	e.ingest(cur, CaptureOK)

	cur = next(cur, 30*time.Minute) // slot 8: green; 6 and 7 are a hole
	e.ingest(cur, CaptureOK)

	got, err := e.h.Timeline(e.ctx, from, from+10*min10, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 {
		t.Fatalf("%d buckets", len(got))
	}
	status := func(b Bucket) string {
		if b.Unknown {
			return "?"
		}
		return b.Status[:1]
	}
	var s strings.Builder
	for i, b := range got {
		if b.From != from+int64(i)*min10 || b.To != b.From+min10 {
			t.Fatalf("bucket %d: %+v", i, b)
		}
		s.WriteString(status(b))
	}
	// Slot 6 keeps slot 5 for nothing: the bucket ends 10 min after the last capture.
	if s.String() != "gyyrrg??g?" {
		t.Fatalf("band %s", s.String())
	}
	if got[3].Severe != 1 || got[3].Events != 2 || got[4].Events != 3 || got[1].Events != 1 || got[0].Events != 0 {
		t.Fatalf("%+v", got)
	}

	// Slots narrower than the period keep the status of the last capture.
	got, err = e.h.Timeline(e.ctx, from+1000, from+1000+4*60_000, 4)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range got {
		if b.Unknown || b.Status != statusGreen {
			t.Fatalf("%+v", got)
		}
	}
	// So does a window that starts after a capture.
	got, err = e.h.Timeline(e.ctx, from+min10+2000, from+min10+62_000, 1)
	if err != nil || got[0].Status != statusYellow || got[0].Unknown {
		t.Fatalf("%+v, %v", got, err)
	}
	// A wide slot without any capture says nothing, however recent the last.
	got, err = e.h.Timeline(e.ctx, from+1001, from+1001+time.Hour.Milliseconds(), 1)
	if err != nil || got[0].Unknown {
		t.Fatalf("%+v, %v", got, err) // this one holds captures
	}
	got, err = e.h.Timeline(e.ctx, cur.At+1, cur.At+1+time.Hour.Milliseconds(), 1)
	if err != nil || !got[0].Unknown {
		t.Fatalf("%+v, %v", got, err)
	}
	// Before the history, and after it: unknown.
	got, err = e.h.Timeline(e.ctx, from-min10, from, 1)
	if err != nil || !got[0].Unknown || got[0].Status != "" {
		t.Fatalf("%+v, %v", got, err)
	}
	got, err = e.h.Timeline(e.ctx, cur.At+time.Hour.Milliseconds(), cur.At+2*time.Hour.Milliseconds(), 1)
	if err != nil || !got[0].Unknown {
		t.Fatalf("%+v, %v", got, err)
	}
	if got, err := e.h.Timeline(e.ctx, 10, 5, 3); got != nil || err != nil {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestTimelineAcrossWeeks(t *testing.T) {
	e := newHEnv(t)
	monday := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC).UnixMilli()
	cur := baseTopo(monday - 60_000)
	e.ingest(cur, CaptureOK)
	cur = next(cur, 2*time.Minute)
	cur.Topic("orders").Partitions[0].ISR = []int32{1}
	e.ingest(cur, CaptureOK)
	got, err := e.h.Timeline(e.ctx, monday-300_000, monday+300_000, 1)
	if err != nil || got[0].Status != statusYellow || got[0].Events != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestEventsPagination(t *testing.T) {
	e := newHEnv(t)
	monday := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC).UnixMilli()
	cur := baseTopo(monday - 120_000)
	for i := range 40 {
		cur.Topics = append(cur.Topics, source.Topic{Name: fmt.Sprintf("t%02d", i), ID: fmt.Sprintf("id%d", i), Partitions: []source.Partition{
			{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}}})
	}
	cur.Sort()
	e.ingest(cur, CaptureOK)
	// 40 events at one date, then a week later 40 more at one date: ids
	// start again in the new file and overlap.
	flip := func(leader int32) {
		cur = next(cur, 60*time.Second)
		for i := range cur.Topics {
			if strings.HasPrefix(cur.Topics[i].Name, "t") {
				cur.Topics[i].Partitions[0].Leader = leader
			}
		}
		_, evs := e.ingest(cur, CaptureOK)
		if len(evs) != 40 {
			t.Fatalf("%d events", len(evs))
		}
	}
	flip(2)
	firstAt := cur.At
	cur = next(cur, 2*time.Minute)
	flip(1)
	if e.count(firstAt, `SELECT min(id) FROM event`) != e.count(cur.At, `SELECT min(id) FROM event`) {
		t.Fatal("the ids should overlap between the two weeks")
	}

	seen := map[string]bool{}
	var cursor *EventCursor
	prev := Event{TsHi: 1 << 62, ID: 1 << 62}
	pages := 0
	for {
		page, nxt, err := e.h.Events(e.ctx, 0, cur.At, nil, 17, cursor)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, ev := range page {
			if ev.TsHi > prev.TsHi || (ev.TsHi == prev.TsHi && ev.ID >= prev.ID) {
				t.Fatalf("order: %+v after %+v", ev, prev)
			}
			prev = ev
			k := fmt.Sprintf("%d/%d", ev.TsHi, ev.ID)
			if seen[k] {
				t.Fatalf("seen twice: %s", k)
			}
			seen[k] = true
		}
		if nxt == nil {
			break
		}
		if len(page) != 17 {
			t.Fatalf("page of %d", len(page))
		}
		cursor = nxt
	}
	if len(seen) != 80 || pages != 5 {
		t.Fatalf("%d events in %d pages", len(seen), pages)
	}
	// An exact page leaves no cursor behind.
	page, nxt, err := e.h.Events(e.ctx, 0, cur.At, nil, 80, nil)
	if err != nil || len(page) != 80 || nxt != nil {
		t.Fatalf("%d, %v, %v", len(page), nxt, err)
	}
	// Filters and window.
	page, nxt, err = e.h.Events(e.ctx, firstAt, firstAt, []string{EvLeaderChanged, EvISRShrunk}, 0, nil)
	if err != nil || len(page) != 40 || nxt != nil {
		t.Fatalf("%d, %v, %v", len(page), nxt, err)
	}
	page, _, err = e.h.Events(e.ctx, 0, cur.At, []string{EvBrokerLeft}, 10, nil)
	if err != nil || len(page) != 0 || page == nil {
		t.Fatalf("%v, %v", page, err)
	}
	if b, _ := json.Marshal(page); string(b) != "[]" {
		t.Fatalf("%s", b)
	}
}

func TestJSONShapes(t *testing.T) {
	check := func(v any, keys ...string) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				t.Errorf("%T: no %q in %s", v, k, b)
			}
		}
		if len(m) != len(keys) {
			t.Errorf("%T: %s, want only %v", v, b, keys)
		}
	}
	check(Bucket{}, "from", "to", "status", "unknown", "events", "severe")
	check(Event{Details: json.RawMessage(`{"a":1}`)}, "id", "ts_lo", "ts_hi", "type", "severity", "subject", "details")
	check(Capture{}, "id", "ts", "kind", "status", "duration_ms", "brokers", "topics", "partitions", "replicas", "offline", "under_replicated", "under_min_isr", "groups")
	b, _ := json.Marshal(Event{Details: json.RawMessage(`{"a":1}`)})
	if !strings.Contains(string(b), `"details":{"a":1}`) {
		t.Fatalf("%s", b)
	}
}

func TestCaptures(t *testing.T) {
	e := newHEnv(t)
	monday := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC).UnixMilli()
	cur := baseTopo(monday - 60_000)
	e.ingest(cur, CaptureOK)
	cur = next(cur, 2*time.Minute)
	e.ingest(cur, CaptureOK)
	cur = next(cur, 30*time.Second)
	e.ingest(cur, CaptureOK)
	all, err := e.h.Captures(e.ctx, 0, cur.At, 0)
	if err != nil || len(all) != 3 || all[0].TS != monday-60_000 || all[2].TS != cur.At {
		t.Fatalf("%+v, %v", all, err)
	}
	some, err := e.h.Captures(e.ctx, monday-60_000, cur.At, 2)
	if err != nil || len(some) != 2 || some[1].TS != all[1].TS {
		t.Fatalf("%+v, %v", some, err)
	}
}

func TestOlderCaptureRefused(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	old := clone(cur)
	old.At -= 1000
	if _, _, err := e.h.Ingest(e.ctx, old, CaptureOK, 0); err == nil {
		t.Fatal("older capture accepted")
	}
	if err := e.h.RecordFailure(e.ctx, old.At, errors.New("x")); err == nil {
		t.Fatal("older failure accepted")
	}
	if _, _, err := e.h.Ingest(e.ctx, cur, CaptureFailed, 0); err == nil {
		t.Fatal("status failed accepted by Ingest")
	}
	if _, _, err := e.h.Ingest(e.ctx, &source.Topology{}, CaptureOK, 0); err == nil {
		t.Fatal("topology without a date accepted")
	}
	// The mirror is still good.
	cur = next(cur, 30*time.Second)
	_, evs := e.ingest(cur, CaptureOK)
	wantEvents(t, evs)
}

func TestSameDateReplaces(t *testing.T) {
	e := newHEnv(t)
	a := baseTopo(hist0.UnixMilli())
	e.ingest(a, CaptureOK)
	e.assertState(a) // cached
	b := clone(a)
	b.Topic("orders").Partitions[0].Leader = 5
	_, evs := e.ingest(b, CaptureOK)
	wantEvents(t, evs, EvLeaderChanged)
	e.assertState(b)
	c := next(b, 30*time.Second)
	c.Topic("orders").Partitions[0].Leader = 3
	e.ingest(c, CaptureOK)
	e.assertState(c)
	e.assertState(b)
}

// A write that fails drops the mirror: the next capture compares with the
// database, and nothing of the failed one remains.
func TestFailedWriteReloadsTheMirror(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	bad := next(cur, 30*time.Second)
	bad.Topic("orders").Partitions[0].Leader = 5
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	if _, _, err := e.h.Ingest(ctx, bad, CaptureOK, 0); err == nil {
		t.Fatal("cancelled ingestion succeeded")
	}
	if e.h.cs != nil {
		t.Fatal("mirror kept after a failure")
	}
	if n := e.count(cur.At, `SELECT count(*) FROM capture`); n != 1 {
		t.Fatalf("%d captures", n)
	}
	_, evs := e.ingest(bad, CaptureOK)
	wantEvents(t, evs, EvLeaderChanged)
	e.assertState(bad)
}

// A later file with no capture (series written first, or an ingestion that
// failed) is not the state of the cluster.
func TestLoadSkipsWeeksWithoutCapture(t *testing.T) {
	e := newHEnv(t)
	monday := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	cur := baseTopo(monday.Add(-time.Minute).UnixMilli())
	e.ingest(cur, CaptureOK)
	if err := e.h.PutSeries(e.ctx, "end", []SeriesBlock{{Key: "a/0", Start: monday.Add(time.Hour).Unix(), Step: 15, Data: []byte{1}}}); err != nil {
		t.Fatal(err)
	}
	e.reopen()
	cur = next(cur, 2*time.Minute)
	cur.Topic("orders").Partitions[0].Leader = 5
	_, evs := e.ingest(cur, CaptureOK) // compared with the week before
	wantEvents(t, evs, EvLeaderChanged)
	if n := e.count(cur.At, `SELECT count(*) FROM partition_iv`); n != 11 {
		t.Fatalf("no keyframe: %d partitions", n)
	}
	e.assertState(cur)
}

func TestRetention(t *testing.T) {
	e := newHEnv(t)
	ret := testRetention
	ret.Topology = 15 * 24 * time.Hour
	e.h.ret = ret
	day := 24 * time.Hour
	start := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC) // Wednesday of W40
	cur := baseTopo(start.UnixMilli())
	e.ingest(cur, CaptureOK)
	for range 5 {
		cur = next(cur, 7*day)
		e.ingest(cur, CaptureOK)
	}
	if n := len(e.h.Weeks()); n != 6 {
		t.Fatalf("%d weeks", n)
	}
	// Week W40 ends on Monday 5 October; 15 days later it goes, not before.
	limit := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC).Add(15 * day).UnixMilli()
	if err := e.h.Retention(e.ctx, limit-1); err != nil {
		t.Fatal(err)
	}
	if n := len(e.h.Weeks()); n != 6 {
		t.Fatalf("%d weeks after the first pass", n)
	}
	if err := e.h.Retention(e.ctx, limit); err != nil {
		t.Fatal(err)
	}
	w := e.h.Weeks()
	if len(w) != 5 || w[0].Key != "2026-W41" {
		t.Fatalf("%+v", w)
	}
	if _, err := os.Stat(filepath.Join(e.h.Dir(), "2026-W40.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file still there: %v", err)
	}
	if topo, c, err := e.h.StateAt(e.ctx, start.UnixMilli()); topo != nil || c != nil || err != nil {
		t.Fatalf("%v %v %v", topo, c, err)
	}
	// However late, the latest week stays, and the history goes on from it.
	if err := e.h.Retention(e.ctx, cur.At+365*24*3600_000); err != nil {
		t.Fatal(err)
	}
	if w := e.h.Weeks(); len(w) != 1 || w[0].Key != WeekOf(cur.At).Key {
		t.Fatalf("%+v", w)
	}
	e.reopen()
	e.assertState(cur)
	cur = next(cur, time.Minute)
	_, evs := e.ingest(cur, CaptureOK)
	wantEvents(t, evs)
}

func TestRetentionKeepsTheWeekOfTheLastCapture(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	// A later file holding only series is the latest, not the state.
	far := hist0.Add(60 * 24 * time.Hour).Unix()
	if err := e.h.PutSeries(e.ctx, "end", []SeriesBlock{{Key: "a/0", Start: far, Step: 15, Data: []byte{1}}}); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Retention(e.ctx, (far+365*24*3600)*1000); err != nil {
		t.Fatal(err)
	}
	if w := e.h.Weeks(); len(w) != 2 {
		t.Fatalf("%+v", w)
	}
	e.assertState(cur)
}

func TestRetentionDisabled(t *testing.T) {
	e := newHEnv(t)
	e.h.ret = config.Retention{}
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	e.ingest(next(cur, 30*24*time.Hour), CaptureOK)
	if err := e.h.Retention(e.ctx, cur.At+365*24*3600_000); err != nil {
		t.Fatal(err)
	}
	if w := e.h.Weeks(); len(w) != 2 {
		t.Fatalf("%+v", w)
	}
}

func TestSeriesAcrossWeeks(t *testing.T) {
	e := newHEnv(t)
	sunday := time.Date(2026, 11, 1, 23, 0, 0, 0, time.UTC).Unix() // W44
	monday := sunday + 3600                                        // W45
	blocks := []SeriesBlock{
		{Key: "orders/0", Start: sunday, Step: 15, Data: []byte("a")},
		{Key: "orders/0", Start: sunday, Step: 60, Data: []byte("b")}, // same start, other step
		{Key: "orders/0", Start: monday, Step: 15, Data: []byte("c")},
		{Key: "orders/1", Start: monday, Step: 15, Data: []byte("d")},
	}
	if err := e.h.PutSeries(e.ctx, "end", blocks); err != nil {
		t.Fatal(err)
	}
	if err := e.h.PutSeries(e.ctx, "commit", []SeriesBlock{{Key: "g|orders/0", Start: sunday, Step: 15, Data: []byte("e")}}); err != nil {
		t.Fatal(err)
	}
	if w := e.h.Weeks(); len(w) != 2 {
		t.Fatalf("%+v", w)
	}
	got, err := e.h.GetSeries(e.ctx, "end", "orders/0", sunday, monday+10)
	if err != nil {
		t.Fatal(err)
	}
	want := []SeriesBlock{blocks[0], blocks[1], blocks[2]}
	if err := sameBlocks(got, want); err != nil {
		t.Fatal(err)
	}
	// A slice started before the window is found.
	got, err = e.h.GetSeries(e.ctx, "end", "orders/0", monday+1800, monday+1900)
	if err != nil || len(got) != 3 {
		t.Fatalf("%d blocks, %v", len(got), err)
	}
	got, err = e.h.GetSeries(e.ctx, "end", "orders/0", monday+seriesLookback+1, monday+seriesLookback+100)
	if err != nil || len(got) != 0 {
		t.Fatalf("%d blocks, %v", len(got), err)
	}
	// Past the end: a block starting after the window is not found.
	got, err = e.h.GetSeries(e.ctx, "end", "orders/0", sunday-100, sunday-1)
	if err != nil || len(got) != 0 {
		t.Fatalf("%d blocks, %v", len(got), err)
	}
	// A kind does not leak into another.
	keys, err := e.h.SeriesKeys(e.ctx, "end", sunday, monday)
	if err != nil || !slices.Equal(keys, []string{"orders/0", "orders/1"}) {
		t.Fatalf("%v, %v", keys, err)
	}
	keys, err = e.h.SeriesKeys(e.ctx, "commit", 0, 1<<62)
	if err != nil || !slices.Equal(keys, []string{"g|orders/0"}) {
		t.Fatalf("%v, %v", keys, err)
	}
}

func sameBlocks(got, want []SeriesBlock) error {
	if len(got) != len(want) {
		return fmt.Errorf("%d blocks, want %d", len(got), len(want))
	}
	for i := range got {
		g, w := got[i], want[i]
		if g.Key != w.Key || g.Start != w.Start || g.Step != w.Step || string(g.Data) != string(w.Data) {
			return fmt.Errorf("block %d: %+v, want %+v", i, g, w)
		}
	}
	return nil
}

func TestSeriesUpsertAndRestart(t *testing.T) {
	e := newHEnv(t)
	start := hist0.Truncate(time.Hour).Unix()
	put := func(data string) {
		t.Helper()
		if err := e.h.PutSeries(e.ctx, "end", []SeriesBlock{{Key: "k", Start: start, Step: 15, Data: []byte(data)}}); err != nil {
			t.Fatal(err)
		}
	}
	put("first")
	put("first, longer") // the same run replaces its block
	got, err := e.h.GetSeries(e.ctx, "end", "k", start, start+10)
	if err != nil || len(got) != 1 || string(got[0].Data) != "first, longer" {
		t.Fatalf("%+v, %v", got, err)
	}
	e.reopen() // a new run: the buffer starts over on the same hour
	put("second")
	got, err = e.h.GetSeries(e.ctx, "end", "k", start, start+10)
	if err != nil || len(got) != 2 || string(got[0].Data) != "first, longer" || string(got[1].Data) != "second" {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestPruneSeries(t *testing.T) {
	e := newHEnv(t)
	sunday := time.Date(2026, 11, 1, 22, 0, 0, 0, time.UTC).Unix()
	monday := sunday + 2*3600
	var blocks []SeriesBlock
	for _, s := range []int64{sunday, monday} {
		for _, step := range []int32{15, 60} {
			blocks = append(blocks, SeriesBlock{Key: "k", Start: s, Step: step, Data: []byte("x")})
		}
	}
	if err := e.h.PutSeries(e.ctx, "end", blocks); err != nil {
		t.Fatal(err)
	}
	if err := e.h.PutSeries(e.ctx, "commit", blocks); err != nil {
		t.Fatal(err)
	}
	n, err := e.h.PruneSeries(e.ctx, "end", 15, monday)
	if err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	n, err = e.h.PruneSeries(e.ctx, "end", 15, monday+1) // both weeks
	if err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	n, err = e.h.PruneSeries(e.ctx, "end", 15, monday+1)
	if err != nil || n != 0 {
		t.Fatalf("%d, %v", n, err)
	}
	got, err := e.h.GetSeries(e.ctx, "end", "k", sunday, monday)
	if err != nil || len(got) != 2 || got[0].Step != 60 || got[1].Step != 60 {
		t.Fatalf("%+v, %v", got, err)
	}
	got, err = e.h.GetSeries(e.ctx, "commit", "k", sunday, monday)
	if err != nil || len(got) != 4 {
		t.Fatalf("%+v, %v", got, err)
	}
}

// mutate applies a few random changes, keeping the topology coherent.
func mutate(r *rand.Rand, t *source.Topology, spare *[]source.Broker, seq *int) {
	for range 1 + r.IntN(4) {
		switch r.IntN(11) {
		case 0: // a broker leaves
			if len(t.Brokers) > 3 {
				i := r.IntN(len(t.Brokers))
				b := t.Brokers[i]
				*spare = append(*spare, b)
				t.Brokers = slices.Delete(t.Brokers, i, i+1)
				t.LogDirs = slices.DeleteFunc(t.LogDirs, func(d source.LogDir) bool { return d.Broker == b.ID })
			}
		case 1: // a broker comes back
			if len(*spare) > 0 {
				b := (*spare)[len(*spare)-1]
				*spare = (*spare)[:len(*spare)-1]
				t.Brokers = append(t.Brokers, b)
				t.LogDirs = append(t.LogDirs, source.LogDir{Broker: b.ID, Dir: "/data", Total: 1 << 40, Usable: 1 << 39})
			}
		case 2, 3: // a leader moves
			if p := anyPartition(r, t); p != nil && len(p.ISR) > 0 {
				p.Leader = p.ISR[r.IntN(len(p.ISR))]
				p.LeaderEpoch++
			}
		case 4: // the ISR shrinks or grows back
			if p := anyPartition(r, t); p != nil {
				if len(p.ISR) > 1 {
					p.ISR = p.ISR[:len(p.ISR)-1]
				} else {
					p.ISR = slices.Clone(p.Replicas)
				}
				if p.Leader >= 0 && !slices.Contains(p.ISR, p.Leader) {
					p.Leader = p.ISR[0]
				}
			}
		case 5: // a partition goes offline or back
			if p := anyPartition(r, t); p != nil {
				if p.Leader >= 0 {
					p.Leader, p.ISR, p.Offline = -1, []int32{}, slices.Clone(p.Replicas)
				} else {
					p.Leader, p.ISR, p.Offline = p.Replicas[0], slices.Clone(p.Replicas), nil
				}
			}
		case 6: // a topic is created
			*seq++
			addTopic(t, fmt.Sprintf("topic-%03d", *seq), fmt.Sprintf("id-%d", *seq), 1+int32(r.IntN(4)), nil)
		case 7: // a topic is deleted
			if len(t.Topics) > 2 {
				i := r.IntN(len(t.Topics))
				t.Topics = slices.Delete(t.Topics, i, i+1)
			}
		case 8: // partitions are added
			if len(t.Topics) > 0 {
				tp := &t.Topics[r.IntN(len(t.Topics))]
				if len(tp.Partitions) > 0 {
					addPartition(tp)
				}
			}
		case 9: // a configuration changes
			if len(t.Topics) > 0 {
				tp := &t.Topics[r.IntN(len(t.Topics))]
				tp.Config = map[string]string{"retention.ms": fmt.Sprint(r.IntN(1000))}
			}
		case 10: // a group moves
			g := &t.Groups[r.IntN(len(t.Groups))]
			g.State = []string{"Stable", "Empty", "PreparingRebalance"}[r.IntN(3)]
			g.Members = []source.Member{{ID: fmt.Sprintf("m%d", r.IntN(5)), ClientID: "c", ClientHost: "/h"}}
		}
	}
	t.Sort()
}

func anyPartition(r *rand.Rand, t *source.Topology) *source.Partition {
	if len(t.Topics) == 0 {
		return nil
	}
	tp := &t.Topics[r.IntN(len(t.Topics))]
	if len(tp.Partitions) == 0 {
		return nil
	}
	return &tp.Partitions[r.IntN(len(tp.Partitions))]
}

// TestReplay ingests random changes across a week change and restarts:
// every capture, read back at any time, is exactly what was ingested.
func TestReplay(t *testing.T) {
	e := newHEnv(t)
	r := rand.New(rand.NewPCG(1, 2))
	cur := baseTopo(time.Date(2026, 11, 1, 23, 40, 0, 0, time.UTC).UnixMilli())
	var spare []source.Broker
	var seq int
	var seen []*source.Topology
	for i := range 400 {
		if i%97 == 96 {
			e.reopen()
		}
		if i%31 == 30 {
			if err := e.h.RecordFailure(e.ctx, cur.At+15_000, errors.New("down")); err != nil {
				t.Fatal(err)
			}
		}
		if i > 0 {
			cur = next(cur, 30*time.Second)
			mutate(r, cur, &spare, &seq)
			fillSizes(cur, 1<<30)
		}
		c, _ := e.ingest(cur, CaptureOK)
		wantCounts(t, c, cur)
		seen = append(seen, cur)
		if i%13 == 0 {
			e.assertState(cur)
		}
	}
	if len(e.h.Weeks()) != 2 {
		t.Fatalf("%+v", e.h.Weeks())
	}
	for _, s := range seen {
		e.assertState(s)
	}
	// The mirror reloaded from disk is the one built by the ingestion.
	e.reopen()
	cur = next(cur, 30*time.Second)
	fillSizes(cur, 1<<30)
	if _, evs := e.ingest(cur, CaptureOK); len(evs) != 0 {
		t.Fatalf("events after a reload: %v", eventTypes(evs))
	}
}

func TestConcurrentReaders(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for g := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				at := hist0.UnixMilli() + int64(g)*30_000
				if _, _, err := e.h.StateAt(e.ctx, at); err != nil {
					t.Error(err)
					return
				}
				if _, err := e.h.Timeline(e.ctx, at-60_000, at+60_000, 4); err != nil {
					t.Error(err)
					return
				}
				if _, _, err := e.h.Events(e.ctx, 0, at+600_000, nil, 10, nil); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	for i := range 20 {
		cur = next(cur, 30*time.Second)
		cur.Topic("orders").Partitions[0].Leader = int32(1 + i%2*2)
		e.ingest(cur, CaptureOK)
		if err := e.h.PutSeries(e.ctx, "end", []SeriesBlock{{Key: "k", Start: cur.At / 1000, Step: 15, Data: []byte("x")}}); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
}

// A topic whose configuration was not read yet is still so after a restart:
// its first reading is no change.
func TestFirstConfigOfATopicAfterARestart(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	fresh := next(cur, 30*time.Second)
	addTopic(fresh, "fresh", "id-fresh", 1, nil)
	fresh.Sort()
	read := next(fresh, 30*time.Second)
	read.Topic("fresh").MinISR = 2
	read.Topic("fresh").Config = map[string]string{"retention.ms": "1"}
	fresh.Topic("fresh").ConfigUnread = true
	fresh.Topic("fresh").MinISR = 0
	e.ingest(fresh, CaptureOK)
	e.reopen()
	if _, evs := e.ingest(read, CaptureOK); len(evs) != 0 {
		t.Errorf("first read: %+v", evs)
	}
	// Read empty is read: a configuration that comes after it is a change.
	empty := next(read, 30*time.Second)
	addTopic(empty, "empty", "id-empty", 1, nil)
	empty.Sort()
	empty.Topic("empty").ConfigUnread = true
	empty.Topic("empty").MinISR = 0
	e.ingest(empty, CaptureOK)
	readEmpty := next(empty, 30*time.Second)
	readEmpty.Topic("empty").ConfigUnread = false // and nothing else changes
	e.ingest(readEmpty, CaptureOK)
	e.reopen()
	later := next(readEmpty, 30*time.Second)
	later.Topic("empty").Config = map[string]string{"retention.ms": "1"}
	if _, evs := e.ingest(later, CaptureOK); len(evs) != 1 || evs[0].Type != EvTopicConfigChanged {
		t.Errorf("a real change: %+v", evs)
	}
}

// The date of the first capture is read without opening its week for writing: nothing is migrated, and a week that
// another is opening is not waited for.
func TestFirstCaptureQuietOpensNoWeek(t *testing.T) {
	e := newHEnv(t)
	quiet := func(want int64) {
		t.Helper()
		ctx, cancel := context.WithTimeout(e.ctx, time.Second)
		defer cancel()
		if got, err := e.h.FirstCaptureQuiet(ctx); err != nil || got != want {
			t.Fatalf("%d %v, want %d", got, err, want)
		}
	}
	quiet(0)
	e.ingest(baseTopo(hist0.UnixMilli()), CaptureOK)
	quiet(hist0.UnixMilli())
	// A week later, the oldest week is no longer the one that the writer opens.
	e.clk.Advance(8 * 24 * time.Hour)
	e.ingest(baseTopo(e.clk.Now().UnixMilli()), CaptureOK)
	e.reopen()
	// Whatever the restart reads, none of the weeks is held.
	e.h.mu.Lock()
	for key, d := range e.h.weeks {
		_ = d.close()
		delete(e.h.weeks, key)
	}
	e.h.mu.Unlock()
	e.h.openHook = func(key string) { t.Errorf("week %s opened", key) }
	quiet(hist0.UnixMilli())
	e.h.openHook = nil
}
