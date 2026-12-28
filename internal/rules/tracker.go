package rules

import (
	"cmp"
	"maps"
	"slices"
	"sync"
)

// Reading is the value of an object at the date of a step. Ref is its reference (the value an
// hour or a day earlier) for a relative rule, nil when it is not known; an absolute rule does
// not look at it.
//
// Added are the values of the conditions added to the rule (Rule.And), in their order: a value that is not known is
// nil, and so is a list that is too short. A rule without and does not look at it.
type Reading struct {
	Object string
	Value  float64
	Ref    *float64
	Added  []*float64
	// At is when the value was measured (ms); 0 is the date of the step. A rule lasts only between two measures: the
	// same measure read again at a later step does not make it last longer.
	At int64
}

// Hit is an object that is in the problem of a rule, with its last known value and, for a
// relative rule, the reference that went with it.
//
// Added are the values of the added conditions when it last held, in the order of Rule.And.
type Hit struct {
	Object string
	Value  float64
	Ref    *float64
	Added  []float64
	// Unread says that the object was taken over (Seed) and no value of it has been read: Value is not a measure.
	Unread bool
	// Unmeasured says that the object is still in the problem but no value of it is read now (its agent is mute): Value
	// is the last one, measured at MeasuredAt (ms), 0 when it was never read since the tracker started.
	Unmeasured bool
	MeasuredAt int64
}

// key is what ranks a hit: its variation from the reference for a relative rule that has one,
// else its value (a seeded object has the threshold of the rule).
func (r *Rule) key(h Hit) float64 {
	if r.Relative() {
		if c, ok := r.Change(h.Value, h.Ref); ok {
			return c
		}
	}
	return h.Value
}

// state is what is known of an object that is over the threshold or still in the problem.
type state struct {
	value float64
	ref   *float64
	added []float64
	gen   uint64 // the step that last saw a value for it
	// trueSince is when the rule began to hold without a break, falseSince when it began not
	// to hold, both ms and only meaningful with true and false.
	trueSince, falseSince int64
	true_, false_         bool
	active                bool
	// early: the object was found crossing the first time this tracker read it (the first reading of
	// its rule, or an agent that answered late), so that its real beginning is not known.
	early bool
	// unread: seeded, and value is still the threshold it was seeded with.
	unread bool
	// measuredAt is the date of the last value read for it; silent says that the last step gave none while it is in.
	measuredAt int64
	silent     bool
}

// Tracker follows the objects of the rules, in memory: after a restart the durations start
// again. It keeps only the objects that are over the threshold or still in the problem.
type Tracker struct {
	// replay: the tracker follows a past series, where a point that cannot be judged only ends the episode.
	replay bool
	mu     sync.Mutex
	gen    uint64
	by     map[string]map[string]*state // rule name, object
	// since is, for a rule that has objects in, the date (ms) at which the first of them entered,
	// -1 when it entered before this tracker saw it (a seeded object): not known.
	since map[string]int64
	// before says, for a rule in since, that the first object to enter was found crossing the first
	// time the tracker read it: it entered no earlier than since says, but may have crossed before.
	before map[string]bool
	// read: for each rule, the objects that the last step with readings gave, crossing or not. An
	// object that is not in it is read for the first time, which for the first reading of a rule is
	// all of them.
	read map[string]map[string]struct{}
	// quiet: for each rule, the date of the last step that had readings and left no object held (Quiet).
	quiet map[string]int64
	// last: for each rule, what the last step was given (Last).
	last map[string]lastRead
}

// lastRead keeps the slice of the last step, not a copy of it.
type lastRead struct {
	readings     []Reading
	at, measured int64
}

// Step gives the objects that are in the problem of a rule at `now` (ms), worst first, from
// the values it has read. Call it once for each reading of the rule; calling it more often
// is harmless, a state being dates and not counts.
//
// An object enters when the rule has held for r.For without a break, and leaves when it has
// not held for r.For. A value that is not given is never a crossing: it breaks a count that
// has not ended, and it counts as the rule not holding for an object that is in, from the
// first step that lacks it, so that it leaves, at the earliest after r.For, with the last
// value it had.
//
// Step takes no object for gone: see StepExisting.
func (t *Tracker) Step(r *Rule, now int64, readings []Reading) []Hit {
	return t.StepExisting(r, now, readings, nil)
}

// StepExisting is Step that knows which objects no longer exist (gone, nil for none). An object that is in the problem and
// that has no value now, though it exists (its agent is mute), stays in: it is not measured, which is not a return under
// the threshold. It is given back with Unmeasured and the date of its last value. It leaves, as it does when its value
// returns under, after r.For, once a value is under the threshold or it is gone. An object that was not yet in is not kept
// by a gap: its count breaks.
func (t *Tracker) StepExisting(r *Rule, now int64, readings []Reading, gone func(object string) bool) []Hit {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.by == nil {
		t.by = map[string]map[string]*state{}
	}
	t.gen++
	states := t.by[r.Name]
	if states == nil {
		states = map[string]*state{}
		t.by[r.Name] = states
	}
	wait := r.For.Milliseconds()
	l := lastRead{readings: readings, at: now, measured: t.last[r.Name].measured}
	if len(readings) > 0 {
		l.measured = now
	}
	if t.last == nil {
		t.last = map[string]lastRead{}
	}
	t.last[r.Name] = l
	// An object found crossing the first time that the tracker reads it may have crossed long before: after
	// a restart, or when its agent answers a cycle late, the tracker cannot tell, and the date that it gives
	// is the one it saw. A step without readings says nothing, and changes nothing.
	prev := t.read[r.Name]
	if len(readings) > 0 {
		if t.read == nil {
			t.read = map[string]map[string]struct{}{}
		}
		seen := make(map[string]struct{}, len(readings))
		for _, rd := range readings {
			seen[rd.Object] = struct{}{}
		}
		t.read[r.Name] = seen
	}
	var hits []Hit
	// advance moves the state of an object on one step and says whether it is still in.
	advance := func(obj string, s *state, holds bool, at int64) {
		switch {
		case holds:
			s.false_ = false
			if !s.true_ {
				s.true_, s.trueSince = true, at
			}
			if !s.active && at-s.trueSince >= wait {
				s.active = true
			}
		case s.active:
			if !s.false_ {
				s.false_, s.falseSince = true, at
			}
			if at-s.falseSince >= wait {
				delete(states, obj)
				return
			}
		default:
			delete(states, obj)
			return
		}
		if s.active {
			hits = append(hits, Hit{obj, s.value, s.ref, slices.Clone(s.added), s.unread, s.silent, s.measuredAt})
		}
	}
	for _, rd := range readings {
		holds := r.CrossedAll(rd)
		s := states[rd.Object]
		if s == nil {
			if !holds {
				continue
			}
			_, known := prev[rd.Object]
			s = &state{early: !known}
			states[rd.Object] = s
		}
		// The value is kept only when it crosses: during the fall back (the object is still in for
		// r.For) the item shows the last value that crossed, not one under the threshold, which
		// the worst-first order would mix with the true ones. A seeded object whose first reading
		// is already under keeps the threshold it was seeded with: there is no better value.
		if holds {
			s.value, s.ref, s.unread = rd.Value, rd.Ref, false
			s.added = s.added[:0]
			for _, a := range rd.Added[:min(len(rd.Added), len(r.And))] {
				s.added = append(s.added, *a)
			}
		}
		s.gen = t.gen
		// A reading that cannot be judged (a reference or an added condition lacks) is not a return under the threshold:
		// an object that is in stays in, not measured, unless it no longer is what the rule judges.
		if !t.replay && s.active && !s.false_ && !holds && !r.Judged(rd) && (gone == nil || !gone(rd.Object)) {
			s.silent = true
			hits = append(hits, Hit{rd.Object, s.value, s.ref, slices.Clone(s.added), s.unread, true, s.measuredAt})
			continue
		}
		at := now
		if rd.At > 0 && rd.At < now {
			at = rd.At
		}
		s.silent, s.measuredAt = false, at
		advance(rd.Object, s, holds, at)
	}
	for obj, s := range states {
		if s.gen == t.gen {
			continue
		}
		// An object that is in and still exists, and whose last value crossed, has no value now: not measured, not calm.
		if s.active && !s.false_ && (gone == nil || !gone(obj)) {
			s.silent = true
			hits = append(hits, Hit{obj, s.value, s.ref, slices.Clone(s.added), s.unread, true, s.measuredAt})
			continue
		}
		advance(obj, s, false, now)
	}
	if len(readings) > 0 && len(states) == 0 {
		if t.quiet == nil {
			t.quiet = map[string]int64{}
		}
		t.quiet[r.Name] = now
	}
	worse := func(a, b float64) int { return cmp.Compare(a, b) }
	if r.Op == ">" || r.Op == ">=" {
		worse = func(a, b float64) int { return cmp.Compare(b, a) }
	}
	slices.SortFunc(hits, func(a, b Hit) int { return cmp.Or(worse(r.key(a), r.key(b)), cmp.Compare(a.Object, b.Object)) })
	if len(hits) == 0 {
		delete(t.since, r.Name)
		delete(t.before, r.Name)
	} else if _, on := t.since[r.Name]; !on {
		if t.since == nil {
			t.since = map[string]int64{}
		}
		t.since[r.Name] = now
		for _, h := range hits {
			if states[h.Object].early {
				if t.before == nil {
					t.before = map[string]bool{}
				}
				t.before[r.Name] = true
				break
			}
		}
	}
	return hits
}

// Judged says whether a reading is enough to tell that the rule does not hold: a relative rule needs its reference, and a
// rule whose main condition is crossed needs the value of each added one.
func (r *Rule) Judged(rd Reading) bool {
	if r.Relative() && rd.Ref == nil {
		return false
	}
	if !r.CrossedRef(rd.Value, rd.Ref) {
		return true
	}
	for i := range r.And {
		if i >= len(rd.Added) || rd.Added[i] == nil {
			return false
		}
	}
	return true
}

// CrossedAll says whether a reading holds the rule: the main condition, and each added one, a value that is not known
// holding none.
func (r *Rule) CrossedAll(rd Reading) bool {
	if !r.CrossedRef(rd.Value, rd.Ref) {
		return false
	}
	for i, c := range r.And {
		if i >= len(rd.Added) || rd.Added[i] == nil || !c.Crossed(*rd.Added[i]) {
			return false
		}
	}
	return true
}

// Standing says how many objects are in the problem of a rule as of the last step, and since when
// (ms) the rule has had one in without a break; 0 when the tracker did not see it begin (the objects
// were seeded after a restart).
func (t *Tracker) Standing(r *Rule) (objects int, since int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.by[r.Name] {
		if s.active {
			objects++
		}
	}
	if objects > 0 {
		since = max(t.since[r.Name], 0)
	}
	return objects, since
}

// StandingBefore says that the date of Standing is only the one at which the tracker saw the rule
// hold an object: the first object in was already crossing the first time it was read, so
// it may have begun before. False when the date is exact, or not known.
func (t *Tracker) StandingBefore(r *Rule) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.before[r.Name] && t.since[r.Name] > 0
}

// Quiet is the date (ms) of the last step that saw the rule hold nothing; 0 when the tracker never saw it so.
func (t *Tracker) Quiet(r *Rule) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.quiet[r.Name]
}

// Last gives what the last step of a rule was given: its readings, which the caller only reads, its date (ms), and the
// date of the last step that had a reading (ms); 0 when there was none.
func (t *Tracker) Last(r *Rule) (readings []Reading, at, measured int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	l := t.last[r.Name]
	return l.readings, l.at, l.measured
}

// Over is an object that a rule holds now: in its problem (Active), or over its threshold and not yet for r.For.
type Over struct {
	Hit
	Active bool
	// Since is when the rule began to hold it, ms; 0 for a seeded object that no reading has held.
	Since int64
}

// Overs lists the objects that a rule holds as of the last step, in no order.
func (t *Tracker) Overs(r *Rule) []Over {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []Over
	for obj, s := range t.by[r.Name] {
		o := Over{Hit: Hit{Object: obj, Value: s.value, Ref: s.ref, Added: slices.Clone(s.added), Unread: s.unread, Unmeasured: s.silent, MeasuredAt: s.measuredAt}, Active: s.active}
		if s.true_ {
			o.Since = s.trueSince
		}
		out = append(out, o)
	}
	return out
}

// Seed puts objects in the problem of a rule without having seen them cross it: those that the
// alert of the rule still names after a restart, when the tracker, in memory, started again. An
// object that was in leaves only when its descent is observed, for r.For, from the first reading
// after this: not having seen it is not a descent. Its value is the threshold until a reading
// gives another.
func (t *Tracker) Seed(r *Rule, objects []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.by == nil {
		t.by = map[string]map[string]*state{}
	}
	states := t.by[r.Name]
	if states == nil {
		states = map[string]*state{}
		t.by[r.Name] = states
	}
	for _, obj := range objects {
		if s := states[obj]; s != nil {
			s.active = true
			continue
		}
		states[obj] = &state{value: r.Value, active: true, unread: true}
	}
	if len(objects) > 0 {
		if _, on := t.since[r.Name]; !on {
			if t.since == nil {
				t.since = map[string]int64{}
			}
			t.since[r.Name] = -1
		}
	}
}

// Size is how many objects a rule keeps.
func (t *Tracker) Size(r *Rule) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.by[r.Name])
}

// Carry takes over from another tracker what it knows of the rules for which keep says so (same
// name, same key): the objects that are in or on their way in, since when the rule holds, and what
// the last step read. What it knows of the others is not taken. It is for a rule set that is swapped
// while the clusters run: the tracker taking over has not stepped yet.
func (t *Tracker) Carry(from *Tracker, keep func(rule string) bool) {
	from.mu.Lock()
	defer from.mu.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	// The states carry the number of the step that last saw them: the next step must be the one after.
	t.gen = max(t.gen, from.gen)
	for name, states := range from.by {
		if !keep(name) {
			continue
		}
		if t.by == nil {
			t.by = map[string]map[string]*state{}
		}
		cp := make(map[string]*state, len(states))
		for obj, s := range states {
			c := *s
			c.added = slices.Clone(s.added)
			cp[obj] = &c
		}
		t.by[name] = cp
		if l, ok := from.last[name]; ok {
			if t.last == nil {
				t.last = map[string]lastRead{}
			}
			t.last[name] = l
		}
		if v, ok := from.quiet[name]; ok {
			if t.quiet == nil {
				t.quiet = map[string]int64{}
			}
			t.quiet[name] = v
		}
		if v, ok := from.since[name]; ok {
			if t.since == nil {
				t.since = map[string]int64{}
			}
			t.since[name] = v
		}
		if from.before[name] {
			if t.before == nil {
				t.before = map[string]bool{}
			}
			t.before[name] = true
		}
		if rd, ok := from.read[name]; ok {
			if t.read == nil {
				t.read = map[string]map[string]struct{}{}
			}
			t.read[name] = maps.Clone(rd)
		}
	}
}

// Hits lists the objects that are in the problem of a rule as of the last step, in no order.
func (t *Tracker) Hits(r *Rule) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []string
	for obj, s := range t.by[r.Name] {
		if s.active {
			out = append(out, obj)
		}
	}
	return out
}

// CrossesStill says whether an object that is in the problem of the rule called name, as of the last step, would
// still be over the threshold of r with the value it had: what a rule that was set again holds on to, rather than
// starting again.
func (t *Tracker) CrossesStill(name string, r *Rule) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.by[name] {
		if s.active && r.CrossedRef(s.value, s.ref) && r.crossedAdded(s.added) {
			return true
		}
	}
	return false
}

// crossedAdded says whether the values of the added conditions that an object had still cross them; an object that
// has none (seeded) is not judged on them.
func (r *Rule) crossedAdded(added []float64) bool {
	if len(added) != len(r.And) {
		return len(added) == 0
	}
	for i, c := range r.And {
		if !c.Crossed(added[i]) {
			return false
		}
	}
	return true
}
