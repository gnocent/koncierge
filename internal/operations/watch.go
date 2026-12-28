package operations

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// WatchDeps is what the follow-up of the restarts nobody declared is given. It reads the collection only, never the cluster.
type WatchDeps struct {
	Cluster string
	Store   *store.Store
	Clock   clock.Clock
	Log     *slog.Logger
	Input   func(ctx context.Context) (diag.Input, bool)
	Latest  func() int64 // date of the latest capture; nil: always built
	Agents  func() map[int32]bool
	// Interval is the rhythm of the captures in force, ms (the paced one when the collection slows down).
	Interval func() int64
	// Journal gives the restarts the journal of the metadata says since a date; read false: the log is not read (the restarts too
	// short for a capture are then deduced); an error: the history failed, nothing is deduced.
	Journal func(ctx context.Context, since int64) (j []SeenJournal, read bool, err error)
}

// Watcher follows, capture after capture, the brokers that leave and come back with no operation to declare it.
type Watcher struct {
	d      WatchDeps
	w      *Watch
	last   int64 // date of the last capture taken in
	jSince int64 // where the next reading of the journal starts
	// queue holds the writes that failed: Step and Drop have changed the memory already, so they would never be produced again.
	queue []seenWrite
	// held are the brokers an operation followed at the last capture, by its id: those it leaves away are taken up.
	held map[int32]int64
	// write is the store's, replaced in tests.
	write func(ctx context.Context, w seenWrite) error
}

// seenWrite is a write of a row of the follow-up: its deletion, or its put.
type seenWrite struct {
	del bool
	row store.SeenRestart
}

func (m *Watcher) store(ctx context.Context, w seenWrite) error {
	if m.write != nil {
		return m.write(ctx, w)
	}
	if w.del {
		return m.d.Store.DeleteSeenRestart(ctx, m.d.Cluster, w.row.Broker, w.row.Down)
	}
	return m.d.Store.PutSeenRestart(ctx, w.row)
}

// flush writes the queue in order and keeps what could not be written, for the next capture.
func (m *Watcher) flush(ctx context.Context) error {
	for len(m.queue) > 0 {
		if err := m.store(ctx, m.queue[0]); err != nil {
			return err
		}
		m.queue = m.queue[1:]
	}
	return nil
}

// NewWatcher gives the follow-up of a cluster.
func NewWatcher(d WatchDeps) *Watcher {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Watcher{d: d}
}

// Run steps until ctx ends.
func (m *Watcher) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.d.Clock.After(Every):
			func() {
				defer func() {
					if p := recover(); p != nil {
						m.d.Log.Error("operations: the follow-up of the restarts broke", "cluster", m.d.Cluster, "panic", p)
					}
				}()
				if err := m.Once(ctx); err != nil && ctx.Err() == nil {
					m.d.Log.Error("operations: restarts seen", "cluster", m.d.Cluster, "err", err)
				}
			}()
		}
	}
}

// resume takes up the rows kept: those not concluded and those back for less than 15 min. A group begun before Koncierge stopped
// has no state before any more: its rows say so.
func (m *Watcher) resume(ctx context.Context, now int64) error {
	rows, err := m.d.Store.SeenRestarts(ctx, m.d.Cluster, now-seenSettleIn-seenGroupSpan, now+1)
	if err != nil {
		return err
	}
	var keep []store.SeenRestart
	for _, r := range rows {
		if !SeenConcluded(r.State) || r.Back >= now-seenGroupGap {
			if r.State == SeenCatching {
				r.State = SeenNoBefore
				if err := m.d.Store.PutSeenRestart(ctx, r); err != nil {
					return err
				}
			}
			keep = append(keep, r)
		}
	}
	m.w, m.jSince = NewWatch(keep), now
	return nil
}

// Once takes in the latest capture if it is a new one, and writes the rows that changed (nothing when nothing moves).
func (m *Watcher) Once(ctx context.Context) error {
	if m.d.Latest != nil {
		if at := m.d.Latest(); at == 0 || at <= m.last {
			return nil
		}
	}
	in, ok := m.d.Input(ctx)
	if !ok || in.Topology == nil || in.Topology.At <= m.last {
		return nil
	}
	now := m.d.Clock.Now().UnixMilli()
	if m.w == nil {
		if err := m.resume(ctx, now); err != nil {
			return err
		}
	}
	if err := m.flush(ctx); err != nil { // what the last capture could not write goes first
		return err
	}
	ops, err := m.d.Store.LiveOperations(ctx, m.d.Cluster)
	if err != nil {
		return err
	}
	followed := map[int32]int64{}
	for _, op := range ops {
		if !op.Active() {
			continue
		}
		var sc Scope
		_ = json.Unmarshal(op.Scope, &sc)
		for _, b := range sc.Brokers {
			followed[b] = op.ID
		}
	}
	skip := func(b int32) bool { return followed[b] != 0 }
	for _, r := range m.w.Drop(skip) {
		m.queue = append(m.queue, seenWrite{del: true, row: r})
	}
	if err := m.takeUp(ctx, in, followed); err != nil {
		return err
	}
	interval := m.d.EveryOr()
	x := SeenInput{In: in, Interval: interval, Skip: skip}
	if m.d.Agents != nil {
		x.Snap = TakeSnapshot(in, m.d.Agents())
	} else {
		x.Snap = TakeSnapshot(in, nil)
	}
	if m.d.Journal != nil {
		j, read, err := m.d.Journal(ctx, m.jSince)
		switch {
		case err != nil: // the history failed: the captures go on, nothing is deduced
			m.d.Log.Warn("operations: journal of the restarts unread", "cluster", m.d.Cluster, "err", err)
			x.JournalRead = true
		case read:
			x.Journal, x.JournalRead = m.outsideOperations(ctx, j), true
			m.jSince = now - max(60_000, interval)
		}
	}
	for _, r := range m.w.Step(x) {
		r.Cluster = m.d.Cluster
		m.queue = append(m.queue, seenWrite{row: r})
	}
	m.last = in.Topology.At
	return m.flush(ctx)
}

// takeUp opens the row of a broker still away that no operation follows any more, dated from the stop of its unit.
func (m *Watcher) takeUp(ctx context.Context, in diag.Input, followed map[int32]int64) error {
	gone := away(in)
	for b, id := range m.held {
		if followed[b] != 0 || !gone[b] {
			continue
		}
		op, err := m.d.Store.Operation(ctx, m.d.Cluster, id)
		if err != nil {
			return err
		}
		units, err := m.d.Store.OperationUnits(ctx, id)
		if err != nil {
			return err
		}
		var sc Scope
		_ = json.Unmarshal(op.Scope, &sc)
		down := in.Topology.At
		for _, d := range Units(in, op.Unit, sc.Brokers) {
			i := slices.IndexFunc(units, func(u store.OperationUnit) bool { return u.Unit == d.ID })
			if i >= 0 && units[i].Down > 0 && slices.Contains(d.Brokers, b) {
				down = units[i].Down
			}
		}
		r := store.SeenRestart{Cluster: m.d.Cluster, Broker: b, Down: down, State: SeenDown}
		if m.w.Adopt(r) {
			m.queue = append(m.queue, seenWrite{row: r})
		}
	}
	m.held = followed
	return nil
}

// outsideOperations leaves out the restarts of the journal that an operation, finished or not, holds.
func (m *Watcher) outsideOperations(ctx context.Context, j []SeenJournal) []SeenJournal {
	if len(j) == 0 {
		return j
	}
	from := j[0].Down
	for _, r := range j {
		from = min(from, r.Down)
	}
	ops, err := m.d.Store.Operations(ctx, m.d.Cluster, from, 0)
	if err != nil {
		m.d.Log.Warn("operations: operations unread for the restarts of the journal", "cluster", m.d.Cluster, "err", err)
		return j
	}
	var out []SeenJournal
	for _, r := range j {
		if !HeldByOperation(ops, r.Broker, r.Down, r.Back) {
			out = append(out, r)
		}
	}
	return out
}

// HeldByOperation says that a restart of a broker, away from down to back, is dated during an operation (finished or not) whose
// scope holds the broker: it is grouped in the report of the operation, even when written after it ended, and is no restart seen.
func HeldByOperation(ops []store.Operation, broker int32, down, back int64) bool {
	for _, op := range ops {
		if op.Started == 0 || op.Started > back || (op.Ended > 0 && op.Ended < down) {
			continue
		}
		var sc Scope
		_ = json.Unmarshal(op.Scope, &sc)
		if slices.Contains(sc.Brokers, broker) {
			return true
		}
	}
	return false
}

// EveryOr gives the rhythm in force, 30 s when nothing says.
func (d WatchDeps) EveryOr() int64 {
	if d.Interval != nil {
		if v := d.Interval(); v > 0 {
			return v
		}
	}
	return int64(30 * time.Second / time.Millisecond)
}
