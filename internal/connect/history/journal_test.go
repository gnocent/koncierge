package history

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"koncierge/internal/connect"
	"koncierge/internal/store"
)

// mem is a history in memory: the events written, and the marks.
type mem struct {
	rows    map[string]store.ConnectState
	read    store.ConnectRead
	found   bool
	events  []store.NewEvent
	capture bool // a capture stands: the events can be dated
}

func (m *mem) ConnectStates(_ context.Context, _ string) ([]store.ConnectState, store.ConnectRead, bool, error) {
	var out []store.ConnectState
	for _, r := range m.rows {
		out = append(out, r)
	}
	return out, m.read, m.found, nil
}

func (m *mem) PutConnectStates(_ context.Context, rows []store.ConnectState, read store.ConnectRead, gone []string) error {
	if m.rows == nil {
		m.rows = map[string]store.ConnectState{}
	}
	for _, r := range rows {
		m.rows[r.Name] = r
	}
	for _, g := range gone {
		delete(m.rows, g)
	}
	if !m.found {
		m.read.SinceMs = read.SinceMs
	}
	m.read.Connect, m.read.OkMs, m.read.DownMs, m.found = read.Connect, read.OkMs, read.DownMs, true
	return nil
}

func (m *mem) RecordEvents(_ context.Context, _ int64, evs []store.NewEvent) (bool, error) {
	if !m.capture {
		return false, nil
	}
	m.events = append(m.events, evs...)
	return true, nil
}

func (m *mem) types() []string {
	var out []string
	for _, e := range m.events {
		out = append(out, e.Type)
	}
	return out
}

func newJournal(m *mem, wall *int64, trail Audits) *Journal {
	return &Journal{Cluster: "demo", Connect: "main", Sink: m, Wall: func() int64 { return *wall }, Zone: func() *time.Location { return time.UTC },
		Audits: func() Audits { return trail }}
}

func list(states ...string) []connect.Connector {
	cn := conn("a", states[0], states[1:]...)
	return []connect.Connector{cn}
}

// Two minutes without a reading make a gap, said at the reading that follows, with the reason of the last failure.
func TestAStretchWithoutReadingIsAGap(t *testing.T) {
	ctx := context.Background()
	m := &mem{capture: true}
	wall := int64(1_000_000)
	j := newJournal(m, &wall, trail{})
	if err := j.Observe(ctx, 1_000_000, list(connect.Running, connect.Running)); err != nil {
		t.Fatal(err)
	}
	if err := j.Observe(ctx, 1_030_000, list(connect.Running, connect.Running)); err != nil || len(m.events) != 0 {
		t.Fatalf("30 s: %v %v", err, m.types())
	}
	j.Down(ctx, 1_060_000, &connect.Error{Message: "no address answers"})
	if m.read.DownMs != 1_060_000 {
		t.Errorf("since when it does not answer: %d", m.read.DownMs)
	}
	if err := j.Observe(ctx, 1_150_000, list(connect.Running, connect.Running)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.types(), []string{store.EvConnectGap}) {
		t.Fatalf("after 2 minutes: %v", m.types())
	}
	d := m.events[0].Details.(map[string]any)
	if d["duration_ms"] != int64(120_000) || d["reason"] != ReasonUnreachable || m.events[0].Subject != "main" || m.read.DownMs != 0 {
		t.Errorf("the gap: %+v down %d", d, m.read.DownMs)
	}
}

// The probe of the bench (27/11, Kafka 4.4): a read of /connectors never answers 409 during a rebalance, only a write does
// ("stale configuration"). A 409 that a read got would be an absence of answer, not a gap: a gap is the time without a
// successful reading, and its reason is then "rebalancing".
func TestAConflictOfConnectIsAnAbsenceOfAnswerNotAGap(t *testing.T) {
	ctx := context.Background()
	m := &mem{capture: true}
	wall := int64(1_000_000)
	j := newJournal(m, &wall, trail{})
	if err := j.Observe(ctx, 1_000_000, list(connect.Running, connect.Running)); err != nil {
		t.Fatal(err)
	}
	j.Down(ctx, 1_030_000, &connect.Error{Status: 409, Message: "stale configuration"})
	if err := j.Observe(ctx, 1_060_000, list(connect.Running, connect.Running)); err != nil || len(m.events) != 0 {
		t.Fatalf("one conflict, 60 s: %v %v", err, m.types())
	}
	j.Down(ctx, 1_090_000, &connect.Error{Status: 409, Message: "stale configuration"})
	j.Down(ctx, 1_120_000, &connect.Error{Status: 409, Message: "stale configuration"})
	j.Down(ctx, 1_150_000, &connect.Error{Status: 409, Message: "stale configuration"})
	if err := j.Observe(ctx, 1_180_000, list(connect.Running, connect.Running)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.types(), []string{store.EvConnectGap}) || m.events[0].Details.(map[string]any)["reason"] != ReasonRebalancing {
		t.Fatalf("conflicts for 2 minutes: %v %+v", m.types(), m.events)
	}
}

// A gesture of Koncierge: nothing is written for its connector, whatever reading comes while it runs and in the 10 s
// that follow; the first reading after compares with the state before and finds the gesture in the audit trail.
func TestAGestureOfKonciergeLeavesItsConnectorAlone(t *testing.T) {
	ctx := context.Background()
	m := &mem{capture: true}
	wall := int64(1_000_000)
	audits := trail{}
	j := newJournal(m, &wall, &audits)
	j.Observe(ctx, 1_000_000, list(connect.Running, connect.Running))
	end := j.Gesture("a")
	paused := list(connect.Paused, connect.Paused)
	wall = 1_005_000
	if err := j.Observe(ctx, 1_005_000, paused); err != nil || len(m.events) != 0 {
		t.Fatalf("during the gesture: %v %v", err, m.types())
	}
	before := m.rows["a"].State
	end()
	audits.list = append(audits.list, entry(5, 1_005_500, "anne", "action.connector.pause", "demo/main/a"))
	wall = 1_012_000 // 7 s after the end: the settle is not over
	j.Observe(ctx, 1_012_000, paused)
	if len(m.events) != 0 || m.rows["a"].State != before {
		t.Fatalf("within the settle: %v, marks moved: %v", m.types(), m.rows["a"].State != before)
	}
	wall = 1_020_000
	if err := j.Observe(ctx, 1_020_000, paused); err != nil {
		t.Fatal(err)
	}
	if len(m.events) != 1 || m.events[0].Type != store.EvConnectorStateChanged {
		t.Fatalf("after the settle: %v", m.types())
	}
	d := m.events[0].Details.(map[string]any)
	if d["by"] != ByKoncierge || d["actor"] != "anne" || d["audit_id"] != int64(5) {
		t.Errorf("the author: %+v", d)
	}
}

// With no audit trail to read, the author is unknown, and a connector that goes is deleted with its first reading.
func TestWithoutAnAuditTrailTheAuthorIsUnknown(t *testing.T) {
	ctx := context.Background()
	m := &mem{capture: true}
	wall := int64(1_000_000)
	j := newJournal(m, &wall, trail{err: errors.New("disk")})
	j.Observe(ctx, 1_000_000, list(connect.Running, connect.Running))
	wall = 1_030_000
	j.Observe(ctx, 1_030_000, list(connect.Paused, connect.Paused))
	j.Observe(ctx, 1_060_000, nil)
	if !slices.Equal(m.types(), []string{store.EvConnectorStateChanged, store.EvConnectorDeleted}) {
		t.Fatalf("%v", m.types())
	}
	for _, e := range m.events {
		if e.Details.(map[string]any)["by"] != ByUnknown {
			t.Errorf("%s: %+v", e.Type, e.Details)
		}
	}
	if _, has := m.rows["a"]; has {
		t.Error("the row of a deleted connector is kept")
	}
}

// A task that is restarted by Koncierge and fails again before the gesture is compared (the cause stays: it runs 8 s and fails) was
// failed before and is failed after: the failure that follows the restart is written all the same, once, and a failure that goes
// on afterwards is not written again.
func TestATaskThatFailsAgainAfterItsRestartIsWritten(t *testing.T) {
	ctx := context.Background()
	m := &mem{capture: true}
	wall := int64(1_000_000)
	audits := trail{}
	j := newJournal(m, &wall, &audits)
	j.Observe(ctx, 1_000_000, list(connect.Running, connect.Running, connect.Failed))
	end := j.Gesture("a")
	wall = 1_003_000 // task 1 runs, for 8 s
	j.Observe(ctx, 1_003_000, list(connect.Running, connect.Running, connect.Running))
	end()
	audits.list = append(audits.list, entry(5, 1_003_500, "anne", "action.task.restart", "demo/main/a/1"))
	wall = 1_012_000 // 9 s after: it failed again
	j.Observe(ctx, 1_012_000, list(connect.Running, connect.Running, connect.Failed))
	if len(m.events) != 0 {
		t.Fatalf("within the settle: %v", m.types())
	}
	wall = 1_020_000
	if err := j.Observe(ctx, 1_020_000, list(connect.Running, connect.Running, connect.Failed)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.types(), []string{store.EvConnectorFailed}) {
		t.Fatalf("after the settle: %v", m.types())
	}
	if d := m.events[0].Details.(map[string]any); d["read_hi"] != int64(1_020_000) || d["failed_tasks"] != 1 {
		t.Errorf("the failure: %+v", d)
	}
	wall = 1_050_000
	j.Observe(ctx, 1_050_000, list(connect.Running, connect.Running, connect.Failed))
	if len(m.events) != 1 {
		t.Errorf("a failure that goes on is written again: %v", m.types())
	}
	// A restart of another task does not make this one fail again.
	end = j.Gesture("a")
	end()
	audits.list = append(audits.list, entry(6, 1_051_000, "bob", "action.task.restart", "demo/main/a/0"))
	wall = 1_070_000
	j.Observe(ctx, 1_070_000, list(connect.Running, connect.Running, connect.Failed))
	if len(m.events) != 1 {
		t.Errorf("the restart of task 0 wrote: %v", m.types())
	}
	// The restart that mends: its return to running is Anne's.
	end = j.Gesture("a")
	end()
	audits.list = append(audits.list, entry(7, 1_071_000, "carl", "action.task.restart", "demo/main/a/1"))
	wall = 1_090_000
	j.Observe(ctx, 1_090_000, list(connect.Running, connect.Running, connect.Running))
	if got := m.types(); !slices.Equal(got, []string{store.EvConnectorFailed, store.EvConnectorRecovered}) || m.events[1].Details.(map[string]any)["actor"] != "carl" {
		t.Errorf("%v %+v", got, m.events[len(m.events)-1].Details)
	}
}

// A replay that still catches up with the present reads thousands of times faster than the real clock: a hole shorter than
// ReplayGap is not a gap while it replays, and it is one once it has caught up.
func TestAHoleOfAReplayStillCatchingUpIsNotAGap(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		replaying bool
		want      []string
	}{{true, nil}, {false, []string{store.EvConnectGap}}} {
		m := &mem{capture: true}
		wall := int64(1_000_000)
		j := newJournal(m, &wall, trail{})
		j.Replaying = func() bool { return tc.replaying }
		if err := j.Observe(ctx, 1_000_000, list(connect.Running, connect.Running)); err != nil {
			t.Fatal(err)
		}
		// 10 minutes without a reading: over GapAfter, under ReplayGap.
		if err := j.Observe(ctx, 1_600_000, list(connect.Running, connect.Running)); err != nil {
			t.Fatal(err)
		}
		if got := m.types(); !slices.Equal(got, tc.want) {
			t.Errorf("replaying=%v: events %v, want %v", tc.replaying, got, tc.want)
		}
		// Past ReplayGap it is a gap even while replaying.
		if tc.replaying {
			if err := j.Observe(ctx, 1_600_000+int64(ReplayGap/time.Millisecond)+1000, list(connect.Running, connect.Running)); err != nil {
				t.Fatal(err)
			}
			if got := m.types(); !slices.Equal(got, []string{store.EvConnectGap}) {
				t.Errorf("replaying, over ReplayGap: events %v", got)
			}
		}
	}
}
