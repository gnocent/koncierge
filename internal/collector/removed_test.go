package collector

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// forgetStream is a stream that tells the positions erased.
type forgetStream struct {
	*rewindStream
	forgets []offsetstream.Forgotten
	dropped uint64
}

func (s *forgetStream) ForgetsSince(seq uint64) ([]offsetstream.Forgotten, uint64) {
	var out []offsetstream.Forgotten
	for _, f := range s.forgets {
		if f.Seq > seq {
			out = append(out, f)
		}
	}
	return out, s.dropped
}

func removalRig(t *testing.T) (*rewindRig, *forgetStream) {
	t.Helper()
	r := newRewindRig(t, &live)
	fs := &forgetStream{rewindStream: r.fs}
	r.coll.mu.Lock()
	r.coll.stream = fs
	r.coll.mu.Unlock()
	return r, fs
}

func (r *rewindRig) removals() []store.Event { return about(r.journal(store.EvOffsetsRemoved), "app") }

// The positions erased by an action of Koncierge are its own: the event tells the audit entry, and is told once the
// action is over.
func TestErasedPositionsOfAnActionOfKonciergeAreItsOwn(t *testing.T) {
	r, fs := removalRig(t)
	r.steps(2)
	at := r.clk.Now()
	fs.forgets = []offsetstream.Forgotten{{Seq: 1, Group: "app", Topic: "clickstream", From: at, To: at, Partitions: 3, Held: 3, LastCommit: at.Add(-time.Hour)}}
	r.coll.WritingOffsets("app")
	r.steps(2)
	if got := r.removals(); len(got) != 0 {
		t.Fatalf("told while the action still writes: %+v", got)
	}
	changes := []map[string]any{{"group": "app", "topic": "clickstream", "partition": 0}}
	if err := r.st.Audit(r.ctx, "m.durand", "action.offsets.delete", "demo/app", map[string]any{"changes": changes}); err != nil {
		t.Fatal(err)
	}
	r.coll.DoneWritingOffsets("app")
	r.steps(2)
	got := r.removals()
	if len(got) != 1 {
		t.Fatalf("events: %+v", got)
	}
	var d struct {
		Cause   string `json:"cause"`
		By      string `json:"by"`
		AuditID int64  `json:"audit_id"`
	}
	if err := json.Unmarshal(got[0].Details, &d); err != nil {
		t.Fatal(err)
	}
	if d.Cause != "koncierge" || d.By != "koncierge" || d.AuditID == 0 {
		t.Errorf("details: %s", got[0].Details)
	}
	r.steps(2)
	if len(r.removals()) != 1 {
		t.Errorf("told twice: %+v", r.removals())
	}
}

// A rewind and an erasure to attribute make one reading of the audit trail, not two.
type countingAudits struct {
	AuditReader
	n atomic.Int32
}

func (a *countingAudits) AuditsOf(ctx context.Context, target string, limit int, before int64) ([]store.AuditEntry, error) {
	a.n.Add(1)
	return a.AuditReader.AuditsOf(ctx, target, limit, before)
}

func TestARewindAndAnErasureReadTheAuditTrailOnce(t *testing.T) {
	r, fs := removalRig(t)
	r.steps(2)
	at := r.clk.Now()
	fs.rewind("app", at, "clickstream", map[int32][2]int64{0: {1000, 40}, 1: {1000, 40}})
	fs.forgets = []offsetstream.Forgotten{{Seq: 1, Group: "app", Topic: "clickstream", From: at, To: at, Partitions: 1}}
	audits := &countingAudits{AuditReader: r.st}
	r.coll.SetAudits(audits)
	r.clk.Advance(time.Minute)
	topo := *r.coll.Latest().Topology
	topo.At = r.clk.Now().UnixMilli()
	rewinds, removals, done := r.coll.rewindsAndRemovals(&topo)
	done()
	if len(rewinds) != 1 || len(removals) != 1 {
		t.Fatalf("rewinds %+v removals %+v", rewinds, removals)
	}
	if n := audits.n.Load(); n != 1 {
		t.Errorf("%d readings of the audit trail", n)
	}
}

func topoWith(retention string, members map[string][]int32) *source.Topology {
	t := &source.Topology{Topics: []source.Topic{{Name: "t"}}, Brokers: []source.Broker{{ID: 1, Config: map[string]string{}}}}
	if retention != "" {
		t.Brokers[0].Config[offsetsRetentionKey] = retention
	}
	t.Groups = []source.Group{{Name: "g", State: "Stable"}}
	if members != nil {
		t.Groups[0].Members = []source.Member{{ID: "m", Assigned: members}}
	}
	return t
}

// The cause is the first that is proved, in the order of the plan; the retention proves an expiry only with a last
// commit as old as itself.
func TestTheCauseOfAnErasureIsTheFirstProved(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	week := 7 * 24 * time.Hour
	f := func(held, parts int, last time.Duration) offsetstream.Forgotten {
		fg := offsetstream.Forgotten{Group: "g", Topic: "t", From: now, To: now, Partitions: parts, Held: held}
		if held > 0 {
			fg.LastCommit = now.Add(-last)
		}
		return fg
	}
	work := func(topo *source.Topology, proven bool) removalWork {
		return removalWork{topo: topo, retention: offsetsRetention(topo), proven: proven, since: now.Add(-2 * week)}
	}
	// goneWork: the group is no longer listed; the watch kept the date it was first seen empty, ago before now.
	goneWork := func(topo *source.Topology, now time.Time, ago time.Duration, ok bool) removalWork {
		topo.Groups = nil
		w := work(topo, true)
		w.emptySince = func(string) (time.Time, bool) { return now.Add(-ago), ok }
		return w
	}
	audit := store.AuditEntry{ID: 7, Ts: now.UnixMilli(), Actor: "a", Action: "action.failed.group.delete",
		Details: []byte(`{"changes":[{"group":"g","topic":"t","partition":0}]}`)}
	cases := []struct {
		name    string
		d       removalDue
		w       removalWork
		entries []store.AuditEntry
		read    bool
		want    string
	}{
		{"topic gone", removalDue{f: f(3, 3, 8*24*time.Hour), gone: true}, work(topoWith("10080", nil), true), []store.AuditEntry{audit}, true, "topic_deleted"},
		{"topic not listed", removalDue{f: func() offsetstream.Forgotten { x := f(3, 3, time.Hour); x.Topic = "x"; return x }()}, work(topoWith("10080", nil), true), nil, true, "unknown"}, // a topic never seen deleted is not said deleted
		{"action, even failed", removalDue{f: f(3, 3, time.Hour)}, work(topoWith("10080", nil), true), []store.AuditEntry{audit}, true, "koncierge"},
		{"expired, held", removalDue{f: f(3, 3, 8*24*time.Hour)}, work(topoWith("10080", nil), true), nil, true, "expired"},
		{"committed yesterday", removalDue{f: f(3, 3, 24*time.Hour)}, work(topoWith("10080", nil), true), nil, true, "outside"},
		{"never held, old stream", removalDue{f: f(0, 3, 0)}, work(topoWith("10080", nil), true), nil, true, "expired"},
		{"never held, stream with a gap", removalDue{f: f(0, 3, 0)}, work(topoWith("10080", nil), false), nil, true, "unknown"},
		{"never held, young stream", removalDue{f: f(0, 3, 0)}, removalWork{topo: topoWith("10080", nil), retention: week, proven: true, since: now.Add(-time.Hour)}, nil, true, "unknown"},
		{"never held, stream that dropped a group", removalDue{f: f(0, 3, 0)}, func() removalWork { w := work(topoWith("10080", nil), true); w.proven = false; return w }(), nil, true, "unknown"},
		{"never held, group the stream does not follow", removalDue{f: f(0, 3, 0), untracked: true}, work(topoWith("10080", nil), true), nil, true, "unknown"},
		{"group gone, empty for eight days when last seen", removalDue{f: f(3, 3, 8*24*time.Hour)}, goneWork(topoWith("10080", nil), now, 8*24*time.Hour, true), nil, true, "expired"},
		{"group gone, empty for a day when last seen", removalDue{f: f(3, 3, 8*24*time.Hour)}, goneWork(topoWith("10080", nil), now, 24*time.Hour, true), nil, true, "unknown"},
		{"group gone, never seen empty", removalDue{f: f(3, 3, 8*24*time.Hour)}, goneWork(topoWith("10080", nil), now, 0, false), nil, true, "unknown"},
		{"a member reads it", removalDue{f: f(3, 3, 8*24*time.Hour)}, work(topoWith("10080", map[string][]int32{"t": {0}}), true), nil, true, "unknown"},
		{"retention unknown", removalDue{f: f(3, 3, 8*24*time.Hour)}, work(topoWith("", nil), true), nil, true, "unknown"},
		{"audit not read", removalDue{f: f(3, 3, 8*24*time.Hour)}, work(topoWith("10080", nil), true), nil, false, "unknown"},
		{"audit not read, topic gone", removalDue{f: f(3, 3, time.Hour), gone: true}, work(topoWith("10080", nil), true), nil, false, "topic_deleted"},
	}
	for _, c := range cases {
		if got, _, _ := removalCause(c.d, withActs(c.w, c.entries), c.entries, c.read); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// Two topics of one instant and cause are one event; another cause is another; the totals follow.
func TestErasuresOfOneInstantAndCauseAreOneEvent(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	topo := &source.Topology{Topics: []source.Topic{{Name: "a"}, {Name: "b"}}}
	w := removalWork{topo: topo, overflow: true, list: []removalDue{
		{f: offsetstream.Forgotten{Group: "g", Topic: "a", From: now, To: now, Partitions: 2, Whole: true}, gone: true},
		{f: offsetstream.Forgotten{Group: "g", Topic: "b", From: now.Add(200 * time.Millisecond), To: now.Add(300 * time.Millisecond), Partitions: 1}, gone: true},
		{f: offsetstream.Forgotten{Group: "g", Topic: "a", From: now.Add(time.Hour), To: now.Add(time.Hour), Partitions: 4}, gone: true},
	}}
	got := (&Cluster{}).removalsOf(w, nil, false)
	if len(got) != 2 || len(got[0].Topics) != 2 || !got[0].Whole || !got[0].AtLeast || got[0].At != now.UnixMilli() || got[1].Topics[0].Partitions != 4 {
		t.Fatalf("%+v", got)
	}
}

// Kafka counts the retention of an empty group from the moment it became empty, not from its last commit: a group
// empty for a day whose last commit is old is not expired; the date that proves it is the one the captures give.
func TestAnEmptyGroupExpiresFromTheMomentItBecameEmpty(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	week := 7 * 24 * time.Hour
	topo := topoWith("10080", nil)
	topo.Groups = []source.Group{{Name: "g", State: stateEmpty}}
	d := removalDue{f: offsetstream.Forgotten{Group: "g", Topic: "t", From: now, To: now, Partitions: 3, Held: 3, LastCommit: now.Add(-30 * 24 * time.Hour)}}
	since := func(ago time.Duration, ok bool) func(string) (time.Time, bool) {
		return func(string) (time.Time, bool) { return now.Add(-ago), ok }
	}
	for _, c := range []struct {
		name  string
		since func(string) (time.Time, bool)
		want  string
	}{
		{"empty for a day, old commit", since(24*time.Hour, true), "unknown"},
		{"empty for eight days", since(8*week/7, true), "expired"},
		{"history does not know", since(0, false), "unknown"},
		{"no history", nil, "unknown"},
	} {
		w := removalWork{topo: topo, retention: offsetsRetention(topo), proven: true, since: now.Add(-2 * week), emptySince: c.since}
		if got, _, _ := removalCause(d, w, nil, true); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// the watch gives the first capture that saw the group empty, and nothing once it has members
	var rw rebalanceWatch
	rw.observe(&source.Topology{At: 1000, Groups: []source.Group{{Name: "g", Type: "classic", State: stateEmpty}}})
	rw.observe(&source.Topology{At: 2000, Groups: []source.Group{{Name: "g", Type: "classic", State: stateEmpty}}})
	if at, ok := rw.emptySince("g"); !ok || at.UnixMilli() != 1000 {
		t.Errorf("emptySince = %v %v, want 1000", at, ok)
	}
	rw.observe(&source.Topology{At: 3000, Groups: []source.Group{{Name: "g", Type: "classic", State: "Stable"}}})
	if _, ok := rw.emptySince("g"); ok {
		t.Error("emptySince of a group with members")
	}
}

// A group that Kafka forgot (its positions all expired) is no longer in the list at the next capture: the date it was
// empty since is the one the watch kept when it left, and only a group that was seen empty keeps one.
func TestAGroupThatLeftTheListKeepsItsEmptySince(t *testing.T) {
	var rw rebalanceWatch
	empty := source.Group{Name: "g", Type: "classic", State: stateEmpty}
	rw.observe(&source.Topology{At: 1000, Groups: []source.Group{empty, {Name: "h", Type: "classic", State: "Stable"}}})
	rw.observe(&source.Topology{At: 2000, Groups: []source.Group{empty, {Name: "h", Type: "classic", State: "Stable"}}})
	rw.observe(&source.Topology{At: 3000})
	if at, ok := rw.emptySince("g"); !ok || at.UnixMilli() != 1000 {
		t.Errorf("emptySince of the group gone = %v %v, want 1000", at, ok)
	}
	if _, ok := rw.emptySince("h"); ok {
		t.Error("a group that had members when it left has no empty date")
	}
	rw.observe(&source.Topology{At: 4000, Groups: []source.Group{{Name: "g", Type: "classic", State: "Stable"}}})
	if _, ok := rw.emptySince("g"); ok {
		t.Error("the group is back with members")
	}
	rw.observe(&source.Topology{At: 5000})
	rw.observe(&source.Topology{At: 5000 + goneFor + 1})
	if _, ok := rw.emptySince("g"); ok {
		t.Error("kept for ever")
	}
}

// A fall of the end of the log makes a topic recreated for the rewinds, not deleted for the erasures; a topic that
// leaves the list, or changes its identifier, is.
func TestOnlyADisappearedOrRenewedTopicIsDeleted(t *testing.T) {
	r, _ := removalRig(t)
	r.steps(2)
	take := func(topics ...source.Topic) {
		topo := *r.coll.Latest().Topology
		topo.Topics = topics
		topo.At = r.clk.Now().UnixMilli()
		_, _, done := r.coll.rewindsAndRemovals(&topo)
		done()
	}
	deleted := func(name string) bool {
		r.coll.rw.mu.Lock()
		defer r.coll.rw.mu.Unlock()
		return r.coll.rw.deletedAt(name)
	}
	take(source.Topic{Name: "a", ID: "1"}, source.Topic{Name: "b", ID: "1"}, source.Topic{Name: "c", ID: "1"})
	r.coll.rw.mu.Lock()
	r.coll.rw.noteRecreated("c", r.clk.Now().UnixMilli()) // the end of its log fell
	r.coll.rw.mu.Unlock()
	r.clk.Advance(time.Minute)
	take(source.Topic{Name: "a", ID: "2"}, source.Topic{Name: "c", ID: "1"}) // a: renewed, b: gone
	if !deleted("a") || !deleted("b") || deleted("c") || deleted("never-seen") {
		t.Errorf("deleted: a %v b %v c %v", deleted("a"), deleted("b"), deleted("c"))
	}
}

// withActs decodes the audit trail the way removalsOf does, for the tests that call removalCause directly.
func withActs(w removalWork, entries []store.AuditEntry) removalWork {
	w.acts = erasures(entries)
	return w
}
