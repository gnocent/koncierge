package clusters

import (
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/fake"
	"koncierge/internal/store"
)

const (
	orderV1 = `{"type":"record","name":"Order","namespace":"shop","fields":[{"name":"id","type":"string"},{"name":"amount","type":"long"}]}`
	orderV2 = `{"type":"record","name":"Order","namespace":"shop","fields":[{"name":"id","type":"string"},{"name":"amount","type":"long"},{"name":"channel","type":"string","default":"web"}]}`
)

// observeRig gives the cluster a registry that lives in the process, which the test changes as it likes.
func observeRig(t *testing.T) (*rig, *fake.Registry) {
	t.Helper()
	r := newRig(t)
	reg := fake.New()
	cfg := config.SchemaRegistry{URLs: []string{fake.SimURL}}
	r.c.Cfg.SchemaRegistry = &cfg
	var err error
	if r.c.schemas, err = registry.New(cfg, reg.Transport()); err != nil {
		t.Fatal(err)
	}
	return r, reg
}

func schemaEvents(t *testing.T, r *rig) []store.Event {
	t.Helper()
	evs, _, err := r.c.hist.Events(r.ctx, 0, r.clk.Now().UnixMilli()+1, []string{"schema.registered", "schema.deleted", "schema.level_changed", "schema.mode_changed"}, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func schemaRows(t *testing.T, r *rig, subject string) []store.SchemaChange {
	t.Helper()
	rows, err := r.c.hist.SchemaChanges(r.ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func find(rows []store.SchemaChange, kind string, version int) *store.SchemaChange {
	for i := range rows {
		if rows[i].Kind == kind && rows[i].Version == version {
			return &rows[i]
		}
	}
	return nil
}

// The first pass writes what is there as "before" and the levels found as "start", and no event. A version that comes
// after is "seen" between the two passes, with its identifier and what changed in it, and is told once in the journal.
func TestSchemaObserveAVersionThatComes(t *testing.T) {
	r, reg := observeRig(t)
	r.run(2)
	reg.Add("orders-value", "AVRO", orderV1)
	reg.SetLevel("orders-value", "FULL")
	r.c.schemaPass(r.ctx)
	first := r.clk.Now().UnixMilli()
	rows := schemaRows(t, r, "orders-value")
	if v := find(rows, store.SchemaRegistered, 1); v == nil || v.Source != store.SchemaSourceBefore || v.AtMs != 0 {
		t.Fatalf("version 1: %+v", rows)
	}
	if l := find(rows, store.SchemaLevel, 0); l == nil || l.Source != store.SchemaSourceStart || l.Value != "FULL" || l.AtMs != first {
		t.Errorf("level at the start: %+v", l)
	}
	glob := schemaRows(t, r, "")
	if l := find(glob, store.SchemaLevel, 0); l == nil || l.Value != "BACKWARD" || l.Source != store.SchemaSourceStart {
		t.Errorf("global level: %+v", glob)
	}
	if find(glob, store.SchemaMode, 0) == nil {
		t.Errorf("global mode: %+v", glob)
	}
	if evs := schemaEvents(t, r); len(evs) != 0 {
		t.Fatalf("events at the start: %+v", evs)
	}

	r.clk.Advance(time.Minute)
	reg.SetLevel("orders-value", "FULL")
	reg.Add("orders-value", "AVRO", orderV2)
	r.run(1) // a capture, then the pass
	rows = schemaRows(t, r, "orders-value")
	v2 := find(rows, store.SchemaRegistered, 2)
	if v2 == nil || v2.Source != store.SchemaSourceSeen || v2.LoMs != first || v2.AtMs <= first || v2.SchemaID == 0 {
		t.Fatalf("version 2: %+v", v2)
	}
	var sum struct {
		Fields, Added int
		AddedN        []string `json:"added_names"`
	}
	if json.Unmarshal([]byte(v2.Summary), &sum); sum.Added != 1 || sum.Fields != 3 || len(sum.AddedN) != 1 || sum.AddedN[0] != "channel" {
		t.Errorf("summary %q", v2.Summary)
	}
	evs := schemaEvents(t, r)
	if len(evs) != 1 || evs[0].Type != "schema.registered" || evs[0].Subject != "orders-value" || evs[0].TsLo != first {
		t.Fatalf("events: %+v", evs)
	}
	// nothing changed: nothing new
	r.clk.Advance(time.Minute)
	r.run(1)
	if got := len(schemaEvents(t, r)); got != 1 {
		t.Errorf("%d events after a pass that saw nothing", got)
	}
}

// A level, the global level and the mode set after the start are told with their window, and deletions with what kind
// they are: soft, for good, and a subject that leaves the registry.
func TestSchemaObserveLevelsModeAndDeletions(t *testing.T) {
	r, reg := observeRig(t)
	r.run(2)
	reg.Add("orders-value", "AVRO", orderV1)
	reg.Add("orders-value", "AVRO", orderV2)
	reg.Add("gone-value", "AVRO", orderV1)
	r.c.schemaPass(r.ctx)
	r.clk.Advance(time.Minute)
	reg.SetLevel("orders-value", "NONE")
	reg.SetLevel("", "FORWARD")
	if _, err := r.c.schemas.DeleteVersion(r.ctx, "orders-value", 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.c.schemas.DeleteSubject(r.ctx, "gone-value", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.c.schemas.DeleteSubject(r.ctx, "gone-value", true); err != nil {
		t.Fatal(err)
	}
	reg.SetMode("", "READONLY")
	r.run(1)
	rows := schemaRows(t, r, "orders-value")
	if d := find(rows, store.SchemaSoftDeleted, 1); d == nil || d.Source != store.SchemaSourceSeen || d.LoMs == 0 {
		t.Errorf("soft deletion: %+v", rows)
	}
	var level *store.SchemaChange
	for i := range rows {
		if rows[i].Kind == store.SchemaLevel && rows[i].Source == store.SchemaSourceSeen {
			level = &rows[i]
		}
	}
	if level == nil || level.Value != "NONE" {
		t.Errorf("level: %+v", rows)
	}
	if h := find(schemaRows(t, r, "gone-value"), store.SchemaHardDeleted, 1); h == nil {
		t.Error("the subject deleted for good: no hard deletion")
	}
	glob := schemaRows(t, r, "")
	var seenLevel, seenMode bool
	for _, g := range glob {
		seenLevel = seenLevel || g.Kind == store.SchemaLevel && g.Value == "FORWARD" && g.Source == store.SchemaSourceSeen
		seenMode = seenMode || g.Kind == store.SchemaMode && g.Value == "READONLY" && g.Source == store.SchemaSourceSeen
	}
	if !seenLevel || !seenMode {
		t.Errorf("global: %+v", glob)
	}
	types := map[string]int{}
	for _, e := range schemaEvents(t, r) {
		types[e.Type]++
	}
	if types["schema.deleted"] != 2 || types["schema.level_changed"] != 2 || types["schema.mode_changed"] != 1 {
		t.Errorf("events: %v", types)
	}
}

// A change that could not be told (the history is suspended) leaves the state where it was: the pass that comes after
// tells it once, with the window of the pass that did see the state before.
func TestSchemaObserveAChangeThatCouldNotBeWrittenIsToldOnce(t *testing.T) {
	r, reg := observeRig(t)
	r.run(2)
	reg.Add("orders-value", "AVRO", orderV1)
	r.c.schemaPass(r.ctx)
	first := r.clk.Now().UnixMilli()
	r.clk.Advance(time.Minute)
	reg.Add("orders-value", "AVRO", orderV2)
	r.c.hist.Suspend()
	r.c.schemaPass(r.ctx)
	r.c.hist.Resume()
	if st := r.c.schemaSt.subject["orders-value"]; len(st.Detail.Versions) != 1 {
		t.Fatalf("the state moved: %+v", st.Detail)
	}
	if find(schemaRows(t, r, "orders-value"), store.SchemaRegistered, 2) != nil || len(schemaEvents(t, r)) != 0 {
		t.Fatal("something was written while suspended")
	}
	r.clk.Advance(time.Minute)
	r.run(1)
	evs := schemaEvents(t, r)
	v2 := find(schemaRows(t, r, "orders-value"), store.SchemaRegistered, 2)
	if len(evs) != 1 || evs[0].TsLo != first || v2 == nil || v2.LoMs != first {
		t.Fatalf("after the resume: %d events, %+v", len(evs), v2)
	}
	// and again: still one
	r.clk.Advance(time.Minute)
	r.run(1)
	if len(schemaEvents(t, r)) != 1 {
		t.Error("told twice")
	}
}

// Before the first capture the journal cannot be written: the pass that finds a change waits for one.
func TestSchemaObserveWaitsForTheFirstCapture(t *testing.T) {
	r, reg := observeRig(t)
	reg.Add("orders-value", "AVRO", orderV1)
	r.c.schemaPass(r.ctx) // the start: no event, so it goes through
	r.clk.Advance(time.Minute)
	reg.Add("orders-value", "AVRO", orderV2)
	r.c.schemaPass(r.ctx)
	if len(r.c.schemaSt.subject["orders-value"].Detail.Versions) != 1 {
		t.Fatal("the state moved before any capture")
	}
	r.run(2)
	if len(schemaEvents(t, r)) != 1 {
		t.Errorf("events: %+v", schemaEvents(t, r))
	}
}
