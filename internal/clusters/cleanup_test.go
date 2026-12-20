package clusters

import (
	"koncierge/internal/source"
	"testing"
	"time"

	"koncierge/internal/cleanup"
)

// The cleanup is drawn from the collection alone, at the time of the test clock: what the simulated cluster writes
// is not idle, and what nobody wrote about for the whole delay is, once the clock has moved on without a reading.
func TestCleanupFromTheCollection(t *testing.T) {
	r := newRig(t)
	r.run(8)
	byName := func(rep cleanup.Report, name string) *cleanup.Candidate {
		for i := range rep.Candidates {
			if rep.Candidates[i].Name == name {
				return &rep.Candidates[i]
			}
		}
		return nil
	}

	in, err := r.c.cleanupInput(r.ctx, r.c.coll.Latest())
	if err != nil {
		t.Fatal(err)
	}
	if want := time.UnixMilli(r.c.coll.Latest().Topology.At); !in.Now.Equal(want) || in.ObservedSince.IsZero() {
		t.Errorf("the time of the input: now %v, observed since %v", in.Now, in.ObservedSince)
	}
	var click *cleanup.Topic
	for i := range in.Topics {
		if in.Topics[i].Name == "clickstream" {
			click = &in.Topics[i]
		}
	}
	if click == nil || !click.User || !click.KeptKnown || !click.BytesKnown || click.Bytes == 0 || click.Partitions != 12 || click.LastWrite.IsZero() {
		t.Fatalf("clickstream: %+v", click)
	}
	for _, g := range in.Groups {
		if g.Name == "clickstream-agg" && g.Partitions != 12 {
			t.Errorf("clickstream-agg: %+v", g)
		}
	}

	rep, known, err := r.c.cleanupReport(r.ctx, 1)
	if err != nil || !known {
		t.Fatalf("report: %v %v", known, err)
	}
	if c := byName(rep, "clickstream"); c != nil {
		t.Errorf("a topic written a few seconds ago is idle: %+v", c)
	}

	// 40 days later with no new reading, nothing more is judged: the data are those of the reading, and so is the time.
	before := len(rep.Candidates)
	r.clk.Advance(40 * 24 * time.Hour)
	rep, _, err = r.c.cleanupReport(r.ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Candidates) != before || byName(rep, "clickstream") != nil || byName(rep, "analytics") != nil {
		t.Errorf("a clock moved on with no reading must add no candidate: %d before, %+v", before, rep.Candidates)
	}
	if !rep.Context.CollectedAt.Equal(in.Now) {
		t.Errorf("collected_at %v, want the time of the reading %v", rep.Context.CollectedAt, in.Now)
	}
	// Once a reading is taken at that time, the group that was never seen with a member is not read any more.
	r.run(2)
	rep, _, err = r.c.cleanupReport(r.ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if g := byName(rep, "analytics"); g == nil || g.Kind != cleanup.KindGroup || g.Reason != cleanup.ReasonNoMembers || g.Partitions != 6 {
		t.Errorf("analytics: %+v", g)
	}
	for _, name := range []string{"__consumer_offsets", "orders", "billing"} {
		if c := byName(rep, name); c != nil {
			t.Errorf("%s must not be judged: %+v", name, c)
		}
	}
}

func TestCleanupRoute(t *testing.T) {
	r := newRig(t)
	r.run(8)
	r.clk.Advance(40 * 24 * time.Hour)
	r.run(2)
	var rep cleanup.Report
	if code := r.get("/api/v1/clusters/demo/cleanup?idle_days=30", &rep); code != 200 || len(rep.Candidates) == 0 || rep.Totals.Candidates != len(rep.Candidates) || rep.Context.ObservedDays == nil || *rep.Context.ObservedDays < 30 {
		t.Fatalf("cleanup: %d %+v", code, rep)
	}
	if c := rep.Context; c.TopicsTotal == 0 || c.TopicsPartitions < c.TopicsTotal || c.GroupsTotal == 0 || c.GroupsIncomplete || rep.KeptTotal+rep.Totals.Candidates < c.TopicsTotal {
		t.Errorf("the totals of the cluster: %+v, kept %d", c, rep.KeptTotal)
	}
	var dflt cleanup.Report
	if code := r.get("/api/v1/clusters/demo/cleanup", &dflt); code != 200 || len(dflt.Candidates) != len(rep.Candidates) {
		t.Errorf("the default is 30 days: %d, %d candidates for %d", code, len(dflt.Candidates), len(rep.Candidates))
	}
	for _, bad := range []string{"0", "366", "x", "-1"} {
		if code := r.get("/api/v1/clusters/demo/cleanup?idle_days="+bad, nil); code != 400 {
			t.Errorf("idle_days=%s: %d, want 400", bad, code)
		}
	}
	for _, ok := range []string{"1", "365"} {
		if code := r.get("/api/v1/clusters/demo/cleanup?idle_days="+ok, nil); code != 200 {
			t.Errorf("idle_days=%s: %d, want 200", ok, code)
		}
	}
	if code := r.get("/api/v1/clusters/nope/cleanup", nil); code != 404 {
		t.Errorf("unknown cluster: %d, want 404", code)
	}
}

// The preset cleanup holds a case of each reason: a topic never written, one emptied by its retention, one that stopped
// being written and nobody reads, one that stopped and is idle for good, and a group without member. The simulated
// clock moves on without a reading, as in the test above.
func TestCleanupOnThePreset(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: cleanup\n")
	r.run(12) // three minutes: the producers of the three topics that stop have stopped
	reasons := func(days int) map[string]string {
		rep, known, err := r.c.cleanupReport(r.ctx, days)
		if err != nil || !known {
			t.Fatalf("report: %v %v", known, err)
		}
		m := map[string]string{}
		for _, c := range rep.Candidates {
			m[c.Name] = c.Reason
		}
		return m
	}
	check := func(when string, got map[string]string, want map[string]string) {
		for name, reason := range want {
			if got[name] != reason {
				t.Errorf("%s, %s: %q, want %q (all: %v)", when, name, got[name], reason, got)
			}
		}
	}

	r.clk.Advance(10 * 24 * time.Hour)
	r.run(2)
	got := reasons(30)
	check("10 days", got, map[string]string{
		"geo.vehicle-positions": cleanup.ReasonNoReader,
	})
	for _, name := range []string{"pricing.promo-campaigns-2027", "reports.quarterly-2025q3"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s is too recent to be said never written or empty: %v", name, got)
		}
	}
	if _, ok := got["inventory.stock-adjustments"]; ok {
		t.Errorf("a topic that a group reads is no candidate within the delay: %v", got)
	}

	r.clk.Advance(30 * 24 * time.Hour)
	r.run(2)
	check("40 days", reasons(30), map[string]string{
		"pricing.promo-campaigns-2027": cleanup.ReasonNeverWritten,
		"reports.quarterly-2025q3":     cleanup.ReasonEmpty,
		"inventory.stock-adjustments":  cleanup.ReasonIdle,
		"geo.vehicle-positions":        cleanup.ReasonIdle,
		"stock-reconciler":             cleanup.ReasonNoMembers,
	})
}

// What the reading does not say is never judged: a write date that could not be settled, a policy that keeps the messages,
// a reading that missed a coordinator, a size short of a silent broker.
func TestCleanupInputUnknowns(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: cleanup\n")
	r.run(12)
	snap := r.c.coll.Latest()
	topicOf := func(in cleanup.Input, name string) cleanup.Topic {
		for _, tp := range in.Topics {
			if tp.Name == name {
				return tp
			}
		}
		t.Fatalf("no topic %s", name)
		return cleanup.Topic{}
	}
	base, err := r.c.cleanupInput(r.ctx, snap)
	if err != nil {
		t.Fatal(err)
	}
	const geo = "geo.vehicle-positions"
	if tp := topicOf(base, geo); tp.Open || tp.Compacted || !tp.BytesKnown || !tp.NoReader {
		t.Fatalf("the starting point: %+v", tp)
	}

	// A topic whose end offsets are missing has no write date: open, not "no write seen".
	off := *snap.Offsets
	off.End = map[string]map[int32]int64{}
	for k, v := range snap.Offsets.End {
		if k != geo {
			off.End[k] = v
		}
	}
	s := snap
	s.Offsets = &off
	in, err := r.c.cleanupInput(r.ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if tp := topicOf(in, geo); !tp.Open {
		t.Errorf("a write date that is unknown must leave the topic open: %+v", tp)
	}

	// A policy without delete, or not read, is compacted for the judgement.
	topo := *snap.Topology
	topo.Topics = append([]source.Topic(nil), snap.Topology.Topics...)
	for i := range topo.Topics {
		if topo.Topics[i].Name == geo {
			topo.Topics[i].CleanupPolicy = "compact"
		}
	}
	s = snap
	s.Topology = &topo
	if in, _ = r.c.cleanupInput(r.ctx, s); !topicOf(in, geo).Compacted {
		t.Error("compact without delete must be Compacted")
	}
	for i := range topo.Topics {
		topo.Topics[i].CleanupPolicy, topo.Topics[i].ConfigUnread = "", true
	}
	if in, _ = r.c.cleanupInput(r.ctx, s); !topicOf(in, geo).Compacted {
		t.Error("a configuration not read must be Compacted")
	}

	// A coordinator that did not answer: no group judged, no topic said unread.
	topo = *snap.Topology
	topo.GroupsIncomplete = true
	s.Topology = &topo
	in, _ = r.c.cleanupInput(r.ctx, s)
	for _, g := range in.Groups {
		if g.Judged {
			t.Errorf("group %s judged on an incomplete reading", g.Name)
		}
	}
	if topicOf(in, geo).NoReader {
		t.Error("no_reader on an incomplete reading")
	}

	// Sizes kept from before a silence: the topics with a replica there have no known size.
	topo = *snap.Topology
	topo.LogDirsKept = []int32{topo.Topics[0].Partitions[0].Replicas[0]}
	s.Topology = &topo
	in, _ = r.c.cleanupInput(r.ctx, s)
	if tp := topicOf(in, topo.Topics[0].Name); tp.BytesKnown {
		t.Errorf("a size short of a silent broker must be unknown: %+v", tp)
	}
}
