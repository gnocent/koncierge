package history

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"koncierge/internal/connect"
	"koncierge/internal/store"
)

const (
	// RelapseWindow is how long after a return to running a new failure is a relapse (ms), and how long a restart
	// has to hold to be said to have held.
	RelapseWindow = int64(30 * 60_000)
	// TraceMax bounds the whole trace of a failure kept in the journal; TracesPerDay how many are kept for a
	// connector in a day: the others keep the start of their trace only.
	TraceMax     = 4 << 10
	TracesPerDay = 48
	// MaxKeys bounds the keys a change of configuration lists; MaxValue the characters of a value it shows.
	MaxKeys  = 50
	MaxValue = 500
)

// TaskAfter is a task as a reading leaves it.
type TaskAfter struct {
	ID     int    `json:"id"`
	State  string `json:"state"`
	Worker string `json:"worker,omitempty"`
}

// After is the whole state of a connector at a reading: what each event of its history leaves it in, so that the
// state at any date is the "after" of the last event before it.
type After struct {
	State  string      `json:"state"`
	Worker string      `json:"worker,omitempty"`
	Tasks  []TaskAfter `json:"tasks"`
}

// AfterOf gives the state of a connector.
func AfterOf(cn connect.Connector) After {
	a := After{State: cn.State, Worker: cn.Worker, Tasks: make([]TaskAfter, len(cn.Tasks))}
	for i, t := range cn.Tasks {
		a.Tasks[i] = TaskAfter{ID: t.ID, State: t.State, Worker: t.Worker}
	}
	return a
}

// Failed says whether the connector, or one of its tasks, is in the state FAILED.
func (a After) Failed() bool {
	return a.State == connect.Failed || slices.ContainsFunc(a.Tasks, func(t TaskAfter) bool { return t.State == connect.Failed })
}

// SelfUnit is the item of a failure that is the connector itself; a task is its number.
const SelfUnit = -1

// FailedUnits lists what is in the state FAILED: the connector (SelfUnit) and its tasks, by number. A failure and a return to
// running are written item by item: a task that fails while another is already failed is a failure of its own.
func (a After) FailedUnits() []int {
	var out []int
	if a.State == connect.Failed {
		out = append(out, SelfUnit)
	}
	for _, t := range a.Tasks {
		if t.State == connect.Failed {
			out = append(out, t.ID)
		}
	}
	return out
}

// without gives the items of a that are not in b.
func without(a, b []int) []int {
	var out []int
	for _, u := range a {
		if !slices.Contains(b, u) {
			out = append(out, u)
		}
	}
	return out
}

// taskIDs gives the tasks among items (the connector itself is not one).
func taskIDs(units []int) []int {
	out := []int{}
	for _, u := range units {
		if u != SelfUnit {
			out = append(out, u)
		}
	}
	return out
}

// Prior is what is kept of a connector between two readings (a row of connector_state, decoded).
type Prior struct {
	Name    string
	FirstMs int64 // the first reading that saw it
	Created bool  // its creation was seen, it was not there at the first reading
	First   After // its state at that reading, never rewritten
	AtMs    int64 // the last reading that saw it: clock of the cluster
	WallMs  int64 // the same reading, clock of the store
	After   After
	// Type, Class and Group are what the last reading knew of it, for its removal.
	Type, Class, Group string
	// TraceSig is the signature of the start of the trace of its last failure. FailedAt is, for each item that is failed
	// (the connector itself: SelfUnit, or a task by its number), when its failure was seen; RecoveredAt when each item that
	// was failed last returned to running: the base of a relapse of that item, and the failures that go on in the readings.
	TraceSig string
	FailedAt map[int]int64
	// FailedGap marks the items of FailedAt that were found failed after a gap of the readings: their date is the reading
	// that saw them, they failed at some point since the one before.
	FailedGap   map[int]bool
	RecoveredAt map[int]int64
	// Config is its configuration, masked, as the last reading that knew the types of its class left it;
	// ConfigKnown is false until there is one.
	Config      map[string]string
	ConfigKnown bool
	TraceDay    string
	Traces      int
	RecoveredMs int64
}

// stored is the JSON of the column state: the after, and what the next reading compares with.
type stored struct {
	After       After         `json:"after"`
	Type        string        `json:"type,omitempty"`
	Class       string        `json:"class,omitempty"`
	Group       string        `json:"group,omitempty"`
	TraceSig    string        `json:"trace_sig,omitempty"`
	FailedAt    map[int]int64 `json:"failed_at,omitempty"`
	FailedGap   map[int]bool  `json:"failed_gap,omitempty"`
	RecoveredAt map[int]int64 `json:"recovered_at,omitempty"`
	ConfigKnown bool          `json:"config_known,omitempty"`
}

// Row encodes the connector for the marks.
func (p Prior) Row(connectName string) (store.ConnectState, error) {
	first, err := json.Marshal(p.First)
	if err != nil {
		return store.ConnectState{}, err
	}
	state, err := json.Marshal(stored{After: p.After, Type: p.Type, Class: p.Class, Group: p.Group, TraceSig: p.TraceSig, FailedAt: p.FailedAt, FailedGap: p.FailedGap, RecoveredAt: p.RecoveredAt, ConfigKnown: p.ConfigKnown})
	if err != nil {
		return store.ConnectState{}, err
	}
	cfg, err := json.Marshal(p.Config)
	if err != nil {
		return store.ConnectState{}, err
	}
	return store.ConnectState{Connect: connectName, Name: p.Name, FirstMs: p.FirstMs, Created: p.Created, FirstState: string(first), AtMs: p.AtMs, WallMs: p.WallMs,
		State: string(state), Config: string(cfg), TraceDay: p.TraceDay, Traces: p.Traces, RecoveredMs: p.RecoveredMs}, nil
}

// Decode reads a row of the marks.
func Decode(r store.ConnectState) (Prior, error) {
	p := Prior{Name: r.Name, FirstMs: r.FirstMs, Created: r.Created, AtMs: r.AtMs, WallMs: r.WallMs, TraceDay: r.TraceDay, Traces: r.Traces, RecoveredMs: r.RecoveredMs}
	var s stored
	if err := json.Unmarshal([]byte(r.State), &s); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(r.FirstState), &p.First); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(r.Config), &p.Config); err != nil {
		return p, err
	}
	p.Config, _ = connect.MaskConfig(p.Config) // what an older mask left in it is neither kept nor seen as a change
	p.After, p.Type, p.Class, p.Group, p.TraceSig, p.FailedAt, p.FailedGap, p.RecoveredAt, p.ConfigKnown = s.After, s.Type, s.Class, s.Group, s.TraceSig, s.FailedAt, s.FailedGap, s.RecoveredAt, s.ConfigKnown
	return p, nil
}

// Reading says when a connector was read.
type Reading struct {
	Connect string
	// Lo is the reading before, Hi this one (clock of the cluster); Wall is this one on the clock of the store.
	Lo, Hi, Wall int64
	// Day is the day of Hi in the zone of the cluster ("2026-11-02"): the full traces are counted by day.
	Day string
	// First is the first reading of the Connect cluster: what it sees was there before, and no event is written.
	First bool
}

// Move is an item that changed between two readings: the connector itself (Task nil) or one of its tasks.
type Move struct {
	Task       *int   `json:"task,omitempty"`
	From       string `json:"from"`
	To         string `json:"to"`
	WorkerFrom string `json:"worker_from,omitempty"`
	WorkerTo   string `json:"worker_to,omitempty"`
}

// Change is one event of the history of a connector, before its author is known.
type Change struct {
	Type, Severity string
	Connector      string
	Details        map[string]any
	// Moves are the items of a state_changed; After the state it leaves.
	Moves  []Move
	After  After
	Before After
	// Units are the items that a failed or a recovered is about (SelfUnit or a task number).
	Units []int
}

// signature identifies the start of a trace, to tell whether two failures are the same.
func signature(start string) string {
	if start == "" {
		return ""
	}
	h := sha256.Sum256([]byte(start))
	return hex.EncodeToString(h[:8])
}

// failureTrace gives the whole trace of the first of the items that failed (the connector itself, or a task) that has one.
func failureTrace(cn connect.Connector, units []int) string {
	for _, u := range units {
		if u == SelfUnit {
			if cn.Trace != "" {
				return cn.Trace
			}
			continue
		}
		for _, t := range cn.Tasks {
			if t.ID == u && t.Trace != "" {
				return t.Trace
			}
		}
	}
	return ""
}

// bound cuts s to n bytes at most, on a character.
func bound(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Compare tells what changed between the last reading of a connector (p, nil when it was not there) and this one (cn,
// nil when it is not there any more): one change by nature, each with the whole state it leaves. It gives what is to be
// kept for the next reading, nil for a connector that is gone. Nothing is written here and nobody is named: see Author.
func Compare(p *Prior, cn *connect.Connector, rd Reading) (*Prior, []Change) {
	switch {
	case p == nil && cn == nil:
		return nil, nil
	case cn == nil:
		return nil, []Change{{Type: store.EvConnectorDeleted, Severity: store.SevInfo, Connector: p.Name, After: p.After, Before: p.After,
			Details: base(rd, p.Name, p.After, map[string]any{"first_ms": p.FirstMs, "type": p.Type, "group": p.Group})}}
	}
	after := AfterOf(*cn)
	next := &Prior{Name: cn.Name, FirstMs: rd.Hi, First: after, AtMs: rd.Hi, WallMs: rd.Wall, After: after, Type: cn.Type, Class: cn.Class, Group: cn.Group()}
	var out []Change
	if p == nil {
		next.Created = !rd.First
		next.TraceDay = rd.Day
		if cn.TypesKnown {
			next.Config, next.ConfigKnown = cn.Config, true
		}
		if !rd.First {
			out = append(out, Change{Type: store.EvConnectorCreated, Severity: store.SevInfo, Connector: cn.Name, After: after,
				Details: base(rd, cn.Name, after, map[string]any{"type": cn.Type, "class": cn.Class})})
			if after.Failed() {
				out = append(out, failure(rd, cn, after, next, After{}, after.FailedUnits()))
			}
		}
		return next, out
	}
	*next = *p
	next.AtMs, next.WallMs, next.After, next.Type, next.Class, next.Group = rd.Hi, rd.Wall, after, cn.Type, cn.Class, cn.Group()
	if next.TraceDay != rd.Day {
		next.TraceDay, next.Traces = rd.Day, 0
	}
	// The configuration: compared when the types of the class are known now and were when it was kept.
	if cn.TypesKnown {
		if p.ConfigKnown {
			if ch, ok := configChange(p.Config, cn.Config); ok {
				out = append(out, Change{Type: store.EvConnectorConfigChange, Severity: store.SevInfo, Connector: cn.Name, After: after, Before: p.After,
					Details: base(rd, cn.Name, after, ch)})
			}
		}
		next.Config, next.ConfigKnown = cn.Config, true
	}
	if moves := movesOf(p.After, after); len(moves) > 0 {
		out = append(out, Change{Type: store.EvConnectorStateChanged, Severity: store.SevInfo, Connector: cn.Name, After: after, Before: p.After, Moves: moves,
			Details: base(rd, cn.Name, after, map[string]any{"before": p.After, "moved": moves})})
	}
	// The failures and the returns to running, item by item.
	was, now := p.After.FailedUnits(), after.FailedUnits()
	next.FailedAt, next.FailedGap, next.RecoveredAt = maps.Clone(p.FailedAt), maps.Clone(p.FailedGap), maps.Clone(p.RecoveredAt)
	for u, at := range next.RecoveredAt {
		if rd.Hi-at > RelapseWindow {
			delete(next.RecoveredAt, u)
		}
	}
	if gone := without(was, now); len(gone) > 0 {
		d := map[string]any{"state": cn.State, "worker_moved": workerMoved(p.After, after), "tasks": taskIDs(gone)}
		since := int64(0)
		for _, u := range gone {
			if at := p.FailedAt[u]; at > 0 && (since == 0 || at < since) {
				since = at
			}
		}
		if since > 0 {
			d["failed_for_ms"] = max(rd.Hi-since, 0)
		}
		out = append(out, Change{Type: store.EvConnectorRecovered, Severity: store.SevInfo, Connector: cn.Name, After: after, Before: p.After, Units: gone, Details: base(rd, cn.Name, after, d)})
		if next.RecoveredAt == nil {
			next.RecoveredAt = map[int]int64{}
		}
		for _, u := range gone {
			delete(next.FailedAt, u)
			delete(next.FailedGap, u)
			next.RecoveredAt[u] = rd.Hi
		}
		next.RecoveredMs = rd.Hi
	}
	if fresh := without(now, was); len(fresh) > 0 {
		out = append(out, failure(rd, cn, after, next, p.After, fresh))
	}
	return next, out
}

// base gives the details every event of a connector carries.
func base(rd Reading, name string, after After, extra map[string]any) map[string]any {
	d := map[string]any{"connect": rd.Connect, "connector": name, "read_lo": rd.Lo, "read_hi": rd.Hi, "after": after}
	for k, v := range extra {
		d[k] = v
	}
	return d
}

// failure makes the event of the items of a connector that fail (units), and updates what is kept for the next one (next).
func failure(rd Reading, cn *connect.Connector, after After, next *Prior, before After, units []int) Change {
	failed := []map[string]any{}
	for _, t := range cn.Tasks {
		if slices.Contains(units, t.ID) && t.State == connect.Failed {
			failed = append(failed, map[string]any{"id": t.ID, "worker": t.Worker, "trace": connect.TraceStart(t.Trace)})
		}
	}
	full := failureTrace(*cn, units)
	start := connect.TraceStart(full)
	d := map[string]any{"state": cn.State, "failed_tasks": len(failed), "trace": start, "tasks": failed}
	if sig := signature(start); sig != "" {
		if next.TraceSig != "" {
			d["same_trace"] = sig == next.TraceSig
		}
		next.TraceSig = sig
	}
	relapse := int64(-1)
	for _, u := range units {
		if at, ok := next.RecoveredAt[u]; ok && rd.Hi-at <= RelapseWindow {
			if gap := max(rd.Hi-at, 0); relapse < 0 || gap < relapse {
				relapse = gap
			}
		}
		delete(next.RecoveredAt, u)
	}
	if relapse >= 0 {
		d["relapse_after_ms"] = relapse
	}
	if full != "" && next.Traces < TracesPerDay {
		d["trace_full"] = bound(full, TraceMax)
		if len(full) > TraceMax {
			d["trace_size"] = len(full) // the cut is told, with the size of the whole
		}
		next.Traces++
	}
	if next.FailedAt == nil {
		next.FailedAt = map[int]int64{}
	}
	// After a gap the failure may be older than the reading that sees it, by as much as the gap: the date is then a bound
	// ("at least since"), and the failure has no hour of its own.
	gap := !rd.First && rd.Lo > 0 && rd.Hi-rd.Lo > GapAfter.Milliseconds()
	if gap {
		d["after_gap"] = true
		if next.FailedGap == nil {
			next.FailedGap = map[int]bool{}
		}
	}
	for _, u := range units {
		next.FailedAt[u] = rd.Hi
		if gap {
			next.FailedGap[u] = true
		}
	}
	return Change{Type: store.EvConnectorFailed, Severity: store.SevWarn, Connector: cn.Name, After: after, Before: before, Units: units, Details: base(rd, cn.Name, after, d)}
}

// workerMoved says whether a worker of the connector or of a task changed between two states.
func workerMoved(was, now After) bool {
	if was.Worker != now.Worker {
		return true
	}
	for _, t := range now.Tasks {
		for _, o := range was.Tasks {
			if o.ID == t.ID && o.Worker != t.Worker {
				return true
			}
		}
	}
	return false
}

// movesOf lists what moved between two states, but the passages to and from FAILED, which are a failure and a
// recovery: the connector, then its tasks by number.
func movesOf(was, now After) []Move {
	var out []Move
	one := func(task *int, from, to, wf, wt string, present bool) {
		if from == connect.Failed || to == connect.Failed || (from == to && wf == wt && present) {
			return
		}
		m := Move{Task: task, From: from, To: to}
		if wf != wt {
			m.WorkerFrom, m.WorkerTo = wf, wt
		}
		out = append(out, m)
	}
	one(nil, was.State, now.State, was.Worker, now.Worker, true)
	ids := []int{}
	for _, t := range was.Tasks {
		ids = append(ids, t.ID)
	}
	for _, t := range now.Tasks {
		ids = append(ids, t.ID)
	}
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		var a, b TaskAfter
		okA, okB := false, false
		for _, t := range was.Tasks {
			if t.ID == id {
				a, okA = t, true
			}
		}
		for _, t := range now.Tasks {
			if t.ID == id {
				b, okB = t, true
			}
		}
		id := id
		one(&id, a.State, b.State, a.Worker, b.Worker, okA && okB)
	}
	return out
}

// keyChange is a key of a configuration that changed: its values, or none when one of them is masked.
type keyChange struct {
	Key    string `json:"key"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Masked bool   `json:"masked,omitempty"`
}

func masked(v string) bool { return strings.Contains(v, connect.Masked) }

// configChange compares two masked configurations: the keys whose value changed, with both values (cut), the keys
// added and the keys removed. A key masked on one side at least is never compared: it is told masked when its two
// sides do not look alike (one is masked and the other is not), and its value is written nowhere.
func configChange(was, now map[string]string) (map[string]any, bool) {
	var changed []keyChange
	var added, removed []string
	for k, v := range now {
		o, had := was[k]
		switch {
		case !had:
			added = append(added, k)
		case masked(o) || masked(v):
			if masked(o) != masked(v) {
				changed = append(changed, keyChange{Key: k, Masked: true})
			}
		case o != v:
			changed = append(changed, keyChange{Key: k, Before: cut(o), After: cut(v)})
		}
	}
	for k := range was {
		if _, has := now[k]; !has {
			removed = append(removed, k)
		}
	}
	if len(changed)+len(added)+len(removed) == 0 {
		return nil, false
	}
	slices.SortFunc(changed, func(a, b keyChange) int { return strings.Compare(a.Key, b.Key) })
	slices.Sort(added)
	slices.Sort(removed)
	d := map[string]any{"changed": []keyChange{}, "added": []string{}, "removed": []string{}}
	if len(changed) > MaxKeys {
		d["more"] = len(changed) - MaxKeys
		changed = changed[:MaxKeys]
	}
	d["changed"] = changed
	if len(added) > 0 {
		d["added"] = added[:min(len(added), MaxKeys)]
	}
	if len(removed) > 0 {
		d["removed"] = removed[:min(len(removed), MaxKeys)]
	}
	return d, true
}

// cut keeps the first MaxValue characters of a value.
func cut(s string) string {
	if r := []rune(s); len(r) > MaxValue {
		return string(r[:MaxValue-1]) + "…"
	}
	return s
}
