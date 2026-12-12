package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/registry/semdiff"
	"koncierge/internal/schemalog"
	"koncierge/internal/store"
)

// The topic of the registry (_schemas) dates what the API does not date. It is read by one reader per cluster, from the
// offset kept in schema_follow, and it never says what is current: the state comes from the API, the topic only gives the
// date of a version, a deletion, a level. A record is taken only if what it says is something this registry holds (the
// same subject, the same version, the same identifier): a topic of another registry, or a setting that points at the wrong
// topic, is counted as foreign and left.

// pendingMax bounds the records that wait for the state of the API to catch up with the topic.
const pendingMax = 10000

// schemaHistory is the reader of the topic of a cluster and what it has not settled yet.
type schemaHistory struct {
	settle  sync.Mutex // one settling at a time: the reader and the pass both settle the records that wait
	mu      sync.Mutex
	reader  *schemalog.Reader
	topic   string
	host    string // the cluster that holds the topic
	problem string // why no reader could be made
	foreign int    // the records that match no version of this registry
	proven  bool   // a record matched (subject, version and identifier): the topic is that of this registry, and the rest of it can be taken
	pending []pendingChange
}

// pendingChange is a record that waits for the next reading of its subject.
type pendingChange struct {
	ch      schemalog.Change
	arrived int64
}

// schemaHistoryTopic is the topic of the registry that is read; empty when none is.
func (c *Cluster) schemaHistoryTopic() string {
	sr := c.Cfg.SchemaRegistry
	switch {
	case sr == nil:
		return ""
	case sr.HistoryTopic == nil:
		return config.DefaultHistoryTopic
	}
	return *sr.HistoryTopic
}

// startSchemaReader makes the reader of the topic of the registry of c and runs it until ctx ends. Nothing is made when
// no topic is set, or when the cluster that holds it is not there.
func (r *Registry) startSchemaReader(ctx context.Context, c *Cluster, wg *sync.WaitGroup) {
	h := &c.schemaHist
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reader != nil || c.hist == nil {
		return
	}
	topic := c.schemaHistoryTopic()
	if topic == "" {
		return
	}
	host := c
	if id := c.Cfg.SchemaRegistry.HistoryCluster; id != "" && id != c.Cfg.ID {
		var ok bool
		if host, ok = r.Get(id); !ok || host.src == nil {
			h.problem = "the cluster " + id + ", which holds the topic, is not started"
			return
		}
	}
	h.problem, h.topic, h.host = "", topic, host.Cfg.ID
	next := int64(0)
	if f, err := c.hist.SchemaFollow(ctx); err == nil && f != nil && f.Topic == topic && f.HostCluster == h.host {
		// what the reading had settled and what it held back survive a restart: the records that waited are not read again
		next, h.foreign, h.proven, h.pending = f.NextOffset, f.ForeignN, f.Proven, decodePending(f.Pending)
	} else {
		h.foreign, h.proven, h.pending = 0, false, nil
	}
	h.reader = schemalog.NewReader(schemalog.SourceScanner{S: host.src}, topic, next, c.clk, c.takeSchemaBatch)
	c.updateFollow(ctx, func(f *store.SchemaFollow) {
		if f.Topic != topic || f.HostCluster != h.host {
			f.NextOffset, f.ForeignN, f.Proven, f.Pending = next, h.foreign, false, ""
		}
		f.Topic, f.HostCluster = topic, h.host
	})
	reader := h.reader
	wg.Add(1)
	go func() {
		defer wg.Done()
		reader.Run(ctx)
	}()
}

// updateFollow changes the following of the registry, which the pass of the collection and the reader of the topic both write.
func (c *Cluster) updateFollow(ctx context.Context, change func(*store.SchemaFollow)) {
	if c.hist == nil {
		return
	}
	s := &c.schemaSt
	s.followMu.Lock()
	defer s.followMu.Unlock()
	s.mu.Lock()
	since := s.since
	s.mu.Unlock()
	next := store.SchemaFollow{SinceMs: since}
	if f, err := c.hist.SchemaFollow(ctx); err == nil && f != nil {
		next = *f
	}
	if next.SinceMs == 0 {
		next.SinceMs = since
	}
	change(&next)
	if next.UpdatedMs == 0 {
		next.UpdatedMs = c.clk.Now().UnixMilli()
	}
	if err := c.hist.PutSchemaFollow(ctx, next); err != nil && !errors.Is(err, store.ErrSuspended) {
		c.log.Warn("schemas: the following of the registry could not be kept", "cluster", c.Cfg.ID, "err", err)
	}
}

// verdict is what becomes of a record of the topic.
type verdict int

const (
	vTake    verdict = iota // it tells something about this registry
	vWait                   // the API has not caught up with it yet
	vForeign                // it matches nothing of this registry, even after a reading of its subject
	vIgnore                 // it tells nothing that is kept
)

// matching is what the comparison of a record of version with the registry gives.
type matching int

const (
	matchYes    matching = iota // subject, version and identifier are those of the registry
	matchWait                   // the registry does not say yet
	matchUnsure                 // the registry could not be asked (the budget is spent, or it does not answer): it waits, whatever the readings say
	matchNo                     // the registry has that version under another identifier
)

// schemaIDReads bounds the versions whose identifier a settling asks the registry for: the others wait for the next one.
// A variable, for the tests.
var schemaIDReads = 300

// schemaView is what the records are compared with, read once for a batch.
type schemaView struct {
	now      int64
	listedMs int64
	listed   []string
	subject  map[string]subjectState
	proven   bool
	// schemasWaiting says that a record of a version still waits for its subject: the topic is not yet known to be foreign.
	schemasWaiting bool
	known          func(subject string) []store.SchemaChange // what Koncierge has met of a subject, in its last life
	knownMemo      map[string][]store.SchemaChange
	// fetch asks the registry for the identifier of a version; it says false when it could not (the budget is spent, or the
	// registry does not answer).
	fetch func(subject string, version int) (int, bool)
	ids   map[string]int
	reads int
}

func (v *schemaView) isListed(name string) bool {
	_, ok := slices.BinarySearch(v.listed, name)
	return ok
}

// settled says that the API has been read about a subject since the record arrived: no match now is a no for good. A subject
// listed and not detailed yet is not: the pass reads it first, and the record waits for that.
func (v *schemaView) settled(name string, arrived int64) bool {
	if v.listedMs <= arrived {
		return false
	}
	st, ok := v.subject[name]
	return !ok || st.Err != "" || st.ReadMs > arrived
}

// versionKnown is a version of the subject that Koncierge has met, in the last life of the subject.
func (v *schemaView) versionKnown(name string, version int) *store.SchemaChange {
	for _, c := range v.known(name) {
		if c.Kind == store.SchemaRegistered && c.Version == version {
			return &c
		}
	}
	return nil
}

// matchVersion compares a version that the topic gives (subject, version, identifier) with what the registry gives. Only an
// identifier that the registry itself gave is a proof: the registered rows that Koncierge wrote without one ("before") are not,
// and neither is a subject of the same name in another registry.
func (v *schemaView) matchVersion(subject string, version, id int) matching {
	st, listed := v.subject[subject]
	k := v.versionKnown(subject, version)
	withID := k != nil && k.SchemaID != 0
	switch {
	case !listed:
		// the subject left the registry since: what Koncierge met of it, with an identifier, still says what it was
		if withID && k.SchemaID == id {
			return matchYes
		}
		return matchWait
	case st.ReadMs == 0 || !slices.Contains(st.Detail.allVersions(), version):
		return matchWait
	case version == st.Detail.Latest.Version:
		if id == st.Detail.Latest.ID {
			return matchYes
		}
		return matchWait
	case withID:
		if k.SchemaID == id {
			return matchYes
		}
		return matchWait
	}
	got, ok := v.fetch(subject, version)
	switch {
	case !ok:
		return matchUnsure
	case got == id:
		return matchYes
	}
	return matchNo
}

// unproven is the verdict of a record that is not a version while no version matched yet: it waits for the versions of the
// topic to be matched, and is foreign once the registry has been read about all of them and none did.
func (v *schemaView) unproven(p pendingChange) verdict {
	if v.schemasWaiting || v.listedMs <= p.arrived {
		return vWait
	}
	return vForeign
}

// judge decides what a record is, and gives the rows it writes.
func (v *schemaView) judge(p pendingChange) (verdict, []store.SchemaChange) {
	ch := p.ch
	waits := func(name string) verdict {
		if v.settled(name, p.arrived) {
			return vForeign
		}
		return vWait
	}
	topic := func(kind string, version int, value string) store.SchemaChange {
		return store.SchemaChange{Subject: ch.Subject, Kind: kind, Version: version, SchemaID: ch.ID, Value: value, AtMs: ch.TimeMs, Source: store.SchemaSourceTopic}
	}
	switch ch.Type {
	case schemalog.TypeSchema:
		if ch.Gone {
			if vd := v.judgeGone(p); vd != vTake {
				return vd, nil
			}
			return vTake, []store.SchemaChange{topic(store.SchemaHardDeleted, ch.Version, "")}
		}
		switch v.matchVersion(ch.Subject, ch.Version, ch.ID) {
		case matchWait:
			return waits(ch.Subject), nil
		case matchUnsure:
			return vWait, nil
		case matchNo:
			return vForeign, nil
		}
		if ch.Deleted {
			// The version was rewritten to be deleted: the record is dated by the deletion. Its registration is dated by the
			// createTs when the registry writes one, and is otherwise before the deletion, its own date being lost.
			reg := topic(store.SchemaRegistered, ch.Version, "")
			if ch.CreatedMs > 0 {
				reg.AtMs = ch.CreatedMs
			} else {
				reg.Source = store.SchemaSourceBefore
			}
			return vTake, []store.SchemaChange{reg, topic(store.SchemaSoftDeleted, ch.Version, "")}
		}
		reg := topic(store.SchemaRegistered, ch.Version, "")
		if ch.Prev != nil && ch.Prev.Version < ch.Version {
			if res, err := semdiff.Diff(ch.SchemaType, ch.Prev.Schema, ch.Schema); err == nil {
				raw, _ := json.Marshal(res.Summary)
				reg.Summary = string(raw)
			}
		}
		return vTake, []store.SchemaChange{reg}
	case schemalog.TypeLevel:
		if !v.proven {
			return v.unproven(p), nil
		}
		if ch.Subject != "" && !v.isListed(ch.Subject) && len(v.known(ch.Subject)) == 0 {
			return waits(ch.Subject), nil
		}
		return vTake, []store.SchemaChange{topic(store.SchemaLevel, 0, ch.Value)}
	case schemalog.TypeMode:
		if ch.Subject != "" || ch.Gone {
			return vIgnore, nil
		}
		if !v.proven {
			return v.unproven(p), nil
		}
		return vTake, []store.SchemaChange{topic(store.SchemaMode, 0, ch.Value)}
	case schemalog.TypeDeleteSubject:
		if !v.proven {
			return v.unproven(p), nil
		}
		st, listed := v.subject[ch.Subject]
		if !listed || st.ReadMs == 0 {
			return waits(ch.Subject), nil
		}
		// The date is the one of the record. What the registry says of the versions that were deleted may be behind it: the
		// record waits for the reading of the subject that shows them, and is left only when that reading shows none.
		var rows []store.SchemaChange
		for _, n := range st.Detail.DeletedVersions {
			if n <= ch.UpTo {
				rows = append(rows, topic(store.SchemaSoftDeleted, n, ""))
			}
		}
		if len(rows) == 0 {
			if v.settled(ch.Subject, p.arrived) {
				return vIgnore, nil
			}
			return vWait, nil
		}
		return vTake, rows
	case schemalog.TypeClearSubject:
		// Read as the code of the registry writes it: not verified on a bench.
		if !v.proven {
			return v.unproven(p), nil
		}
		st := v.subject[ch.Subject]
		var rows []store.SchemaChange
		for _, k := range v.known(ch.Subject) {
			if k.Kind == store.SchemaRegistered && !slices.Contains(st.Detail.allVersions(), k.Version) {
				rows = append(rows, topic(store.SchemaHardDeleted, k.Version, ""))
			}
		}
		if len(rows) == 0 {
			return vIgnore, nil
		}
		return vTake, rows
	}
	return vIgnore, nil
}

// judgeGone is the verdict on the record that removes a version for good (a null value: it has no identifier to match). It is
// taken only when the topic is proven to be this registry's, the version was one Koncierge knew, and the registry no longer
// shows it.
func (v *schemaView) judgeGone(p pendingChange) verdict {
	ch := p.ch
	if !v.proven {
		return v.unproven(p)
	}
	st, listed := v.subject[ch.Subject]
	inState := listed && slices.Contains(st.Detail.allVersions(), ch.Version)
	switch {
	case !inState && v.versionKnown(ch.Subject, ch.Version) == nil:
		return vIgnore // a version Koncierge never knew: nothing to date
	case inState && v.settled(ch.Subject, p.arrived):
		return vIgnore
	case inState:
		return vWait
	}
	return vTake
}

// schemaViewNow reads the state that records are compared with.
func (c *Cluster) schemaViewNow(ctx context.Context, proven bool) *schemaView {
	s := &c.schemaSt
	s.mu.Lock()
	v := &schemaView{now: c.clk.Now().UnixMilli(), listedMs: s.listedMs, listed: s.listed, subject: make(map[string]subjectState, len(s.subject)), proven: proven,
		knownMemo: map[string][]store.SchemaChange{}, ids: map[string]int{}, reads: schemaIDReads}
	for name, st := range s.subject {
		v.subject[name] = *st
	}
	s.mu.Unlock()
	v.known = func(name string) []store.SchemaChange {
		if rows, ok := v.knownMemo[name]; ok {
			return rows
		}
		var rows []store.SchemaChange
		if c.hist != nil {
			rows, _ = c.hist.SchemaChanges(ctx, name)
		}
		v.knownMemo[name] = rows
		return rows
	}
	v.fetch = func(subject string, version int) (int, bool) {
		key := subject + "\x00" + strconv.Itoa(version)
		if id, ok := v.ids[key]; ok {
			return id, true
		}
		if v.reads <= 0 || c.schemas == nil || ctx.Err() != nil {
			return 0, false
		}
		v.reads--
		fetched, err := c.schemas.AnyVersion(ctx, subject, version)
		if err != nil {
			return 0, false // not there, or the registry does not answer: the record waits
		}
		v.ids[key] = fetched.ID
		return fetched.ID, true
	}
	return v
}

// takeSchemaBatch is what the reader hands the records to: those that match are written with the date of the topic, those
// that wait for the API are kept until its next reading, the others are counted foreign. A failure leaves everything as it was.
func (c *Cluster) takeSchemaBatch(ctx context.Context, b schemalog.Batch) error {
	h := &c.schemaHist
	h.settle.Lock()
	defer h.settle.Unlock()
	h.mu.Lock()
	queue := slices.Clone(h.pending)
	h.mu.Unlock()
	now := c.clk.Now().UnixMilli()
	for _, ch := range b.Changes {
		queue = append(queue, pendingChange{ch: ch, arrived: now})
	}
	return c.settleSchema(ctx, queue, b.Next)
}

// retrySchemaPending settles again the records that waited, after a pass of the collection.
func (c *Cluster) retrySchemaPending(ctx context.Context) {
	h := &c.schemaHist
	h.settle.Lock()
	defer h.settle.Unlock()
	h.mu.Lock()
	queue := slices.Clone(h.pending)
	reader := h.reader
	h.mu.Unlock()
	if len(queue) == 0 || reader == nil {
		return
	}
	if err := c.settleSchema(ctx, queue, -1); err != nil {
		c.log.Warn("schemas: the records of the topic could not be settled", "cluster", c.Cfg.ID, "err", err)
	}
}

// settleSchema judges a queue of records (the versions that are registered first: one that matches proves the topic is that of this
// registry), writes what is taken, and keeps what waits. next, when it is not -1, is the offset where the reader resumes.
// The caller holds h.settle: the queue it gives is the whole of what waits.
func (c *Cluster) settleSchema(ctx context.Context, queue []pendingChange, next int64) error {
	h := &c.schemaHist
	h.mu.Lock()
	proven := h.proven
	h.mu.Unlock()
	v := c.schemaViewNow(ctx, proven)
	var rows []store.SchemaChange
	var still []pendingChange
	var dirty []string
	foreigners := 0
	for _, second := range []bool{false, true} {
		for _, p := range queue {
			if (p.ch.Type != schemalog.TypeSchema || p.ch.Gone) != second {
				continue
			}
			verdict, out := v.judge(p)
			switch verdict {
			case vTake:
				rows = append(rows, out...)
				if p.ch.Type == schemalog.TypeSchema && !p.ch.Gone {
					v.proven = true
				}
			case vWait:
				if len(still) < pendingMax {
					still = append(still, p)
					if p.ch.Subject != "" {
						dirty = append(dirty, p.ch.Subject)
					}
					if p.ch.Type == schemalog.TypeSchema {
						v.schemasWaiting = true
					}
				} else {
					foreigners++
				}
			case vForeign:
				foreigners++
			}
		}
	}
	if c.hist != nil && len(rows) > 0 {
		if err := c.hist.PutSchemaSubjectStates(ctx, nil, rows, nil); err != nil {
			return err
		}
	}
	h.mu.Lock()
	h.pending, h.proven = still, v.proven
	h.foreign += foreigners
	foreignN := h.foreign
	h.mu.Unlock()
	c.schemaSt.markWaiting(c.clk.Now().UnixMilli(), c.hist != nil && c.hist.Suspended(), dirty...)
	pending := encodePending(still)
	c.updateFollow(ctx, func(f *store.SchemaFollow) {
		if next >= 0 {
			f.NextOffset = next
		}
		f.ForeignN, f.Proven, f.Pending = foreignN, v.proven, pending
	})
	return nil
}

// pendingWire is a record that waits, as it is kept in the base: without its text, which a restart does without (the
// summary of what changed in the version is then left to the reading that saw it).
type pendingWire struct {
	Type       string `json:"t"`
	Subject    string `json:"s,omitempty"`
	Version    int    `json:"v,omitempty"`
	ID         int    `json:"i,omitempty"`
	Deleted    bool   `json:"d,omitempty"`
	Gone       bool   `json:"g,omitempty"`
	Value      string `json:"l,omitempty"`
	UpTo       int    `json:"u,omitempty"`
	SchemaType string `json:"y,omitempty"`
	TimeMs     int64  `json:"m,omitempty"`
	CreatedMs  int64  `json:"c,omitempty"`
	Exact      bool   `json:"x,omitempty"`
	Offset     int64  `json:"o,omitempty"`
	Arrived    int64  `json:"a"`
}

func encodePending(ps []pendingChange) string {
	if len(ps) == 0 {
		return ""
	}
	out := make([]pendingWire, len(ps))
	for i, p := range ps {
		ch := p.ch
		out[i] = pendingWire{ch.Type, ch.Subject, ch.Version, ch.ID, ch.Deleted, ch.Gone, ch.Value, ch.UpTo, ch.SchemaType, ch.TimeMs, ch.CreatedMs, ch.Exact, ch.Offset, p.arrived}
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

func decodePending(raw string) []pendingChange {
	if raw == "" {
		return nil
	}
	var in []pendingWire
	if json.Unmarshal([]byte(raw), &in) != nil {
		return nil
	}
	out := make([]pendingChange, len(in))
	for i, w := range in {
		out[i] = pendingChange{ch: schemalog.Change{Type: w.Type, Subject: w.Subject, Version: w.Version, ID: w.ID, Deleted: w.Deleted, Gone: w.Gone, Value: w.Value,
			UpTo: w.UpTo, SchemaType: w.SchemaType, TimeMs: w.TimeMs, CreatedMs: w.CreatedMs, Exact: w.Exact, Offset: w.Offset}, arrived: w.Arrived}
	}
	return out
}

// schemaWake is the pace at which a record that waits for its subject may have the pass of the collection made early.
const schemaWake = 2 * time.Second

// schemaTopicDenied says that Kafka refused the reader the topic of the registry: a proof that Describe and Read are missing on it.
func (c *Cluster) schemaTopicDenied() bool {
	c.schemaHist.mu.Lock()
	rd := c.schemaHist.reader
	c.schemaHist.mu.Unlock()
	return rd != nil && rd.Status().State == schemalog.Denied
}
