package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/replay"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// crossRig is two clusters on two fake brokers, a and b, behind local accounts: olga operates every
// cluster (a global role), rita too, sam operates a and only reads b.
type crossRig struct {
	t          *testing.T
	ctx        context.Context
	clk        *clock.Manual
	reg        *Registry
	st         *store.Store
	a, b       *Cluster
	fa, fb     *kfake.Cluster
	olga, rita *person
	sam        *person
	roles      *rolesRig
}

// crossOpts say what differs between the clusters of a rig: what follows "enabled: true" in the
// actions of each, and more settings of each cluster (a registry).
type crossOpts struct {
	aActions, bActions string
	aExtra, bExtra     string
	// aNoProduce, bNoProduce leave actions.produce closed: a rig opens it by default, for a replay
	// to another cluster needs it.
	aNoProduce, bNoProduce bool
	// masking is the masking: block of the configuration (rules and exemptions), "" for none.
	masking string
}

func produceOf(open bool) string {
	if open {
		return ", produce: true"
	}
	return ""
}

// newCrossRig makes the rig. a holds t and t-in (three partitions each), b holds t and t-in too.
func newCrossRig(t *testing.T, o crossOpts) *crossRig {
	t.Helper()
	ctx := context.Background()
	fa, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t", "t-in"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fa.Close)
	fb, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t", "t-in"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fb.Close)
	cfg, err := config.Parse([]byte(fmt.Sprintf(`
auth:
  mode: local
%s
clusters:
  - {id: a, name: A, bootstrap: [%s], actions: {enabled: true%s%s}%s}
  - {id: b, name: B, bootstrap: [%s], actions: {enabled: true%s%s}%s}
`, o.masking, fa.ListenAddrs()[0], produceOf(!o.aNoProduce), o.aActions, o.aExtra, fb.ListenAddrs()[0], produceOf(!o.bNoProduce), o.bActions, o.bExtra)))
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(t0)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := New(cfg.Clusters)
	reg.SetMasking(cfg.Masking.Rules)
	if err := reg.Open(ctx, t.TempDir(), clk, log); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc := auth.New(cfg.Auth, st, clk, log, false)
	svc.SetClusters(cfg.Clusters)
	svc.SetMasking(cfg.Masking)
	s := api.New(api.Options{Log: log, Clock: clk, Store: st, Auth: svc})
	Register(s, reg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	rr := &rolesRig{t: t, srv: srv, server: s, st: st, svc: svc, reg: reg}
	rr.addLocal("olga", auth.RoleOperator, nil)
	rr.addLocal("rita", auth.RoleOperator, nil)
	rr.addLocal("sam", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader})
	a, _ := reg.Get("a")
	b, _ := reg.Get("b")
	return &crossRig{t: t, ctx: ctx, clk: clk, reg: reg, st: st, a: a, b: b, fa: fa, fb: fb,
		roles: rr, olga: rr.must("olga", localPassword), rita: rr.must("rita", localPassword), sam: rr.must("sam", localPassword)}
}

// replayBody is a replay of t on a to the topic dst of the cluster to (empty: the same one).
func replayBody(dst, to string) actionBody {
	return actionBody{Kind: actTopicReplay, Topic: "t", Target: dst, TargetCluster: to}
}

func (r *crossRig) plan(who *person, cluster string, body actionBody) (int, string) {
	r.t.Helper()
	return who.do("POST", "/api/v1/clusters/"+cluster+"/actions/plan", body)
}

// planned previews a replay that is expected to answer, and decodes it.
func (r *crossRig) planned(who *person, cluster string, body actionBody) (planIn, replayView) {
	r.t.Helper()
	status, out := r.plan(who, cluster, body)
	var p planIn
	if status != 200 || json.Unmarshal([]byte(out), &p) != nil {
		r.t.Fatalf("plan: %d %s", status, out)
	}
	return p, p.replayView(r.t)
}

func (r *crossRig) execute(who *person, cluster string, body actionBody, p planIn) (int, string) {
	r.t.Helper()
	return who.do("POST", "/api/v1/clusters/"+cluster+"/actions/execute", struct {
		actionBody
		Fingerprint string `json:"fingerprint"`
		Confirm     string `json:"confirm,omitempty"`
	}{body, p.Fingerprint, p.Confirm})
}

// started previews and executes a replay, and gives its job.
func (r *crossRig) started(who *person, cluster string, body actionBody) int64 {
	r.t.Helper()
	p, _ := r.planned(who, cluster, body)
	status, out := r.execute(who, cluster, body, p)
	if status != 200 {
		r.t.Fatalf("execute: %d %s (%+v)", status, out, p.Blockers)
	}
	var res struct {
		Result struct {
			Replay int64 `json:"replay"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Result.Replay == 0 {
		r.t.Fatalf("no replay in %s: %v", out, err)
	}
	return res.Result.Replay
}

// drain steps the replays of a cluster until nothing is left to do, and gives the job.
func (r *crossRig) drain(c *Cluster, id int64) store.ReplayJob {
	r.t.Helper()
	for range 500 {
		worked, err := c.replays.Step(r.ctx)
		if err != nil {
			r.t.Fatal(err)
		}
		if !worked {
			break
		}
	}
	j, err := r.st.ReplayJobByID(r.ctx, c.Cfg.ID, id)
	if err != nil {
		r.t.Fatal(err)
	}
	return j
}

// log reads every message of a partition of a topic of a cluster.
func (r *crossRig) log(c *Cluster, topic string, partition int32) []source.Record {
	r.t.Helper()
	var out []source.Record
	if err := c.src.Scan(r.ctx, topic, partition, 0, func(rec source.Record) bool { out = append(out, rec); return true }); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// A replay to a topic of another cluster reads the source and writes there, to the byte, on the
// same partition, with the cluster of the source in the header; the preview writes nothing, says
// the target cluster, and the journal too. The target topic is looked for on the target cluster.
func TestAReplayToAnotherClusterWritesOnIt(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 40)

	body := replayBody("t-in", "b")
	body.Value = `"kind":"keep"`
	p, v := r.planned(r.olga, "a", body)
	if v.TargetCluster != "b" || !v.Keep || v.TargetPartitions != 3 || v.Messages != 60 || len(p.Blockers) != 0 || p.Confirm != "t-in" || p.Target != "t" {
		t.Fatalf("plan: %+v view %+v", p, v)
	}
	if p.warns("schema_ids_untranslated") || p.warns("replay_same_topic") || p.warns("replay_partitions_differ") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	if got := r.log(r.b, "t-in", 0); len(got) != 0 {
		t.Fatalf("the preview wrote %d messages", len(got))
	}
	// A topic that exists on the source cluster only is no target.
	r.a.src.TopicCreate(r.ctx, "only-a", 3, 1, nil)
	if p, _ := r.planned(r.olga, "a", replayBody("only-a", "b")); !p.blockedBy("target_unknown") {
		t.Errorf("a topic of the source cluster is a target on the other one: %+v", p.Blockers)
	}

	id := r.started(r.olga, "a", body)
	if a := lastAuditOf(t, r); a.Action != "action.topic.replay" || a.Target != "a/t" || !strings.Contains(string(a.Details), `"target_cluster":"b"`) {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
	job := r.drain(r.a, id)
	if job.State != store.ReplayDone || job.DoneMessages != 60 || job.Cluster != "a" || job.TargetCluster != "b" {
		t.Fatalf("job: %+v", job)
	}
	for part := range int32(3) {
		got := r.log(r.b, "t-in", part)
		if len(got) != 20 {
			t.Fatalf("partition %d: %d messages", part, len(got))
		}
		var want []source.Record
		for _, rec := range r.log(r.a, "t", part) {
			if strings.Contains(string(rec.Value), `"kind":"keep"`) {
				want = append(want, rec)
			}
		}
		for i, rec := range got {
			if string(rec.Key) != string(want[i].Key) || string(rec.Value) != string(want[i].Value) {
				t.Fatalf("partition %d message %d: %s %s", part, i, rec.Key, rec.Value)
			}
			origin, ok := header(rec, replay.HeaderName)
			var o replay.Origin
			if !ok || json.Unmarshal([]byte(origin), &o) != nil || o.Cluster != "a" || o.Topic != "t" || o.Partition != part || o.Offset != want[i].Offset {
				t.Fatalf("partition %d message %d: header %q", part, i, origin)
			}
		}
		if got := r.log(r.a, "t-in", part); len(got) != 0 {
			t.Errorf("the source cluster received %d messages", len(got))
		}
	}
}

// A target cluster that is the cluster of the source is the same cluster: the plan does not carry it,
// and it is the same plan, the same job and the same header as without it.
func TestATargetClusterThatIsTheSourceIsLeftOut(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	p0, v0 := r.planned(r.olga, "a", replayBody("t-in", ""))
	p1, v1 := r.planned(r.olga, "a", replayBody("t-in", "a"))
	if v1.TargetCluster != "" || v0.TargetCluster != "" || p0.Fingerprint != p1.Fingerprint {
		t.Fatalf("plans differ: %+v / %+v", v0, v1)
	}
	// Even a caller who does not reach it (sam operates a: this is the same cluster anyway).
	if status, out := r.plan(r.sam, "a", replayBody("t-in", "a")); status != 200 {
		t.Errorf("sam: %d %s", status, out)
	}
	id := r.started(r.olga, "a", replayBody("t-in", "a"))
	job := r.drain(r.a, id)
	if job.TargetCluster != "" || job.DoneMessages != 30 {
		t.Fatalf("job: %+v", job)
	}
	rec := r.log(r.a, "t-in", 0)[0]
	if origin, _ := header(rec, replay.HeaderName); strings.Contains(origin, "cluster") {
		t.Errorf("header: %s", origin)
	}
}

// Every way the target cluster is out of reach answers the same 404, which a cluster that does not
// exist answers too: it does not tell whether the cluster is there. The plan and the execution alike,
// and nothing starts.
func TestACrossReplayRefusesAClusterOutOfReachAsUnknown(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	_, want := r.plan(r.olga, "a", replayBody("t-in", "zzz"))
	if status, _ := r.plan(r.olga, "a", replayBody("t-in", "zzz")); status != 404 || !strings.Contains(want, "unknown cluster") {
		t.Fatalf("unknown: %d %s", status, want)
	}
	check := func(why string, who *person) {
		t.Helper()
		body := replayBody("t-in", "b")
		if status, out := r.plan(who, "a", body); status != 404 || out != want {
			t.Errorf("%s, plan: %d %s", why, status, out)
		}
		p := planIn{Fingerprint: "x", Confirm: "t-in"}
		if status, out := r.execute(who, "a", body, p); status != 404 || out != want {
			t.Errorf("%s, execute: %d %s", why, status, out)
		}
		if job, _ := r.a.replays.Active(r.ctx); job != nil {
			t.Errorf("%s: a replay started: %+v", why, job)
		}
	}
	check("a reader of the target", r.sam)

	r.b.Cfg.Actions.Enabled = false
	check("a target closed to actions", r.olga)
	r.b.Cfg.Actions.Enabled = true

	r.b.err = fmt.Errorf("it did not start")
	check("a target that did not start", r.olga)
	r.b.err = nil

	// A body that says target_cluster for another kind of action is a mistake, not a replay.
	status, out := r.plan(r.olga, "a", actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1, TargetCluster: "b"})
	if status != 400 || !strings.Contains(out, "target_cluster") {
		t.Errorf("another kind: %d %s", status, out)
	}
	// And it works when none of it holds.
	if _, v := r.planned(r.olga, "a", replayBody("t-in", "b")); v.TargetCluster != "b" {
		t.Errorf("view: %+v", v)
	}
}

// topics counts what a source is asked.
type topics struct {
	source.Source
	topology, topic atomic.Int32
}

func (s *topics) Topology(ctx context.Context) (*source.Topology, error) {
	s.topology.Add(1)
	return s.Source.Topology(ctx)
}

func (s *topics) Topic(ctx context.Context, name string) (*source.Topic, error) {
	s.topic.Add(1)
	return s.Source.Topic(ctx, name)
}

// Of the cluster it writes to, a replay reads the target topic and nothing else of its topology: not
// when it is previewed, not when it is run.
func TestACrossReplayReadsOnlyTheTargetTopicOfTheOtherCluster(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	spy := &topics{Source: r.b.src}
	r.b.src = spy
	id := r.started(r.olga, "a", replayBody("t-in", "b"))
	if job := r.drain(r.a, id); job.State != store.ReplayDone || job.DoneMessages != 30 {
		t.Fatalf("job: %+v", job)
	}
	if spy.topology.Load() != 0 || spy.topic.Load() == 0 {
		t.Errorf("the target cluster was asked its topology %d times and the topic %d", spy.topology.Load(), spy.topic.Load())
	}
}

// With fewer partitions on the target, the messages no longer go to the partition they came from, and
// the preview says so: the check of the "same partition" mode is on the target cluster.
func TestACrossReplayKeepsPartitionsOnlyWithAsManyOnTheTarget(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	if err := r.b.src.TopicCreate(r.ctx, "two", 2, 1, nil); err != nil {
		t.Fatal(err)
	}
	p, v := r.planned(r.olga, "a", replayBody("two", "b"))
	if v.Keep || v.SourcePartitions != 3 || v.TargetPartitions != 2 || !p.warns("replay_partitions_differ") {
		t.Fatalf("plan: %+v view %+v", p.Warnings, v)
	}
	id := r.started(r.olga, "a", replayBody("two", "b"))
	if job := r.drain(r.a, id); job.State != store.ReplayDone || job.DoneMessages != 30 {
		t.Fatalf("job: %+v", job)
	}
	total := 0
	for part := range int32(2) {
		total += len(r.log(r.b, "two", part))
	}
	if total != 30 {
		t.Errorf("%d messages on the target", total)
	}
}

// The warning that the identifiers of schema are not translated comes when the two clusters do not
// have the same registry addresses, or when only one has one.
func TestRegistriesDiffer(t *testing.T) {
	of := func(id string, sr *config.SchemaRegistry) *Cluster {
		return &Cluster{Cfg: config.Cluster{ID: id, SchemaRegistry: sr}}
	}
	urls := func(u ...string) *config.SchemaRegistry { return &config.SchemaRegistry{URLs: u} }
	for _, tc := range []struct {
		name string
		a, b *config.SchemaRegistry
		want bool
	}{
		{"none at all", nil, nil, false},
		{"the same one", urls("http://r:8081"), urls("http://r:8081"), false},
		{"the same set, another order and a slash", urls("http://r1:8081", "http://r2:8081"), urls("http://r2:8081/", "http://r1:8081"), false},
		{"another one", urls("http://r1:8081"), urls("http://r2:8081"), true},
		{"a bigger set", urls("http://r1:8081"), urls("http://r1:8081", "http://r2:8081"), true},
		{"one only", urls("http://r1:8081"), nil, true},
		{"the other only", nil, urls("http://r1:8081"), true},
		{"two simulated ones", &config.SchemaRegistry{Sim: true}, &config.SchemaRegistry{Sim: true}, true},
	} {
		if got := registriesDiffer(of("a", tc.a), of("b", tc.b)); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	// Two simulated registries of the same cluster are the same one.
	same := of("a", &config.SchemaRegistry{Sim: true})
	if registriesDiffer(same, same) {
		t.Error("a registry differs from itself")
	}
}

// The preview carries the warning when the registries of the two clusters are not the same.
func TestACrossReplayWarnsThatSchemaIdsAreNotTranslated(t *testing.T) {
	r := newCrossRig(t, crossOpts{
		aExtra: ", schema_registry: {urls: [\"http://registry-a:8081\"]}",
		bExtra: ", schema_registry: {urls: [\"http://registry-b:8081\"]}",
	})
	fill(t, r.fa, "t", 3, 10)
	p, _ := r.planned(r.olga, "a", replayBody("t-in", "b"))
	if got := p.warning("schema_ids_untranslated"); got != "b" {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	// On the same cluster it never comes.
	if p, _ := r.planned(r.olga, "a", replayBody("t-in", "")); p.warns("schema_ids_untranslated") {
		t.Errorf("warned for the same cluster: %+v", p.Warnings)
	}
	same := newCrossRig(t, crossOpts{
		aExtra: ", schema_registry: {urls: [\"http://registry:8081\"]}",
		bExtra: ", schema_registry: {urls: [\"http://registry:8081\"]}",
	})
	fill(t, same.fa, "t", 3, 10)
	if p, _ := same.planned(same.olga, "a", replayBody("t-in", "b")); p.warns("schema_ids_untranslated") {
		t.Errorf("warned for one registry: %+v", p.Warnings)
	}
}

// The locks of two clusters are taken in the order of their ids: two who ask for them the two ways
// round never wait for each other, and a cluster named twice is locked once.
func TestTheLocksOfTwoClustersAreTakenInOrder(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		for _, ids := range [][]string{{"lock-a", "lock-b"}, {"lock-b", "lock-a"}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 2000 {
					unlock := lockActions(ids...)
					unlock()
				}
			}()
		}
		wg.Wait()
		unlock := lockActions("lock-a", "lock-a", "")
		unlock()
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the locks wait for each other")
	}
}

// Two replays that cross, a to b and b to a, started together, both go through: they do not
// wait for each other's lock.
func TestTwoCrossedReplaysDoNotBlockEachOther(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	fill(t, r.fb, "t", 3, 10)
	type result struct {
		status int
		out    string
	}
	exec := func(who *person, from, to string) result {
		body := replayBody("t-in", to)
		_, out := r.plan(who, from, body)
		var p planIn
		if err := json.Unmarshal([]byte(out), &p); err != nil {
			return result{0, out}
		}
		status, out := r.execute(who, from, body, p)
		return result{status, out}
	}
	var wg sync.WaitGroup
	got := make([]result, 2)
	start := make(chan struct{})
	for i, c := range []struct {
		who      *person
		from, to string
	}{{r.olga, "a", "b"}, {r.rita, "b", "a"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got[i] = exec(c.who, c.from, c.to)
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	close(start)
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("two crossed replays wait for each other")
	}
	for i, g := range got {
		if g.status != 200 {
			t.Errorf("replay %d: %d %s", i, g.status, g.out)
		}
	}
	if job, _ := r.a.replays.Active(r.ctx); job == nil || job.TargetCluster != "b" {
		t.Errorf("job of a: %+v", job)
	}
	if job, _ := r.b.replays.Active(r.ctx); job == nil || job.TargetCluster != "a" {
		t.Errorf("job of b: %+v", job)
	}
}

// What resumes a replay that writes to another cluster: an operator of both, while the target is still
// configured and open to actions; the others have a 409 that says why. A pause and a cancel only
// ask the operator of the cluster of the source.
func TestAReplayToAnotherClusterResumesOnlyWhileTheTargetIsOpen(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	id := r.started(r.olga, "a", replayBody("t-in", "b"))
	command := func(who *person, what string) (int, string) {
		return who.do("POST", fmt.Sprintf("/api/v1/clusters/a/replays/%d/%s", id, what), struct{}{})
	}
	if status, out := command(r.sam, "pause"); status != 204 {
		t.Fatalf("pause by an operator of the source: %d %s", status, out)
	}
	refused := func(who *person, want string) {
		t.Helper()
		if status, out := command(who, "resume"); status != 409 || !strings.Contains(out, "replay_target_cluster") || !strings.Contains(out, want) {
			t.Errorf("resume, want %q: %d %s", want, status, out)
		}
		if j := r.drain(r.a, id); j.State != store.ReplayPaused {
			t.Errorf("job: %+v", j)
		}
	}
	refused(r.sam, "operator role on b")
	r.b.Cfg.Actions.Enabled = false
	refused(r.olga, "closed to actions")
	r.b.Cfg.Actions.Enabled = true
	r.b.err = fmt.Errorf("it did not start")
	refused(r.olga, "not started")
	r.b.err = nil

	// A target that left the configuration since (the job was made on a configuration of before).
	if status, out := command(r.olga, "cancel"); status != 204 {
		t.Fatalf("cancel: %d %s", status, out)
	}
	gone, err := r.a.replays.Start(r.ctx, store.ReplayJob{Actor: "olga", Source: "t", Target: "t-in", TargetCluster: "gone"},
		[]store.ReplayItem{{Partition: 0, From: 0, Until: 10, Messages: 10}})
	if err != nil {
		t.Fatal(err)
	}
	id = gone
	if err := r.a.replays.Pause(r.ctx, "olga", id); err != nil {
		t.Fatal(err)
	}
	refused(r.olga, "no longer in the configuration")
	if status, out := command(r.sam, "cancel"); status != 204 {
		t.Fatalf("cancel by an operator of the source: %d %s", status, out)
	}

	// All of it open: it resumes, and finishes.
	id = r.started(r.olga, "a", replayBody("t-in", "b"))
	if status, out := command(r.olga, "pause"); status != 204 {
		t.Fatalf("pause: %d %s", status, out)
	}
	if status, out := command(r.olga, "resume"); status != 204 {
		t.Fatalf("resume: %d %s", status, out)
	}
	if job := r.drain(r.a, id); job.State != store.ReplayDone || job.DoneMessages != 30 {
		t.Errorf("job: %+v", job)
	}
}

// A target cluster closed to actions, or not started, after the job began fails the lots (the
// runner finds the cluster at each one), and after three the job waits for an operator.
func TestAReplayWhoseTargetClosesFailsThenPauses(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	id := r.started(r.olga, "a", replayBody("t-in", "b"))
	r.b.Cfg.Actions.Enabled = false
	for range 3 {
		if _, err := r.a.replays.Step(r.ctx); err == nil || !strings.Contains(err.Error(), "closed to actions") {
			t.Fatalf("step: %v", err)
		}
	}
	job, err := r.st.ReplayJobByID(r.ctx, "a", id)
	if err != nil || job.State != store.ReplayPaused || job.DoneMessages != 0 || !strings.Contains(job.Reason, "closed to actions") {
		t.Fatalf("job: %+v %v", job, err)
	}
	if got := r.log(r.b, "t-in", 0); len(got) != 0 {
		t.Errorf("%d messages on the target", len(got))
	}
}

// The way the registry gives the source of a target: never a panic, and what is wrong said.
func TestTheRegistryGivesTheSourceOfATargetCluster(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	if src, err := r.reg.replayTarget("b"); err != nil || src == nil {
		t.Fatalf("b: %v", err)
	}
	for id, want := range map[string]string{"zzz": "not in the configuration", "": "not in the configuration"} {
		if _, err := r.reg.replayTarget(id); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", id, err)
		}
	}
	r.b.err = fmt.Errorf("it did not start")
	if _, err := r.reg.replayTarget("b"); err == nil || !strings.Contains(err.Error(), "not started") {
		t.Errorf("a cluster not started: %v", err)
	}
}

// lastAuditOf gives the latest entry of the journal.
func lastAuditOf(t *testing.T, r *crossRig) store.AuditEntry {
	t.Helper()
	entries, err := r.st.Audits(r.ctx, 1, 0)
	if err != nil || len(entries) != 1 {
		t.Fatalf("audit: %v %v", entries, err)
	}
	return entries[0]
}

// A replay to another cluster is refused when the target cluster does not open actions.produce, and the
// same cluster does not ask for it.
func TestACrossReplayIsRefusedWhenTheTargetClusterDoesNotOpenProduce(t *testing.T) {
	r := newCrossRig(t, crossOpts{bNoProduce: true})
	fill(t, r.fa, "t", 3, 10)
	if p, _ := r.planned(r.olga, "a", replayBody("t-in", "b")); !p.blockedBy("produce_actions_disabled") {
		t.Errorf("not blocked: %+v", p.Blockers)
	}
	if got := r.log(r.b, "t-in", 0); len(got) != 0 {
		t.Errorf("%d messages written", len(got))
	}
}

// A masked account does not replay to another cluster, into a topic that does not mask what the source
// masks; one that is covered is let through.
func TestAMaskedReplayToAnotherClusterIsRefusedTowardAnUncoveredTarget(t *testing.T) {
	r := newCrossRig(t, crossOpts{masking: crossMasking})
	fill(t, r.fa, "t", 3, 10)
	p, _ := r.planned(r.olga, "a", replayBody("t-in", "b"))
	if !p.blockedBy("replay_target_not_masked") {
		t.Errorf("not blocked: %+v", p.Blockers)
	}
	body := replayBody("t-in", "b")
	if status, _ := r.execute(r.olga, "a", body, p); status == 200 {
		t.Error("the replay was started")
	}
}
