package operations

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// Every is the step of the loop of a cluster: the clock (start, deadline) is judged this often, whatever the captures do.
const Every = 5 * time.Second

// Scope is what store.Operation.Scope holds: the brokers resolved at the declaration, and the rack or machine named.
type Scope struct {
	Brokers []int32 `json:"brokers"`
	Rack    string  `json:"rack,omitempty"`
	Machine string  `json:"machine,omitempty"`
	// Version is the one an upgrade goes to, when it was declared.
	Version string `json:"version,omitempty"`
}

// Deps is what the runner of a cluster is given. It reads nothing from the cluster: the captures come from the collection.
type Deps struct {
	Cluster string
	Store   *store.Store
	Clock   clock.Clock
	Log     *slog.Logger
	// Input gives the latest capture as the diagnosis reads it; false when there is none yet.
	Input func(ctx context.Context) (diag.Input, bool)
	// Latest gives the date of the latest capture (0: none), read without building anything: the input is built only when
	// it is newer than the one taken in. nil: always built.
	Latest func() int64
	// Agents gives the brokers whose agent answers; nil: none is read.
	Agents func() map[int32]bool
	// Around works out what happened near an operation that ended; ready false: not yet due. nil: not worked out.
	Around func(ctx context.Context, op store.Operation, now int64) (a Around, ready bool, err error)
	// Usual gives what is usual for a stop of some brokers; nil: not known.
	Usual func(ctx context.Context) (func(brokers []int32) *Usual, error)
	// EveryMs is the interval of the captures, to say the advice old after three of them.
	EveryMs int64
	// Interval, when given, is the rhythm in force, ms: longer than EveryMs when the collection slowed down.
	Interval func() int64
}

// State is what the runner knows of the operation in progress, as of the last capture it took in.
type State struct {
	Op      store.Operation       `json:"operation"`
	Defs    []UnitDef             `json:"defs"`
	Units   []store.OperationUnit `json:"units"`
	Within  []string              `json:"within"` // the units in progress that the parallelism covers, by order of going down
	Beyond  []string              `json:"beyond"` // those that it does not cover
	Advice  Advice                `json:"advice"`
	Before  Snapshot              `json:"-"`
	Cur     Snapshot              `json:"-"`
	Samples []Sample              `json:"-"`
	At      int64                 `json:"at"` // the capture it comes from; 0: none yet
	// Held are the alerts expected that lasted long enough to go out and were not sent, one per episode (heldOf).
	Held []ExpectedAlert `json:"-"`
	// Overdue are the units down for so long that their alerts are no longer expected (Overdue), at the last step.
	Overdue []string `json:"-"`
}

// Runner follows the operation of a cluster: it starts it and ends it by the clock, and moves its units at each new capture.
type Runner struct {
	d  Deps
	mu sync.Mutex
	st *State
	// expected are the alerts that the operation in progress expected, written to the base when they change (expected.go).
	expected []ExpectedAlert
	dirty    bool
	endedBy  string // how the operation being ended ends, for its report
	// afterRead is a test hook: called in Step between the first read of the operations and the lock.
	afterRead func()
}

// New gives the runner of a cluster.
func New(d Deps) *Runner {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Runner{d: d}
}

// Run steps until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.d.Clock.After(Every):
			r.guarded(ctx)
		}
	}
}

func (r *Runner) guarded(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			r.d.Log.Error("operations: a step broke", "cluster", r.d.Cluster, "panic", p)
		}
	}()
	if err := r.Step(ctx); err != nil && ctx.Err() == nil {
		r.d.Log.Error("operations", "cluster", r.d.Cluster, "err", err)
	}
}

// Current gives what the runner knows of the operation in progress; false when none is.
func (r *Runner) Current() (State, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st == nil {
		return State{}, false
	}
	return r.st.clone(), true
}

// clone is a copy that shares no array with the state: Mark writes into the units of the runner's own.
func (s *State) clone() State {
	c := *s
	c.Defs = slices.Clone(s.Defs)
	for i := range c.Defs {
		c.Defs[i].Brokers = slices.Clone(c.Defs[i].Brokers)
	}
	c.Units = slices.Clone(s.Units)
	c.Within = slices.Clone(s.Within)
	c.Beyond = slices.Clone(s.Beyond)
	c.Samples = slices.Clone(s.Samples)
	c.Held = slices.Clone(s.Held)
	c.Overdue = slices.Clone(s.Overdue)
	c.Advice.Touch = slices.Clone(s.Advice.Touch)
	c.Advice.Beyond = slices.Clone(s.Advice.Beyond)
	c.Advice.Go = slices.Clone(s.Advice.Go)
	c.Advice.Candidates = slices.Clone(s.Advice.Candidates)
	return c
}

// Step does what the clock and the latest capture ask: starts a programmed operation whose time came, ends one whose deadline
// passed (both even with no capture: a cluster out of reach must not hold the next declaration), and moves the units along a
// capture that is new.
func (r *Runner) Step(ctx context.Context) error {
	now := r.d.Clock.Now().UnixMilli()
	ops, err := r.d.Store.LiveOperations(ctx, r.d.Cluster)
	if err != nil {
		return err
	}
	// The input is built out of the lock, and only when an operation needs it and the capture is a new one.
	var in diag.Input
	var have bool
	first := make(map[int64]bool, len(ops))
	for _, op := range ops {
		first[op.ID] = true
	}
	for _, op := range ops {
		if op.Active() || (op.Programmed() && now >= op.Start) {
			in, have = r.fetch(ctx)
			break
		}
	}
	// The episodes are read out of the lock: Expects, on the path of the alerts, waits for the same one.
	var episodes []store.Episode
	var episodesOf int64 // the operation they were read for, 0: not read
	// The usual durations are read from the journal, out of the lock too.
	var usualOf func([]int32) *Usual
	for _, op := range ops {
		if op.Active() {
			if eps, err := r.d.Store.EpisodesBetween(ctx, []string{r.d.Cluster}, op.Started, now+1); err != nil {
				r.d.Log.Error("operations: episodes", "cluster", r.d.Cluster, "err", err)
			} else {
				episodes, episodesOf = eps, op.ID
			}
			if r.d.Usual != nil {
				if usualOf, err = r.d.Usual(ctx); err != nil {
					r.d.Log.Error("operations: usual durations", "cluster", r.d.Cluster, "err", err)
				}
			}
			break
		}
	}
	if r.afterRead != nil {
		r.afterRead()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// An operation may have ended (End, a person) since the first read: what is applied is what the base says under the lock.
	if ops, err = r.d.Store.LiveOperations(ctx, r.d.Cluster); err != nil {
		return err
	}
	var active *store.Operation
	for i := range ops {
		op := ops[i]
		// An operation that appeared since the first read has no input (have is false, Before would stay empty): it starts at the next step.
		if op.Programmed() && now >= op.Start && now < op.End && (have || first[op.ID]) {
			if err := r.start(ctx, &op, now, in, have); err != nil {
				return err
			}
		}
		if op.Active() && now >= op.End {
			if err := r.end(ctx, op, now, store.OperationEndedByDeadline, ""); err != nil {
				return err
			}
			continue
		}
		if op.Programmed() && now >= op.End { // never started: its window went by (the clock stood still, Koncierge was stopped)
			if err := r.end(ctx, op, now, store.OperationEndedByDeadline, ""); err != nil {
				return err
			}
			continue
		}
		if op.Active() && active == nil {
			active = &op
		}
	}
	if active == nil {
		r.st = nil
		return nil
	}
	if r.st == nil || r.st.Op.ID != active.ID {
		if err := r.load(ctx, *active); err != nil {
			return err
		}
	}
	if err := r.capture(ctx, now, in, have); err != nil {
		return err
	}
	if r.st.Op.ID == episodesOf {
		r.st.Held = heldAlerts(r.expected, episodes, r.st.Op.Started)
	}
	r.st.overdue(usualOf, now)
	return r.saveExpected(ctx)
}

// overdue dates the units that stayed down too long against the clock; an old advice says nothing of them.
func (s *State) overdue(usualOf func([]int32) *Usual, now int64) {
	s.Overdue = nil
	if s.Advice.Kind == AdviceStale {
		return
	}
	usual := map[string]*Usual{}
	if usualOf != nil {
		for _, d := range s.Defs {
			usual[d.ID] = usualOf(d.Brokers)
		}
	}
	s.Overdue = Overdue(s.Units, usual, now)
}

// fetch gives the input of the latest capture, unless it is not newer than the one taken in (the comparison is on its date alone).
func (r *Runner) fetch(ctx context.Context) (diag.Input, bool) {
	if r.d.Latest != nil {
		r.mu.Lock()
		var last int64
		if r.st != nil {
			last = r.st.At
		}
		r.mu.Unlock()
		if at := r.d.Latest(); at == 0 || at <= last {
			return diag.Input{}, false
		}
	}
	return r.d.Input(ctx)
}

// start makes a programmed operation active, with the state of the cluster before it when a capture says it.
func (r *Runner) start(ctx context.Context, op *store.Operation, now int64, in diag.Input, ok bool) error {
	var before json.RawMessage
	if ok && in.Topology != nil {
		before, _ = json.Marshal(TakeSnapshot(in, r.agents()))
	}
	started, err := r.d.Store.StartOperation(ctx, op.ID, now, before)
	if err != nil {
		return err
	}
	if started {
		op.Started, op.Before = now, before
	}
	return nil
}

// end ends an operation and freezes its report.
func (r *Runner) end(ctx context.Context, op store.Operation, now int64, by, closer string) error {
	var report json.RawMessage
	if op.Started > 0 {
		if r.st == nil || r.st.Op.ID != op.ID {
			_ = r.load(ctx, op)
		}
		if r.st != nil {
			r.endedBy = by
			report = r.buildReport(ctx, op, *r.st, now)
		}
		if raw, _ := json.Marshal(r.expected); len(r.expected) > 0 {
			_ = r.d.Store.SetExpected(ctx, op.ID, raw)
		}
	}
	if _, err := r.d.Store.EndOperation(ctx, op.ID, now, by, closer, report); err != nil {
		return err
	}
	if r.st != nil && r.st.Op.ID == op.ID {
		r.st = nil
	}
	return nil
}

// End ends the operation at the request of a person.
func (r *Runner) End(ctx context.Context, id int64, closer string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	op, err := r.d.Store.Operation(ctx, r.d.Cluster, id)
	if err != nil {
		return false, err
	}
	if !op.Active() {
		return false, nil
	}
	return true, r.end(ctx, op, r.d.Clock.Now().UnixMilli(), store.OperationEndedByPerson, closer)
}

func (r *Runner) agents() map[int32]bool {
	if r.d.Agents == nil {
		return nil
	}
	return r.d.Agents()
}

// ErrNotActive is the answer to a gesture on an operation that is not in progress.
var ErrNotActive = errors.New("operations: the operation is not in progress")

// Mark says that a person judges a unit done (restarted and well), whatever the follow-up says of it.
func (r *Runner) Mark(ctx context.Context, id int64, unit, user string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	op, err := r.d.Store.Operation(ctx, r.d.Cluster, id)
	if err != nil {
		return err
	}
	if !op.Active() {
		return ErrNotActive
	}
	if r.st == nil || r.st.Op.ID != id {
		if err := r.load(ctx, op); err != nil {
			return err
		}
	}
	for i := range r.st.Units {
		if r.st.Units[i].Unit == unit {
			u := r.st.Units[i]
			u.State, u.MarkedBy, u.MarkedAt = store.UnitMarked, user, r.d.Clock.Now().UnixMilli()
			if err := r.d.Store.SetUnit(ctx, u); err != nil {
				return err
			}
			r.st.Units[i] = u
			r.st.Within, r.st.Beyond = Running(r.st.Units, r.st.Defs, op.Parallel)
			return nil
		}
	}
	return store.ErrNotFound
}
