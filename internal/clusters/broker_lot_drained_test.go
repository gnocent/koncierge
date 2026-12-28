package clusters

import (
	"encoding/json"
	"maps"
	"testing"

	"koncierge/internal/store"
)

// A broker is drained while its latest drain job is done and nothing has given it a replica since.
func TestDrainedBrokers(t *testing.T) {
	job := func(target, state string, ended int64) store.MoveJob {
		return store.MoveJob{Target: target, State: state, Ended: ended}
	}
	moved := func(at int64, from, to string) store.Event {
		return store.Event{TsHi: at, Details: json.RawMessage(`{"from":` + from + `,"to":` + to + `}`)}
	}
	jobs := []store.MoveJob{ // newest first
		job("broker:4", store.MoveDone, 900),
		job("broker:3", store.MoveCancelled, 500),
		job("broker:2", store.MoveDone, 100),
		job("broker:1", store.MoveDone, 100),
		job("broker:1", store.MoveDone, 50),
	}
	got := drainedBrokers(jobs, []store.Event{moved(300, "[1,5]", "[2,5]"), moved(120, "[1,5]", "[6,5]")}, 800)
	if want := map[int32]int64{1: 100}; !maps.Equal(got, want) {
		t.Errorf("drained %v, want %v", got, want)
	}
}

// A read of the changes that was cut says nothing of what happened before its oldest one: a refill may be there.
func TestDrainedNotSaidBeyondTheChangesRead(t *testing.T) {
	changes := []store.Event{{TsHi: 700}, {TsHi: 400}} // newest first
	got := map[int32]int64{1: 100, 2: 500}
	dropUnread(got, changes, true)
	if want := map[int32]int64{2: 500}; !maps.Equal(got, want) {
		t.Errorf("cut: %v, want %v", got, want)
	}
	got = map[int32]int64{1: 100}
	if dropUnread(got, changes, false); len(got) != 1 {
		t.Errorf("whole: %v", got)
	}
}

// The changes of replicas go with their week: a job that ended before the oldest week kept says nothing of what followed,
// with no read cut at all.
func TestDrainedNotSaidBeforeTheWeeksKept(t *testing.T) {
	got := map[int32]int64{1: 100, 2: 500}
	dropUnkept(got, []store.WeekInfo{{Week: store.Week{FromMs: 400}}, {Week: store.Week{FromMs: 900}}})
	if want := map[int32]int64{2: 500}; !maps.Equal(got, want) {
		t.Errorf("kept: %v, want %v", got, want)
	}
	got = map[int32]int64{1: 100}
	if dropUnkept(got, nil); len(got) != 0 {
		t.Errorf("no week: %v", got)
	}
}
