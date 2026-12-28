package history

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"koncierge/internal/connect"
	"koncierge/internal/store"
)

const (
	// GapAfter is how long without a successful reading makes a gap of the history: three readings, as for the gap of
	// the collection.
	GapAfter = 90 * time.Second
	// ReplayGap is the shortest hole that a replay still catching up tells as a gap (as collector's replayGap).
	ReplayGap = 30 * time.Minute
	// GestureSettle is how long after a gesture of Koncierge the readings leave its connector alone: the audit entry
	// of the gesture is written just after it ends, and a change written before it would be told outside.
	GestureSettle = 10 * time.Second
)

// Why a Connect cluster did not answer (the reason of a gap, and of a reading without success).
const (
	ReasonUnreachable = "unreachable"
	ReasonRebalancing = "rebalancing"
	ReasonError       = "error"
	ReasonNotStarted  = "not_started"
	// ReasonNotRead is a stretch where Koncierge read nothing: it was stopped, or its history suspended.
	ReasonNotRead = "not_read"
)

// Reason classes why a reading failed.
func Reason(err error) string {
	var e *connect.Error
	switch {
	case err == nil:
		return ""
	case connect.Unreachable(err):
		return ReasonUnreachable
	case errors.As(err, &e) && e.Status == 409:
		return ReasonRebalancing
	}
	return ReasonError
}

// Sink is where the journal writes: the history of a cluster.
type Sink interface {
	ConnectStates(ctx context.Context, connect string) ([]store.ConnectState, store.ConnectRead, bool, error)
	PutConnectStates(ctx context.Context, rows []store.ConnectState, read store.ConnectRead, gone []string) error
	RecordEvents(ctx context.Context, since int64, evs []store.NewEvent) (bool, error)
}

// Journal writes the history of the connectors of one Connect cluster: it compares each reading with the one before,
// kept in the marks, writes what changed into the journal, and keeps the reading.
type Journal struct {
	// Cluster is the identifier of the cluster, the start of the targets of its audit trail; Connect the name of the
	// Connect cluster.
	Cluster, Connect string
	Sink             Sink
	// Audits gives the audit trail; nil, or a function that gives nil, says that none can be read.
	Audits func() Audits
	// GapAfter is how long without a reading makes a gap; zero: the GapAfter constant. The seed of the end-to-end tests,
	// which plays days of readings that it does not make, sets it high.
	GapAfter time.Duration
	// Replaying says that the clock is a replay still catching up with the present, which reads the past thousands of
	// times faster than the machine: a reading that skips minutes of it is no gap, so only ReplayGap is one. Nil: never.
	Replaying func() bool
	// Wall is the clock of the store, which dates the audit trail (ms); Zone the zone of the cluster, which counts the days.
	Wall func() int64
	Zone func() *time.Location

	mu     sync.Mutex // the reading and what it keeps
	loaded bool
	found  bool
	read   store.ConnectRead
	known  map[string]*Prior
	reason string // why the last reading failed

	gmu    sync.Mutex // the gestures under way
	busy   map[string]*gesture
	gseq   int64                  // how many gestures began
	lastAt map[string]*compareDue // for each connector, the gestures that began on it since a reading compared it
}

// compareDue says that a connector had gestures that the readings have not compared yet: the number of the last one, and when
// the first one began (clock of the store).
type compareDue struct{ seq, since int64 }

type gesture struct {
	n     int
	until int64 // wall ms; 0 while one runs
}

// Gesture says that Koncierge is acting on a connector, and gives what ends it. The readings write nothing for that
// connector, and leave what is kept of it as it is, from now until GestureSettle after the end: what changed is
// compared with the state before the gesture by the first reading after, once its audit entry stands.
func (j *Journal) Gesture(name string) (end func()) {
	j.gmu.Lock()
	defer j.gmu.Unlock()
	if j.busy == nil {
		j.busy = map[string]*gesture{}
	}
	g := j.busy[name]
	if g == nil {
		g = &gesture{}
		j.busy[name] = g
	}
	g.n++
	j.gseq++
	if j.lastAt == nil {
		j.lastAt = map[string]*compareDue{}
	}
	if d := j.lastAt[name]; d != nil {
		d.seq = j.gseq
	} else {
		j.lastAt[name] = &compareDue{seq: j.gseq, since: j.Wall()}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			j.gmu.Lock()
			defer j.gmu.Unlock()
			if g.n--; g.n == 0 {
				g.until = j.Wall() + GestureSettle.Milliseconds()
			}
		})
	}
}

// underGesture says whether a connector is left alone by the readings.
func (j *Journal) underGesture(name string, wall int64) bool {
	j.gmu.Lock()
	defer j.gmu.Unlock()
	g := j.busy[name]
	if g == nil {
		return false
	}
	if g.n == 0 && wall >= g.until {
		delete(j.busy, name)
		return false
	}
	return true
}

// gestured gives the gestures that began on a connector and that no reading has compared yet (nil: none).
func (j *Journal) gestured(name string) *compareDue {
	j.gmu.Lock()
	defer j.gmu.Unlock()
	if d := j.lastAt[name]; d != nil {
		c := *d
		return &c
	}
	return nil
}

// compared says that the readings have compared a connector since the gesture that has this number: a gesture that began since
// stays to be compared.
func (j *Journal) compared(name string, seq int64) {
	j.gmu.Lock()
	defer j.gmu.Unlock()
	if d := j.lastAt[name]; d != nil && d.seq == seq {
		delete(j.lastAt, name)
	}
}

// Down says that a reading failed: the reason is what a gap of the history tells, and since when it does not answer
// is kept in the marks.
func (j *Journal) Down(ctx context.Context, at int64, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.reason = Reason(err)
	if !j.load(ctx) || !j.found || j.read.DownMs != 0 {
		return
	}
	next := j.read
	next.DownMs = at
	if j.Sink.PutConnectStates(ctx, nil, next, nil) == nil {
		j.read = next
	}
}

// load reads the marks the first time; false when it could not.
func (j *Journal) load(ctx context.Context) bool {
	if j.loaded {
		return true
	}
	rows, read, found, err := j.Sink.ConnectStates(ctx, j.Connect)
	if err != nil {
		return false
	}
	j.known = make(map[string]*Prior, len(rows))
	for _, r := range rows {
		p, err := Decode(r)
		if err != nil {
			continue // a row that does not read is read again as a connector never seen: its next reading is a creation
		}
		j.known[r.Name] = &p
	}
	j.read, j.found, j.loaded = read, found, true
	return true
}

// Observe compares a successful reading of the Connect cluster, made at at (clock of the cluster), with the one
// before, and writes what changed. The first reading of a Connect cluster writes no event: it only keeps what it saw.
// It writes the events first, then the marks: a stop between the two writes an event twice, never loses one. When the
// events cannot be written (no capture yet, the history suspended) the marks stay as they were, and the next reading
// finds the same changes.
func (j *Journal) Observe(ctx context.Context, at int64, list []connect.Connector) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.load(ctx) {
		return errors.New("the marks of the connectors cannot be read")
	}
	wall := j.Wall()
	zone := j.Zone()
	day := time.UnixMilli(at).In(zone).Format("2006-01-02")
	first := !j.found
	rd := Reading{Connect: j.Connect, Lo: j.read.OkMs, Hi: at, Wall: wall, Day: day, First: first}
	if first {
		rd.Lo = at
	}
	var evs []store.NewEvent
	var rows []store.ConnectState
	var gone []string
	next := map[string]*Prior{}
	for name, p := range j.known {
		next[name] = p
	}
	// A stretch without reading: Koncierge was stopped, or Connect did not answer.
	after := cmp.Or(j.GapAfter, GapAfter)
	if j.Replaying != nil && j.Replaying() {
		after = max(after, ReplayGap)
	}
	if !first && at-j.read.OkMs > after.Milliseconds() {
		why := j.reason
		if why == "" {
			why = ReasonNotRead
		}
		evs = append(evs, store.NewEvent{Type: store.EvConnectGap, Severity: store.SevInfo, Subject: j.Connect, Details: map[string]any{
			"connect": j.Connect, "read_lo": j.read.OkMs, "read_hi": at, "duration_ms": at - j.read.OkMs, "reason": why}})
	}
	var trail Audits
	if j.Audits != nil {
		trail = j.Audits()
	}
	listed := map[string]bool{}
	seen := map[string]int64{} // the gestures that this reading compares
	for i := range list {
		cn := &list[i]
		listed[cn.Name] = true
		if j.underGesture(cn.Name, wall) {
			continue
		}
		prior := j.known[cn.Name]
		reads := j.trailOf(ctx, trail, rd, prior, cn.Name)
		// A gesture of Koncierge that ended since the reading before: what it restarted and what failed again is told.
		if due := j.gestured(cn.Name); due != nil {
			seen[cn.Name] = due.seq
			prior = restarted(prior, cn, reads, due.since)
		}
		p, ch := Compare(prior, cn, rd)
		next[cn.Name] = p
		evs = append(evs, events(j.Connect, reads, ch)...)
	}
	for name, p := range j.known {
		if listed[name] || j.underGesture(name, wall) {
			continue
		}
		_, ch := Compare(p, nil, rd)
		evs = append(evs, events(j.Connect, j.trailOf(ctx, trail, rd, p, name), ch)...)
		delete(next, name)
		gone = append(gone, name)
	}
	slices.Sort(gone)
	if len(evs) > 0 {
		written, err := j.Sink.RecordEvents(ctx, rd.Lo, evs)
		if err != nil || !written {
			return err
		}
	}
	for name, p := range next {
		if !listed[name] || p == j.known[name] {
			continue // gone, or left alone under a gesture
		}
		row, err := p.Row(j.Connect)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	read := store.ConnectRead{Connect: j.Connect, SinceMs: at, OkMs: at}
	if !first {
		read.SinceMs = j.read.SinceMs
	}
	if err := j.Sink.PutConnectStates(ctx, rows, read, gone); err != nil {
		return err
	}
	j.known, j.read, j.found, j.reason = next, read, true, ""
	for name, seq := range seen {
		j.compared(name, seq)
	}
	return nil
}

// auditRead is the gestures of Koncierge about a connector, read when a change asks for them (once for a reading).
type auditRead struct {
	ctx    context.Context
	audits Audits
	// target is the one of the audit trail, from..to the window in which a gesture may explain a change (clock of the store).
	target   string
	from, to int64
	done     bool
	entries  []store.AuditEntry
	err      error
}

// trailOf prepares the reading of the gestures about a connector between its reading before (p, nil when it was not there) and
// this one: the window runs from a minute before the reading before to this reading.
func (j *Journal) trailOf(ctx context.Context, audits Audits, rd Reading, p *Prior, name string) *auditRead {
	lo := rd.Wall - (rd.Hi - rd.Lo)
	if p != nil {
		lo = p.WallMs
	}
	return &auditRead{ctx: ctx, audits: audits, target: j.Cluster + "/" + j.Connect + "/" + name, from: lo - authorSlack, to: rd.Wall}
}

func (t *auditRead) get() ([]store.AuditEntry, error) {
	if !t.done {
		t.done = true
		if t.audits == nil {
			t.err = errors.New("no audit trail")
		} else {
			t.entries, t.err = Gestures(t.ctx, t.audits, t.target, t.from, t.to)
		}
	}
	return t.entries, t.err
}

// events turns the changes of a connector into events of the journal, each with its author. A failure has none: nobody makes it.
func events(connectName string, t *auditRead, changes []Change) []store.NewEvent {
	var out []store.NewEvent
	for _, c := range changes {
		if c.Type != store.EvConnectorFailed {
			entries, err := t.get()
			Attribute(c, t.target, entries, err, t.from+authorSlack, t.to).Put(c.Details)
		}
		out = append(out, store.NewEvent{Type: c.Type, Severity: c.Severity, Subject: connectName + "/" + c.Connector, Details: c.Details})
	}
	return out
}

// restarted brings the state of a connector kept before a gesture of Koncierge to what a restart made of it: an item that failed
// before, was restarted by the gesture and fails now was running in between and failed again, which Compare cannot see from a
// state that was failed and is failed. Without it a task that fails again at once after its restart, or whose cause stays, leaves
// no trace. Only the gestures that began at since (clock of the store) or later count: the readings before compared the others.
// Nothing changes when no restart of Koncierge is found, or when what it restarted is not failed now.
func restarted(p *Prior, cn *connect.Connector, t *auditRead, since int64) *Prior {
	if p == nil {
		return p
	}
	now := AfterOf(*cn).FailedUnits()
	var still []int // failed before and now
	for _, u := range p.After.FailedUnits() {
		if slices.Contains(now, u) {
			still = append(still, u)
		}
	}
	if len(still) == 0 {
		return p
	}
	entries, err := t.get()
	if err != nil && !errors.Is(err, ErrAuditQuota) {
		return p
	}
	var again []int
	for _, e := range entries {
		if e.Ts < since {
			continue // a gesture that an earlier reading has compared
		}
		for _, u := range restartedBy(e, t.target, still) {
			if !slices.Contains(again, u) {
				again = append(again, u)
			}
		}
	}
	if len(again) == 0 {
		return p
	}
	cp := *p
	cp.After.Tasks = slices.Clone(p.After.Tasks)
	cp.FailedAt, cp.FailedGap = maps.Clone(p.FailedAt), maps.Clone(p.FailedGap)
	for _, u := range again {
		delete(cp.FailedAt, u)
		delete(cp.FailedGap, u)
		if u == SelfUnit {
			cp.After.State = connect.Running
			continue
		}
		for i := range cp.After.Tasks {
			if cp.After.Tasks[i].ID == u {
				cp.After.Tasks[i].State = connect.Running
			}
		}
	}
	return &cp
}

// Known gives what is kept of a connector, for the tests and the seed: nil when it is not known.
func (j *Journal) Known(name string) *Prior {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.known[name]
}
