package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/registry"
	"koncierge/internal/store"
)

// The collection of the Schema Registry. Until v30 every screen of the schemas asked the registry when it was drawn; now a
// pass, once a minute, reads it and keeps what it read, and the screens draw from that (the routes: schemas.go).
//
// A pass lists the subjects, reads the global level and the mode, then the detail of at most schemaDetailBudget subjects:
// those a gesture or the topic of the registry flagged, those never detailed, then the ones read longest ago, so that a
// registry of 10,000 subjects is gone round in a couple of hours and a new subject is read at once. The probe of the
// minute (registry_probe.go) is unchanged: it asks /subjects alone, for the pastille and the problem of the home screen.
// What a pass read is kept in marks.db (schema_subject_state), so that a restart draws the list and its last details
// before the first pass ends.

// schemaDetailBudget is how many subjects a pass reads in detail. A variable, for the tests.
var schemaDetailBudget = 100

// schemaDetail is what the detail read of a subject says, kept as the JSON of schema_subject_state.
type schemaDetail struct {
	Type string `json:"type,omitempty"`
	// Versions are the live versions, DeletedVersions those deleted without being removed (a soft deletion).
	Versions        []int `json:"versions"`
	DeletedVersions []int `json:"deleted_versions,omitempty"`
	Latest          struct {
		Version int `json:"version"`
		ID      int `json:"id"`
	} `json:"latest"`
	Refs     []registry.Reference `json:"refs,omitempty"`
	OwnLevel string               `json:"own_level,omitempty"` // the level set on the subject; "": it follows the global one
	// LoMs is, for a subject listed and not yet detailed, the last listing that did not have it: what it holds when it is
	// first read was registered after that.
	LoMs int64 `json:"lo_ms,omitempty"`
	// Shapes are the versions in numbers of fields (schema_shapes.go).
	Shapes []schemaShape `json:"shapes,omitempty"`
}

// Deleted says that every version of the subject was deleted without being removed.
func (d schemaDetail) Deleted() bool { return len(d.Versions) == 0 }

// subjectState is a subject as the collection holds it.
type subjectState struct {
	FirstMs int64 // the first listing that saw it
	ReadMs  int64 // the last detail read; 0: listed, never detailed
	Detail  schemaDetail
	// Err is why the last detail read failed: the subject left the registry since the listing. Memory only.
	Err string
}

// schemaState is the last reading of the registry of a cluster.
type schemaState struct {
	mu     sync.Mutex
	loaded bool // the states of the base were read
	// listed: the subjects of the last listing, sorted; deleted: those whose every version was deleted softly.
	listed  []string
	deleted map[string]bool
	subject map[string]*subjectState
	// dirty are the subjects that the next pass reads first: a gesture touched them, or the topic told of them.
	dirty map[string]bool
	// wokenFor is, for a subject whose records of the topic wait, when it last had a pass made early (ms).
	wokenFor map[string]int64
	// put writes the rows and the states of a pass; nil: the history of the cluster. A test puts a write that fails here.
	put func(ctx context.Context, states []store.SchemaSubjectState, changes []store.SchemaChange, gone []string) error
	// lastChanges replaces the reading of the last changes in the tests
	lastChanges func(context.Context, int64) (map[string]store.SchemaLastChange, error)
	// late are the events of passes whose rows were written and whose events could not be (the journal was not there yet).
	late []lateEvents

	since             int64 // the first pass that went through: since when the registry is followed; 0: none yet
	globalLevel, mode string
	contexts          []string // the contexts of the registry as the last pass read them; none for a registry without (Karapace)
	listedMs          int64    // the last listing that went through; 0: none yet
	readMs            int64    // the end of the last pass that went through
	tried             bool     // a pass was made, whatever came of it
	triedMs           int64    // the date of the last pass, whatever came of it
	refreshedMs       int64    // the last "try again" that was served (schema_refresh.go)
	err               error    // why the last pass failed; nil: it went through
	failingSince      int64    // when the passes began to fail, without a success since; 0: they go through
	// detailed is how many subjects the last pass read in detail, out of how many were listed.
	detailed, ofTotal int
	// failedTries are the passes that failed in a row.
	failedTries int

	pass     sync.Mutex // one pass at a time
	followMu sync.Mutex // one write of schema_follow at a time: the pass and the reader of the topic both make one
	wake     chan struct{}
	runs     atomic.Int64
}

// markDirty has the next pass read these subjects first.
func (s *schemaState) markDirty(subjects ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dirty == nil {
		s.dirty = map[string]bool{}
	}
	for _, name := range subjects {
		s.dirty[name] = true
	}
	if len(subjects) > 0 {
		select {
		case s.wakeChan() <- struct{}{}:
		default:
		}
	}
}

// schemaWakeEvery is the least time between two passes made early for the same subject: its records wait for the registry to be
// read, which a pass a minute does anyway.
const schemaWakeEvery = time.Minute

// markWaiting has the next pass read the subjects whose records of the topic wait for the registry, and wakes it for them at
// most once a minute for each subject. While the history is suspended it wakes nothing: a pass could not keep what it read.
func (s *schemaState) markWaiting(now int64, suspended bool, subjects ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dirty == nil {
		s.dirty = map[string]bool{}
	}
	if s.wokenFor == nil {
		s.wokenFor = map[string]int64{}
	}
	if len(s.wokenFor) > 4*schemaDetailBudget {
		for name, at := range s.wokenFor {
			if now-at >= schemaWakeEvery.Milliseconds() {
				delete(s.wokenFor, name)
			}
		}
	}
	wake := false
	for _, name := range subjects {
		s.dirty[name] = true
		if at, ok := s.wokenFor[name]; !suspended && (!ok || now-at >= schemaWakeEvery.Milliseconds()) {
			s.wokenFor[name], wake = now, true
		}
	}
	if wake {
		select {
		case s.wakeChan() <- struct{}{}:
		default:
		}
	}
}

// wakeChan is the channel that has the next pass made early (the caller holds mu).
func (s *schemaState) wakeChan() chan struct{} {
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	return s.wake
}

// woken is the channel to wait on for a pass made early.
func (s *schemaState) woken() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wakeChan()
}

// load reads the states of the base, once: a subject listed and never detailed comes back with ReadMs 0.
func (c *Cluster) loadSchemaStates(ctx context.Context) {
	s := &c.schemaSt
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded {
		return
	}
	s.loaded = true
	if s.subject == nil {
		s.subject = map[string]*subjectState{}
	}
	if c.hist == nil {
		return
	}
	rows, err := c.hist.SchemaSubjectStates(ctx)
	if err != nil {
		c.log.Warn("schemas: the states of the subjects could not be read", "cluster", c.Cfg.ID, "err", err)
		return
	}
	deleted := map[string]bool{}
	for _, row := range rows {
		st := &subjectState{FirstMs: row.FirstMs, ReadMs: row.ReadMs}
		if row.State != "" {
			_ = json.Unmarshal([]byte(row.State), &st.Detail)
		}
		s.subject[row.Subject] = st
		s.listed = append(s.listed, row.Subject) // the rows come sorted
		if st.ReadMs > 0 && st.Detail.Deleted() {
			deleted[row.Subject] = true
		}
	}
	if f, err := c.hist.SchemaFollow(ctx); err == nil && f != nil {
		s.since, s.globalLevel, s.mode, s.readMs = f.SinceMs, f.GlobalLevel, f.Mode, f.UpdatedMs
		// What the base holds is the last reading that went through: the screens draw from it until a pass goes through, and
		// say, if the registry does not answer, since when it does not.
		s.listedMs, s.deleted = f.UpdatedMs, deleted
	}
}

// schemaPass makes one pass over the registry: the listing, the levels, the details that are due. It says nothing when
// the cluster has no registry. A registry that does not answer leaves what was read, with the date it began to fail.
func (c *Cluster) schemaPass(ctx context.Context) { c.schemaPassOf(ctx, nil) }

// schemaPassOf is a pass that reads the detail of the given subjects only (a gesture has changed them), or, with none, of those
// that are due.
func (c *Cluster) schemaPassOf(ctx context.Context, only []string) {
	if c.schemas == nil {
		return
	}
	due := c.readRegistry(ctx, only)
	if only == nil { // a gesture waits for its answer: it reads no text
		c.countShapes(ctx, due)
	}
}

// readRegistry is the part of a pass that holds it; it gives the subjects whose detail it has read.
func (c *Cluster) readRegistry(ctx context.Context, only []string) []string {
	s := &c.schemaSt
	s.pass.Lock()
	defer s.pass.Unlock()
	c.loadSchemaStates(ctx)
	now := c.clk.Now().UnixMilli()
	due, err := c.readSchemaPass(ctx, now, only)
	if err != nil && ctx.Err() != nil {
		return nil // the pass was cut short by whoever asked it (shutdown): the registry did not fail
	}
	s.mu.Lock()
	s.tried, s.triedMs, s.err = true, now, err
	if err == nil {
		s.failingSince, s.readMs, s.failedTries = 0, now, 0
	} else {
		s.failingSince = cmp.Or(s.failingSince, now)
		s.failedTries++
	}
	s.mu.Unlock()
	if err == nil {
		c.retrySchemaPending(ctx) // the records of the topic that waited for this reading
	}
	return due
}

// failSchemaPass records a pass that was not made because the probe, which came first, found the registry down. What the base
// holds of the last reading is read first: a registry down at the restart gives its screens from the base, not an error.
func (c *Cluster) failSchemaPass(ctx context.Context, err error) {
	if c.schemas != nil {
		c.loadSchemaStates(ctx)
	}
	s := &c.schemaSt
	s.mu.Lock()
	defer s.mu.Unlock()
	now := c.clk.Now().UnixMilli()
	s.tried, s.triedMs, s.err = true, now, err
	s.failingSince = cmp.Or(s.failingSince, now)
	s.failedTries++
}

func (c *Cluster) readSchemaPass(ctx context.Context, now int64, only []string) ([]string, error) {
	s := &c.schemaSt
	live, err := c.schemas.Subjects(ctx)
	if err != nil {
		return nil, err
	}
	all, err := c.schemas.AllSubjects(ctx)
	if err != nil {
		return nil, err
	}
	names := mergeSubjects(live, all)
	global, err := c.schemas.Level(ctx, "")
	if err != nil {
		return nil, err
	}
	// Some registries do not give their mode: it is left out then.
	mode, _ := c.schemas.Mode(ctx)
	// The contexts come with the pass, so that a screen never asks the registry for them. A registry that does not answer on them keeps the last list.
	if ctxs, err := c.schemas.Contexts(ctx); err == nil {
		s.mu.Lock()
		s.contexts = ctxs
		s.mu.Unlock()
	}

	// What is due, by priority: flagged, never detailed, read longest ago.
	s.mu.Lock()
	var first, gone []string
	for _, name := range names.names {
		if s.subject[name] == nil {
			first = append(first, name)
		}
	}
	listedNow := make(map[string]bool, len(names.names))
	for _, name := range names.names {
		listedNow[name] = true
	}
	for name := range s.subject {
		if !listedNow[name] {
			gone = append(gone, name)
		}
	}
	dirty := s.dirty
	s.dirty = nil
	due := slices.Clone(names.names)
	rank := func(name string) int64 {
		st := s.subject[name]
		switch {
		case dirty[name]:
			return -2
		case st == nil || st.ReadMs == 0 || st.Detail.Deleted() != names.deleted[name]: // or the listing contradicts the detail
			return -1
		case st.Detail.missingShapes():
			return 0
		}
		return st.ReadMs
	}
	slices.SortStableFunc(due, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
	if only != nil {
		due = slices.DeleteFunc(slices.Clone(only), func(name string) bool { return !listedNow[name] })
	}
	if len(due) > schemaDetailBudget {
		due = due[:schemaDetailBudget]
	}
	s.mu.Unlock()
	sort.Strings(gone)

	details, errs, err := c.readSchemaDetails(ctx, due)
	if err != nil {
		return nil, err
	}
	c.fillShapes(due, details)
	return due, c.commitSchemaPass(ctx, now, names, global, mode, first, gone, details, errs)
}

// lateEvents are the events of an observation whose rows were written and whose events were not: the journal was not there.
type lateEvents struct {
	since  int64
	events []store.NewEvent
}

// commitSchemaPass keeps what a pass read: it compares each detail with the one before (schema_observe.go), writes the
// rows and the states together, then moves what the screens hold, then writes the events. Memory goes after the rows: a write
// that fails (the history is suspended, the disk) leaves the screens and the next comparison where they were, so that the next
// pass tells the same changes again and nothing is lost. The events go after the rows too: after a restart, a change whose rows
// were not written is not told twice. An observation that has events waits for the journal to be able to take them (before the
// first capture, or while the history is suspended), and stays as it was until then.
func (c *Cluster) commitSchemaPass(ctx context.Context, now int64, names registrySubjects, global, mode string, first, gone []string, details map[string]schemaDetail, errs map[string]string) error {
	// Only the pass writes what it reads here (the passes are one at a time), so nothing is locked while the registry and
	// the base are asked: a screen reads the state meanwhile.
	s := &c.schemaSt
	firstEver := s.since == 0
	since := s.since
	if firstEver {
		since = now
	}
	canJournal := true
	if c.hist != nil {
		c.flushLateEvents(ctx)
		canJournal, _ = c.hist.CanRecordEvents(ctx)
	}
	var rows []store.SchemaSubjectState
	for _, name := range first {
		rows = append(rows, store.SchemaSubjectState{Subject: name, FirstMs: now, State: placeholder(s.listedMs)})
	}
	var changes []store.SchemaChange
	var told []schemaObservation
	keep := func(o schemaObservation) bool {
		if len(o.events) > 0 && !canJournal {
			return false
		}
		changes = append(changes, o.changes...)
		if len(o.events) > 0 {
			told = append(told, o)
		}
		return true
	}
	read := map[string]subjectState{}
	var stale []string // the subjects whose texts that were read are no longer those of the registry
	for name, d := range details {
		prev := s.subject[name]
		if prev == nil {
			prev = &subjectState{FirstMs: now, Detail: schemaDetail{LoMs: s.listedMs}}
		}
		if c.hist != nil {
			o, err := c.observeSchemaSubject(ctx, name, prev, d, now, since, prev.FirstMs <= since)
			if err != nil {
				return err
			}
			if !keep(o) {
				continue
			}
		}
		if textsChanged(prev, d) {
			stale = append(stale, name)
		}
		read[name] = subjectState{FirstMs: prev.FirstMs, ReadMs: now, Detail: d}
		raw, _ := json.Marshal(d)
		rows = append(rows, store.SchemaSubjectState{Subject: name, FirstMs: prev.FirstMs, ReadMs: now, State: string(raw)})
	}
	var left []string
	for _, name := range gone {
		if c.hist == nil || keep(observeSchemaGone(name, s.subject[name], now)) {
			left = append(left, name)
		}
	}
	if c.hist != nil && !keep(observeSchemaGlobal(firstEver, since, s.readMs, now, s.globalLevel, s.mode, global, mode)) {
		global, mode = s.globalLevel, s.mode
	}
	if c.hist != nil {
		put := s.put
		if put == nil {
			put = c.hist.PutSchemaSubjectStates
		}
		if err := put(ctx, rows, changes, left); err != nil {
			if !errors.Is(err, store.ErrSuspended) && ctx.Err() == nil {
				c.log.Warn("schemas: the states of the subjects could not be kept", "cluster", c.Cfg.ID, "err", err)
			}
			return nil // nothing moved: the next pass reads and tells it again
		}
	}

	s.mu.Lock()
	for _, name := range first {
		s.subject[name] = &subjectState{FirstMs: now, Detail: schemaDetail{LoMs: s.listedMs}}
	}
	for name, st := range read {
		st := st
		s.subject[name] = &st
	}
	for _, name := range left {
		delete(s.subject, name)
	}
	for name, why := range errs {
		if st := s.subject[name]; st != nil {
			st.Err = why
		}
	}
	s.since, s.listed, s.deleted = since, names.names, names.deleted
	s.globalLevel, s.mode, s.listedMs = global, mode, now
	s.detailed, s.ofTotal = len(read), len(names.names)
	s.mu.Unlock()
	for _, name := range append(stale, left...) {
		c.schemaTx.forgetSubject(name)
	}
	if c.hist == nil {
		return nil
	}
	for _, o := range told {
		c.journalLate(ctx, o.since, o.events)
	}
	c.keepSchemaFollow(ctx, now, global, mode)
	return nil
}

// textsChanged says that a subject is no longer the one whose texts were read: a version is gone for good, or the last one
// is another (the subject was deleted and made again between two readings).
func textsChanged(prev *subjectState, cur schemaDetail) bool {
	if prev == nil || prev.ReadMs == 0 {
		return false
	}
	now := cur.allVersions()
	for _, n := range prev.Detail.allVersions() {
		if !slices.Contains(now, n) {
			return true
		}
	}
	return prev.Detail.Latest.Version == cur.Latest.Version && prev.Detail.Latest.ID != cur.Latest.ID
}

// lateEventsMax bounds what waits for the journal.
const lateEventsMax = 200

// journalLate writes the events of an observation whose rows are kept; those that the journal does not take now (it was
// suspended in between) are kept in memory and written by a later pass.
func (c *Cluster) journalLate(ctx context.Context, since int64, events []store.NewEvent) {
	written, err := c.hist.RecordEvents(ctx, since, events)
	if err != nil && ctx.Err() == nil && !errors.Is(err, store.ErrSuspended) {
		c.log.Error("schemas: the journal", "cluster", c.Cfg.ID, "err", err)
	}
	if err == nil && written {
		return
	}
	s := &c.schemaSt
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.late) < lateEventsMax {
		s.late = append(s.late, lateEvents{since, events})
	}
}

// flushLateEvents tries again the events that the journal did not take.
func (c *Cluster) flushLateEvents(ctx context.Context) {
	s := &c.schemaSt
	s.mu.Lock()
	late := s.late
	s.late = nil
	s.mu.Unlock()
	for _, l := range late {
		c.journalLate(ctx, l.since, l.events)
	}
}

// placeholder is the state of a subject listed and not yet detailed: only the window that its first detail will use.
func placeholder(loMs int64) string {
	if loMs == 0 {
		return ""
	}
	raw, _ := json.Marshal(schemaDetail{LoMs: loMs})
	return string(raw)
}

// keepSchemaFollow writes the following of the registry: since when it is read, and the global level and mode it had.
func (c *Cluster) keepSchemaFollow(ctx context.Context, now int64, global, mode string) {
	c.updateFollow(ctx, func(f *store.SchemaFollow) { f.GlobalLevel, f.Mode, f.UpdatedMs = global, mode, now })
}

// readSchemaDetails reads the detail of subjects, a few at a time; it gives up at the first failure of the registry
// itself. A subject that left the registry since the listing is left out: the next listing drops it.
func (c *Cluster) readSchemaDetails(parent context.Context, subjects []string) (map[string]schemaDetail, map[string]string, error) {
	out := make(map[string]schemaDetail, len(subjects))
	errs := map[string]string{}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		once    sync.Once
		failure error
		next    atomic.Int64
	)
	for range min(schemaWorkers, len(subjects)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(subjects) {
					return
				}
				d, err := c.readSchemaDetail(ctx, subjects[i])
				switch {
				case err == nil:
					mu.Lock()
					out[subjects[i]] = d
					mu.Unlock()
				case registry.NotFound(err):
					mu.Lock()
					errs[subjects[i]] = err.Error()
					mu.Unlock()
				default:
					once.Do(func() { failure = err; cancel() })
					return
				}
			}
		}()
	}
	wg.Wait()
	if failure == nil {
		failure = parent.Err()
	}
	return out, errs, failure
}

// readSchemaDetail asks the registry for the versions of a subject, its last one and the level set on it.
func (c *Cluster) readSchemaDetail(ctx context.Context, subject string) (schemaDetail, error) {
	var d schemaDetail
	all, err := c.schemas.AllVersions(ctx, subject)
	if err != nil {
		return d, err
	}
	live, err := c.schemas.Versions(ctx, subject)
	if err != nil && !registry.NotFound(err) {
		return d, err
	}
	d.Versions = live
	if d.Versions == nil {
		d.Versions = []int{}
	}
	for _, n := range all {
		if !slices.Contains(live, n) {
			d.DeletedVersions = append(d.DeletedVersions, n)
		}
	}
	read := c.schemas.Version
	if len(live) == 0 {
		read = c.schemas.AnyVersion // a subject with no live version is read among its deleted ones
	}
	latest, err := read(ctx, subject, registry.Latest)
	if err != nil {
		return d, err
	}
	d.Type, d.Latest.Version, d.Latest.ID, d.Refs = latest.Type, latest.Version, latest.ID, latest.References
	d.OwnLevel, err = c.schemas.OwnLevel(ctx, subject)
	return d, err
}

// schemaSnap is what the collection holds of the registry, copied for a screen.
type schemaSnap struct {
	Tried             bool
	TriedMs           int64    // the date of the last pass, whatever came of it
	Contexts          []string // the contexts of the registry, the default one "." included; empty: a registry without contexts
	ListedMs          int64    // the last listing that went through; 0: none yet
	ReadMs            int64    // the end of the last pass that went through
	FailingSince      int64    // 0: the passes go through
	Err               error
	GlobalLevel, Mode string
	Detailed, Total   int
	Since             int64 // when the following of the registry began; 0: not yet
	FailedTries       int
	Addresses         []string // where the registry is asked, without credentials
	names             registrySubjects
	subject           map[string]subjectState
}

// schemaSnapshot copies the state. It asks nothing of the registry.
func (c *Cluster) schemaSnapshot() schemaSnap {
	s := &c.schemaSt
	s.mu.Lock()
	defer s.mu.Unlock()
	out := schemaSnap{Tried: s.tried, TriedMs: s.triedMs, ListedMs: s.listedMs, ReadMs: s.readMs, FailingSince: s.failingSince, Err: s.err,
		Contexts: slices.Clone(s.contexts), GlobalLevel: s.globalLevel, Mode: s.mode, Detailed: s.detailed, Total: s.ofTotal, Since: s.since,
		names:   registrySubjects{names: s.listed, deleted: s.deleted},
		subject: make(map[string]subjectState, len(s.subject)), FailedTries: s.failedTries}
	if sr := c.Cfg.SchemaRegistry; sr != nil {
		out.Addresses = bareAddresses(sr.URLs)
	}
	for name, st := range s.subject {
		out.subject[name] = *st
	}
	return out
}

// Reading says that the registry was never read: the first pass is under way (or has not begun).
func (s schemaSnap) Reading() bool { return s.ListedMs == 0 && s.Err == nil }

// refreshSchemaSubject reads a subject again, at once: a gesture changed it. The screens draw from the collection, which would
// show the subject as it was for up to a minute otherwise.
func (c *Cluster) refreshSchemaSubject(ctx context.Context, subject string) {
	c.schemaTx.forgetSubject(subject)
	c.schemaSt.markDirty(subject)
	c.schemaPassOf(ctx, []string{subject})
}

// CollectSchemas makes one pass over the registry of the cluster, as the loop of the collection does every minute: nothing
// without a registry. The benches of the tests that read the registry through the screens or the tools call it where they
// call the collector.
func (c *Cluster) CollectSchemas(ctx context.Context) { c.schemaPass(ctx) }
