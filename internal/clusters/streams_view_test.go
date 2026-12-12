package clusters

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

// The instances and the changes of the page of an application come from the pass: null before the first pass (the
// page says it is computing) and at a date of the past, the real members after it, and "unknown" where the pass could
// not read (never 0, never an empty list).
func TestStreamsRouteMembersAndChangesComeFromThePass(t *testing.T) {
	r := streamsRig(t)
	type in struct {
		Members *streamMembersView `json:"instances"`
		Changes []streamChangeView `json:"changes"`
	}
	const path = "/api/v1/clusters/demo/streams/orders-enricher"
	var o in
	if status := r.get(path, &o); status != 200 || o.Members != nil || o.Changes != nil {
		t.Fatalf("before the first pass: %d %+v", status, o)
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var live streamsAppIn
	r.get(path, &live)
	o = in{}
	if status := r.get(path, &o); status != 200 || o.Members == nil || !o.Members.Known || len(o.Members.Items) == 0 {
		t.Fatalf("after the pass: %d %+v", status, o.Members)
	}
	n := 0
	for _, i := range o.Members.Items {
		n += len(i.Threads)
		if i.ID == "" || i.Partitions == 0 || len(i.Assigned) == 0 {
			t.Errorf("instance without what it carries: %+v", i)
		}
	}
	if n != live.Members {
		t.Errorf("%d threads for %d members", n, live.Members)
	}
	if o.Members.Before.State != streams.PresenceUnknown || o.Members.Before.Count != 0 {
		t.Errorf("a history under 24 h says nothing of before: %+v", o.Members.Before)
	}
	// what the pass could not read: members refused, history unread
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: r.clk.Now().UnixMilli(), Apps: map[string]*streamsAppReport{
			"orders-enricher": {Members: streamsMembersOut{Before: streams.Before{State: streams.PresenceUnknown}}},
		}}
	}
	r.c.streamsPass(r.ctx)
	o = in{}
	r.get(path, &o)
	if o.Members == nil || o.Members.Known || o.Members.Items != nil || o.Members.Before.State != streams.PresenceUnknown || o.Changes != nil {
		t.Fatalf("unread: members %+v changes %+v", o.Members, o.Changes)
	}
	// a change that the pass saw
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: 1, Apps: map[string]*streamsAppReport{
			"orders-enricher": {ChangesRead: true, Changes: []streams.Change{{At: 20, Lo: 10, Appeared: []string{"a"}}}},
			"other":           {ChangesRead: true},
		}}
	}
	r.c.streamsPass(r.ctx)
	o = in{}
	r.get(path, &o)
	if len(o.Changes) != 1 || o.Changes[0].At != 20 || o.Changes[0].Lo != 10 || len(o.Changes[0].Appeared) != 1 || o.Changes[0].Disappeared == nil {
		t.Fatalf("changes = %+v", o.Changes)
	}
	o = in{}
	if r.get(fmt.Sprintf("%s?at=%d", path, r.clk.Now().Add(-5*time.Minute).UnixMilli()), &o); (o.Members != nil && (!o.Members.Past || o.Members.Before.State != streams.PresenceUnknown || o.Members.Before.Count != 0)) || o.Changes != nil {
		t.Fatalf("at a date nothing of today is taken: %+v", o)
	}
}

// The life of the internal topics and the checks of an application come from the pass: the abandoned are listed there
// (out of the topology), "no write since" is not a date of last write, an application that is not certain has no
// finding, and what the pass did not say is null, never an empty list.
func TestStreamsRouteLivesAndChecksComeFromThePass(t *testing.T) {
	r := streamsRig(t)
	type in struct {
		Stores []struct{ Changelog string }
		Lives  []streamLifeView  `json:"lives"`
		Checks []streamCheckView `json:"checks"`
	}
	const path = "/api/v1/clusters/demo/streams/orders-enricher"
	var o in
	r.get(path, &o)
	if o.Lives != nil || o.Checks != nil {
		t.Fatalf("before the first pass: %+v %+v", o.Lives, o.Checks)
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	o = in{}
	r.get(path, &o)
	if len(o.Lives) != 3+1 || o.Checks == nil {
		t.Fatalf("the real pass: lives %+v checks %+v", o.Lives, o.Checks)
	}
	live, store := o.Stores[0].Changelog, o.Stores[1].Changelog
	gone := "orders-enricher-KSTREAM-AGGREGATE-STATE-STORE-0000000009-changelog"
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: 1, Brokers: 3, Apps: map[string]*streamsAppReport{},
			Lives: map[string]streamsLifeOut{
				live:  {Life: streams.Life{Topic: live, Appeared: 5, LastWrite: 9}, Status: streams.StatusLive},
				gone:  {Life: streams.Life{Topic: gone}, Status: streams.StatusAbandoned, OpenSince: 7},
				"zzz": {Life: streams.Life{Topic: "zzz"}, Status: streams.StatusLive},
			},
			Abandoned: map[string]bool{gone: true},
			Checks:    map[string][]diag.StreamsTopic{diag.KindStreamsSingleCopy: {{Name: store}, {Name: "other-changelog"}}}}
	}
	r.c.streamsPass(r.ctx)
	o = in{}
	r.get(path, &o)
	if len(o.Lives) != 2 || o.Lives[0].Topic != gone || o.Lives[0].Status != streams.StatusAbandoned || o.Lives[0].OpenSince != 7 || o.Lives[0].LastWrite != 0 ||
		o.Lives[1].Topic != live || o.Lives[1].Appeared != 5 || o.Lives[1].LastWrite != 9 {
		t.Fatalf("lives = %+v", o.Lives)
	}
	if len(o.Checks) != 1 || o.Checks[0].Check != streams.CheckOneCopy || o.Checks[0].Topic != store || !o.Checks[0].Gesture {
		t.Fatalf("checks = %+v", o.Checks)
	}
	o = in{}
	r.get(fmt.Sprintf("%s?at=%d", path, r.clk.Now().Add(-5*time.Minute).UnixMilli()), &o)
	if o.Lives != nil || o.Checks != nil {
		t.Fatalf("at a date nothing of today is taken: %+v %+v", o.Lives, o.Checks)
	}
}

// The state of an application comes from the pass: null before it and at a date, the sizes of the real pass after it,
// and a missing size is not a total (null, never 0).
func TestStreamsRouteStateComesFromThePass(t *testing.T) {
	r := streamsRig(t)
	type in struct {
		State *streamStateView `json:"kept_state"`
	}
	const path = "/api/v1/clusters/demo/streams/orders-enricher"
	var o in
	if r.get(path, &o); o.State != nil {
		t.Fatalf("before the first pass: %+v", o.State)
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	r.get(path, &o)
	if o.State == nil || len(o.State.Stores) != 3 || (o.State.Complete && o.State.Total == nil) || (!o.State.Complete && o.State.Total != nil) {
		t.Fatalf("the real pass: %+v", o.State)
	}
	fake := func(st streams.State) {
		r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
			return &streamsReport{At: 1, Apps: map[string]*streamsAppReport{"orders-enricher": {State: &st}}}
		}
		r.c.streamsPass(r.ctx)
		o = in{}
		r.get(path, &o)
	}
	fake(streams.State{Complete: true, Total: 50, Stores: []streams.StoreState{{Name: "a", Changelog: "a-changelog", Bytes: 50, Complete: true}},
		ByInstance: []streams.InstanceState{{ID: "i", Host: "h", Floor: 10, Ceil: 50}}})
	if o.State == nil || o.State.Total == nil || *o.State.Total != 50 || *o.State.Stores[0].Bytes != 50 || len(o.State.ByInstance) != 1 || o.State.ByInstance[0].Ceil != 50 {
		t.Fatalf("complete: %+v", o.State)
	}
	fake(streams.State{Total: 30, Stores: []streams.StoreState{{Name: "a", Bytes: 30}}, ByInstance: []streams.InstanceState{{ID: "i", Floor: 30}}})
	if o.State == nil || o.State.Total != nil || o.State.Stores[0].Bytes != nil || o.State.ByInstance != nil {
		t.Fatalf("a size is missing, nothing partial is served: %+v", o.State)
	}
	fake(streams.State{Complete: true, AllApprox: true, Total: 5, Stores: []streams.StoreState{{Name: "a", Bytes: 5, Approx: true, Complete: true}}})
	if o.State == nil || o.State.Total == nil || o.State.ByInstance != nil || !o.State.AllApprox {
		t.Fatalf("all approximate: no share: %+v", o.State)
	}
	o = in{}
	if r.get(fmt.Sprintf("%s?at=%d", path, r.clk.Now().Add(-5*time.Minute).UnixMilli()), &o); o.State != nil && (o.State.Total == nil || len(o.State.Stores) != 0 || o.State.ByInstance != nil) {
		t.Fatalf("at a date only the total is told (arbitration 4), nothing of today's pass: %+v", o.State)
	}
}

// The restorations and the estimates: a retained one gives the rate and the span of an instance (600 bytes in a minute,
// 10 B/s, floor 100 and ceiling 300: 10 to 30 s); with none retained or no sure store the duration is unknown with its
// reason, never 0; the route serves what the pass holds and nothing at a date.
func TestStreamsRouteRestoresAndEstimates(t *testing.T) {
	line := func(v string, from int64) store.StreamsRestore {
		return store.StreamsRestore{Receiver: "b", FromMs: from, ToMs: from + 60_000, Bytes: 600, Partitions: 2, Verdict: v}
	}
	full := streams.State{Complete: true, ByInstance: []streams.InstanceState{{ID: "b", Host: "h", Floor: 100, Ceil: 300}}}
	rs, es := streamsRestoreViewsFrom([]store.StreamsRestore{line("kept", 1000), line("short", 500)}, full)
	if len(rs) != 2 || len(es) != 1 || !es[0].Known || es[0].Rate != 10 || es[0].MinMs != 10_000 || es[0].MaxMs != 30_000 || !es[0].Range || es[0].Excluded["short"] != 1 {
		t.Fatalf("kept: %+v %+v", rs, es)
	}
	if _, es = streamsRestoreViewsFrom(nil, full); es[0].Known || es[0].Reason != streams.NoDurationNoRestore || es[0].MaxMs != 0 {
		t.Fatalf("none retained: %+v", es)
	}
	if _, es = streamsRestoreViewsFrom([]store.StreamsRestore{line("kept", 1)}, streams.State{Complete: true, Stores: []streams.StoreState{{Name: "a", Complete: true}}}); es[0].Known || es[0].Reason != streams.NoDurationNoInstance {
		t.Fatalf("no member: %+v", es)
	}
	if _, es = streamsRestoreViewsFrom([]store.StreamsRestore{line("kept", 1)}, streams.State{Complete: true}); es[0].Known || es[0].Reason != streams.NoDurationStateless {
		t.Fatalf("stateless: %+v", es)
	}
	holds := streams.State{Complete: true, ByInstance: []streams.InstanceState{{ID: "b"}}}
	if _, es = streamsRestoreViewsFrom([]store.StreamsRestore{line("kept", 1)}, holds); es[0].Known || es[0].Reason != streams.NoDurationStateless || es[0].MaxMs != 0 {
		t.Fatalf("an instance with no sure store is not 0 ms: %+v", es)
	}
	if _, es = streamsRestoreViewsFrom([]store.StreamsRestore{line("kept", 1)}, streams.State{AllApprox: true, Complete: true}); es[0].Known || es[0].Reason != streams.NoDurationAllApprox {
		t.Fatalf("all approximate: %+v", es)
	}
	r := streamsRig(t)
	type in struct {
		Restores  []streamRestoreView  `json:"restores"`
		Estimates []streamEstimateView `json:"estimates"`
	}
	const path = "/api/v1/clusters/demo/streams/orders-enricher"
	var o in
	if r.get(path, &o); o.Restores != nil || o.Estimates != nil {
		t.Fatalf("before the first pass: %+v", o)
	}
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: 1, Apps: map[string]*streamsAppReport{"orders-enricher": {Restores: rs, Estimates: es}}}
	}
	r.c.streamsPass(r.ctx)
	r.get(path, &o)
	if len(o.Restores) != 2 || o.Restores[0].Verdict != "kept" || len(o.Estimates) != 1 {
		t.Fatalf("live: %+v", o)
	}
	o = in{}
	if r.get(fmt.Sprintf("%s?at=%d", path, r.clk.Now().Add(-5*time.Minute).UnixMilli()), &o); o.Restores != nil || o.Estimates != nil {
		t.Fatalf("at a date: %+v", o)
	}
}

// A topic from before the history has no date of appearance: the route does not say one.
func TestStreamsRouteATopicFromBeforeTheHistoryHasNoAppearedDate(t *testing.T) {
	r := streamsRig(t)
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: 1, Apps: map[string]*streamsAppReport{}, Abandoned: map[string]bool{"orders-enricher-x-changelog": true},
			Lives: map[string]streamsLifeOut{"orders-enricher-x-changelog": {Life: streams.Life{Topic: "orders-enricher-x-changelog", BeforeHistory: true, LastWrite: 9}, Status: streams.StatusAbandoned}}}
	}
	r.c.streamsPass(r.ctx)
	raw := map[string]any{}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &raw)
	lives, _ := raw["lives"].([]any)
	if len(lives) != 1 {
		t.Fatalf("lives: %v", raw["lives"])
	}
	l := lives[0].(map[string]any)
	if _, has := l["appeared"]; has || l["status"] != string(streams.StatusAbandoned) {
		t.Fatalf("no date of appearance on the route: %v", l)
	}
}

// The abandoned topic of a gone application with a generated name is not listed in the live application whose name
// is a prefix of it.
func TestStreamsLivesLeaveOutTheAbandonedOfAnotherApplication(t *testing.T) {
	gone := "orders-enricher-KSTREAM-aggregate-state-store-0000000003-changelog"
	rep := &streamsReport{Apps: map[string]*streamsAppReport{"orders": {}}, Abandoned: map[string]bool{gone: true},
		Lives: map[string]streamsLifeOut{gone: {Status: streams.StatusAbandoned, Life: streams.Life{Topic: gone}}}}
	if lives, _ := streamsLivesAndChecks(rep, &streams.Application{Name: "orders"}); len(lives) != 0 {
		t.Fatalf("lives of orders: %+v", lives)
	}
	if lives, _ := streamsLivesAndChecks(rep, &streams.Application{Name: "orders-enricher"}); len(lives) != 1 {
		t.Fatalf("lives of orders-enricher: %+v", lives)
	}
}

type fakeSeener struct {
	from, to int64
	calls    int
	err      error
}

func (f *fakeSeener) GroupsSeen(_ context.Context, from, to int64) ([]string, error) {
	f.from, f.to, f.calls = from, to, f.calls+1
	return []string{"app"}, f.err
}

func TestStreamsSeenAtReadsTheFifteenDaysBeforeTheDateOnce(t *testing.T) {
	const at = int64(1_700_000_000_000)
	f := &fakeSeener{}
	seen, ok := streamsSeenAt(context.Background(), f, at)
	if !ok || len(seen) != 1 || f.calls != 1 || f.to != at || f.from != at-streamsHistoryMs {
		t.Fatalf("%v %v %+v", seen, ok, f)
	}
	f = &fakeSeener{err: errors.New("no")}
	if _, ok := streamsSeenAt(context.Background(), f, at); ok {
		t.Fatal("a failed reading affirms nothing")
	}
}

func TestStreamsGestureNeedsASecondBroker(t *testing.T) {
	if streamsGestureOf(streams.CheckOneCopy, 1) || !streamsGestureOf(streams.CheckOneCopy, 2) || streamsGestureOf(streams.CheckNotCompacted, 3) {
		t.Fatal("the geste of a second copy needs two brokers, and only for the check of one copy")
	}
}

func TestGroupIsStreamsReadsTheGroupsSeenOnlyForAGroupThatCanBeOne(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders-agg-changelog"}, {Name: "payments"}}}
	calls := 0
	seenOn := func() ([]string, bool) { calls++; return []string{"orders"}, true }
	deduce := func([]string) []streams.Application { return []streams.Application{{Name: "orders"}} }
	if groupIsStreamsWith(topo, &source.Group{Name: "billing", ProtocolType: "consumer", Protocol: "range"}, seenOn, deduce) || calls != 0 {
		t.Fatalf("a group with no internal topic and no assignor of Streams reads nothing: %d", calls)
	}
	if !groupIsStreamsWith(topo, &source.Group{Name: "orders", ProtocolType: "consumer", Protocol: "range"}, seenOn, deduce) || calls != 1 {
		t.Fatalf("a group that owns an internal topic is read once: %d", calls)
	}
	calls = 0
	if !groupIsStreamsWith(topo, &source.Group{Name: "orders", ProtocolType: "consumer", Protocol: "stream"}, seenOn, deduce) || calls != 1 {
		t.Fatalf("%d", calls)
	}
}

// The geste proposes 3 copies, or as many as there are brokers when there are fewer; none where it is not ready.
func TestStreamsCopiesProposedIsTheSmallerOfThreeAndTheBrokers(t *testing.T) {
	for _, c := range []struct {
		check   string
		brokers int
		want    int
	}{{streams.CheckOneCopy, 2, 2}, {streams.CheckOneCopy, 3, 3}, {streams.CheckOneCopy, 12, 3}, {streams.CheckOneCopy, 1, 0}, {streams.CheckNotCompacted, 5, 0}} {
		if got := streamsCopiesProposed(c.check, c.brokers); got != c.want {
			t.Errorf("%s on %d brokers: %d, want %d", c.check, c.brokers, got, c.want)
		}
	}
}
