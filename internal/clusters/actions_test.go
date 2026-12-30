package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/offsets"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const openCluster = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true}\n"

type planIn struct {
	Kind        string           `json:"kind"`
	Target      string           `json:"target"`
	Destructive bool             `json:"destructive"`
	Confirm     string           `json:"confirm"`
	Reversible  bool             `json:"reversible"`
	Blockers    []note           `json:"blockers"`
	Warnings    []note           `json:"warnings"`
	Before      json.RawMessage  `json:"before"`
	After       json.RawMessage  `json:"after"`
	Changes     []offsets.Change `json:"changes"`
	Fingerprint string           `json:"fingerprint"`
	// ExecutionToken is what a preview of a message.produce gives, for its execution to send back.
	ExecutionToken string         `json:"execution_token"`
	SchemaReaders  *schemaReaders `json:"schema_readers"`
	Validated      *validated     `json:"validated"`
}

func (p planIn) blockedBy(code string) bool {
	for _, n := range p.Blockers {
		if n.Code == code {
			return true
		}
	}
	return false
}

func (p planIn) warns(code string) bool {
	for _, n := range p.Warnings {
		if n.Code == code {
			return true
		}
	}
	return false
}

// post sends a JSON body and gives the status and the answer.
func (r *rig) post(path string, body any) (int, []byte) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(r.http.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func (r *rig) plan(body actionBody) planIn {
	r.t.Helper()
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	if status != 200 {
		r.t.Fatalf("plan %s: %d %s", body.Kind, status, out)
	}
	var p planIn
	if err := json.Unmarshal(out, &p); err != nil {
		r.t.Fatal(err)
	}
	if p.ExecutionToken != "" {
		if r.tokens == nil {
			r.tokens = map[string]string{}
		}
		r.tokens[p.Fingerprint] = p.ExecutionToken
	}
	return p
}

// execute sends the execution of a body with the fingerprint of its preview, and the execution token that this preview
// gave when it gave one (a message.produce).
func (r *rig) execute(body actionBody, fingerprint, confirm string) (int, []byte) {
	r.t.Helper()
	return r.post("/api/v1/clusters/demo/actions/execute", executeBody{actionBody: body, Fingerprint: fingerprint, Confirm: confirm, ExecutionToken: r.tokens[fingerprint]})
}

// apply previews and runs an action that must go through.
func (r *rig) apply(body actionBody) {
	r.t.Helper()
	p := r.plan(body)
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 200 {
		r.t.Fatalf("execute %s: %d %s (%+v)", body.Kind, status, out, p.Blockers)
	}
}

func (r *rig) commitsOf(group string) map[string]map[int32]int64 {
	r.t.Helper()
	s, err := r.c.src.Offsets(r.ctx, []string{}, []string{group})
	if err != nil {
		r.t.Fatal(err)
	}
	return s.Commits[group]
}

func (r *rig) lastAudit() store.AuditEntry {
	r.t.Helper()
	entries, err := r.server.Store().Audits(r.ctx, 1, 0)
	if err != nil || len(entries) != 1 {
		r.t.Fatalf("audit: %v %v", entries, err)
	}
	return entries[0]
}

func TestActionsAreClosedByDefault(t *testing.T) {
	r := newRig(t)
	r.run(1)
	var list struct {
		Items []Summary `json:"items"`
	}
	r.get("/api/v1/clusters", &list)
	if list.Items[0].Actions {
		t.Error("open by default")
	}
	body := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}
	for _, path := range []string{"plan", "execute"} {
		status, out := r.post("/api/v1/clusters/demo/actions/"+path, body)
		if status != 403 || !strings.Contains(string(out), "actions_disabled") {
			t.Errorf("%s: %d %s", path, status, out)
		}
	}
	o := rigWith(t, openCluster)
	o.run(1)
	o.get("/api/v1/clusters", &list)
	if !list.Items[0].Actions {
		t.Error("opened cluster seen as closed")
	}
}

func TestPreviewWritesNothing(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	body := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 3, Replication: 3}
	p := r.plan(body)
	if len(p.Blockers) != 0 || p.Destructive || p.Fingerprint == "" {
		t.Fatalf("plan: %+v", p)
	}
	topo, _ := r.c.src.Topology(r.ctx)
	if topo.Topic("fresh") != nil {
		t.Fatal("the preview created the topic")
	}
	if status, _ := r.execute(body, "", ""); status != 409 {
		t.Errorf("no fingerprint: %d", status)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	// The answer comes after a new reading: the view is already up to date.
	if r.c.coll.Latest().Topology.Topic("fresh") == nil {
		t.Error("the latest reading misses the topic")
	}
	a := r.lastAudit()
	if a.Action != "action.topic.create" || a.Target != "demo/fresh" {
		t.Errorf("audit: %+v", a)
	}
	again := r.plan(body)
	if !again.blockedBy("topic_exists") {
		t.Errorf("created twice: %+v", again)
	}
	if status, out := r.execute(body, again.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("blocked: %d %s", status, out)
	}
}

func TestPlanRefusals(t *testing.T) {
	r := rigWith(t, produceCluster)
	r.run(1)
	for name, body := range map[string]actionBody{
		"kind":         {Kind: "topic.nope"},
		"name":         {Kind: actTopicCreate, Topic: "no way", Partitions: 1, Replication: 1},
		"partitions":   {Kind: actTopicCreate, Topic: "x", Replication: 1},
		"no config":    {Kind: actTopicConfig, Topic: "orders"},
		"group":        {Kind: actOffsetsReset, To: "latest"},
		"to":           {Kind: actOffsetsReset, Group: "analytics"},
		"source":       {Kind: actOffsetsAlign, Group: "analytics"},
		"clean topics": {Kind: actOffsetsClean},
		"date":         {Kind: actOffsetsReset, Group: "analytics", To: "date:x"},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	for _, body := range []actionBody{
		{Kind: actTopicDelete, Topic: "nope"},
		{Kind: actTopicPartitions, Topic: "nope", Partitions: 3},
		{Kind: actProduce, Topic: "nope"},
		{Kind: actOffsetsRestore, AuditID: 999},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 404 {
			t.Errorf("%s: %d %s", body.Kind, status, out)
		}
	}
	if p := r.plan(actionBody{Kind: actTopicCreate, Topic: "x", Partitions: 1, Replication: 99}); !p.blockedBy("replication_above_brokers") {
		t.Errorf("replication: %+v", p)
	}
	if p := r.plan(actionBody{Kind: actTopicCreate, Topic: "x", Partitions: 1, Replication: 1}); len(p.Blockers) != 0 || !p.warns("low_replication") {
		t.Errorf("low replication: %+v", p)
	}
	three := "3"
	if p := r.plan(actionBody{Kind: actTopicCreate, Topic: "x", Partitions: 1, Replication: 2, Config: map[string]*string{"min.insync.replicas": &three}}); !p.blockedBy("min_isr_above_replication") {
		t.Errorf("min ISR: %+v", p)
	}
}

func TestTopicConfigAction(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	short := "3600000"
	body := actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": &short}}
	p := r.plan(body)
	if !p.warns("retention_shorter") || !p.Reversible || !strings.Contains(string(p.Before), "604800000") {
		t.Fatalf("plan: %+v %s", p, p.Before)
	}
	r.apply(body)
	entries, err := r.c.src.TopicConfig(r.ctx, "orders")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || (e.Key == "retention.ms" && e.Value == short && e.Source == source.ConfigDynamicTopic)
	}
	if !found {
		t.Errorf("config: %+v", entries)
	}
	if p := r.plan(body); !p.blockedBy("no_change") {
		t.Errorf("same value: %+v", p)
	}
	back := actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": nil}}
	r.apply(back)
	if topo, _ := r.c.src.Topology(r.ctx); topo.Topic("orders").Config["retention.ms"] != "" {
		t.Error("the key stayed")
	}
}

func TestPartitionsAction(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	if p := r.plan(actionBody{Kind: actTopicPartitions, Topic: "orders", Partitions: 6}); !p.blockedBy("partitions_only_grow") {
		t.Errorf("same count: %+v", p)
	}
	body := actionBody{Kind: actTopicPartitions, Topic: "orders", Partitions: 8}
	if p := r.plan(body); !p.warns("keys_move") {
		t.Errorf("keys: %+v", p)
	}
	r.apply(body)
	if got := len(r.c.coll.Latest().Topology.Topic("orders").Partitions); got != 8 {
		t.Errorf("partitions: %d", got)
	}
}

func TestDeleteTakesTheName(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	body := actionBody{Kind: actTopicDelete, Topic: "orders"}
	p := r.plan(body)
	if !p.Destructive || p.Confirm != "orders" || p.Reversible || !p.warns("topic_has_readers") {
		t.Fatalf("plan: %+v", p)
	}
	if status, out := r.execute(body, p.Fingerprint, "order"); status != 400 || !strings.Contains(string(out), "confirm_mismatch") {
		t.Errorf("wrong name: %d %s", status, out)
	}
	if topo, _ := r.c.src.Topology(r.ctx); topo.Topic("orders") == nil {
		t.Fatal("deleted without the name")
	}
	if status, out := r.execute(body, p.Fingerprint, "orders"); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if topo, _ := r.c.src.Topology(r.ctx); topo.Topic("orders") != nil {
		t.Error("still there")
	}
	if p := r.plan(actionBody{Kind: actTopicDelete, Topic: "__consumer_offsets"}); !p.blockedBy("topic_internal") {
		t.Errorf("deleting __consumer_offsets is not blocked by topic_internal: %+v", p)
	}
}

// A plan does not go stale because a topic grows.
func TestFingerprintFollowsTheStart(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	del := actionBody{Kind: actTopicDelete, Topic: "orders"}
	a := r.plan(del)
	r.run(4)
	if b := r.plan(del); a.Fingerprint != b.Fingerprint {
		t.Error("the traffic made a delete stale")
	}
	reset := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest"}
	before := r.plan(reset)
	r.run(4)
	if p := r.plan(reset); p.Fingerprint != before.Fingerprint {
		t.Error("the end of the log made a reset stale")
	}
	if err := r.c.src.OffsetsCommit(r.ctx, "analytics", map[string]map[int32]int64{"orders": {0: 3}}); err != nil {
		t.Fatal(err)
	}
	if status, out := r.execute(reset, before.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("stale: %d %s", status, out)
	}
}

func TestResetAndRestore(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	before := r.commitsOf("analytics")

	// Forward goes through, back asks for it.
	r.apply(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest"})
	moved := r.commitsOf("analytics")
	for p, o := range moved["orders"] {
		if o <= before["orders"][p] {
			t.Errorf("partition %d: %d, was %d", p, o, before["orders"][p])
		}
	}
	id := r.lastAudit().ID
	r.run(1)
	back := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "earliest"}
	p := r.plan(back)
	if !p.blockedBy("offsets_backward") {
		t.Fatalf("backward: %+v", p)
	}
	back.Force = true
	if p := r.plan(back); len(p.Blockers) != 0 || !p.warns("offsets_backward") {
		t.Fatalf("forced: %+v", p)
	}

	// Restore puts back what the journal holds, and moves back on its own.
	body := actionBody{Kind: actOffsetsRestore, AuditID: id}
	if p := r.plan(body); len(p.Blockers) != 0 || len(p.Changes) == 0 || p.Target != fmt.Sprintf("journal:%d", id) {
		t.Fatalf("restore: %+v", p)
	}
	r.apply(body)
	got := r.commitsOf("analytics")
	for topic, parts := range before {
		for partition, o := range parts {
			if got[topic][partition] != o {
				t.Errorf("%s/%d: %d, was %d", topic, partition, got[topic][partition], o)
			}
		}
	}
	if a := r.lastAudit(); a.Action != "action.offsets.restore" {
		t.Errorf("audit: %+v", a)
	}
}

func TestResetToADateAndPartitions(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	at := r.clk.Now().UnixMilli()
	r.run(8)
	body := actionBody{Kind: actOffsetsReset, Group: "analytics", To: fmt.Sprintf("date:%d", at), Topics: []string{"orders"}, Only: []int32{1}, Force: true}
	p := r.plan(body)
	if len(p.Changes) != 1 || p.Changes[0].Partition != 1 {
		t.Fatalf("plan: %+v", p)
	}
	want, err := r.c.src.OffsetAfter(r.ctx, "orders", 1, at)
	if err != nil || p.Changes[0].New != want {
		t.Errorf("new %d, want %d, %v", p.Changes[0].New, want, err)
	}
}

func TestActiveGroupIsRefused(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	body := actionBody{Kind: actOffsetsReset, Group: "billing", To: "earliest", Force: true}
	p := r.plan(body)
	if !p.blockedBy("group_active") {
		t.Fatalf("active: %+v", p)
	}
	if status, _ := r.execute(body, p.Fingerprint, ""); status != 409 {
		t.Errorf("execute: %d", status)
	}
}

func TestAlignDeleteClean(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	r.apply(actionBody{Kind: actOffsetsAlign, Group: "analytics", Source: "billing", Topics: []string{"orders"}})
	got, want := r.commitsOf("analytics")["orders"], r.commitsOf("billing")["orders"]
	for p, o := range got {
		if o > want[p] {
			t.Errorf("partition %d: %d past %d", p, o, want[p])
		}
	}

	del := actionBody{Kind: actOffsetsDelete, Group: "analytics", Topics: []string{"orders"}, Only: []int32{0}}
	p := r.plan(del)
	if !p.Destructive || p.Confirm != "analytics" || !p.Reversible || len(p.Changes) != 1 || p.Changes[0].New != offsets.None {
		t.Fatalf("delete: %+v", p)
	}
	if status, out := r.execute(del, p.Fingerprint, "analytics"); status != 200 {
		t.Fatalf("delete: %d %s", status, out)
	}
	if _, ok := r.commitsOf("analytics")["orders"][0]; ok {
		t.Error("offset still there")
	}
	if _, ok := r.commitsOf("analytics")["orders"][1]; !ok {
		t.Error("another partition went")
	}

	// Clean leaves one group per topic; here the active one has the lead.
	clean := actionBody{Kind: actOffsetsClean, Topics: []string{"orders"}, Keep: "billing"}
	if p := r.plan(clean); !p.Destructive || p.Confirm != "orders" {
		t.Errorf("clean: %+v", p)
	}
}

// The groups of a topic, at once: aligned on a reference, or all erased but
// the reference, in one plan each; an active group blocks it; the reference and
// the other topics do not move; several groups only on named topics.
func TestTheGroupsOfATopicAtOnce(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	ref := r.commitsOf("analytics")["orders"]
	if len(ref) != 6 {
		t.Fatalf("analytics: %v", ref)
	}
	behind := map[int32]int64{}
	for p, o := range ref {
		behind[p] = o / 2
	}
	for _, g := range []string{"late-1", "late-2"} {
		if err := r.c.src.OffsetsCommit(r.ctx, g, map[string]map[int32]int64{"orders": behind}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.c.src.OffsetsCommit(r.ctx, "late-2", map[string]map[int32]int64{"payments": {0: 1}}); err != nil {
		t.Fatal(err)
	}

	align := actionBody{Kind: actOffsetsAlign, Groups: []string{"late-1", "late-2"}, Source: "analytics", Topics: []string{"orders"}}
	p := r.plan(align)
	if len(p.Blockers) != 0 || p.Destructive || !p.Reversible || p.Target != "orders" || len(p.Changes) != 12 {
		t.Fatalf("align: %+v", p)
	}
	for _, ch := range p.Changes {
		if ch.Group == "analytics" || ch.Topic != "orders" || ch.Old != behind[ch.Partition] || ch.New != ref[ch.Partition] {
			t.Errorf("change: %+v", ch)
		}
	}
	r.apply(align)
	for _, g := range []string{"late-1", "late-2"} {
		if got := r.commitsOf(g)["orders"]; !maps.Equal(got, ref) {
			t.Errorf("%s: %v, reference %v", g, got, ref)
		}
	}
	if got := r.commitsOf("late-2")["payments"]; got[0] != 1 {
		t.Errorf("another topic moved: %v", got)
	}
	if got := r.commitsOf("analytics")["orders"]; !maps.Equal(got, ref) {
		t.Errorf("the reference moved: %v", got)
	}
	if a := r.lastAudit(); a.Action != "action.offsets.align" || a.Target != "demo/orders" {
		t.Errorf("audit: %+v", a)
	}

	// All but the reference erased: the topic typed again, the reference kept.
	del := actionBody{Kind: actOffsetsDelete, Groups: []string{"late-1", "late-2"}, Topics: []string{"orders"}}
	p = r.plan(del)
	if len(p.Blockers) != 0 || !p.Destructive || p.Confirm != "orders" || p.Target != "orders" || len(p.Changes) != 12 {
		t.Fatalf("delete: %+v", p)
	}
	for _, ch := range p.Changes {
		if ch.Group == "analytics" || ch.New != offsets.None {
			t.Errorf("change: %+v", ch)
		}
	}
	if status, out := r.execute(del, p.Fingerprint, "orders"); status != 200 {
		t.Fatalf("delete: %d %s", status, out)
	}
	for _, g := range []string{"late-1", "late-2"} {
		if got := r.commitsOf(g)["orders"]; len(got) != 0 {
			t.Errorf("%s not erased: %v", g, got)
		}
	}
	if got := r.commitsOf("late-2")["payments"]; got[0] != 1 {
		t.Errorf("another topic erased: %v", got)
	}
	if got := r.commitsOf("analytics")["orders"]; !maps.Equal(got, ref) {
		t.Errorf("the reference moved: %v", got)
	}

	// billing has members: Kafka would refuse, the plan says so.
	if p := r.plan(actionBody{Kind: actOffsetsAlign, Groups: []string{"billing"}, Source: "analytics", Topics: []string{"orders"}, Force: true}); !p.blockedBy("group_active") {
		t.Errorf("active aligned: %+v", p)
	}
	if p := r.plan(actionBody{Kind: actOffsetsDelete, Groups: []string{"billing", "analytics"}, Topics: []string{"orders"}}); !p.blockedBy("group_active") || len(p.Changes) != 12 {
		t.Errorf("active erased: %+v", p)
	}
	for _, body := range []actionBody{
		{Kind: actOffsetsAlign, Groups: []string{"late-1"}, Source: "analytics"},
		{Kind: actOffsetsAlign, Groups: []string{"late-1"}, Group: "late-2", Source: "analytics", Topics: []string{"orders"}},
		{Kind: actOffsetsReset, Groups: []string{"late-1"}, To: "latest", Topics: []string{"orders"}},
		{Kind: actOffsetsDelete, Groups: []string{"late-1"}},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%+v: %d %s", body, status, out)
		}
	}
}

// transferIn decodes what a transfer plan does.
func transferIn(t *testing.T, p planIn) transferView {
	t.Helper()
	var v transferView
	if err := json.Unmarshal(p.After, &v); err != nil {
		t.Fatalf("after: %v %s", err, p.After)
	}
	return v
}

// The reading of orders passes from analytics, stopped, to a new group: the
// positions copied are those of analytics, which keeps its own; an active
// target is refused; with erase, the source loses its positions once copied.
func TestTransfer(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	from := r.commitsOf("analytics")["orders"]
	if len(from) != 6 {
		t.Fatalf("analytics: %v", from)
	}

	active := actionBody{Kind: actOffsetsTransfer, Group: "billing", Source: "analytics", Topic: "orders", Force: true}
	p := r.plan(active)
	if !p.blockedBy("group_active") {
		t.Fatalf("active target: %+v", p)
	}
	if status, _ := r.execute(active, p.Fingerprint, ""); status != 409 {
		t.Errorf("active target executed: %d", status)
	}

	body := actionBody{Kind: actOffsetsTransfer, Group: "relay", Source: "analytics", Topic: "orders"}
	p = r.plan(body)
	if len(p.Blockers) != 0 || p.Destructive || !p.Reversible || p.Target != "relay" || len(p.Changes) != 6 {
		t.Fatalf("copy: %+v", p)
	}
	view := transferIn(t, p)
	if view.Source != "analytics" || view.Target != "relay" || view.Topic != "orders" || view.Erase || len(view.Partitions) != 6 {
		t.Fatalf("view: %+v", view)
	}
	for _, row := range view.Partitions {
		if row.Source == nil || *row.Source != from[row.Partition] || row.Target != nil || row.After == nil || *row.After != *row.Source {
			t.Errorf("row %d: %+v", row.Partition, row)
		}
	}
	r.apply(body)
	if got := r.commitsOf("relay")["orders"]; !maps.Equal(got, from) {
		t.Errorf("copied %v, source %v", got, from)
	}
	if got := r.commitsOf("analytics")["orders"]; !maps.Equal(got, from) {
		t.Errorf("the source moved: %v, was %v", got, from)
	}
	if a := r.lastAudit(); a.Action != "action.offsets.transfer" || a.Target != "demo/relay" {
		t.Errorf("audit: %+v", a)
	}

	// Copy and erase: the name of the source typed again, its positions gone.
	erase := actionBody{Kind: actOffsetsTransfer, Group: "relay-2", Source: "relay", Topic: "orders", Erase: true}
	p = r.plan(erase)
	if len(p.Blockers) != 0 || !p.Destructive || p.Confirm != "relay" || len(p.Changes) != 12 {
		t.Fatalf("copy and erase: %+v", p)
	}
	// The copies come before the deletions.
	if p.Changes[0].Group != "relay-2" || p.Changes[11].Group != "relay" || p.Changes[11].New != offsets.None {
		t.Errorf("order: %+v", p.Changes)
	}
	if status, out := r.execute(erase, p.Fingerprint, "relay"); status != 200 {
		t.Fatalf("copy and erase: %d %s", status, out)
	}
	if got := r.commitsOf("relay-2")["orders"]; !maps.Equal(got, from) {
		t.Errorf("copied %v, source %v", got, from)
	}
	if got := r.commitsOf("relay")["orders"]; len(got) != 0 {
		t.Errorf("not erased: %v", got)
	}

	// A source that reads: the copy warns, the erase is refused.
	p = r.plan(actionBody{Kind: actOffsetsTransfer, Group: "copy-of-billing", Source: "billing", Topic: "orders"})
	if len(p.Blockers) != 0 || !p.warns("source_active") {
		t.Errorf("active source: %+v", p)
	}
	p = r.plan(actionBody{Kind: actOffsetsTransfer, Group: "copy-of-billing", Source: "billing", Topic: "orders", Erase: true})
	if !p.blockedBy("group_active") {
		t.Errorf("active source erased: %+v", p)
	}
	if p := r.plan(actionBody{Kind: actOffsetsTransfer, Group: "analytics", Source: "analytics", Topic: "orders"}); !p.blockedBy("offsets_refused") {
		t.Errorf("onto itself: %+v", p)
	}
	if p := r.plan(actionBody{Kind: actOffsetsTransfer, Group: "relay-3", Source: "analytics", Topic: "payments"}); !p.blockedBy("offsets_refused") {
		t.Errorf("no position on the topic: %+v", p)
	}
	for body, want := range map[*actionBody]int{
		{Kind: actOffsetsTransfer, Group: "x", Source: "analytics", Topic: "nope"}: 404,
		{Kind: actOffsetsTransfer, Group: "x", Source: "nobody", Topic: "orders"}:  404,
		{Kind: actOffsetsTransfer, Group: "x", Source: "analytics"}:                400,
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != want {
			t.Errorf("%+v: %d %s", *body, status, out)
		}
	}
}

// The transfer on a fake broker, through the real client: the commits and
// the deletions are the requests a real Kafka receives.
func TestTransferOnAFakeBroker(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    bootstrap: [%s]\n    actions: {enabled: true}\n", fc.ListenAddrs()[0]))
	for p := range int32(3) {
		for range p + 2 {
			if _, _, err := r.c.src.Produce(r.ctx, "t", source.Record{Partition: p, Value: []byte("x")}); err != nil {
				t.Fatal(err)
			}
		}
	}
	from := map[int32]int64{0: 1, 1: 2, 2: 4}
	if err := r.c.src.OffsetsCommit(r.ctx, "old", map[string]map[int32]int64{"t": from}); err != nil {
		t.Fatal(err)
	}
	r.run(1)

	r.apply(actionBody{Kind: actOffsetsTransfer, Group: "new", Source: "old", Topic: "t"})
	if got := r.commitsOf("new")["t"]; !maps.Equal(got, from) {
		t.Errorf("copied %v, source %v", got, from)
	}
	if got := r.commitsOf("old")["t"]; !maps.Equal(got, from) {
		t.Errorf("the source moved: %v", got)
	}
	erase := actionBody{Kind: actOffsetsTransfer, Group: "newer", Source: "new", Topic: "t", Erase: true}
	p := r.plan(erase)
	if status, out := r.execute(erase, p.Fingerprint, p.Confirm); status != 200 {
		t.Fatalf("copy and erase: %d %s (%+v)", status, out, p)
	}
	if got := r.commitsOf("newer")["t"]; !maps.Equal(got, from) {
		t.Errorf("copied %v, source %v", got, from)
	}
	if got := r.commitsOf("new")["t"]; len(got) != 0 {
		t.Errorf("not erased: %v", got)
	}
}

func TestProduceKeepsNoContents(t *testing.T) {
	r := rigWith(t, produceCluster)
	r.run(1)
	partition := int32(2)
	body := actionBody{Kind: actProduce, Topic: "orders", Partition: &partition, Key: "k-1", Value: `{"secret":"s3cret"}`, Headers: map[string]string{"origin": "koncierge"}}
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var done struct {
		Result struct {
			Partition int32 `json:"partition"`
			Offset    int64 `json:"offset"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &done); err != nil {
		t.Fatal(err)
	}
	var page pageOut
	r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=%d&limit=1", done.Result.Offset), &page)
	if len(page.Items) != 1 || !strings.Contains(page.Items[0].Value.Text, "s3cret") || page.Items[0].Key.Text != "k-1" {
		t.Errorf("read back: %+v", page.Items)
	}
	var trail store.AuditEntry
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/", 10, 0)
	for _, e := range entries {
		if e.Action == "action.message.produce" {
			trail = e
		}
	}
	// The journal says size and place and holds no content. No rule of the masking aims at orders: it keeps the key typed and the digest of
	// the value (26-X2; with a rule on the topic it keeps neither, see produce_journal_test.go).
	if len(trail.Details) == 0 || strings.Contains(string(trail.Details), "s3cret") || !strings.Contains(string(trail.Details), `"key":"k-1"`) || !strings.Contains(string(trail.Details), `"sha256":"`+hexSum(body.Value)) || !strings.Contains(string(trail.Details), `"size"`) {
		t.Errorf("journal: %+v", trail)
	}
	// A gesture weighs 1 MiB at most, counted on what is sent (the body of the request was the
	// bound before, which a value of exactly 1 MiB went over).
	big := actionBody{Kind: actProduce, Topic: "orders", Value: strings.Repeat("x", 1<<20+1)}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", big); status != 400 {
		t.Errorf("large: %d", status)
	}
}

// refusing refuses the deletion of a topic.
type refusing struct{ source.Source }

func (refusing) TopicDelete(context.Context, string) error {
	return fmt.Errorf("refused by the broker: %w", kerr.PolicyViolation)
}

func TestFailureGoesToTheJournal(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	r.c.src = refusing{r.c.src}
	body := actionBody{Kind: actTopicDelete, Topic: "orders"}
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "orders")
	if status != 502 || !strings.Contains(string(out), "refused by the broker") {
		t.Fatalf("execute: %d %s", status, out)
	}
	a := r.lastAudit()
	if a.Action != "action.failed.topic.delete" || !strings.Contains(string(a.Details), "refused by the broker") {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
}

func TestJournalByCluster(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	r.apply(actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 3})
	if err := r.server.Store().Audit(r.ctx, "x", "action.topic.create", "other/fresh", nil); err != nil {
		t.Fatal(err)
	}
	var mine []store.AuditEntry
	if status := r.get("/api/v1/audit?cluster=demo", &mine); status != 200 || len(mine) != 1 || mine[0].Target != "demo/fresh" {
		t.Errorf("journal: %d %+v", status, mine)
	}
	var all []store.AuditEntry
	if r.get("/api/v1/audit", &all); len(all) != 2 {
		t.Errorf("all: %+v", all)
	}
}

// unreadCommits loses the commits of a group, as when its coordinator does not
// answer the reading of the offsets.
type unreadCommits struct {
	source.Source
	group string
}

func (s unreadCommits) Offsets(ctx context.Context, topics []string, groups []string) (*source.OffsetsSample, error) {
	out, err := s.Source.Offsets(ctx, topics, groups)
	if err == nil && slices.Contains(groups, s.group) {
		delete(out.Commits, s.group)
		out.GroupErrors = map[string]string{s.group: "coordinator not available"}
	}
	return out, err
}

// A group whose commits did not come is not taken for a group without offsets:
// every action on its offsets waits. So does a group that the reading of the
// groups may have missed, until a reading finds it.
func TestAnUnreadGroupBlocksItsOffsets(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	plain := r.c.src
	r.c.src = unreadCommits{plain, "analytics"}
	reset := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "earliest", Force: true}
	for _, body := range []actionBody{
		reset,
		{Kind: actOffsetsAlign, Group: "analytics", Source: "billing", Force: true},
		{Kind: actOffsetsDelete, Group: "analytics"},
		{Kind: actOffsetsTransfer, Group: "relay", Source: "analytics", Topic: "orders"},
		{Kind: actOffsetsTransfer, Group: "analytics", Source: "billing", Topic: "orders"},
	} {
		if p := r.plan(body); !p.blockedBy("group_unread") {
			t.Errorf("%s %s: %+v", body.Kind, body.Group, p.Blockers)
		}
	}
	p := r.plan(reset)
	if status, _ := r.execute(reset, p.Fingerprint, ""); status != 409 {
		t.Errorf("executed: %d", status)
	}

	// Its coordinator stops: the next reading of the groups misses it.
	r.c.src = plain
	topo, err := plain.Topology(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.sim.BrokerDown(topo.Group("analytics").Coordinator); err != nil {
		t.Fatal(err)
	}
	if p := r.plan(reset); !p.blockedBy("group_unread") {
		t.Errorf("missed by the reading: %+v", p.Blockers)
	}
	if p := r.plan(reset); p.blockedBy("group_unread") {
		t.Errorf("found again: %+v", p.Blockers)
	}
}

// errRefused is what the broker says when it refuses a write: an error of Kafka, as opposed to a write that gets
// no answer (see lostReply).
var errRefused = fmt.Errorf("refused by the broker: %w", kerr.GroupAuthorizationFailed)

// refusingCommit fails on one group, after the others went through.
type refusingCommit struct {
	source.Source
	group string
}

func (s refusingCommit) OffsetsCommit(ctx context.Context, group string, offsets map[string]map[int32]int64) error {
	if group == s.group {
		return errRefused
	}
	return s.Source.OffsetsCommit(ctx, group, offsets)
}

// A copy refused leaves the source as it was: nothing is erased before every
// copy went through.
func TestTransferKeepsTheSourceWhenTheCopyFails(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	from := r.commitsOf("analytics")["orders"]
	r.c.src = refusingCommit{r.c.src, "relay"}
	body := actionBody{Kind: actOffsetsTransfer, Group: "relay", Source: "analytics", Topic: "orders", Erase: true}
	p := r.plan(body)
	if status, out := r.execute(body, p.Fingerprint, "analytics"); status != 502 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if got := r.commitsOf("analytics")["orders"]; !maps.Equal(got, from) {
		t.Errorf("the source lost its positions: %v, was %v", got, from)
	}
}

func TestRestoreAfterAPartialFailure(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	before := r.commitsOf("analytics")
	done := []offsets.Change{
		{Group: "analytics", Topic: "orders", Partition: 0, Old: before["orders"][0], New: before["orders"][0] + 1},
		{Group: "stuck", Topic: "orders", Partition: 0, Old: offsets.None, New: 1},
	}
	r.c.src = refusingCommit{r.c.src, "stuck"}
	if err := applyOffsets(r.ctx, r.c.src, done); err == nil {
		t.Fatal("the failure did not come back")
	}
	if got := r.commitsOf("analytics")["orders"][0]; got != before["orders"][0]+1 {
		t.Fatalf("first group: %d", got)
	}
	if err := r.server.Store().Audit(r.ctx, "x", "action.failed.offsets.align", "demo/analytics", map[string]any{"changes": done, "error": "refused"}); err != nil {
		t.Fatal(err)
	}
	r.apply(actionBody{Kind: actOffsetsRestore, AuditID: r.lastAudit().ID})
	if got := r.commitsOf("analytics")["orders"][0]; got != before["orders"][0] {
		t.Errorf("after restore: %d, was %d", got, before["orders"][0])
	}
}

// A reset moves the commits of a group nobody reads: that is not a speed.
func TestResetIsNotConsumption(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(3)
	r.apply(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest"})
	r.run(2)
	topo := r.c.coll.Latest().Topology
	in, err := r.c.input(r.ctx, &view{Live: true, At: topo.At, Topology: topo})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, g := range in.Lags {
		if g.Group == "analytics" {
			found = true
			if g.Rate != 0 {
				t.Errorf("%s reads %.1f msg/s without a member", g.Topic, g.Rate)
			}
		}
	}
	if !found {
		t.Fatalf("no position of analytics: %+v", in.Lags)
	}
}

func TestRestoreRefusesAnotherCluster(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	if err := r.server.Store().Audit(r.ctx, "x", "action.offsets.reset", "other/g", map[string]any{"changes": []offsets.Change{{Group: "g", Topic: "orders"}}}); err != nil {
		t.Fatal(err)
	}
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actOffsetsRestore, AuditID: r.lastAudit().ID}); status != 400 {
		t.Errorf("other cluster: %d %s", status, out)
	}
}

func TestRestoreSaysWhatIsGone(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	r.apply(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest"})
	id := r.lastAudit().ID
	if err := r.c.src.TopicDelete(r.ctx, "orders"); err != nil {
		t.Fatal(err)
	}
	if p := r.plan(actionBody{Kind: actOffsetsRestore, AuditID: id}); !p.blockedBy("offsets_refused") {
		t.Errorf("gone: %+v", p)
	}
}

// A plan of topic.config says what each key becomes and where it will come from; removing an override that is
// longer than what the broker gives is a shorter retention, and the plan warns of it.
func TestTopicConfigPlanSaysWhatTheKeyBecomes(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	month := "2592000000"
	set := actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": &month}}
	r.apply(set)

	var moves []configChange
	back := actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": nil}}
	p := r.plan(back)
	if err := json.Unmarshal(p.Before, &moves); err != nil || len(moves) != 1 {
		t.Fatalf("before: %s %v", p.Before, err)
	}
	if b := moves[0].Becomes; b == nil || b.Key != "log.retention.hours" || b.Value != "168" || b.Source != source.ConfigStaticBroker {
		t.Errorf("becomes: %+v", moves[0].Becomes)
	}
	if !p.warns("retention_shorter") {
		t.Errorf("a month back to a week is shorter: %+v", p)
	}

	// A new value becomes itself, set on the topic; a longer one does not warn.
	moves = nil
	longer := "5184000000"
	p = r.plan(actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": &longer}})
	if err := json.Unmarshal(p.Before, &moves); err != nil || len(moves) != 1 || moves[0].Becomes == nil || moves[0].Becomes.Value != longer || moves[0].Becomes.Source != source.ConfigDynamicTopic || p.warns("retention_shorter") {
		t.Errorf("a longer retention: %s %+v", p.Before, p)
	}

	// Back to the default, from a retention shorter than what the broker gives: no warning.
	hour := "3600000"
	r.apply(actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": &hour}})
	if p := r.plan(back); p.warns("retention_shorter") {
		t.Errorf("an hour back to a week is longer: %+v", p)
	}
}
