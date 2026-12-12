package store

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

// withDir2 gives the broker a second directory, offline or not, and drops from the sizes the replicas that a failed
// directory would not list: those of the broker (the test does not care which share of them lives there).
func withDir2(t *source.Topology, broker int32, offline bool) *source.Topology {
	d := source.LogDir{Broker: broker, Dir: "/data2", Total: 1 << 40, Usable: 1 << 39}
	if offline {
		d = source.LogDir{Broker: broker, Dir: "/data2", Total: -1, Usable: -1, Offline: true}
		t.ReplicaSizes = slices.DeleteFunc(t.ReplicaSizes, func(r source.ReplicaSize) bool { return r.Broker == broker })
	}
	t.LogDirs = append(t.LogDirs, d)
	t.Sort()
	return t
}

func TestLogDirEvents(t *testing.T) {
	e := newHEnv(t)
	cur := withDir2(baseTopo(hist0.UnixMilli()), 3, false)
	_, evs := e.ingest(cur, CaptureOK)
	wantEvents(t, evs)

	cur = withDir2(next(baseTopo(cur.At), 30*time.Second), 3, true)
	cur.At = hist0.UnixMilli() + 30_000
	_, evs = e.ingest(cur, CaptureOK)
	wantEvents(t, evs, EvLogDirOffline)
	ev := eventOf(t, evs, EvLogDirOffline)
	var details logDirEvent
	if err := json.Unmarshal(ev.Details, &details); err != nil {
		t.Fatal(err)
	}
	if ev.Severity != SevSevere || ev.Subject != "3" || details != (logDirEvent{Broker: 3, Dir: "/data2"}) || ev.TsLo != hist0.UnixMilli() {
		t.Errorf("event: %+v %+v", ev, details)
	}

	// Told once: the next reading, and the one after a restart of Koncierge in the middle of the failure, say nothing.
	again := next(cur, 30*time.Second)
	_, evs = e.ingest(again, CaptureOK)
	wantEvents(t, evs)
	e.reopen()
	again = next(again, 30*time.Second)
	_, evs = e.ingest(again, CaptureOK)
	wantEvents(t, evs)

	// A restart in the middle of the failure, and the directory back: told once.
	back := withDir2(next(baseTopo(again.At), 30*time.Second), 3, false)
	back.At = again.At + 30_000
	e.reopen()
	_, evs = e.ingest(back, CaptureOK)
	wantEvents(t, evs, EvLogDirOnline)
	if ev := eventOf(t, evs, EvLogDirOnline); ev.Severity != SevInfo || ev.Subject != "3" {
		t.Errorf("event: %+v", ev)
	}
	_, evs = e.ingest(next(back, 30*time.Second), CaptureOK)
	wantEvents(t, evs)
	e.reopen()
	_, evs = e.ingest(next(back, 60*time.Second), CaptureOK)
	wantEvents(t, evs)
}

// A failed directory lists none of its replicas: they keep their last size, in the history and in the mirror, until it
// is back or a reading lists them again. Without a failed directory a replica that is no longer listed is deleted.
func TestReplicaSizesKeptWhileALogDirIsOffline(t *testing.T) {
	e := newHEnv(t)
	cur := withDir2(baseTopo(hist0.UnixMilli()), 3, false)
	e.ingest(cur, CaptureOK)
	rows := e.count(cur.At, `SELECT count(*) FROM replica_size`)
	onBroker := e.count(cur.At, `SELECT count(*) FROM replica_size WHERE broker = 3`)
	if onBroker == 0 || rows == onBroker {
		t.Fatalf("%d rows, %d on broker 3", rows, onBroker)
	}

	off := withDir2(next(baseTopo(cur.At), 30*time.Second), 3, true)
	off.At = cur.At + 30_000
	e.ingest(off, CaptureOK)
	if n := e.count(off.At, `SELECT count(*) FROM replica_size WHERE broker = 3`); n != onBroker {
		t.Errorf("%d replicas of broker 3 kept, want %d", n, onBroker)
	}
	// After a restart too: the sizes come from the file, the failure from the events.
	e.reopen()
	again := next(off, 30*time.Second)
	e.ingest(again, CaptureOK)
	if n := e.count(again.At, `SELECT count(*) FROM replica_size WHERE broker = 3`); n != onBroker {
		t.Errorf("after a restart, %d replicas of broker 3 kept, want %d", n, onBroker)
	}
	// The failed directory has no row of disk usage either: its last one stays.
	if n := e.count(again.At, `SELECT count(*) FROM logdir_metric WHERE broker = 3 AND dir = '/data2' AND ts > ?`, cur.At); n != 0 {
		t.Errorf("%d measures of a failed directory", n)
	}

	// Control: with no failed directory the replicas that are no longer listed go.
	gone := withDir2(next(baseTopo(again.At), 30*time.Second), 3, false)
	gone.At = again.At + 30_000
	gone.ReplicaSizes = slices.DeleteFunc(gone.ReplicaSizes, func(r source.ReplicaSize) bool { return r.Broker == 3 })
	e.ingest(gone, CaptureOK)
	if n := e.count(gone.At, `SELECT count(*) FROM replica_size WHERE broker = 3`); n != 0 {
		t.Errorf("%d replicas of broker 3 stay with no failed directory", n)
	}
}
