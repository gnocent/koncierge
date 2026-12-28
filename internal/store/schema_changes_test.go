package store

import (
	"strconv"
	"testing"
	"time"
)

func schemaVersion(subject string, v int, source string, at, lo int64) SchemaChange {
	return SchemaChange{Subject: subject, Kind: SchemaRegistered, Version: v, SchemaID: 10 + v, AtMs: at, LoMs: lo, Source: source}
}

// The date of a version comes from the best source: the topic's replaces the observed one, and a "before" replaces nothing.
func TestSchemaChangeTopicReplacesSeen(t *testing.T) {
	e := newHEnv(t)
	for _, c := range []SchemaChange{
		schemaVersion("orders-value", 1, SchemaSourceBefore, 0, 0),
		schemaVersion("orders-value", 2, SchemaSourceSeen, 2000, 1000),
	} {
		if ok, err := e.h.UpsertSchemaChange(e.ctx, c); err != nil || !ok {
			t.Fatalf("%+v: %v %v", c, ok, err)
		}
	}
	if ok, _ := e.h.UpsertSchemaChange(e.ctx, schemaVersion("orders-value", 2, SchemaSourceBefore, 0, 0)); ok {
		t.Error("a before replaced an observed date")
	}
	if ok, _ := e.h.UpsertSchemaChange(e.ctx, schemaVersion("orders-value", 2, SchemaSourceSeen, 3000, 2500)); ok {
		t.Error("a second sighting replaced the first")
	}
	if ok, err := e.h.UpsertSchemaChange(e.ctx, schemaVersion("orders-value", 2, SchemaSourceTopic, 1500, 0)); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, _ := e.h.UpsertSchemaChange(e.ctx, schemaVersion("orders-value", 2, SchemaSourceRegistry, 1800, 0)); ok {
		t.Error("the API's date replaced the topic's")
	}
	// the exact date of the topic of version 1, which was "before"
	if _, err := e.h.UpsertSchemaChange(e.ctx, schemaVersion("orders-value", 1, SchemaSourceTopic, 500, 0)); err != nil {
		t.Fatal(err)
	}
	got, err := e.h.SchemaChanges(e.ctx, "orders-value")
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].Version != 1 || got[0].AtMs != 500 || got[0].Source != SchemaSourceTopic || got[1].Version != 2 || got[1].AtMs != 1500 || got[1].LoMs != 0 || got[1].Source != SchemaSourceTopic {
		t.Errorf("%+v", got)
	}
}

// The author of a gesture stays when the topic brings the exact date of the same fact, in either order.
func TestSchemaChangeGestureKeepsItsAuthor(t *testing.T) {
	e := newHEnv(t)
	g := schemaVersion("s", 1, SchemaSourceGesture, 900, 0)
	g.Actor, g.Approver, g.ApprovalID = "alice", "bob", 7
	e.h.UpsertSchemaChange(e.ctx, g)
	if ok, err := e.h.UpsertSchemaChange(e.ctx, schemaVersion("s", 1, SchemaSourceTopic, 880, 0)); err != nil || !ok {
		t.Fatal(ok, err)
	}
	g2 := schemaVersion("t", 1, SchemaSourceTopic, 880, 0)
	e.h.UpsertSchemaChange(e.ctx, g2)
	g3 := schemaVersion("t", 1, SchemaSourceGesture, 900, 0)
	g3.Actor = "carol"
	e.h.UpsertSchemaChange(e.ctx, g3)
	for _, name := range []string{"s", "t"} {
		got, _ := e.h.SchemaChanges(e.ctx, name)
		if len(got) != 1 || got[0].AtMs != 880 || got[0].Actor == "" || got[0].Source != SchemaSourceTopic {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A level seen between two readings is replaced by the same level from the topic that falls in its bounds.
func TestSchemaChangeLevelTopicReplacesSeen(t *testing.T) {
	e := newHEnv(t)
	lv := func(source string, at, lo int64, value string) SchemaChange {
		return SchemaChange{Subject: "s", Kind: SchemaLevel, Value: value, AtMs: at, LoMs: lo, Source: source}
	}
	e.h.UpsertSchemaChange(e.ctx, lv(SchemaSourceStart, 100, 0, "BACKWARD"))
	e.h.UpsertSchemaChange(e.ctx, lv(SchemaSourceSeen, 2000, 1000, "FULL"))
	e.h.UpsertSchemaChange(e.ctx, lv(SchemaSourceSeen, 4000, 3000, "NONE"))
	if ok, _ := e.h.UpsertSchemaChange(e.ctx, lv(SchemaSourceSeen, 4000, 3000, "NONE")); ok {
		t.Error("the same sighting twice")
	}
	e.h.UpsertSchemaChange(e.ctx, lv(SchemaSourceTopic, 1400, 0, "FULL"))
	got, _ := e.h.SchemaChanges(e.ctx, "s")
	if len(got) != 3 || got[1].Source != SchemaSourceTopic || got[1].AtMs != 1400 || got[2].Value != "NONE" {
		t.Errorf("%+v", got)
	}
}

// States and changes are written together or not at all, and a state outlives a restart.
func TestSchemaSubjectStateAllOrNothing(t *testing.T) {
	e := newHEnv(t)
	ok := SchemaChange{Subject: "a", Kind: SchemaRegistered, Version: 1, Source: SchemaSourceBefore}
	bad := SchemaChange{Subject: "a", Kind: "nonsense", Version: 2, Source: SchemaSourceSeen}
	err := e.h.PutSchemaSubjectStates(e.ctx, []SchemaSubjectState{{Subject: "a", FirstMs: 1, ReadMs: 2, State: `{}`}}, []SchemaChange{ok, bad}, nil)
	if err == nil {
		t.Fatal("a change out of the list went through")
	}
	if st, _ := e.h.SchemaSubjectStates(e.ctx); len(st) != 0 {
		t.Errorf("a half write: %+v", st)
	}
	if ch, _ := e.h.SchemaChanges(e.ctx, "a"); len(ch) != 0 {
		t.Errorf("a half write: %+v", ch)
	}
	if err := e.h.PutSchemaSubjectStates(e.ctx, []SchemaSubjectState{{Subject: "a", FirstMs: 1, ReadMs: 2, State: `{"v":1}`}, {Subject: "b", FirstMs: 1, ReadMs: 0}}, []SchemaChange{ok}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.h.PutSchemaSubjectStates(e.ctx, []SchemaSubjectState{{Subject: "a", FirstMs: 99, ReadMs: 5, State: `{"v":2}`}}, nil, []string{"b"}); err != nil {
		t.Fatal(err)
	}
	e.reopen()
	st, _ := e.h.SchemaSubjectStates(e.ctx)
	if len(st) != 1 || st[0].FirstMs != 1 || st[0].ReadMs != 5 || st[0].State != `{"v":2}` {
		t.Errorf("%+v", st)
	}
	if ch, _ := e.h.SchemaChanges(e.ctx, "a"); len(ch) != 1 {
		t.Errorf("history lost: %+v", ch)
	}
}

func TestSchemaFollowRoundTrip(t *testing.T) {
	e := newHEnv(t)
	if f, err := e.h.SchemaFollow(e.ctx); f != nil || err != nil {
		t.Fatal(f, err)
	}
	want := SchemaFollow{SinceMs: 5, GlobalLevel: "BACKWARD", Mode: "READWRITE", Topic: "_schemas", HostCluster: "c", NextOffset: 42, ForeignN: 1, Proven: true, Pending: `[{"subject":"a"}]`, UpdatedMs: 9}
	e.h.PutSchemaFollow(e.ctx, want)
	want.NextOffset = 43
	e.h.PutSchemaFollow(e.ctx, want)
	e.reopen()
	if f, err := e.h.SchemaFollow(e.ctx); err != nil || f == nil || *f != want {
		t.Errorf("%+v %v", f, err)
	}
}

// A marks.db made before the tables of the registry takes them at the next opening, and keeps what it had.
func TestSchemaTablesMigrateAnOlderMarks(t *testing.T) {
	e := newHEnv(t)
	if err := e.h.PutMarks(e.ctx, []byte("kept")); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE schema_change`, `DROP TABLE schema_subject_state`, `DROP TABLE schema_follow`, `DROP TABLE newest_stamp`, `DROP TABLE client_seen`, `PRAGMA user_version = ` + itoa(len(marksSchema)-3)} {
		if _, err := e.h.marks.ExecContext(e.ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	e.reopen()
	if got, _ := e.h.Marks(e.ctx); string(got) != "kept" {
		t.Errorf("marks lost: %q", got)
	}
	if _, err := e.h.UpsertSchemaChange(e.ctx, SchemaChange{Subject: "a", Kind: SchemaRegistered, Version: 1, Source: SchemaSourceBefore}); err != nil {
		t.Error(err)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// A version that was there before the following, and that a soft deletion read in the topic dates from above, says more
// than "before" alone: the bound is kept, and a second "before" does not move it.
func TestSchemaChangeBeforeTakesTheBoundOfASoftDeletion(t *testing.T) {
	e := newHEnv(t)
	e.h.UpsertSchemaChange(e.ctx, schemaVersion("s", 1, SchemaSourceBefore, 0, 0))
	if ok, err := e.h.UpsertSchemaChange(e.ctx, schemaVersion("s", 1, SchemaSourceBefore, 7000, 0)); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, _ := e.h.UpsertSchemaChange(e.ctx, schemaVersion("s", 1, SchemaSourceBefore, 0, 0)); ok {
		t.Error("a before without a bound replaced the bound")
	}
	got, _ := e.h.SchemaChanges(e.ctx, "s")
	if len(got) != 1 || got[0].AtMs != 7000 || got[0].Source != SchemaSourceBefore {
		t.Errorf("%+v", got)
	}
}

// A subject deleted for good and made again has a new life: the rows of the old one are kept, apart, and what is read is the
// new one, in which version 1 is alive.
func TestSchemaChangeASubjectMadeAgainHasANewLife(t *testing.T) {
	e := newHEnv(t)
	for _, c := range []SchemaChange{
		schemaVersion("s", 1, SchemaSourceSeen, 2000, 1000),
		{Subject: "s", Kind: SchemaHardDeleted, Version: 1, AtMs: 5000, LoMs: 4000, Source: SchemaSourceSeen},
		schemaVersion("s", 1, SchemaSourceSeen, 9000, 8000),
	} {
		if _, err := e.h.UpsertSchemaChange(e.ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := e.h.SchemaChanges(e.ctx, "s")
	if len(got) != 1 || got[0].Kind != SchemaRegistered || got[0].AtMs != 9000 || got[0].Life != 1 {
		t.Fatalf("the new life: %+v", got)
	}
	var n int
	if err := e.h.marks.QueryRowContext(e.ctx, `SELECT COUNT(*) FROM schema_change WHERE subject = 's' AND life = 0`).Scan(&n); err != nil || n != 2 {
		t.Errorf("the old life keeps its rows: %d %v", n, err)
	}
	// the topic replays the record of the old life, older than the deletion: it stays in that life
	if _, err := e.h.UpsertSchemaChange(e.ctx, schemaVersion("s", 1, SchemaSourceTopic, 1500, 0)); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.h.SchemaChanges(e.ctx, "s"); len(got) != 1 || got[0].Life != 1 || got[0].AtMs != 9000 {
		t.Errorf("a record of the old life moved the new one: %+v", got)
	}
	// and the new one, dated by the topic, replaces the sighting
	if _, err := e.h.UpsertSchemaChange(e.ctx, schemaVersion("s", 1, SchemaSourceTopic, 8500, 0)); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.h.SchemaChanges(e.ctx, "s"); len(got) != 1 || got[0].AtMs != 8500 || got[0].Source != SchemaSourceTopic {
		t.Errorf("%+v", got)
	}
}

// A level that a gesture sets, that the reading saw and that the topic dated is one row, whatever the order and the dates
// within the minute: the exact date of the topic, the author of the gesture.
func TestSchemaChangeALevelFromTheGestureTheReadingAndTheTopicIsOneRow(t *testing.T) {
	lv := func(source string, at, lo int64) SchemaChange {
		return SchemaChange{Subject: "s", Kind: SchemaLevel, Value: "FULL", AtMs: at, LoMs: lo, Source: source}
	}
	gesture := lv(SchemaSourceGesture, 100_450, 0)
	gesture.Actor = "alice"
	for name, order := range map[string][]SchemaChange{
		"seen, gesture, topic": {lv(SchemaSourceSeen, 100_300, 40_000), gesture, lv(SchemaSourceTopic, 100_100, 0)},
		"gesture, seen, topic": {gesture, lv(SchemaSourceSeen, 100_300, 40_000), lv(SchemaSourceTopic, 100_100, 0)},
		"topic, seen, gesture": {lv(SchemaSourceTopic, 100_100, 0), lv(SchemaSourceSeen, 100_300, 40_000), gesture},
		"topic, gesture, seen": {lv(SchemaSourceTopic, 100_100, 0), gesture, lv(SchemaSourceSeen, 100_300, 40_000)},
	} {
		e := newHEnv(t)
		for _, c := range order {
			if _, err := e.h.UpsertSchemaChange(e.ctx, c); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := e.h.SchemaChanges(e.ctx, "s")
		if len(got) != 1 || got[0].Actor != "alice" || got[0].AtMs != 100_100 || got[0].Source != SchemaSourceTopic {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// without the topic: the gesture alone replaces the sighting, though it is dated after it
	e := newHEnv(t)
	e.h.UpsertSchemaChange(e.ctx, lv(SchemaSourceSeen, 100_300, 40_000))
	e.h.UpsertSchemaChange(e.ctx, gesture)
	if got, _ := e.h.SchemaChanges(e.ctx, "s"); len(got) != 1 || got[0].Source != SchemaSourceGesture || got[0].AtMs != 100_450 {
		t.Errorf("%+v", got)
	}
	// a level of another value, or far away in time, is another fact
	e.h.UpsertSchemaChange(e.ctx, SchemaChange{Subject: "s", Kind: SchemaLevel, Value: "NONE", AtMs: 100_450, Source: SchemaSourceGesture})
	e.h.UpsertSchemaChange(e.ctx, lv(SchemaSourceGesture, 900_000, 0))
	if got, _ := e.h.SchemaChanges(e.ctx, "s"); len(got) != 3 {
		t.Errorf("%+v", got)
	}
}

// With the real clock: the reading that saw a level set is dated before the gesture that set it, by a few milliseconds, the date of the
// gesture being taken when it is signed. They are one fact; the gesture replaces the sighting.
func TestSchemaChangeALevelGestureIsTheSightingThatCameBeforeIt(t *testing.T) {
	e := newHEnv(t)
	last := time.Now().Add(-time.Minute).UnixMilli()
	seen := SchemaChange{Subject: "s", Kind: SchemaLevel, Value: "NONE", AtMs: time.Now().UnixMilli(), LoMs: last, Source: SchemaSourceSeen}
	if _, err := e.h.UpsertSchemaChange(e.ctx, seen); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	gesture := SchemaChange{Subject: "s", Kind: SchemaLevel, Value: "NONE", AtMs: time.Now().UnixMilli(), Source: SchemaSourceGesture, Actor: "alice"}
	if _, err := e.h.UpsertSchemaChange(e.ctx, gesture); err != nil {
		t.Fatal(err)
	}
	got, _ := e.h.SchemaChanges(e.ctx, "s")
	if len(got) != 1 || got[0].Source != SchemaSourceGesture || got[0].Actor != "alice" || got[0].AtMs != gesture.AtMs {
		t.Errorf("%+v", got)
	}
}

func TestSchemaLastChanges(t *testing.T) {
	e := newHEnv(t)
	up := func(c SchemaChange) {
		t.Helper()
		if _, err := e.h.UpsertSchemaChange(e.ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	signed := func(c SchemaChange) SchemaChange { c.Actor = "alice"; return c }
	// two lives: the first one is forgotten
	up(schemaVersion("old", 1, SchemaSourceTopic, 100, 0))
	up(SchemaChange{Subject: "old", Kind: SchemaHardDeleted, Version: 1, Source: SchemaSourceTopic, AtMs: 200})
	second := schemaVersion("old", 1, SchemaSourceTopic, 5000, 0)
	second.Life = 1
	up(second)
	// date unknown: not changed, but the subject is there
	up(schemaVersion("before", 1, SchemaSourceBefore, 0, 0))
	// a gesture is the last change of "mixed", after a sighting
	up(schemaVersion("mixed", 1, SchemaSourceSeen, 1000, 900))
	up(signed(schemaVersion("mixed", 2, SchemaSourceGesture, 3000, 0)))
	// observed last
	up(signed(schemaVersion("seen", 1, SchemaSourceGesture, 1000, 0)))
	up(schemaVersion("seen", 2, SchemaSourceSeen, 4000, 3500))
	// the global level is not a subject
	up(SchemaChange{Subject: "", Kind: SchemaLevel, Value: "FULL", Source: SchemaSourceTopic, AtMs: 9000})

	// what was found when the following started is no change: the version there before stays the only fact
	up(schemaVersion("started", 1, SchemaSourceBefore, 0, 0))
	up(SchemaChange{Subject: "started", Kind: SchemaLevel, Value: "FULL", Source: SchemaSourceStart, AtMs: 6000})
	// a level set after a version: the change is the level, the version keeps its date
	up(schemaVersion("levelled", 1, SchemaSourceTopic, 1500, 0))
	up(SchemaChange{Subject: "levelled", Kind: SchemaLevel, Value: "NONE", Source: SchemaSourceTopic, AtMs: 7000})
	// an old version deleted while a newer one already was: the change touches the old one
	for v := 1; v <= 3; v++ {
		up(schemaVersion("pruned", v, SchemaSourceTopic, int64(100*v), 0))
	}
	up(SchemaChange{Subject: "pruned", Kind: SchemaSoftDeleted, Version: 3, Source: SchemaSourceTopic, AtMs: 3000})
	up(SchemaChange{Subject: "pruned", Kind: SchemaSoftDeleted, Version: 1, Source: SchemaSourceTopic, AtMs: 4000})
	// versions deleted at once: the latest of them is the one named
	for v := 1; v <= 2; v++ {
		up(schemaVersion("swept", v, SchemaSourceTopic, int64(100*v), 0))
	}
	for v := 2; v >= 1; v-- {
		up(SchemaChange{Subject: "swept", Kind: SchemaSoftDeleted, Version: v, Source: SchemaSourceTopic, AtMs: 5000})
	}

	got, err := e.h.SchemaLastChanges(e.ctx, 2000)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]SchemaLastChange{
		"old":      {Kind: SchemaRegistered, Version: 1, VersionMs: 5000, LastMs: 5000, Unsigned: true, Versions: 1},
		"before":   {Kind: SchemaRegistered, Version: 1, Unsigned: true},
		"mixed":    {Kind: SchemaRegistered, Version: 2, VersionMs: 3000, LastMs: 3000, Versions: 1},
		"seen":     {Kind: SchemaRegistered, Version: 2, VersionMs: 4000, LastMs: 4000, Unsigned: true, Versions: 1},
		"started":  {Kind: SchemaRegistered, Version: 1, Unsigned: true},
		"levelled": {Kind: SchemaLevel, VersionMs: 1500, LastMs: 7000, Unsigned: true},
		"pruned":   {Kind: SchemaSoftDeleted, Version: 1, VersionMs: 200, LastMs: 4000, Unsigned: true},
		"swept":    {Kind: SchemaSoftDeleted, Version: 2, VersionMs: 200, LastMs: 5000, Unsigned: true},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %+v, want %+v", k, got[k], w)
		}
	}
	all, _ := e.h.SchemaLastChanges(e.ctx, 0)
	if all["mixed"].Versions != 2 || all["before"].Versions != 0 {
		t.Errorf("%+v", all)
	}
}
