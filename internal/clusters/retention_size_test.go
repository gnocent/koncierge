package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// sizeLag is a pair of rt that keeps a limit in bytes, whose age is known and far from its retention.
func sizeLag(group string, lag int64, roomS float64) diag.GroupLag {
	hour := int64(3_600_000)
	return diag.GroupLag{Group: group, Topic: "rt", Lag: lag, Retention: 100 * hour, BytesToo: true, RoomS: roomS, Behind: &diag.Behind{Lo: hour, Hi: hour, Est: hour}}
}

func (r *rig) project(to int64, lags []diag.GroupLag) {
	r.t.Helper()
	r.c.projectRetention(r.ctx, &view{Live: true, At: to * 1000, Topology: r.c.coll.Latest().Topology}, lags)
}

// A pair that keeps a limit in bytes is projected whatever its age says, and is judged again at each cycle: two cycles in
// a row give the same mark, and the resumption of the group clears it.
func TestAPairWithALimitInBytesIsProjectedAndTheMarkFollowsTheCorridor(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	for cycle := range 2 {
		lags := []diag.GroupLag{sizeLag("rg", 10, 0)}
		r.project(to, lags)
		l := lags[0]
		if !l.Projected || l.Next == nil || l.Next.Topic != "rt" || !near(l.Next.At, to+1800) || l.NextFrom != to*1000 {
			t.Fatalf("cycle %d: %+v", cycle, l)
		}
		if !diag.AtRisk(l) || diag.AtRiskByAge(l) {
			t.Fatalf("cycle %d: at risk by the projection alone", cycle)
		}
	}
	// The group resumes: the corridor projects nothing, and the mark of the last cycle is not carried over.
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retFaster)
	r.c.retention.mu.Lock()
	r.c.retention.by = nil
	r.c.retention.mu.Unlock()
	lags := []diag.GroupLag{sizeLag("rg", 10, 0)}
	lags[0].Projected, lags[0].Next, lags[0].NextFrom = true, &diag.Deadline{Topic: "rt", At: 1}, 1
	r.project(to, lags)
	if l := lags[0]; l.Projected || l.Next != nil || l.NextFrom != 0 {
		t.Errorf("resumed: %+v", l)
	}
}

// A compacted pair, a pair that is lost and a pair with a retention by time and a known age are not projected.
func TestPairsThatAreNotProjected(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	lags := []diag.GroupLag{sizeLag("rg", 10, 0), sizeLag("rg", 10, 0), sizeLag("rg", 10, 0)}
	lags[0].Compacted = true
	lags[1].Lost = true
	lags[2].BytesToo = false // by time, with a closed age: the count by age says all
	r.project(to, lags)
	for i, l := range lags {
		if l.Projected || l.Next != nil {
			t.Errorf("pair %d marked: %+v", i, l)
		}
	}
}

// Past the bound of 50, the groups nearest to the purge go first, then those whose room is not known, then the most behind.
func TestTheGroupsNearestToThePurgeAreProjectedFirst(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	lags := []diag.GroupLag{sizeLag("rg", 1, 30), sizeLag("rg-far", 1, 90_000)}
	for i := range retentionProjected + 9 {
		name := fmt.Sprintf("extra-%03d", i)
		if err := r.sim.CreateGroup(sim.GroupSpec{Name: name, Topics: []string{"rt"}, Behaviour: sim.Stopped, Lag: 20}); err != nil {
			t.Fatal(err)
		}
		lags = append(lags, sizeLag(name, 1000+int64(i), 0))
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	r.project(to, lags)
	r.c.retention.mu.Lock()
	read, near := len(r.c.retention.by), r.c.retention.by["rg"] != nil
	_, far := r.c.retention.by["rg-far"]
	r.c.retention.mu.Unlock()
	if read != retentionProjected || !near || !far {
		t.Errorf("%d read (bound %d), the nearest to the purge %v, the second %v", read, retentionProjected, near, far)
	}
	// rg-far has a room, so it comes before the 59 unknown ones: the least behind of those is out.
	last := fmt.Sprintf("extra-%03d", 0)
	r.c.retention.mu.Lock()
	_, in := r.c.retention.by[last]
	r.c.retention.mu.Unlock()
	if in {
		t.Errorf("%s, the least behind of the unknown rooms, is read", last)
	}
}

// sizeRig is retRig with a limit in bytes on rt and its own config; rg has stopped on it.
func sizeRig(t *testing.T, cfg map[string]string, topics ...string) (*rig, int64) {
	t.Helper()
	r := newRig(t)
	for _, name := range topics {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: name, Partitions: 1, RF: 3, Messages: 1000, RetentionBytes: 1, Config: cfg}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "rg", Topics: topics, Behaviour: sim.Stopped, Lag: 10}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	return r, r.c.coll.Latest().Topology.At / 1000
}

// The purge by size, in half an hour, is the same delay in the problem, on the sheet of the group, in the list of the groups
// and in the list of the topics, whether the time retention is the default or none.
func TestThePurgeBySizeIsTheSameDelayOnEveryPage(t *testing.T) {
	for name, cfg := range map[string]map[string]string{"default": nil, "no time limit": {"retention.ms": "-1"}} {
		t.Run(name, func(t *testing.T) {
			r, to := sizeRig(t, cfg, "rt")
			r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
			if _, _, _, err := r.c.issuesNow(r.ctx); err != nil { // the cycle calculates, the pages read
				t.Fatal(err)
			}
			var issues struct {
				Items []diag.Issue `json:"items"`
			}
			r.get("/api/v1/clusters/demo/issues", &issues)
			var next *diag.Deadline
			for _, iss := range issues.Items {
				for _, it := range iss.Items {
					if iss.Kind == diag.KindRetentionRisk && it.Name == "rg" {
						next = it.Next
					}
				}
			}
			if next == nil || !near(next.At, to+1800) {
				t.Fatalf("the problem: %+v", next)
			}
			var sheet struct {
				Summary struct {
					Left *diag.RetentionLeftOut `json:"retention_left"`
				} `json:"summary"`
			}
			r.get("/api/v1/clusters/demo/groups/rg", &sheet)
			var groups struct {
				Items []groupOut `json:"items"`
			}
			r.get("/api/v1/clusters/demo/groups?q=rg", &groups)
			var topics struct {
				Items []topicOut `json:"items"`
			}
			r.get("/api/v1/clusters/demo/topics?q=rt", &topics)
			var listed *diag.RetentionLeftOut
			for _, g := range groups.Items {
				if g.Name == "rg" {
					listed = g.RetentionLeft
				}
			}
			var erased *int64
			for _, tp := range topics.Items {
				if tp.Name == "rt" {
					erased = tp.ErasedInMs
				}
			}
			want := next.At - to*1000
			for page, left := range map[string]*diag.RetentionLeftOut{"sheet": sheet.Summary.Left, "list": listed} {
				if left == nil || left.Ms == nil || left.Basis != diag.BasisSize || left.Topic != "rt" || *left.Ms != want {
					t.Errorf("%s: %+v, want %d ms by size", page, left, want)
				}
			}
			if erased == nil || *erased != want {
				t.Errorf("topics: %v, want %d", erased, want)
			}
		})
	}
}

// A group caught on a topic and at ease on another marks the first only.
func TestAGroupCaughtOnOneTopicDoesNotMarkTheOther(t *testing.T) {
	r, to := sizeRig(t, nil, "rt", "rt2")
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	r.seedRetention("rt2", "rg", 0, to-24*3600, to, retFaster)
	lags := []diag.GroupLag{sizeLag("rg", 10, 0), sizeLag("rg", 10, 0)}
	lags[1].Topic = "rt2"
	r.project(to, lags)
	if !lags[0].Projected || lags[1].Projected || lags[1].Next != nil {
		t.Errorf("rt %+v, rt2 %+v", lags[0], lags[1])
	}
}

// Only the cycle of the alerts calculates: the input, the problems and the index of the advice read the memory, which a calculation
// would fill, and a page of a topic calculates the groups of its topic alone.
func TestOnlyTheCycleAndTheOwnPageCalculateTheProjection(t *testing.T) {
	r, to := sizeRig(t, nil, "rt")
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	held := func() int {
		r.c.retention.mu.Lock()
		defer r.c.retention.mu.Unlock()
		return len(r.c.retention.by)
	}
	in, err := r.c.input(r.ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.c.viewIssues(r.ctx, v); err != nil {
		t.Fatal(err)
	}
	h := &handlers{s: r.server, reg: r.reg}
	if _, err := h.adviceIndex(r.ctx, r.c, v); err != nil {
		t.Fatal(err)
	}
	if n := held(); n != 0 {
		t.Fatalf("%d groups calculated outside the cycle", n)
	}
	for _, l := range in.Lags {
		if l.Projected {
			t.Errorf("marked with an empty memory: %+v", l)
		}
	}
	// The page of the topic calculates its group, and the others are left.
	var page struct{}
	r.get("/api/v1/clusters/demo/topics/rt", &page)
	if n := held(); n != 1 {
		t.Errorf("%d groups calculated by the page of the topic, 1 expected (rg)", n)
	}
}

// The memory is read without waiting for a calculation under way, and only while it is young and its catch has not come.
func TestTheMemoryIsReadWithoutWaitingAndOnlyWhileFresh(t *testing.T) {
	r, to := sizeRig(t, nil, "rt")
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: to * 1000, Topology: snap.Topology}
	r.project(to, []diag.GroupLag{sizeLag("rg", 10, 0)}) // kept
	r.c.retention.mu.Lock()
	e := r.c.retention.by["rg"]
	r.c.retention.mu.Unlock()
	e.mu.Lock() // a calculation is under way
	defer e.mu.Unlock()
	read := func(at int64) diag.GroupLag {
		lags := []diag.GroupLag{sizeLag("rg", 10, 0)}
		done := make(chan struct{})
		go func() {
			defer close(done)
			w := *v
			w.At = at * 1000
			r.c.readRetention(&w, lags)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the read waits for the calculation")
		}
		return lags[0]
	}
	if l := read(to + 400); !l.Projected || l.Next == nil { // older than the 300 s of the cycle, younger than 600
		t.Errorf("at 400 s: %+v", l)
	}
	if l := read(to + 700); l.Projected || l.Next != nil {
		t.Errorf("at 700 s: %+v", l)
	}
	if l := read(to + 1900); l.Projected { // the catch (in 1800 s) has come
		t.Errorf("past the catch: %+v", l)
	}
	// A pair the memory does not know keeps no old mark.
	lags := []diag.GroupLag{sizeLag("other", 10, 0)}
	lags[0].Projected, lags[0].Next, lags[0].NextFrom = true, &diag.Deadline{Topic: "rt", At: 1}, 1
	r.c.readRetention(v, lags)
	if lags[0].Projected || lags[0].Next != nil || lags[0].NextFrom != 0 {
		t.Errorf("unknown group: %+v", lags[0])
	}
}

// Between the date of a catch and the next cycle of the alerts, a page still tells the group, with no time left; not for long.
func TestACatchThatIsDueStaysOnThePagesUntilTheNextCycle(t *testing.T) {
	r, to := sizeRig(t, nil, "rt")
	// The catch is in 100 seconds.
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retLine{s0: 1_000_000, c0: 1_000_500, e0: 1_500_000, ps: 5, pc: 0, pe: 5})
	r.project(to, []diag.GroupLag{sizeLag("rg", 10, 0)})
	for _, c := range []struct {
		after int64
		told  bool
	}{{50, true}, {180, true}, {260, false}} {
		lags := []diag.GroupLag{sizeLag("rg", 10, 0)}
		r.c.readRetention(&view{Live: true, At: (to + c.after) * 1000, Topology: r.c.coll.Latest().Topology}, lags)
		if l := lags[0]; l.Projected != c.told || (l.Next != nil) != c.told {
			t.Errorf("%d s after the calculation: projected %v next %+v, told %v expected", c.after, l.Projected, l.Next, c.told)
		}
	}
}
