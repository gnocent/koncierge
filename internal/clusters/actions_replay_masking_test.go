package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/masking"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// maskedReplayRig is a fake broker whose topic t holds customers with an e-mail, behind
// the real authentication: alice operates the cluster and is masked, carol operates it
// and is exempted.
type maskedReplayRig struct {
	t            *testing.T
	ctx          context.Context
	c            *Cluster
	st           *store.Store
	clk          *clock.Manual
	alice, carol *person
	carol2       *person // exempted too; only with a rig that submits to approval
	targets      int
}

const (
	replayMaskedEmail = "a•••@x.org" // what the rule gives for alice@x.org
	replayPerPart     = 10           // messages on each of the three partitions
)

func newMaskedReplayRig(t *testing.T) *maskedReplayRig {
	t.Helper()
	return newMaskedReplayRigOf(t, "")
}

// newMaskedReplayRigOf is the rig with more in the actions of the cluster (", approval: [messages]"
// makes a replay wait for the approval of a second operator). carol2 operates it and is exempted too.
func newMaskedReplayRigOf(t *testing.T, actions string) *maskedReplayRig {
	t.Helper()
	ctx := context.Background()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cfg, err := config.Parse([]byte(fmt.Sprintf(`
auth:
  mode: local
masking:
  rules:
    - {name: pii-email, topics: [t, "dst-*"], fields: [value.customer.email], method: email, category: pii}
    - {name: pii-other, topics: ["hashed-*"], fields: [value.customer.email], method: all, category: pii}
  exempt:
    users: [carol, carol2]
clusters:
  - {id: demo, name: Demo, bootstrap: [%s], actions: {enabled: true%s}}
`, fc.ListenAddrs()[0], actions)))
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
	c, _ := reg.Get("demo")

	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	for p := range 3 {
		var recs []*kgo.Record
		for i := range replayPerPart {
			who := []string{"alice", "bob"}[i%2]
			recs = append(recs, &kgo.Record{Topic: "t", Partition: int32(p), Key: fmt.Appendf(nil, "k%d-%d", p, i),
				Value:   fmt.Appendf(nil, `{"id":"%d-%d","customer":{"email":"%s@x.org","name":"N"}}`, p, i, who),
				Headers: []kgo.RecordHeader{{Key: "trace", Value: fmt.Appendf(nil, "t-%d-%d", p, i)}}})
		}
		if err := prod.ProduceSync(ctx, recs...).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	rr := &rolesRig{t: t, srv: srv, server: s, st: st, svc: svc, reg: reg}
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"demo": auth.RoleOperator})
	rr.addLocal("carol", auth.RoleNone, map[string]auth.Role{"demo": auth.RoleOperator})
	rr.addLocal("carol2", auth.RoleNone, map[string]auth.Role{"demo": auth.RoleOperator})
	return &maskedReplayRig{t: t, ctx: ctx, c: c, st: st, clk: clk, alice: rr.must("alice", localPassword), carol: rr.must("carol", localPassword), carol2: rr.must("carol2", localPassword)}
}

// target creates a topic of three partitions that a replay writes to.
func (m *maskedReplayRig) target() string {
	m.t.Helper()
	m.targets++
	name := fmt.Sprintf("dst-%d", m.targets)
	if err := m.c.src.TopicCreate(m.ctx, name, 3, 1, nil); err != nil {
		m.t.Fatal(err)
	}
	m.c.coll.CollectTopology(m.ctx)
	m.c.coll.CollectOffsets(m.ctx)
	m.clk.Advance(15 * time.Second)
	return name
}

// bare creates a topic that no rule aims at; hashed one that masks the same field by another method (all instead of email).
func (m *maskedReplayRig) bare(prefix string) string {
	m.t.Helper()
	m.targets++
	name := fmt.Sprintf("%s-%d", prefix, m.targets)
	if err := m.c.src.TopicCreate(m.ctx, name, 3, 1, nil); err != nil {
		m.t.Fatal(err)
	}
	m.c.coll.CollectTopology(m.ctx)
	m.c.coll.CollectOffsets(m.ctx)
	m.clk.Advance(15 * time.Second)
	return name
}

// plan previews a replay of t for who.
func (m *maskedReplayRig) plan(who *person, target, value string) (planIn, replayView) {
	m.t.Helper()
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: target, Value: value}
	status, out := who.do("POST", "/api/v1/clusters/demo/actions/plan", body)
	var p planIn
	if status != 200 || json.Unmarshal([]byte(out), &p) != nil {
		m.t.Fatalf("plan: %d %s", status, out)
	}
	return p, p.replayView(m.t)
}

// replay previews and runs a replay for who, and carries it out: the status of the
// execution, the job (zero when none was made) and the preview.
func (m *maskedReplayRig) replay(who *person, target, value string) (int, store.ReplayJob, replayView) {
	m.t.Helper()
	p, view := m.plan(who, target, value)
	body := executeBody{actionBody: actionBody{Kind: actTopicReplay, Topic: "t", Target: target, Value: value}, Fingerprint: p.Fingerprint, Confirm: p.Confirm}
	status, out := who.do("POST", "/api/v1/clusters/demo/actions/execute", body)
	if status != 200 {
		return status, store.ReplayJob{}, view
	}
	var res struct {
		Result struct {
			Replay int64 `json:"replay"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		m.t.Fatalf("%v: %s", err, out)
	}
	return status, m.drain(res.Result.Replay), view
}

func (m *maskedReplayRig) drain(id int64) store.ReplayJob {
	m.t.Helper()
	for range 500 {
		worked, err := m.c.replays.Step(m.ctx)
		if err != nil {
			m.t.Fatal(err)
		}
		if !worked {
			j, err := m.st.ReplayJobByID(m.ctx, "demo", id)
			if err != nil {
				m.t.Fatal(err)
			}
			return j
		}
	}
	m.t.Fatal("the replay does not end")
	return store.ReplayJob{}
}

// copied gives every message of a topic.
func (m *maskedReplayRig) copied(topic string) []source.Record {
	m.t.Helper()
	var out []source.Record
	for p := range int32(3) {
		if err := m.c.src.Scan(m.ctx, topic, p, 0, func(rec source.Record) bool { out = append(out, rec); return true }); err != nil {
			m.t.Fatal(err)
		}
	}
	return out
}

// A filter on the e-mail in the clear finds nothing for an account that is masked: the
// count of the preview does not tell whether a hidden value is there. The plan is blocked
// as an empty one, and no job is made.
func TestAMaskedAccountCountsNothingOnAHiddenValue(t *testing.T) {
	m := newMaskedReplayRig(t)
	dst := m.target()
	p, view := m.plan(m.alice, dst, "alice@x.org")
	if view.Messages != 0 || !view.Masked || !p.blockedBy("replay_empty") {
		t.Fatalf("view %+v, plan %+v", view, p)
	}
	if status, job, _ := m.replay(m.alice, dst, "alice@x.org"); status == 200 || job.ID != 0 {
		t.Fatalf("a replay that copies nothing was started: %d %+v", status, job)
	}
	if got := m.copied(dst); len(got) != 0 {
		t.Errorf("%d messages copied", len(got))
	}
}

// The runner judges a job that is Masked on the masked messages, whatever the preview
// said: a filter on the clear value copies nothing.
func TestTheRunnerFiltersAMaskedJobOnTheMaskedValue(t *testing.T) {
	m := newMaskedReplayRig(t)
	dst := m.target()
	var items []store.ReplayItem
	for p := range int32(3) {
		items = append(items, store.ReplayItem{Partition: p, From: 0, Until: replayPerPart, Messages: 5})
	}
	id, err := m.c.replays.Start(m.ctx, store.ReplayJob{Actor: "alice", Source: "t", Target: dst,
		Spec: store.ReplaySpec{Value: "alice@x.org", Keep: true, Masked: true}}, items)
	if err != nil {
		t.Fatal(err)
	}
	job := m.drain(id)
	if job.State != store.ReplayDone || job.DoneMessages != 0 {
		t.Fatalf("job: %+v", job)
	}
	if got := m.copied(dst); len(got) != 0 {
		t.Errorf("%d messages copied", len(got))
	}
}

// An exempted account filters on the clear value: it counts and copies the messages, and
// what is copied is what Kafka holds, to the byte.
func TestAnExemptedAccountReplaysOnTheClearValueAsItIs(t *testing.T) {
	m := newMaskedReplayRig(t)
	dst := m.target()
	status, job, view := m.replay(m.carol, dst, "alice@x.org")
	if status != 200 || view.Masked || view.Messages != 15 || job.Spec.Masked || job.DoneMessages != 15 {
		t.Fatalf("status %d, view %+v, job %+v", status, view, job)
	}
	got := m.copied(dst)
	if len(got) != 15 {
		t.Fatalf("%d messages copied", len(got))
	}
	// Each source message that holds the e-mail is on the target, as it is.
	want := map[string]source.Record{}
	for _, rec := range m.copied("t") {
		if bytes.Contains(rec.Value, []byte("alice@x.org")) {
			want[string(rec.Key)] = rec
		}
	}
	for _, rec := range got {
		src, ok := want[string(rec.Key)]
		if !ok || !bytes.Equal(rec.Value, src.Value) {
			t.Errorf("copied %q: %s", rec.Key, rec.Value)
		}
		delete(want, string(rec.Key))
	}
	if len(want) != 0 {
		t.Errorf("not copied: %d", len(want))
	}
	// The masked text is not in the topic: the exempted account finds nothing with it.
	if _, view := m.plan(m.carol, m.target(), replayMaskedEmail); view.Messages != 0 {
		t.Errorf("the masked text found %d messages in the clear", view.Messages)
	}
}

// A masked account filters on what it sees: the filter on the masked value finds the
// messages, and what is copied is not masked.
func TestAMaskedAccountFiltersOnTheMaskedValueAndCopiesTheMessagesAsTheyAre(t *testing.T) {
	m := newMaskedReplayRig(t)
	dst := m.target()
	status, job, view := m.replay(m.alice, dst, replayMaskedEmail)
	if status != 200 || !view.Masked || view.Messages != 15 || !job.Spec.Masked || job.DoneMessages != 15 {
		t.Fatalf("status %d, view %+v, job %+v", status, view, job)
	}
	got := m.copied(dst)
	if len(got) != 15 {
		t.Fatalf("%d messages copied", len(got))
	}
	for _, rec := range got {
		if !strings.Contains(string(rec.Value), `"email":"alice@x.org"`) {
			t.Errorf("a copy is masked or is not the one asked for: %s", rec.Value)
		}
	}
	// The job tells that its filters were judged masked.
	if _, out := m.alice.do("GET", fmt.Sprintf("/api/v1/clusters/demo/replays/%d", job.ID), nil); !strings.Contains(out, `"masked":true`) {
		t.Errorf("job: %s", out)
	}
}

// A masked account does not replay into a topic that does not mask what the source masks: the copy
// is not masked, so the target would show the clear value. The same masking by another method does
// not cover it either. Nothing is written. An exempted account is not concerned.
func TestAMaskedAccountDoesNotReplayIntoATargetThatIsNotMaskedTheSame(t *testing.T) {
	m := newMaskedReplayRig(t)
	for _, prefix := range []string{"plain", "hashed"} {
		dst := m.bare(prefix)
		p, _ := m.plan(m.alice, dst, replayMaskedEmail)
		if !p.blockedBy("replay_target_not_masked") {
			t.Errorf("%s: not blocked: %+v", prefix, p)
		}
		if status, job, _ := m.replay(m.alice, dst, replayMaskedEmail); status == 200 || job.ID != 0 {
			t.Errorf("%s: a replay was started: %d %+v", prefix, status, job)
		}
		if got := m.copied(dst); len(got) != 0 {
			t.Errorf("%s: %d messages copied", prefix, len(got))
		}
		if p, _ := m.plan(m.carol, dst, "alice@x.org"); p.blockedBy("replay_target_not_masked") {
			t.Errorf("%s: an exempted account is blocked: %+v", prefix, p)
		}
	}
}

// The names of headers have no case: a target that masks headers.Trace covers a source that masks headers.trace.
func TestUncoveredFieldsComparesHeaderNamesWithoutCase(t *testing.T) {
	rule := func(name, field, method string) config.MaskRule {
		return config.MaskRule{Name: name, Topics: []string{"*"}, Fields: []string{field}, Method: method, Category: "pii"}
	}
	src := masking.New([]config.MaskRule{rule("s", "headers.trace", "all"), rule("v", "value.a", "all")}).For("t")
	dst := masking.New([]config.MaskRule{rule("d", "headers.Trace", "all")}).For("t")
	if got := uncoveredFields(src, dst); len(got) != 1 || got[0] != "value.a" {
		t.Errorf("uncovered: %v", got)
	}
}
