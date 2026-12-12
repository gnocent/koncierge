package clusters

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/fake"
	"koncierge/internal/schemalog"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The tests of the relecture of the lot E2: what the topic of the registry may date, and what a restart, a failed write, a
// subject made again or a gesture do to the history.

func detailOf(versions []int, latest, id int) schemaDetail {
	d := schemaDetail{Versions: versions}
	d.Latest.Version, d.Latest.ID = latest, id
	return d
}

// judgeView is what the records are compared with: the subjects as the collection holds them, what Koncierge met of them, and
// the identifiers that the registry would give a version when asked.
func judgeView(proven bool, subjects map[string]subjectState, known map[string][]store.SchemaChange, ids map[string]int) *schemaView {
	v := &schemaView{listedMs: 2000, subject: subjects, proven: proven}
	for name := range subjects {
		v.listed = append(v.listed, name)
	}
	slices.Sort(v.listed)
	v.known = func(name string) []store.SchemaChange { return known[name] }
	v.fetch = func(subject string, version int) (int, bool) {
		id, ok := ids[fmt.Sprintf("%s/%d", subject, version)]
		return id, ok
	}
	return v
}

func version(subject string, v, id int) pendingChange {
	return pendingChange{ch: schemalog.Change{Type: schemalog.TypeSchema, Subject: subject, Version: v, ID: id, TimeMs: 500, SchemaType: "AVRO"}, arrived: 1000}
}

// A line of the topic that is a version is taken only once it is matched with the registry on its subject, its version and its
// identifier. Until its subject is detailed it waits, and it is never taken as exact on the name alone: a line "before" with no
// identifier is no proof, and neither is a subject of the same name in another registry.
func TestAVersionOfTheTopicIsTakenOnlyOnceMatchedOnSubjectVersionAndIdentifier(t *testing.T) {
	subjects := map[string]subjectState{
		"orders-value":  {ReadMs: 2000, Detail: detailOf([]int{1, 2}, 2, 22)},
		"pending-value": {ReadMs: 0},
		"broken-value":  {Err: "left the registry"},
	}
	known := map[string][]store.SchemaChange{"orders-value": {{Kind: store.SchemaRegistered, Version: 1, Source: store.SchemaSourceBefore}}}
	cases := []struct {
		what string
		p    pendingChange
		ids  map[string]int
		want verdict
	}{
		{"the last version, its identifier", version("orders-value", 2, 22), nil, vTake},
		{"the last version, another identifier: the topic may be another registry's, said once the registry was read", version("orders-value", 2, 99), nil, vForeign},
		{"an older version, the identifier the registry gives it", version("orders-value", 1, 11), map[string]int{"orders-value/1": 11}, vTake},
		{"an older version, another identifier than the registry's", version("orders-value", 1, 12), map[string]int{"orders-value/1": 11}, vForeign},
		{"an older version known only as \"before\", with no identifier, and the registry cannot be asked: no proof, it waits", version("orders-value", 1, 11), nil, vWait},
		{"a version the registry does not have", version("orders-value", 3, 33), nil, vForeign},
		{"a subject listed and not detailed: it waits, though a reading came after it arrived", version("pending-value", 1, 5), nil, vWait},
		{"a subject that left the registry before it was read", version("broken-value", 1, 5), nil, vForeign},
		{"a subject the registry does not list, after a listing that came after it", version("nobody-value", 1, 5), nil, vForeign},
	}
	for _, c := range cases {
		v := judgeView(false, subjects, known, c.ids)
		got, rows := v.judge(c.p)
		if got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
		if got != vTake && len(rows) > 0 {
			t.Errorf("%s: rows written for a record that was not taken: %+v", c.what, rows)
		}
		if got == vTake && (len(rows) != 1 || rows[0].Source != store.SchemaSourceTopic || rows[0].SchemaID != c.p.ch.ID) {
			t.Errorf("%s: %+v", c.what, rows)
		}
	}
	// a record that arrives after the last listing still waits, whatever it says
	v := judgeView(false, subjects, known, nil)
	late := version("nobody-value", 1, 5)
	late.arrived = 3000
	if got, _ := v.judge(late); got != vWait {
		t.Errorf("a record newer than the listing: %v", got)
	}
}

// What a topic says of levels, modes and deletions is taken only once a version matched: the topic is then that of this registry.
// Until then these records wait, and they are foreign when no version is left that could prove the topic.
func TestTheOtherRecordsOfTheTopicWaitForAVersionToMatch(t *testing.T) {
	subjects := map[string]subjectState{"orders-value": {ReadMs: 2000, Detail: detailOf([]int{1}, 1, 11)}}
	level := pendingChange{ch: schemalog.Change{Type: schemalog.TypeLevel, Subject: "orders-value", Value: "FULL", TimeMs: 500}, arrived: 1000}
	mode := pendingChange{ch: schemalog.Change{Type: schemalog.TypeMode, Value: "READONLY", TimeMs: 500}, arrived: 1000}
	gone := pendingChange{ch: schemalog.Change{Type: schemalog.TypeSchema, Subject: "orders-value", Version: 4, Gone: true, TimeMs: 500}, arrived: 1000}
	known := map[string][]store.SchemaChange{"orders-value": {{Kind: store.SchemaRegistered, Version: 4, Source: store.SchemaSourceSeen, SchemaID: 40}}}
	for _, p := range []pendingChange{level, mode, gone} {
		v := judgeView(false, subjects, known, nil)
		v.schemasWaiting = true
		if got, rows := v.judge(p); got != vWait || len(rows) != 0 {
			t.Errorf("%s, unproven, a version still waits: %v %+v", p.ch.Type, got, rows)
		}
		v = judgeView(false, subjects, known, nil)
		if got, _ := v.judge(p); got != vForeign {
			t.Errorf("%s, unproven and no version left to wait for: %v", p.ch.Type, got)
		}
		v = judgeView(true, subjects, known, nil)
		if got, rows := v.judge(p); got != vTake || len(rows) != 1 || rows[0].Source != store.SchemaSourceTopic {
			t.Errorf("%s, proven: %v %+v", p.ch.Type, got, rows)
		}
	}
}

// The deletion of a subject is dated by its record in the topic. The registry may not have been read since: the record waits
// for that reading instead of being left, and is left only when the reading shows nothing deleted.
func TestADeleteSubjectRecordWaitsForTheReadingOfItsSubject(t *testing.T) {
	del := pendingChange{ch: schemalog.Change{Type: schemalog.TypeDeleteSubject, Subject: "clicks-value", UpTo: 2, TimeMs: 7777}, arrived: 1000}
	stale := map[string]subjectState{"clicks-value": {ReadMs: 900, Detail: detailOf([]int{1, 2}, 2, 22)}}
	live := map[string]subjectState{"clicks-value": {ReadMs: 2000, Detail: detailOf([]int{1, 2}, 2, 22)}}
	v := judgeView(true, stale, nil, nil)
	v.listedMs = 900
	if got, rows := v.judge(del); got != vWait || len(rows) != 0 {
		t.Fatalf("the registry has not been read since: %v %+v", got, rows)
	}
	// read after the record arrived, deleted softly: each version up to the one carried gets the date of the record
	deleted := map[string]subjectState{"clicks-value": {ReadMs: 2000, Detail: schemaDetail{DeletedVersions: []int{1, 2, 3}, Latest: detailOf(nil, 3, 33).Latest}}}
	got, rows := judgeView(true, deleted, nil, nil).judge(del)
	if got != vTake || len(rows) != 2 {
		t.Fatalf("after the reading: %v %+v", got, rows)
	}
	for _, r := range rows {
		if r.Kind != store.SchemaSoftDeleted || r.AtMs != 7777 || r.Source != store.SchemaSourceTopic || r.Version > 2 {
			t.Errorf("%+v", r)
		}
	}
	// read after it arrived and nothing is deleted: it says nothing of this registry
	if got, _ := judgeView(true, live, nil, nil).judge(del); got != vIgnore {
		t.Errorf("a reading that shows nothing deleted: %v", got)
	}
	// unproven: nothing is dated by it
	if got, rows := judgeView(false, deleted, nil, nil).judge(del); got == vTake || len(rows) != 0 {
		t.Errorf("unproven: %v %+v", got, rows)
	}
}

// A version rewritten to be deleted dates its deletion by the record, and its registration by the createTs when it has one; it is
// never the createTs that dates a deletion.
func TestASoftDeletionIsDatedByTheRecordNotByTheCreateTs(t *testing.T) {
	subjects := map[string]subjectState{"s": {ReadMs: 2000, Detail: schemaDetail{Versions: []int{2}, DeletedVersions: []int{1}, Latest: detailOf(nil, 2, 22).Latest}}}
	ids := map[string]int{"s/1": 11}
	rec := schemalog.Change{Type: schemalog.TypeSchema, Subject: "s", Version: 1, ID: 11, Deleted: true, TimeMs: 9000, CreatedMs: 1000}
	got, rows := judgeView(false, subjects, nil, ids).judge(pendingChange{ch: rec, arrived: 1000})
	if got != vTake || len(rows) != 2 {
		t.Fatalf("%v %+v", got, rows)
	}
	if rows[0].Kind != store.SchemaRegistered || rows[0].AtMs != 1000 || rows[0].Source != store.SchemaSourceTopic {
		t.Errorf("registration: %+v", rows[0])
	}
	if rows[1].Kind != store.SchemaSoftDeleted || rows[1].AtMs != 9000 {
		t.Errorf("deletion: %+v", rows[1])
	}
	rec.CreatedMs = 0
	_, rows = judgeView(false, subjects, nil, ids).judge(pendingChange{ch: rec, arrived: 1000})
	if rows[0].Source != store.SchemaSourceBefore || rows[0].AtMs != 9000 || rows[1].AtMs != 9000 {
		t.Errorf("without a createTs: %+v", rows)
	}
}

// producer of the records of another registry, with the names of the subjects of this one but not their identifiers.
func produceForeign(t *testing.T, r *rig, topic string, at time.Time, settings bool) int {
	t.Helper()
	n := 0
	put := func(key, value string) {
		t.Helper()
		var v []byte
		if value != "" {
			v = []byte(value)
		}
		if _, _, err := r.sim.ProduceAt(r.ctx, topic, source.Record{Partition: 0, Key: []byte(key), Value: v}, at); err != nil {
			t.Fatal(err)
		}
		n++
	}
	ver := func(subject string, v, shift int) {
		s, err := r.c.schemas.AnyVersion(r.ctx, subject, v)
		if err != nil {
			t.Fatal(err)
		}
		put(fmt.Sprintf(`{"keytype":"SCHEMA","subject":%q,"version":%d,"magic":1}`, subject, v),
			fmt.Sprintf(`{"subject":%q,"version":%d,"id":%d,"schema":"\"string\"","deleted":false}`, subject, v, s.ID+shift))
	}
	ver("orders-value", 1, 500)
	ver("orders-value", 2, 500)
	ver("legacy-events-value", 1, 500)
	ver("legacy-events-value", 3, 500)
	if !settings {
		return n
	}
	put(`{"keytype":"CONFIG","subject":"orders-value","magic":0}`, `{"subject":"orders-value","compatibilityLevel":"FULL"}`)
	put(`{"keytype":"MODE","magic":0}`, `{"mode":"READONLY"}`)
	put(`{"keytype":"DELETE_SUBJECT","subject":"audit-log-value","magic":0}`, `{"subject":"audit-log-value","version":1}`)
	return n
}

const sharedYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    schema_registry: {sim: true, sim_history: true, history_topic: shared}\n"

// Two registries that share the names of their subjects: the versions of the other one come first in the topic, the same subjects,
// the same versions, other identifiers. None of them dates anything of this registry; the dates are those of its own records.
func TestTwoRegistriesWithTheSameSubjectNamesOnOneTopicDateOnlyTheirOwn(t *testing.T) {
	r := rigWith(t, sharedYAML)
	r.run(2)
	if err := r.sim.TopicCreate(r.ctx, "shared", 1, 3, nil); err != nil {
		t.Fatal(err)
	}
	foreign := produceForeign(t, r, "shared", r.clk.Now().Add(-700*24*time.Hour), false)
	for _, d := range fake.DemoHistory().History(r.clk.Now()) {
		if _, _, err := r.sim.ProduceAt(r.ctx, "shared", source.Record{Partition: 0, Key: d.Key, Value: d.Value}, d.At); err != nil {
			t.Fatal(err)
		}
	}
	startReader(t, r)
	r.clk.Advance(time.Second)
	r.c.schemaPass(r.ctx) // the registry is read after everything arrived: what still waits is settled
	floor := r.clk.Now().Add(-601 * 24 * time.Hour).UnixMilli()
	for _, c := range []struct {
		subject string
		version int
	}{{"orders-value", 1}, {"orders-value", 2}, {"legacy-events-value", 1}, {"legacy-events-value", 3}} {
		row := find(schemaRows(t, r, c.subject), store.SchemaRegistered, c.version)
		if row == nil || row.Source != store.SchemaSourceTopic || row.AtMs < floor {
			t.Errorf("%s v%d dated by the other registry: %+v", c.subject, c.version, row)
		}
	}
	if f, _ := r.c.hist.SchemaFollow(r.ctx); f == nil || f.ForeignN != foreign || !f.Proven {
		t.Errorf("follow: %+v, want %d foreign and proven", f, foreign)
	}
}

// A history_topic that points at the topic of another registry proves nothing and dates nothing: no exact date, no level, nothing.
func TestAWrongHistoryTopicDatesNothingAndProvesNothing(t *testing.T) {
	r := rigWith(t, sharedYAML)
	r.run(2)
	if err := r.sim.TopicCreate(r.ctx, "shared", 1, 3, nil); err != nil {
		t.Fatal(err)
	}
	foreign := produceForeign(t, r, "shared", r.clk.Now().Add(-100*24*time.Hour), true)
	startReader(t, r)
	r.clk.Advance(time.Second)
	r.c.schemaPass(r.ctx)
	r.clk.Advance(time.Second)
	r.c.schemaPass(r.ctx)
	for _, subject := range []string{"orders-value", "legacy-events-value", "audit-log-value", ""} {
		for _, row := range schemaRows(t, r, subject) {
			if row.Source == store.SchemaSourceTopic {
				t.Errorf("%q: a date of the wrong topic was taken: %+v", subject, row)
			}
		}
	}
	f, _ := r.c.hist.SchemaFollow(r.ctx)
	if f == nil || f.Proven || f.ForeignN != foreign || f.Pending != "" {
		t.Errorf("follow: %+v, want %d foreign and nothing proven", f, foreign)
	}
	if h := &r.c.schemaHist; h.proven || len(h.pending) != 0 || h.foreign != foreign {
		t.Errorf("history: proven %v, %d waiting, %d foreign", h.proven, len(h.pending), h.foreign)
	}
	var out historyOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/history", &out); status != 200 {
		t.Fatalf("%d", status)
	}
	for _, ch := range out.Changes {
		if ch.Precision == precisionExact {
			t.Errorf("an exact date from the wrong topic: %+v", ch)
		}
	}
	if out.Topic.Foreign != foreign {
		t.Errorf("the screen counts %d foreign records, want %d", out.Topic.Foreign, foreign)
	}
}

// What the reading had proven and what it held back outlast a restart: the records that waited are not lost, and are not read
// again.
func TestARestartKeepsWhatWasProvenAndWhatWaits(t *testing.T) {
	r := rigWith(t, historyYAML)
	r.run(2)
	ctx, cancel := context.WithCancel(r.ctx)
	var wg sync.WaitGroup
	r.c.schemaPass(ctx)
	r.reg.startSchemaReader(ctx, r.c, &wg)
	waitReader(t, r.c)
	r.c.schemaPass(ctx)
	// the deletion of a subject that the registry has not shown yet
	if _, _, err := r.sim.Produce(ctx, "_schemas", source.Record{Partition: 0,
		Key: []byte(`{"keytype":"DELETE_SUBJECT","subject":"clickstream-value","magic":0}`), Value: []byte(`{"subject":"clickstream-value","version":1}`)}); err != nil {
		t.Fatal(err)
	}
	r.c.schemaHist.reader.Wake()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		r.c.schemaHist.mu.Lock()
		n := len(r.c.schemaHist.pending)
		r.c.schemaHist.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	f, _ := r.c.hist.SchemaFollow(ctx)
	if f == nil || !f.Proven || f.Pending == "" || f.NextOffset == 0 {
		t.Fatalf("follow before the restart: %+v", f)
	}
	cancel()
	wg.Wait()

	// the restart: a new cluster over the same base
	r.c.schemaHist, r.c.schemaSt = schemaHistory{}, schemaState{}
	ctx2, cancel2 := context.WithCancel(r.ctx)
	var wg2 sync.WaitGroup
	t.Cleanup(func() { cancel2(); wg2.Wait() })
	r.c.loadSchemaStates(ctx2)
	r.reg.startSchemaReader(ctx2, r.c, &wg2)
	h := &r.c.schemaHist
	h.mu.Lock()
	proven, pending := h.proven, len(h.pending)
	h.mu.Unlock()
	if !proven || pending != 1 {
		t.Fatalf("after the restart: proven %v, %d waiting", proven, pending)
	}
	if got := r.c.schemaHist.reader.Status().Next; got != f.NextOffset {
		t.Errorf("the reading resumes at %d, not at %d", got, f.NextOffset)
	}
	// the registry then shows the deletion: the record that waited is settled with the date of the topic
	if _, err := r.c.schemas.DeleteSubject(ctx2, "clickstream-value", false); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Second)
	r.c.schemaPass(ctx2)
	if d := find(schemaRows(t, r, "clickstream-value"), store.SchemaSoftDeleted, 1); d == nil || d.Source != store.SchemaSourceTopic {
		t.Errorf("the deletion that waited: %+v", d)
	}
}

// A registry that is down when Koncierge starts gives its screens from the base, with the date it stopped answering: no error.
func TestARegistryThatIsDownAtTheRestartShowsWhatTheBaseHolds(t *testing.T) {
	r, stub := stateRig(t, 3)
	r.c.schemaPass(r.ctx)
	r.clk.Advance(time.Minute)
	stub.mu.Lock()
	stub.down = true
	stub.mu.Unlock()
	r.c.schemaSt = schemaState{} // the restart
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() { r.reg.followRegistry(ctx, r.c); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if snap := r.c.schemaSnapshot(); snap.Tried {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 {
		t.Fatalf("a registry down at the restart: %d", status)
	}
	if list.Reading || len(list.Items) != 3 || list.StaleSince == 0 || list.Items[0].Version != 1 || list.Items[0].Unread {
		t.Errorf("%+v", list)
	}
	var sub subjectOut
	if status := r.get("/api/v1/clusters/demo/schemas/s0001-value", &sub); status != 200 || sub.Version != 1 || sub.StaleSince == 0 {
		t.Errorf("subject: %d %+v", status, sub)
	}
}

// A subject that follows the global level has no level of its own: its band is the global one and moves with it. One that holds a
// level equal to the global one keeps it.
func TestTheBandOfTheLevelOfASubjectThatFollowsTheGlobalOneMovesWithIt(t *testing.T) {
	r, reg := observeRig(t)
	r.run(2)
	reg.Add("follows-value", "AVRO", orderV1)
	reg.Add("own-value", "AVRO", orderV1)
	reg.SetLevel("own-value", "BACKWARD") // the global one is BACKWARD too
	r.c.schemaPass(r.ctx)
	if l := find(schemaRows(t, r, "follows-value"), store.SchemaLevel, 0); l == nil || l.Source != store.SchemaSourceStart || l.Value != "" {
		t.Fatalf("the start row of a subject that follows the global level: %+v", l)
	}
	if l := find(schemaRows(t, r, "own-value"), store.SchemaLevel, 0); l == nil || l.Value != "BACKWARD" {
		t.Fatalf("the start row of a subject with a level of its own: %+v", l)
	}
	r.clk.Advance(time.Minute)
	reg.SetLevel("", "FULL")
	r.run(1)
	last := func(subject string) levelSegment {
		var h historyOut
		if status := r.get("/api/v1/clusters/demo/schemas/"+subject+"/history", &h); status != 200 || len(h.Levels) == 0 {
			t.Fatalf("%s: %d %+v", subject, status, h)
		}
		return h.Levels[len(h.Levels)-1]
	}
	if s := last("follows-value"); s.Level != "FULL" || s.Own || !s.Known {
		t.Errorf("a subject that follows the global level: %+v", s)
	}
	if s := last("own-value"); s.Level != "BACKWARD" || !s.Own {
		t.Errorf("a subject whose own level equals the global one: %+v", s)
	}
}

// A subject deleted for good and made again is a new life: what it was is kept apart, version 1 alive is not shown deleted, and the
// text of the old version 1 is not served for the new one.
func TestASubjectDeletedForGoodAndMadeAgainIsANewLife(t *testing.T) {
	r, reg := observeRig(t)
	r.run(2)
	reg.Add("phoenix-value", "AVRO", orderV1)
	r.c.schemaPass(r.ctx)
	var v versionOut
	if status := r.get("/api/v1/clusters/demo/schemas/phoenix-value/versions/1", &v); status != 200 || !strings.Contains(v.Schema, `"amount"`) || strings.Contains(v.Schema, "channel") {
		t.Fatalf("version 1: %d %s", status, v.Schema)
	}
	r.clk.Advance(time.Minute)
	if _, err := r.c.schemas.DeleteSubject(r.ctx, "phoenix-value", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.c.schemas.DeleteSubject(r.ctx, "phoenix-value", true); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	if h := find(schemaRows(t, r, "phoenix-value"), store.SchemaHardDeleted, 1); h == nil {
		t.Fatal("the subject deleted for good: no hard deletion")
	}
	r.clk.Advance(time.Minute)
	reg.Add("phoenix-value", "AVRO", orderV2)
	r.run(1)
	rows := schemaRows(t, r, "phoenix-value")
	if v1 := find(rows, store.SchemaRegistered, 1); v1 == nil || v1.Source != store.SchemaSourceSeen || v1.Life != 1 {
		t.Errorf("version 1 of the new life: %+v", rows)
	}
	for _, kind := range []string{store.SchemaHardDeleted, store.SchemaSoftDeleted} {
		if d := find(rows, kind, 1); d != nil {
			t.Errorf("version 1 alive is shown deleted (%s): %+v", kind, d)
		}
	}
	var h historyOut
	if status := r.get("/api/v1/clusters/demo/schemas/phoenix-value/history", &h); status != 200 {
		t.Fatalf("%d", status)
	}
	for _, ch := range h.Changes {
		if ch.Kind == store.SchemaHardDeleted || ch.Kind == store.SchemaSoftDeleted {
			t.Errorf("the screen shows a deletion for the subject that is alive: %+v", ch)
		}
	}
	// the old rows are kept, in the life that ended
	all, _ := r.c.hist.SchemaChanges(r.ctx, "phoenix-value")
	if len(all) == 0 || all[0].Life != 1 {
		t.Errorf("%+v", all)
	}
	v = versionOut{}
	if status := r.get("/api/v1/clusters/demo/schemas/phoenix-value/versions/1", &v); status != 200 || !strings.Contains(v.Schema, "channel") {
		t.Errorf("the text of the old version 1 is served for the new one: %d %s", status, v.Schema)
	}
}

// A write of the rows that fails moves nothing: the screens and the comparison stay where they were, no event is written, and
// after a restart the change is told once, not twice.
func TestAWriteThatFailsLosesNothingAndTellsNothingTwice(t *testing.T) {
	r, reg := observeRig(t)
	r.run(2)
	reg.Add("orders-value", "AVRO", orderV1)
	r.c.schemaPass(r.ctx)
	r.clk.Advance(time.Minute)
	reg.Add("orders-value", "AVRO", orderV2)
	r.run(1) // a capture, so that the journal can take the event
	// run() already told it: take another change, then fail its write
	before := len(schemaEvents(t, r))
	r.clk.Advance(time.Minute)
	reg.Add("orders-value", "AVRO", orderV2+" ")
	r.c.schemaSt.put = func(context.Context, []store.SchemaSubjectState, []store.SchemaChange, []string) error {
		return fmt.Errorf("disk full")
	}
	r.c.schemaPass(r.ctx)
	r.c.schemaSt.put = nil
	if got := len(r.c.schemaSt.subject["orders-value"].Detail.Versions); got != 2 {
		t.Fatalf("the memory moved to %d versions while the write failed", got)
	}
	if got := len(schemaEvents(t, r)); got != before {
		t.Fatalf("%d events written for rows that were not: %d before", got, before)
	}
	// the restart, then the pass: the change is told once
	r.c.schemaSt = schemaState{}
	r.clk.Advance(time.Minute)
	r.c.schemaPass(r.ctx)
	if got := len(schemaEvents(t, r)); got != before+1 {
		t.Errorf("after the restart: %d events, want %d", got, before+1)
	}
	if v3 := find(schemaRows(t, r, "orders-value"), store.SchemaRegistered, 3); v3 == nil || v3.Source != store.SchemaSourceSeen {
		t.Errorf("version 3: %+v", v3)
	}
	r.clk.Advance(time.Minute)
	r.c.schemaPass(r.ctx)
	if got := len(schemaEvents(t, r)); got != before+1 {
		t.Errorf("told again: %d events", got)
	}
}

// A gesture that sets a level is the same fact as the reading that saw it a moment before and the record of the topic: one row, with
// the date of the topic and the author of the gesture, whatever the order and the real time between them.
func TestALevelGestureReplacesWhatTheReadingSawOfTheSameFact(t *testing.T) {
	r, reg := observeRig(t)
	r.run(2)
	reg.Add("orders-value", "AVRO", orderV1)
	r.c.schemaPass(r.ctx)
	r.clk.Advance(time.Minute)
	reg.SetLevel("orders-value", "NONE")
	r.c.refreshSchemaSubject(r.ctx, "orders-value") // what the gesture does first: it reads again
	r.clk.Advance(3 * time.Second)                  // the gesture is dated after that reading, as with a real clock
	var g schemaGesture
	g.level(r.c, "orders-value", "NONE")
	g.signed(r.c)("alice", "", 0)
	n := 0
	for _, row := range schemaRows(t, r, "orders-value") {
		if row.Kind == store.SchemaLevel && row.Value == "NONE" {
			n++
			if row.Source != store.SchemaSourceGesture || row.Actor != "alice" {
				t.Errorf("%+v", row)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d rows for one level set: %+v", n, schemaRows(t, r, "orders-value"))
	}
}

// Registering a schema that the registry already holds makes nothing: the version it answers with is not signed with the date of the day.
func TestRegisteringAnIdenticalSchemaSignsNothing(t *testing.T) {
	r, reg := observeRig(t)
	r.run(2)
	reg.Add("orders-value", "AVRO", orderV1)
	reg.Add("orders-value", "AVRO", orderV2)
	// the collection has not read the subject yet: it cannot tell what was there
	held, sure := r.c.versionsHeld(r.ctx, "orders-value")
	if !sure || len(held) != 2 {
		t.Fatalf("%v %v", held, sure)
	}
	var g schemaGesture
	g.registered(r.c, "orders-value", 1, 11, held, sure)
	g.registered(r.c, "orders-value", 3, 33, held, sure)
	g.registered(r.c, "orders-value", 4, 44, held, false)
	if len(g.rows) != 1 || g.rows[0].Version != 3 {
		t.Errorf("a version that was there is signed: %+v", g.rows)
	}
	if held, sure := r.c.versionsHeld(r.ctx, "new-value"); !sure || len(held) != 0 {
		t.Errorf("a new subject: %v %v", held, sure)
	}
}

// While the history is suspended a record that waits wakes no pass; otherwise a subject has one pass made early a minute at most.
func TestAWaitingRecordWakesAPassOnceAMinuteAndNeverWhileSuspended(t *testing.T) {
	var s schemaState
	woke := func() bool {
		select {
		case <-s.woken():
			return true
		default:
			return false
		}
	}
	const minute = int64(60_000)
	s.markWaiting(1000, true, "a")
	if woke() || !s.dirty["a"] {
		t.Fatal("suspended: it woke a pass, or did not flag the subject")
	}
	s.markWaiting(1000, false, "a")
	if !woke() {
		t.Fatal("not suspended: no pass was woken")
	}
	s.markWaiting(1000+5_000, false, "a")
	if woke() {
		t.Error("the same subject woke a pass twice within a minute")
	}
	s.markWaiting(1000+5_000, false, "a", "b")
	if !woke() {
		t.Error("another subject woke nothing")
	}
	s.markWaiting(1000+minute, false, "a")
	if !woke() {
		t.Error("a minute later: no pass was woken")
	}

	// and through the settling of the records
	r := rigWith(t, historyYAML)
	r.run(2)
	startReader(t, r)
	r.c.schemaHist.pending = []pendingChange{version("ghost-value", 1, 5)}
	r.c.schemaHist.pending[0].arrived = r.clk.Now().UnixMilli() + 10_000
	for len(r.c.schemaSt.wakeChan()) > 0 {
		<-r.c.schemaSt.wakeChan()
	}
	r.c.hist.Suspend()
	r.c.retrySchemaPending(r.ctx)
	r.c.hist.Resume()
	if len(r.c.schemaSt.wakeChan()) > 0 {
		t.Error("the settling of a record that waits woke a pass while the history was suspended")
	}
	r.c.retrySchemaPending(r.ctx)
	if len(r.c.schemaSt.wakeChan()) == 0 {
		t.Error("the settling of a record that waits woke nothing once the history was back")
	}
}

// The reader of the topic and the pass settle the same records that wait: neither overwrites what the other keeps.
func TestTheBatchesAndTheRetriesShareWhatWaits(t *testing.T) {
	r := rigWith(t, historyYAML)
	r.run(2)
	startReader(t, r)
	r.c.schemaHist.pending = nil
	var wg sync.WaitGroup
	const batches = 60
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < batches; i++ {
			b := schemalog.Batch{Changes: []schemalog.Change{{Type: schemalog.TypeSchema, Subject: fmt.Sprintf("ghost-%d-value", i), Version: 1, ID: i + 1}}, Next: -1}
			_ = r.c.takeSchemaBatch(r.ctx, b)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < batches; i++ {
			r.c.retrySchemaPending(r.ctx)
		}
	}()
	wg.Wait()
	r.c.schemaHist.mu.Lock()
	got := len(r.c.schemaHist.pending)
	r.c.schemaHist.mu.Unlock()
	if got != batches {
		t.Errorf("%d records wait, %d were handed over", got, batches)
	}
}

// A client that leaves in the middle of a "try again" does not have the registry marked as down: the pass is not its own.
func TestAClientThatLeavesDoesNotMarkTheRegistryDown(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	stub := &stubRegistry{n: 2, asked: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/subjects" {
			once.Do(func() {
				entered <- struct{}{}
				<-release
			})
		}
		stub.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	r := newRig(t)
	r.run(2)
	cfg := config.SchemaRegistry{URLs: []string{srv.URL}}
	r.c.Cfg.SchemaRegistry = &cfg
	var err error
	if r.c.schemas, err = registry.New(cfg, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, r.http.URL+"/api/v1/clusters/demo/schemas/refresh", strings.NewReader("null"))
	req.Header.Set("Content-Type", "application/json")
	gone := make(chan struct{})
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
		}
		close(gone)
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the registry was never asked")
	}
	cancel() // the client leaves while the registry is being read
	<-gone
	close(release)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if snap := r.c.schemaSnapshot(); snap.ListedMs != 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	snap := r.c.schemaSnapshot()
	if snap.ListedMs == 0 || snap.Err != nil || snap.FailingSince != 0 {
		t.Errorf("the pass of a client that left: listed %d, err %v, failing since %d", snap.ListedMs, snap.Err, snap.FailingSince)
	}
}

// The imports of the two versions of a difference are read at once and the whole is bounded.
func TestTheImportsOfADifferenceAreReadAtOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		time.Sleep(120 * time.Millisecond)
		fmt.Fprint(w, `{"subject":"x","version":1,"id":7,"schema":"\"string\""}`)
	}))
	t.Cleanup(srv.Close)
	r := newRig(t)
	cfg := config.SchemaRegistry{URLs: []string{srv.URL}}
	r.c.Cfg.SchemaRegistry = &cfg
	var err error
	if r.c.schemas, err = registry.New(cfg, nil); err != nil {
		t.Fatal(err)
	}
	var refs []registry.Reference
	for i := 0; i < 6; i++ {
		refs = append(refs, registry.Reference{Name: fmt.Sprintf("n%d", i), Subject: fmt.Sprintf("imp-%d", i), Version: 1})
	}
	start := time.Now()
	out := r.c.refTextsCached(r.ctx, refs)
	if took := time.Since(start); took > 500*time.Millisecond || len(out) != 6 {
		t.Errorf("%d imports read in %v: they were read one after the other", len(out), took)
	}
	// and what does not come in time is left out
	slow, cancel := context.WithTimeout(r.ctx, 30*time.Millisecond)
	defer cancel()
	if got := r.c.refTextsCached(slow, []registry.Reference{{Name: "late", Subject: "late-value", Version: 1}}); len(got) != 0 {
		t.Errorf("an import that did not come in time: %v", got)
	}
}

// A pass cut short by whoever asked it is not a failure of the registry.
func TestAPassCutShortIsNotAFailureOfTheRegistry(t *testing.T) {
	r, _ := stateRig(t, 2)
	ctx, cancel := context.WithCancel(r.ctx)
	cancel()
	r.c.schemaPass(ctx)
	if s := &r.c.schemaSt; s.err != nil || s.failingSince != 0 || s.tried {
		t.Errorf("%v %d %v", s.err, s.failingSince, s.tried)
	}
}
