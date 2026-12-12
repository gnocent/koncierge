package collector

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// rewindSim gives the group "app" the commits the test says on the partitions of clickstream, over
// the simulator: absent from the map, a partition is not committed. fail is a coordinator that does
// not answer for the group; topicID the identifier of the topic; shrinkEnds an end offset that went down.
type rewindSim struct {
	source.Source
	mu         sync.Mutex
	commit     map[int32]int64
	fail       bool
	topicID    string
	shrinkEnds bool
}

func (s *rewindSim) set(f func(s *rewindSim)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

func (s *rewindSim) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range topo.Topics {
		if topo.Topics[i].Name == "clickstream" {
			topo.Topics[i].ID = s.topicID
		}
	}
	return topo, nil
}

func (s *rewindSim) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shrinkEnds {
		for p, e := range o.End["clickstream"] {
			o.End["clickstream"][p] = e / 2
		}
	}
	if s.fail {
		delete(o.Commits, "app")
		o.GroupErrors = map[string]string{"app": "coordinator not available"}
		return o, nil
	}
	o.Commits["app"] = map[string]map[int32]int64{"clickstream": maps.Clone(s.commit)}
	return o, nil
}

// rewindStream is a stream that tells the commits that went back.
type rewindStream struct {
	*fakeStream
	rewinds []offsetstream.Rewind
}

func (s *rewindStream) RewindsSince(seq uint64) []offsetstream.Rewind {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []offsetstream.Rewind
	for _, r := range s.rewinds {
		if r.Seq > seq {
			out = append(out, r)
		}
	}
	return out
}

// rewind adds the commits that put partitions back (partition -> old, new), all dated at.
func (s *rewindStream) rewind(group string, at time.Time, topic string, parts map[int32][2]int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range slices.Sorted(maps.Keys(parts)) {
		s.rewinds = append(s.rewinds, offsetstream.Rewind{Seq: uint64(len(s.rewinds) + 1), Group: group, Topic: topic, Partition: p,
			Old: parts[p][0], New: parts[p][1], At: at})
	}
}

type rewindRig struct {
	*rig
	src *rewindSim
	fs  *rewindStream
	st  *store.Store
}

// newRewindRig is a collector over the simulator, with the group "app" committed at 1000 on the
// partitions 0 to 2 of clickstream, a stream in the state given (nil: none) and the audit trail.
func newRewindRig(t *testing.T, stream *offsetstream.State) *rewindRig {
	t.Helper()
	r := newRig(t)
	src := &rewindSim{Source: r.sim, commit: map[int32]int64{0: 1000, 1: 1000, 2: 1000}, topicID: "id-1"}
	opts := Options{Clock: r.clk}
	rr := &rewindRig{rig: r, src: src}
	if stream != nil {
		rr.fs = &rewindStream{fakeStream: newFakeStream(*stream)}
		opts.OffsetStream = rr.fs
	}
	r.coll = New(r.cfg, src, r.hist, opts)
	st, err := store.Open(r.ctx, t.TempDir(), r.clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rr.st = st
	r.coll.SetAudits(st)
	return rr
}

// step is a capture of the topology and two samples of the offsets, 30 s in all.
func (r *rewindRig) step() {
	r.t.Helper()
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectOffsets(r.ctx)
	r.clk.Advance(15 * time.Second)
	r.coll.CollectOffsets(r.ctx)
	r.clk.Advance(15 * time.Second)
}

func (r *rewindRig) steps(n int) {
	for range n {
		r.step()
	}
}

// commits changes what the group has committed.
func (r *rewindRig) commits(m map[int32]int64) { r.src.set(func(s *rewindSim) { s.commit = m }) }

// rewound is the details of the event, read.
type rewound struct {
	Partitions []struct {
		Topic     string
		Partition int32
		Old, New  int64
	}
	PartitionsTotal int `json:"partitions_total"`
	Messages        int64
	By              string
	AuditID         int64 `json:"audit_id"`
}

func (r *rewindRig) rewinds() []store.Event { return about(r.journal(store.EvOffsetsRewound), "app") }

func detailsOf(t *testing.T, e store.Event) rewound {
	t.Helper()
	var d rewound
	if err := json.Unmarshal(e.Details, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

var live = offsetstream.Live

// A commit that the stream reads below the one it held is one event of the group, dated at the commit,
// with the partitions, the messages to read again and the author: nobody it knows, so outside.
func TestARewindReadInTheStreamIsOneEventFromOutside(t *testing.T) {
	r := newRewindRig(t, &live)
	r.steps(2)
	at := r.clk.Now().Add(-20 * time.Second)
	r.fs.rewind("app", at, "clickstream", map[int32][2]int64{0: {1000, 40}, 1: {1000, 40}, 2: {1000, 995}})
	r.steps(3)
	got := r.rewinds()
	if len(got) != 1 {
		t.Fatalf("events: %+v", got)
	}
	d := detailsOf(t, got[0])
	if got[0].TsHi != at.UnixMilli() || got[0].TsLo != 0 || got[0].Severity != store.SevWarn {
		t.Errorf("event: %+v", got[0])
	}
	if d.By != "outside" || d.AuditID != 0 || d.Messages != 960+960+5 || d.PartitionsTotal != 3 || len(d.Partitions) != 3 ||
		d.Partitions[0].Topic != "clickstream" || d.Partitions[0].Old != 1000 || d.Partitions[0].New != 40 {
		t.Errorf("details: %s", got[0].Details)
	}
}

// A reset by Koncierge writes its audit entry with the offsets it set: the rewind that holds those
// offsets for those partitions, near the entry, is by Koncierge, with the link of the entry. Other
// offsets, an entry too old or an action that is not on the offsets are no proof.
func TestARewindMatchingAnAuditEntryIsByKoncierge(t *testing.T) {
	change := func(p int32, to int64) map[string]any {
		return map[string]any{"group": "app", "topic": "clickstream", "partition": p, "old": 1000, "new": to}
	}
	cases := []struct {
		name    string
		action  string
		age     time.Duration // between the audit entry and the rewind
		changes []map[string]any
		by      string
	}{
		{"the reset", "action.offsets.reset", 0, []map[string]any{change(0, 40), change(1, 40)}, "koncierge"},
		{"an alignment 100 s before", "action.offsets.align", 100 * time.Second, []map[string]any{change(0, 40), change(1, 40)}, "koncierge"},
		{"other offsets", "action.offsets.reset", 0, []map[string]any{change(0, 40), change(1, 41)}, "outside"},
		{"a partition missing", "action.offsets.reset", 0, []map[string]any{change(0, 40)}, "outside"},
		{"an entry five minutes before", "action.offsets.reset", 5 * time.Minute, []map[string]any{change(0, 40), change(1, 40)}, "outside"},
		{"another action", "action.topic.config", 0, []map[string]any{change(0, 40), change(1, 40)}, "outside"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRewindRig(t, &live)
			r.steps(2)
			// The entry is written, and the rewind dated age after it, read a little later.
			entryAt := r.clk.Now()
			if err := r.st.Audit(r.ctx, "m.durand", tc.action, "demo/app", map[string]any{"changes": tc.changes}); err != nil {
				t.Fatal(err)
			}
			r.clk.Advance(tc.age + 20*time.Second)
			at := entryAt.Add(tc.age)
			r.fs.rewind("app", at, "clickstream", map[int32][2]int64{0: {1000, 40}, 1: {1000, 40}})
			r.steps(2)
			got := r.rewinds()
			if len(got) != 1 {
				t.Fatalf("events: %+v", got)
			}
			d := detailsOf(t, got[0])
			if d.By != tc.by {
				t.Fatalf("by %q, want %q: %s", d.By, tc.by, got[0].Details)
			}
			if tc.by == "koncierge" && (d.AuditID == 0 || got[0].Severity != store.SevInfo) {
				t.Errorf("the link of the audit entry and info: %s %s", got[0].Severity, got[0].Details)
			}
			if tc.by == "outside" && (d.AuditID != 0 || got[0].Severity != store.SevWarn) {
				t.Errorf("outside is a warning without a link: %s %s", got[0].Severity, got[0].Details)
			}
		})
	}
}

// While the stream starts it tells nothing: what it read does not stand for all that was written. A rewind it
// read in that state is not told, once it is live either.
func TestNothingIsToldWhileTheStreamStarts(t *testing.T) {
	starting := offsetstream.Starting
	r := newRewindRig(t, &starting)
	r.steps(2)
	r.fs.rewind("app", r.clk.Now().Add(-20*time.Second), "clickstream", map[int32][2]int64{0: {1000, 40}})
	r.steps(2)
	r.fs.setState(offsetstream.Live)
	r.steps(3)
	if got := r.rewinds(); len(got) != 0 {
		t.Fatalf("told while it started: %+v", got)
	}
}

// The captures tell a rewind that no stream tells, from two samples that both hold the partition.
func TestTheCapturesTellARewindWithoutTheStream(t *testing.T) {
	r := newRewindRig(t, nil)
	r.steps(2)
	before := r.clk.Now()
	r.commits(map[int32]int64{0: 40, 1: 1000, 2: 995})
	r.steps(3)
	got := r.rewinds()
	if len(got) != 1 {
		t.Fatalf("events: %+v", got)
	}
	d := detailsOf(t, got[0])
	if d.By != "outside" || d.Messages != 960+5 || len(d.Partitions) != 2 || d.Partitions[0].Partition != 0 || d.Partitions[1].New != 995 {
		t.Errorf("details: %s", got[0].Details)
	}
	if got[0].TsLo == 0 || got[0].TsLo > before.UnixMilli()+15_000 || got[0].TsHi <= got[0].TsLo {
		t.Errorf("bounds of the two samples: %d %d (at %d)", got[0].TsLo, got[0].TsHi, before.UnixMilli())
	}
	// Told once: the same positions, read again, say no more.
	r.steps(3)
	if got := r.rewinds(); len(got) != 1 {
		t.Errorf("told again: %+v", got)
	}
}

// The stream and the captures see the same rewind: one event, whichever tells it. While the stream covers
// the captures, it is the stream; when it is live again only, the captures come first and the stream's
// is the one left out.
func TestTheStreamAndTheCapturesTellARewindOnce(t *testing.T) {
	t.Run("the stream covers the captures", func(t *testing.T) {
		r := newRewindRig(t, &live)
		r.steps(2)
		at := r.clk.Now().Add(-20 * time.Second)
		r.commits(map[int32]int64{0: 40, 1: 40, 2: 1000})
		r.fs.rewind("app", at, "clickstream", map[int32][2]int64{0: {1000, 40}, 1: {1000, 40}})
		r.steps(6)
		got := r.rewinds()
		if len(got) != 1 {
			t.Fatalf("events: %+v", got)
		}
		if got[0].TsHi != at.UnixMilli() || got[0].TsLo != 0 {
			t.Errorf("the stream is the one that tells it: %+v", got[0])
		}
	})
	t.Run("the stream is live again", func(t *testing.T) {
		failing := offsetstream.Failing
		r := newRewindRig(t, &failing)
		r.steps(2)
		at := r.clk.Now()
		r.commits(map[int32]int64{0: 40, 1: 40, 2: 1000})
		r.steps(3) // the captures tell it
		if got := r.rewinds(); len(got) != 1 {
			t.Fatalf("told by the captures: %+v", got)
		}
		r.fs.setState(offsetstream.Live)
		r.fs.rewind("app", at, "clickstream", map[int32][2]int64{0: {1000, 40}, 1: {1000, 40}}) // read late
		r.steps(6)
		if got := r.rewinds(); len(got) != 1 {
			t.Fatalf("events: %+v", got)
		}
	})
	t.Run("the stream did not hold the partition", func(t *testing.T) {
		// The first commit it read of a partition is nothing to compare with: it tells no rewind, the captures do.
		r := newRewindRig(t, &live)
		r.steps(2)
		r.commits(map[int32]int64{0: 40, 1: 1000, 2: 1000})
		r.steps(5)
		if got := r.rewinds(); len(got) != 1 {
			t.Fatalf("events: %+v", got)
		}
	})
}

// A partition that one of the two samples does not have is no rewind: the coordinator did not answer
// for the group, the position expired or was deleted and a commit starts it again lower.
func TestAPartitionAbsentFromACaptureIsNoRewind(t *testing.T) {
	t.Run("the group did not answer", func(t *testing.T) {
		r := newRewindRig(t, nil)
		r.steps(2)
		r.src.set(func(s *rewindSim) { s.fail = true })
		r.commits(map[int32]int64{0: 40, 1: 40, 2: 40}) // what a sample would say, had it been read
		r.steps(2)
		r.src.set(func(s *rewindSim) { s.fail = false })
		r.steps(4)
		if got := r.rewinds(); len(got) != 0 {
			t.Fatalf("told: %+v", got)
		}
	})
	t.Run("the position expired", func(t *testing.T) {
		r := newRewindRig(t, nil)
		r.steps(2)
		r.commits(map[int32]int64{1: 1000, 2: 1000}) // the partition 0 is gone
		r.steps(2)
		r.commits(map[int32]int64{0: 10, 1: 1000, 2: 1000}) // and committed again, lower
		r.steps(4)
		if got := r.rewinds(); len(got) != 0 {
			t.Fatalf("told: %+v", got)
		}
	})
	t.Run("a partial answer", func(t *testing.T) {
		// The answer holds the partitions 1 and 2 only, the 0 is missing; the 1 is lower: the 1 alone is a rewind.
		r := newRewindRig(t, nil)
		r.steps(2)
		r.commits(map[int32]int64{1: 10, 2: 1000})
		r.steps(4)
		got := r.rewinds()
		if len(got) != 1 {
			t.Fatalf("events: %+v", got)
		}
		if d := detailsOf(t, got[0]); len(d.Partitions) != 1 || d.Partitions[0].Partition != 1 {
			t.Errorf("only what both samples hold: %s", got[0].Details)
		}
	})
}

// A topic deleted and created again is no rewind: the identifier changed, or its end offset went down
// (the identifier alone misses a topic recreated between two topologies). Told by the stream or by the captures.
func TestARecreatedTopicIsNoRewind(t *testing.T) {
	t.Run("the identifier changed", func(t *testing.T) {
		r := newRewindRig(t, nil)
		r.steps(2)
		r.src.set(func(s *rewindSim) { s.topicID = "id-2" })
		r.commits(map[int32]int64{0: 10, 1: 10, 2: 10})
		r.steps(5)
		if got := r.rewinds(); len(got) != 0 {
			t.Fatalf("told: %+v", got)
		}
	})
	t.Run("the end went down", func(t *testing.T) {
		r := newRewindRig(t, nil)
		r.steps(2)
		r.src.set(func(s *rewindSim) { s.shrinkEnds = true })
		r.commits(map[int32]int64{0: 10, 1: 10, 2: 10})
		r.steps(5)
		if got := r.rewinds(); len(got) != 0 {
			t.Fatalf("told: %+v", got)
		}
	})
	t.Run("read in the stream", func(t *testing.T) {
		r := newRewindRig(t, &live)
		r.steps(2)
		r.src.set(func(s *rewindSim) { s.topicID = "id-2" })
		r.steps(1)
		r.fs.rewind("app", r.clk.Now().Add(-20*time.Second), "clickstream", map[int32][2]int64{0: {1000, 10}})
		r.steps(3)
		if got := r.rewinds(); len(got) != 0 {
			t.Fatalf("told: %+v", got)
		}
	})
}
