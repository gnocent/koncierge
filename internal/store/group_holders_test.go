package store

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

// holdersEnv writes readings of one group "g" whose members are given by the caller, one reading each (a reading with the same members
// writes no interval); rebalances are told with the reading that follows them.
type holdersEnv struct {
	*henv
	topo *source.Topology
}

func (e *holdersEnv) read(at time.Time, protocol string, members []source.Member, rebalanceAt int64) {
	e.t.Helper()
	topo := baseTopo(at.UnixMilli())
	topo.Groups = []source.Group{{Name: "g", State: "Stable", ProtocolType: protocol, Protocol: "range", Members: members}}
	ex := &Exact{}
	if rebalanceAt > 0 {
		ex.Rebalances = []Rebalance{{At: rebalanceAt, Group: "g", Generation: 2, Previous: 1, Members: len(members), Joined: []string{"x"}, Left: []string{"y"}}}
	}
	e.ingestWith(topo, ex)
}

func (e *holdersEnv) holders(at time.Time) map[partKey]Holder {
	e.t.Helper()
	got, err := e.h.GroupHolders(e.ctx, "g", at.UnixMilli())
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[partKey]Holder{}
	for _, x := range got.Holders {
		out[partKey{x.Topic, x.Partition}] = x
	}
	return out
}

func member(id, instance string, parts ...int32) source.Member {
	return source.Member{ID: id, InstanceID: instance, ClientID: id, ClientHost: "/10.0.0.1", Assigned: map[string][]int32{"t": parts}}
}

// A static holder across a change of ISO week is read as one run (the keyframe copy of the week is not a change), and what is
// not older than the first reading is "at least"; a handover told by the stream is exact, one that was not is "towards".
func TestHoldersAcrossAWeekAndHandovers(t *testing.T) {
	e := &holdersEnv{henv: newHEnv(t)}
	t0 := hist0 // Friday, week 44; Monday 2 November begins week 45
	e.read(t0, "consumer", []source.Member{member("m1", "pod-0", 0, 1), member("m2", "pod-1", 2, 3)}, 0)
	e.read(t0.Add(60*time.Hour), "consumer", []source.Member{member("m1", "pod-0", 0, 1), member("m2", "pod-1", 2, 3)}, 0) // same: nothing written
	// partition 1 goes to m2 at the reading of t0+70h, the stream told it at t0+69h30; partition 3 goes to m1 at t0+80h, not told.
	told := t0.Add(69*time.Hour + 30*time.Minute).UnixMilli()
	e.read(t0.Add(70*time.Hour), "consumer", []source.Member{member("m1", "pod-0", 0), member("m2", "pod-1", 1, 2, 3)}, told)
	e.read(t0.Add(80*time.Hour), "consumer", []source.Member{member("m1", "pod-0", 0, 3), member("m2", "pod-1", 1, 2)}, 0)
	got := e.holders(t0.Add(90 * time.Hour))
	if p := got[partKey{"t", 0}]; p.Since != t0.UnixMilli() || !p.AtLeast || p.Instance != "pod-0" {
		t.Errorf("partition 0 (static, across the week): %+v", p)
	}
	if p := got[partKey{"t", 2}]; p.Since != t0.UnixMilli() || !p.AtLeast {
		t.Errorf("partition 2: %+v", p)
	}
	if p := got[partKey{"t", 1}]; p.Since != told || !p.Exact || p.AtLeast || p.Member != "m2" {
		t.Errorf("partition 1 handed over and told: %+v", p)
	}
	if p := got[partKey{"t", 3}]; p.Since != t0.Add(80*time.Hour).UnixMilli() || p.Exact || p.AtLeast || p.Member != "m1" {
		t.Errorf("partition 3 handed over, not told (towards the reading): %+v", p)
	}
	if past := e.holders(t0.Add(65 * time.Hour)); past[partKey{"t", 1}].Member != "m1" || past[partKey{"t", 1}].Since != t0.UnixMilli() {
		t.Errorf("at a past date: %+v", past[partKey{"t", 1}])
	}
}

// A right lost then given back is never dated from its return as if it were exact, and an interval that does not describe
// the group stops the reading; before the window nothing is said as exact either.
func TestHoldersLostThenGivenBackAndUndescribed(t *testing.T) {
	e := &holdersEnv{henv: newHEnv(t)}
	t0 := hist0
	e.read(t0, "consumer", []source.Member{member("m1", "", 0)}, 0)
	e.read(t0.Add(time.Hour), "consumer", []source.Member{{ID: "m1", ClientID: "m1"}}, 0) // no assignment
	back := t0.Add(2 * time.Hour)
	e.read(back, "consumer", []source.Member{member("m1", "", 0)}, 0)
	if p := e.holders(back.Add(time.Hour))[partKey{"t", 0}]; p.Since != back.UnixMilli() || p.AtLeast || p.Exact {
		t.Errorf("lost then given back: %+v", p)
	}
	e.read(back.Add(time.Hour), "", nil, 0) // a refusal written as an interval without protocol
	if got := e.holders(back.Add(90 * time.Minute)); len(got) != 0 {
		t.Errorf("an interval that does not describe the group says no holder: %v", got)
	}
	if got := e.holders(t0.Add(-time.Hour)); len(got) != 0 {
		t.Errorf("before any reading: %v", got)
	}
}

// 2 000 partitions over 200 intervals are read in a bounded time and say AtLeast beyond the window.
func TestHoldersOfTwoThousandPartitions(t *testing.T) {
	e := &holdersEnv{henv: newHEnv(t)}
	var a, b []int32
	for p := int32(0); p < 2000; p++ {
		a = append(a, p)
	}
	for p := int32(0); p < 1000; p++ {
		b = append(b, p)
	}
	t0 := hist0
	for i := 0; i < 205; i++ { // 205 intervals in 3 days: only the 200 newest are read
		m1, m2 := member("m1", "p0", a...), member("m2", "p1")
		if i%2 == 1 {
			m1, m2 = member("m1", "p0", b...), member("m2", "p1", a[1000:]...)
		}
		e.read(t0.Add(time.Duration(i)*20*time.Minute), "consumer", []source.Member{m1, m2}, 0)
	}
	began := time.Now()
	got := e.holders(t0.Add(205 * 20 * time.Minute))
	if len(got) != 2000 {
		t.Fatalf("%d holders, want 2000", len(got))
	}
	if p := got[partKey{"t", 5}]; !p.AtLeast {
		t.Errorf("past the 200 intervals: %+v", p)
	}
	t.Logf("2000 partitions over 200 intervals: %s", time.Since(began))
}

// A rebalance the stream told while the previous holder was still read afterwards is not the handover of a later reading: the
// interval of the previous holder lasts days, the handover is after its last reading.
func TestHoldersARebalanceBeforeTheLastReadingOfThePreviousHolderIsNotTheHandover(t *testing.T) {
	e := &holdersEnv{henv: newHEnv(t)}
	t0 := hist0
	e.read(t0, "consumer", []source.Member{member("m1", "", 0, 1)}, 0)
	e.read(t0.Add(20*time.Hour), "consumer", []source.Member{member("m1", "", 0, 1)}, 0) // same members: nothing written
	e.read(t0.Add(40*time.Hour), "consumer", []source.Member{member("m1", "", 0, 1)}, 0)
	old := t0.Add(10 * time.Hour).UnixMilli() // a rebalance of 10 h, m1 was read holding both partitions at 20 h and 40 h
	e.read(t0.Add(41*time.Hour), "consumer", []source.Member{member("m1", "", 0), member("m2", "", 1)}, old)
	p := e.holders(t0.Add(42 * time.Hour))[partKey{"t", 1}]
	if p.Exact || p.Since != t0.Add(41*time.Hour).UnixMilli() || p.Member != "m2" {
		t.Errorf("the old rebalance dates the handover: %+v", p)
	}
}

// A stop of the collection between the last reading of the previous holder and the reading of the new one: the handover may
// be anywhere in it, even a rebalance the stream told: "at least", never a date.
func TestHoldersAStopOfTheCollectionBeforeTheHandoverSaysAtLeast(t *testing.T) {
	e := &holdersEnv{henv: newHEnv(t)}
	e.h.SetGapOver(time.Hour)
	t0 := hist0
	e.read(t0, "consumer", []source.Member{member("m1", "", 0, 1)}, 0)
	e.read(t0.Add(10*time.Minute), "consumer", []source.Member{member("m1", "", 0, 1)}, 0)
	back := t0.Add(30 * time.Hour) // nothing read for 30 h: the journal tells the stop
	e.read(back, "consumer", []source.Member{member("m1", "", 0), member("m2", "", 1)}, t0.Add(20*time.Hour).UnixMilli())
	p := e.holders(back.Add(time.Hour))[partKey{"t", 1}]
	if p.Exact || !p.AtLeast || p.Since != back.UnixMilli() || p.Member != "m2" {
		t.Errorf("a handover across a stop of the collection: %+v", p)
	}
}

// At a date where the last interval does not describe the group, the answer says "not read", not "nobody": the page of a past date
// has no Undescribed to tell it.
func TestHoldersOfAPastDateWithoutDescriptionAreUnread(t *testing.T) {
	e := &holdersEnv{henv: newHEnv(t)}
	e.read(hist0, "consumer", []source.Member{member("m1", "", 0)}, 0)
	e.read(hist0.Add(time.Hour), "", nil, 0)
	got, err := e.h.GroupHolders(e.ctx, "g", hist0.Add(90*time.Minute).UnixMilli())
	if err != nil || !got.Unread || len(got.Holders) != 0 {
		t.Errorf("%+v %v", got, err)
	}
	if got, err := e.h.GroupHolders(e.ctx, "g", hist0.Add(30*time.Minute).UnixMilli()); err != nil || got.Unread || len(got.Holders) != 1 {
		t.Errorf("described: %+v %v", got, err)
	}
}

// The rebalances of the other groups do not use up what is read of the rebalances of this one: with a limit of three, five newer
// rebalances of another group leave the handover of "g" dated by its own.
func TestHoldersTheRebalancesOfOtherGroupsDoNotCrowdTheirs(t *testing.T) {
	old := holdersEvents
	holdersEvents = 3
	defer func() { holdersEvents = old }()
	e := &holdersEnv{henv: newHEnv(t)}
	t0 := hist0
	e.read(t0, "consumer", []source.Member{member("m1", "", 0, 1)}, 0)
	told := t0.Add(time.Hour).UnixMilli()
	topo := baseTopo(t0.Add(2 * time.Hour).UnixMilli())
	topo.Groups = []source.Group{{Name: "g", State: "Stable", ProtocolType: "consumer", Protocol: "range", Members: []source.Member{member("m1", "", 0), member("m2", "", 1)}}}
	ex := &Exact{Rebalances: []Rebalance{{At: told, Group: "g", Generation: 2, Previous: 1, Members: 2, Joined: []string{"m2"}}}}
	for i := int32(1); i <= 5; i++ { // newer than the one of g
		ex.Rebalances = append(ex.Rebalances, Rebalance{At: told + int64(i)*60_000, Group: "other", Generation: i + 1, Previous: i, Members: 2})
	}
	e.ingestWith(topo, ex)
	p := e.holders(t0.Add(3 * time.Hour))[partKey{"t", 1}]
	if !p.Exact || p.Since != told || p.Member != "m2" {
		t.Errorf("the handover is dated by the rebalance of its group: %+v", p)
	}
}

// A week cut at the bound of the intervals is not followed by the week before it: the open state of that one would look like the
// same run, though intervals were skipped in between.
func TestHoldersAWeekCutAtTheBoundIsNotJoinedToTheOneBefore(t *testing.T) {
	old := holdersIntervals
	holdersIntervals = 4
	defer func() { holdersIntervals = old }()
	e := &holdersEnv{henv: newHEnv(t)}
	t0 := hist0 // Friday, week 44
	a := []source.Member{member("m1", "", 0, 1), member("m2", "", 2)}
	b := []source.Member{member("m1", "", 0), member("m2", "", 1, 2)}
	e.read(t0, "consumer", a, 0)
	for i := 0; i < 9; i++ { // week 45: b, a, b, a…: the four newest begin with a, the state of week 44
		m := b
		if i%2 == 1 {
			m = a
		}
		e.read(t0.Add(time.Duration(70+i)*time.Hour), "consumer", m, 0)
	}
	p := e.holders(t0.Add(80 * time.Hour))[partKey{"t", 0}]
	if want := t0.Add(75 * time.Hour).UnixMilli(); p.Since < want || !p.AtLeast {
		t.Errorf("the run stops at the bound: %+v, want %d at least", p, want)
	}
}
