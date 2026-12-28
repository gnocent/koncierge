package clusters

import (
	"koncierge/internal/source"
	"testing"
	"time"

	"koncierge/internal/cleanup"
	"koncierge/internal/diag"
	"koncierge/internal/security"
	"koncierge/internal/sim"
)

// watch moves the clock on while the collection reads, often enough to leave no gap that hides anything.
func (r *rig) watch(d time.Duration) {
	for ; d > 0; d -= 12 * time.Hour {
		r.clk.Advance(min(d, 12*time.Hour) - time.Minute)
		r.run(2)
	}
}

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

	rep, known, err := r.c.cleanupReport(r.ctx, r.server.Store(), 1)
	if err != nil || !known {
		t.Fatalf("report: %v %v", known, err)
	}
	if c := byName(rep, "clickstream"); c != nil {
		t.Errorf("a topic written a few seconds ago is idle: %+v", c)
	}

	// 40 days later with no new reading, nothing more is judged: the data are those of the reading, and so is the time.
	before := len(rep.Candidates)
	r.clk.Advance(40 * 24 * time.Hour)
	rep, _, err = r.c.cleanupReport(r.ctx, r.server.Store(), 30)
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
	r.watch(31 * 24 * time.Hour)
	rep, _, err = r.c.cleanupReport(r.ctx, r.server.Store(), 30)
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
	r.watch(40 * 24 * time.Hour)
	var rep cleanup.Report
	if code := r.get("/api/v1/clusters/demo/cleanup?idle_days=30", &rep); code != 200 || len(rep.Candidates) == 0 || rep.Totals.Candidates != len(rep.Candidates) || rep.Context.ObservedDays == nil || *rep.Context.ObservedDays < 30 {
		t.Fatalf("cleanup: %d %+v", code, rep)
	}
	if c := rep.Context; c.TopicsTotal == 0 || c.TopicsPartitions < c.TopicsTotal || c.GroupsTotal == 0 || c.GroupsIncomplete || rep.KeptTotal+rep.HeldTotal+rep.Totals.Candidates < c.TopicsTotal {
		t.Errorf("the totals of the cluster: %+v, kept %d, held back %d", c, rep.KeptTotal, rep.HeldTotal)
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
// clock moves on while the collection reads.
func TestCleanupOnThePreset(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: cleanup\n")
	r.run(12) // three minutes: the producers of the three topics that stop have stopped
	reasons := func(days int) map[string]string {
		rep, known, err := r.c.cleanupReport(r.ctx, r.server.Store(), days)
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

	r.watch(10 * 24 * time.Hour)
	got := reasons(30)
	// Nothing is proposed before the collection has watched for the delay, and a topic still written is held.
	if len(got) != 0 {
		t.Errorf("10 days watched of 30: %v", got)
	}
	for _, name := range []string{"pricing.promo-campaigns-2027", "reports.quarterly-2025q3"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s is too recent to be said never written or empty: %v", name, got)
		}
	}
	if _, ok := got["inventory.stock-adjustments"]; ok {
		t.Errorf("a topic that a group reads is no candidate within the delay: %v", got)
	}

	r.watch(30 * 24 * time.Hour)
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
	// Brokers of the rig are down: six of the eighteen replicas of this topic have no size, so it is not known.
	if tp := topicOf(base, geo); tp.Open || tp.Compacted || tp.BytesKnown || !tp.ReadersKnown || len(tp.Readers) != 0 {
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
	if topicOf(in, geo).ReadersKnown {
		t.Error("readers said known on an incomplete reading")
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

// The size of a topic is said the same way by the list and by the cleanup: a topic whose replicas did not all give their
// size is partial in the first and unknown in the second, and an empty topic is 0, not absent.
func TestTopicSizesAgreeAcrossReaders(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "empty.one", Partitions: 1, RF: 1}); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	var list struct {
		Items []topicOut `json:"items"`
	}
	if code := r.get("/api/v1/clusters/demo/topics?limit=500&nature=all", &list); code != 200 {
		t.Fatalf("topics: %d", code)
	}
	topo := r.c.coll.Latest().Topology
	sizes := diag.TopicSizes(topo)
	in, err := r.c.cleanupInput(r.ctx, r.c.coll.Latest())
	if err != nil {
		t.Fatal(err)
	}
	for _, ct := range in.Topics {
		if z := sizes[ct.Name]; ct.BytesKnown != (z.State == diag.SizeWhole) || ct.Bytes != z.Bytes {
			t.Errorf("%s: cleanup says known=%v %d, TopicSizes %+v", ct.Name, ct.BytesKnown, ct.Bytes, z)
		}
	}
	for _, o := range list.Items {
		z, ok := sizes[o.Name]
		if !ok {
			continue
		}
		if o.Bytes == nil || *o.Bytes != z.Bytes || o.SizePartial != z.Partial() {
			t.Errorf("%s: list says %v partial=%v, TopicSizes %+v", o.Name, o.Bytes, o.SizePartial, z)
		}
	}
	if z := sizes["empty.one"]; z.State != diag.SizeWhole || z.Bytes != 0 {
		t.Errorf("an empty topic is 0 and whole: %+v", z)
	}
}

// The ACLs of a topic deleted for the whole delay are proposed, as the collection holds them; before they are read, the
// report says so.
func TestCleanupACLsOfADeletedTopic(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "short-lived", Partitions: 2, RF: 3, Messages: 100}); err != nil {
		t.Fatal(err)
	}
	acl := security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: "short-lived", Principal: "User:etl", Host: "*", Operation: security.Read, Permission: security.Allow}
	if err := r.sim.ACLsCreate(r.ctx, []security.ACL{acl}); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	read := func() cleanup.Report {
		var rep cleanup.Report
		if code := r.get("/api/v1/clusters/demo/cleanup?idle_days=30", &rep); code != 200 {
			t.Fatalf("cleanup: %d", code)
		}
		return rep
	}
	of := func(list []cleanup.Candidate) *cleanup.Candidate {
		for i := range list {
			if list[i].Kind == cleanup.KindACL && *list[i].ACL == acl {
				return &list[i]
			}
		}
		return nil
	}
	if rep := read(); rep.Context.ACLs != "pending" || of(rep.Candidates) != nil || of(rep.Held) != nil {
		t.Fatalf("before the ACLs are read: %q", rep.Context.ACLs)
	}
	r.c.coll.CollectACLs(r.ctx)
	if err := r.sim.DeleteTopic("short-lived"); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Hour)
	r.run(2)
	r.clk.Advance(40 * 24 * time.Hour)
	r.run(2)
	rep := read()
	c := of(rep.Candidates)
	if rep.Context.ACLs != "" || c == nil || c.Reason != cleanup.ReasonTopicDeleted || c.Since == nil {
		t.Fatalf("after 40 days: %q %+v, held %+v", rep.Context.ACLs, c, of(rep.Held))
	}
}

// An account that may not describe every topic cannot say that a topic is gone: no ACL is judged.
func TestCleanupACLsWithoutDescribeOnAllTopics(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.coll.CollectACLs(r.ctx)
	r.c.Cfg.Sim, r.c.Cfg.Principal = "", "nobody"
	var in cleanup.Input
	r.c.aclInput(r.ctx, &in)
	if in.ACLsUnread != aclsTopicsUnseen || in.ACLs != nil {
		t.Errorf("%q, %d ACLs", in.ACLsUnread, len(in.ACLs))
	}
}
