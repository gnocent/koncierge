package clusters

import (
	"context"
	"encoding/json"
	"koncierge/internal/auth"
	"sync"
	"testing"
	"time"

	"koncierge/internal/schemalog"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const historyYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    schema_registry: {sim: true, sim_history: true}\n"

// startReader runs the reader of the topic of the registry of the cluster until the test ends, and waits for it to be up to date.
func startReader(t *testing.T, r *rig) {
	t.Helper()
	ctx, cancel := context.WithCancel(r.ctx)
	var wg sync.WaitGroup
	t.Cleanup(func() { cancel(); wg.Wait() })
	r.c.schemaPass(ctx)
	r.reg.startSchemaReader(ctx, r.c, &wg)
	waitReader(t, r.c)
}

func waitReader(t *testing.T, c *Cluster) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if rd := c.schemaHist.reader; rd != nil {
			if st := rd.Status(); st.State == schemalog.Live && st.Next >= st.End {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the reader did not catch up")
}

// The topic of a registry that keeps its history dates what the collection saw at its start: the versions are exact, from
// twenty months ago, not "before"; the level of the subject too; nothing is foreign.
func TestSchemaHistoryDatesTheVersionsFromTheTopic(t *testing.T) {
	r := rigWith(t, historyYAML)
	r.run(2)
	startReader(t, r)
	r.c.schemaPass(r.ctx) // settles what waited for the first reading
	rows := schemaRows(t, r, "legacy-events-value")
	now := r.clk.Now().UnixMilli()
	for _, n := range []int{1, 3} {
		v := find(rows, store.SchemaRegistered, n)
		if v == nil || v.Source != store.SchemaSourceTopic || v.AtMs <= 0 || v.AtMs > now-10*24*3600*1000 {
			t.Errorf("version %d: %+v", n, v)
		}
	}
	// version 2 was deleted softly: its date of registration is lost, its deletion is dated
	v2, d2 := find(rows, store.SchemaRegistered, 2), find(rows, store.SchemaSoftDeleted, 2)
	if v2 == nil || v2.Source == store.SchemaSourceTopic || d2 == nil || d2.Source != store.SchemaSourceTopic || d2.AtMs <= 0 {
		t.Errorf("version 2: %+v %+v", v2, d2)
	}
	if find(schemaRows(t, r, "orders-value"), store.SchemaLevel, 0) == nil {
		t.Error("no level for orders-value")
	}
	glob := schemaRows(t, r, "")
	topicMode := false
	for _, g := range glob {
		topicMode = topicMode || g.Kind == store.SchemaMode && g.Source == store.SchemaSourceTopic
	}
	if !topicMode {
		t.Errorf("global: %+v", glob)
	}
	if f, _ := r.c.hist.SchemaFollow(r.ctx); f == nil || f.Topic != "_schemas" || f.HostCluster != "demo" || f.NextOffset == 0 || f.ForeignN != 0 {
		t.Errorf("follow: %+v", f)
	}
	if n := len(r.c.schemaHist.pending); n != 0 {
		t.Errorf("%d records still wait", n)
	}
}

// A record that matches no version of this registry (another registry on the same topic) is counted and left; one that
// is read after a restart resumes from the offset kept.
func TestSchemaHistoryCountsTheForeignAndResumes(t *testing.T) {
	r := rigWith(t, historyYAML)
	r.run(2)
	startReader(t, r)
	r.c.schemaPass(r.ctx)
	end := r.c.schemaHist.reader.Status().End
	if _, _, err := r.sim.Produce(r.ctx, "_schemas", source.Record{Partition: 0,
		Key:   []byte(`{"keytype":"SCHEMA","subject":"alien-value","version":1,"magic":1}`),
		Value: []byte(`{"subject":"alien-value","version":1,"id":999,"schema":"\"string\"","deleted":false}`)}); err != nil {
		t.Fatal(err)
	}
	r.c.schemaHist.reader.Wake()
	deadline := time.Now().Add(10 * time.Second)
	for r.c.schemaHist.reader.Status().Next <= end && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	r.clk.Advance(time.Second)
	r.c.schemaPass(r.ctx) // a reading of the registry after the record arrived: it is foreign for good
	f, _ := r.c.hist.SchemaFollow(r.ctx)
	if f == nil || f.ForeignN != 1 || f.NextOffset != end+1 {
		t.Fatalf("follow: %+v (end %d)", f, end)
	}
	if rows := schemaRows(t, r, "alien-value"); len(rows) != 0 {
		t.Errorf("a foreign record was written: %+v", rows)
	}
}

// history_topic empty: nothing is read, and the dates come from what is seen.
func TestSchemaHistoryOffWithAnEmptyTopic(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    schema_registry: {sim: true, sim_history: true, history_topic: \"\"}\n")
	r.run(2)
	var wg sync.WaitGroup
	r.reg.startSchemaReader(r.ctx, r.c, &wg)
	wg.Wait()
	if r.c.schemaHist.reader != nil || r.c.schemaHistoryTopic() != "" {
		t.Error("a reader was made with no topic")
	}
	if find(schemaRows(t, r, "legacy-events-value"), store.SchemaRegistered, 1).Source != store.SchemaSourceBefore {
		t.Error("the dates do not come from what was seen")
	}
}

func TestSchemaHistoryTopicOfAClusterWithoutRegistry(t *testing.T) {
	r := newRig(t)
	if r.c.schemaHistoryTopic() != "" {
		t.Error("a topic without a registry")
	}
}

// The route of the history says the dates of a subject from the collection and the topic, with their precision, the stretch of its level
// that is unknown, and where the reading of the topic stands; a registry that stops answering changes nothing of it.
func TestTheRouteOfTheHistoryOfASubject(t *testing.T) {
	r := rigWith(t, historyYAML)
	r.run(2)
	startReader(t, r)
	r.c.schemaPass(r.ctx)
	var h historyOut
	if status := r.get("/api/v1/clusters/demo/schemas/legacy-events-value/history", &h); status != 200 {
		t.Fatalf("history: %d", status)
	}
	by := map[string]historyChange{}
	for _, ch := range h.Changes {
		by[ch.Kind+"/"+string(rune('0'+ch.Version))] = ch
	}
	if v := by["registered/1"]; v.Precision != precisionExact || v.Source != "topic" || v.AtMs == 0 {
		t.Errorf("version 1: %+v", v)
	}
	if v := by["registered/2"]; v.Precision != precisionBounded || v.Source != "before" || v.AtMs == 0 {
		t.Errorf("version 2, deleted softly: its registration is before its deletion: %+v", v)
	}
	if d := by["soft_deleted/2"]; d.Precision != precisionExact {
		t.Errorf("deletion of version 2: %+v", d)
	}
	if h.SinceMs == 0 || h.Topic.State != "live" || h.Topic.Topic != "_schemas" || h.Topic.Foreign != 0 || h.Topic.ReadTo == 0 || h.ReadAt == 0 {
		t.Errorf("follow: since %d, topic %+v", h.SinceMs, h.Topic)
	}
	if len(h.Levels) == 0 || h.Levels[0].Known {
		t.Errorf("levels: %+v", h.Levels)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/nobody/history", nil); status != 404 {
		t.Errorf("a subject that is not there: %d", status)
	}
}

func TestLevelSegments(t *testing.T) {
	rows := func(at int64, v string, src string) store.SchemaChange {
		return store.SchemaChange{Kind: store.SchemaLevel, AtMs: at, Value: v, Source: src}
	}
	got := levelSegments(
		[]store.SchemaChange{rows(100, "FULL", store.SchemaSourceStart), rows(300, "NONE", store.SchemaSourceSeen), rows(500, "", store.SchemaSourceSeen)},
		[]store.SchemaChange{rows(100, "BACKWARD", store.SchemaSourceStart)})
	want := []levelSegment{{ToMs: 100}, {FromMs: 100, ToMs: 300, Level: "FULL", Own: true, Known: true}, {FromMs: 300, ToMs: 500, Level: "NONE", Own: true, Known: true}, {FromMs: 500, Level: "BACKWARD", Known: true}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("segment %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// A reader sees who made a gesture; the target to look for in the journal of the gestures is for an operator only.
func TestAReaderSeesTheAuthorOfAGestureButNotTheEntryOfTheJournal(t *testing.T) {
	r := serveRoles(t, "auth:\n  mode: local\nclusters:\n  - {id: a, sim: small, schema_registry: {sim: true}}\n")
	c, _ := r.reg.Get("a")
	c.CollectSchemas(context.Background())
	if _, err := c.hist.UpsertSchemaChange(context.Background(), store.SchemaChange{Subject: "orders-value", Kind: store.SchemaRegistered, Version: 3, SchemaID: 9,
		AtMs: 1000, Source: store.SchemaSourceGesture, Actor: "alice", Approver: "bob", ApprovalID: 4}); err != nil {
		t.Fatal(err)
	}
	r.addLocal("carol", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	r.addLocal("dave", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	for who, wantJournal := range map[string]string{"carol": "", "dave": "a/orders-value"} {
		var h historyOut
		status, body := r.must(who, localPassword).do("GET", "/api/v1/clusters/a/schemas/orders-value/history", nil)
		if err := json.Unmarshal([]byte(body), &h); status != 200 || err != nil {
			t.Fatalf("%s: %d %s", who, status, body)
		}
		v3 := historyChange{}
		for _, ch := range h.Changes {
			if ch.Version == 3 {
				v3 = ch
			}
		}
		if v3.Actor != "alice" || v3.Approver != "bob" || v3.ApprovalID != 4 || v3.Journal != wantJournal {
			t.Errorf("%s sees %+v", who, v3)
		}
	}
}

// A gesture dated afterwards by the topic keeps its author, and the entry of the journal with it (for an operator only).
func TestTheEntryOfTheJournalOfAGestureStaysOnceTheTopicDatesIt(t *testing.T) {
	r := serveRoles(t, "auth:\n  mode: local\nclusters:\n  - {id: a, sim: small, schema_registry: {sim: true}}\n")
	c, _ := r.reg.Get("a")
	c.CollectSchemas(context.Background())
	gesture := store.SchemaChange{Subject: "orders-value", Kind: store.SchemaRegistered, Version: 3, SchemaID: 9, AtMs: 1000, Source: store.SchemaSourceGesture, Actor: "alice"}
	if _, err := c.hist.UpsertSchemaChange(context.Background(), gesture); err != nil {
		t.Fatal(err)
	}
	dated := store.SchemaChange{Subject: "orders-value", Kind: store.SchemaRegistered, Version: 3, SchemaID: 9, AtMs: 990, Source: store.SchemaSourceTopic}
	if _, err := c.hist.UpsertSchemaChange(context.Background(), dated); err != nil {
		t.Fatal(err)
	}
	r.addLocal("carol", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	r.addLocal("dave", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	for who, wantJournal := range map[string]string{"carol": "", "dave": "a/orders-value"} {
		var h historyOut
		status, body := r.must(who, localPassword).do("GET", "/api/v1/clusters/a/schemas/orders-value/history", nil)
		if err := json.Unmarshal([]byte(body), &h); status != 200 || err != nil {
			t.Fatalf("%s: %d %s", who, status, body)
		}
		v3 := historyChange{}
		for _, ch := range h.Changes {
			if ch.Version == 3 {
				v3 = ch
			}
		}
		if v3.Source != store.SchemaSourceTopic || v3.Actor != "alice" || v3.Journal != wantJournal {
			t.Errorf("%s sees %+v", who, v3)
		}
	}
}
