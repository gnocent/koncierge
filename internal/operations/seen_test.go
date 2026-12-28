package operations

import (
	"slices"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestSeenGroups(t *testing.T) {
	const min = 60_000
	r := func(b int32, down, back int64) store.SeenRestart {
		return store.SeenRestart{Broker: b, Down: down * min, Back: back * min}
	}
	// Four brokers of a machine, one after the other while one is away; a fifth 14 min after the last return joins, a sixth 16 min
	// after the last return does not.
	rows := []store.SeenRestart{r(1, 0, 5), r(2, 1, 6), r(3, 22, 25), r(4, 39, 40), r(5, 56, 58)}
	g := GroupSeen(rows)
	if len(g) != 3 || len(g[0]) != 2 || len(g[1]) != 2 || len(g[2]) != 1 {
		t.Fatalf("groups %+v", g)
	}
	// 14 min after the return of 3 (25) joins: 39; 16 min after (40 + 16 = 56) does not.
	if g[1][1].Broker != 4 || g[2][0].Broker != 5 {
		t.Fatalf("who: %+v", g)
	}
	// A group is bounded to 12 h: a chain of restarts, each one joining the previous one, is cut.
	var chain []store.SeenRestart
	for i := int64(0); i < 100; i++ {
		chain = append(chain, r(int32(i), i*10, i*10+5))
	}
	if g := GroupSeen(chain); len(g) < 2 || g[0][len(g[0])-1].Down-g[0][0].Down > seenGroupSpan {
		t.Fatalf("12 h: %d groups", len(g))
	}
}

func TestSeenCheckLeaders(t *testing.T) {
	snap := func(at int64, leaders int) Snapshot {
		s := Snapshot{At: at, Leaders: map[int32]int{1: leaders}, OutOfISR: map[int32]int{}, Config: map[int32]map[string]string{}}
		return s
	}
	before := snap(0, 10)
	synced := int64(1_000_000)
	// Leaders given back: as good. Not given back at 10 min: waiting, even with the rebalance cut. At 16 min: worse.
	if c := SeenCheck(before, snap(synced+60_000, 10), 1, 1, synced); c.Verdict != VerdictSame {
		t.Fatalf("given back: %+v", c)
	}
	off := snap(synced+10*60_000, 2)
	off.Config[1] = map[string]string{KeyAutoRebalance: "false"}
	if c := SeenCheck(before, off, 1, 1, synced); c.Verdict != VerdictWait {
		t.Fatalf("10 min: %+v", c)
	}
	off.At = synced + 16*60_000
	if c := SeenCheck(before, off, 1, 1, synced); c.Verdict != VerdictWorse {
		t.Fatalf("16 min: %+v", c)
	}
	on := snap(synced+16*60_000, 2)
	if c := SeenCheck(before, on, 1, 1, synced); c.Verdict != VerdictWorse {
		t.Fatalf("16 min, rebalance on: %+v", c)
	}
}

// A restart seen: away, back, one state before for the whole group, the departure that the snapshots cannot see deduced.
func TestSeenWatchDepartureAndReturn(t *testing.T) {
	f := newFake(2)
	w := NewWatch(nil)
	step := func(at int64) []store.SeenRestart {
		f.at = at
		in := f.input()
		return w.Step(SeenInput{In: in, Snap: TakeSnapshot(in, nil), Interval: 30_000, JournalRead: true})
	}
	for _, at := range []int64{940_000, 970_000, 1_000_000} {
		if got := step(at); len(got) != 0 {
			t.Fatalf("nothing away at %d: %+v", at, got)
		}
	}
	f.stop(3)
	got := step(1_030_000)
	if len(got) != 1 || got[0].Broker != 3 || got[0].State != SeenDown || got[0].Down != 1_030_000 {
		t.Fatalf("away: %+v", got)
	}
	if got := step(1_060_000); len(got) != 0 {
		t.Fatalf("nothing moves: %+v", got)
	}
	f.stop(4) // a second one while the first is away: same group, one state before
	step(1_090_000)
	f.start(false, 3)
	got = step(1_120_000)
	if len(got) != 1 || got[0].Broker != 3 || got[0].State != SeenCatching || got[0].Back != 1_120_000 {
		t.Fatalf("back: %+v", got)
	}
	if len(w.befores) != 1 || w.befores[1_030_000].At != 970_000 {
		t.Fatalf("one state before, 60 s earlier: %+v", w.befores)
	}
}

func seenSnap(at int64, leaders, out int, b int32) Snapshot {
	return Snapshot{At: at, Leaders: map[int32]int{b: leaders}, OutOfISR: map[int32]int{b: out}, Config: map[int32]map[string]string{}}
}

// Too short for a capture: 10 leaders lost with the ISR broken is a restart, 9 is not; the journal read replaces the deduction.
func TestSeenWatchDeduced(t *testing.T) {
	for _, c := range []struct {
		leaders int
		journal bool
		want    int
	}{{10, false, 1}, {9, false, 0}, {10, true, 0}} {
		w := NewWatch(nil)
		in := newFake(2).input()
		for i, at := range []int64{0, 60_000, 120_000} {
			l, o := 10, 0
			if i == 2 {
				l, o = 0, 3
			}
			got := w.Step(SeenInput{In: in, Snap: seenSnap(at, min(l, c.leaders+0*i), o, 1), Interval: 60_000, JournalRead: c.journal})
			if i == 2 && len(got) != c.want {
				t.Fatalf("%+v: %+v", c, got)
			}
		}
	}
}

// The journal gives a restart no row covers once; unsettled at 24 h; two machines one after the other share one state before and
// are judged together.
func TestSeenWatchJournalUnsettledAndGroup(t *testing.T) {
	f := newFake(2)
	w := NewWatch(nil)
	step := func(at int64, journal ...SeenJournal) []store.SeenRestart {
		f.at = at
		in := f.input()
		return w.Step(SeenInput{In: in, Snap: TakeSnapshot(in, nil), Interval: 30_000, JournalRead: true, Journal: journal})
	}
	step(0)
	step(30_000)
	step(60_000)
	j := SeenJournal{Broker: 5, Down: 70_000, Back: 80_000}
	if got := step(90_000, j); len(got) != 1 || got[0].Broker != 5 || !got[0].Deduced {
		t.Fatalf("journal: %+v", got)
	}
	if got := step(120_000, j); len(got) > 1 || len(got) == 1 && got[0].Broker == 5 && got[0].Down != 70_000 {
		t.Fatalf("covered, one row: %+v", got)
	}
	for _, at := range []int64{1_000_000, 1_030_000, 1_060_000, 1_090_000} { // more than 15 min after the journal restart
		step(at)
	}
	f.stop(1)
	step(1_120_000)
	f.start(true, 1)
	f.stop(2)
	step(1_150_000)
	step(1_180_000)
	f.start(true, 2)
	f.elect()
	step(1_210_000)
	step(1_240_000)
	got := w.Rows()
	state := map[int32]string{}
	for _, r := range got {
		state[r.Broker] = r.State
	}
	if state[1] != SeenChecked || state[2] != SeenChecked || w.befores[1_120_000].At != 1_060_000 {
		t.Fatalf("group judged together: %v, befores %d", state, len(w.befores))
	}
	f.stop(7)
	step(1_300_000)
	if got := step(1_300_000 + seenSettleIn); len(got) != 1 || got[0].Broker != 7 || got[0].State != SeenUnsettled {
		t.Fatalf("24 h: %+v", got)
	}
}

// A broker that the collection set aside (StaleSince alone) is still in the metadata: nothing is seen.
func TestSeenWatchMuteAloneIsNothing(t *testing.T) {
	f := newFake(2)
	w := NewWatch(nil)
	for _, at := range []int64{940_000, 970_000, 1_000_000, 1_030_000, 1_060_000} {
		f.at = at
		in := f.input()
		if at >= 1_030_000 {
			in.Stale = map[int32]source.Stale{3: {Since: 1_030_000, ValuesAt: 1_000_000}}
		}
		if got := w.Step(SeenInput{In: in, Snap: TakeSnapshot(in, nil), Interval: 30_000, JournalRead: true}); len(got) != 0 {
			t.Fatalf("mute alone at %d: %+v", at, got)
		}
	}
}

// A broker that left, was not back after 24 h (unsettled) and then came back gets its return dated: a row with Back == 0 would
// stay away for good and absorb every later departure.
func TestSeenWatchSeenBackAfterUnsettled(t *testing.T) {
	f := newFake(2)
	w := NewWatch(nil)
	step := func(at int64) []store.SeenRestart {
		f.at = at
		in := f.input()
		return w.Step(SeenInput{In: in, Snap: TakeSnapshot(in, nil), Interval: 30_000, JournalRead: true})
	}
	step(1_000_000)
	step(1_030_000)
	f.stop(7)
	step(1_060_000)
	if got := step(1_060_000 + seenSettleIn); len(got) != 1 || got[0].State != SeenUnsettled || got[0].Back != 0 {
		t.Fatalf("24 h: %+v", got)
	}
	f.start(true, 7)
	at := int64(1_090_000 + seenSettleIn)
	got := step(at)
	if len(got) != 1 || got[0].Broker != 7 || got[0].Back != at || got[0].State != SeenUnsettled {
		t.Fatalf("back after unsettled: %+v", got)
	}
}

// A row unsettled that never came back is not listed and joins no group.
func TestSeenGroupsIgnoresUnsettledNeverBack(t *testing.T) {
	rows := []store.SeenRestart{
		{Broker: 7, Down: 1000, State: SeenUnsettled},
		{Broker: 1, Down: 1000 + 3600_000, Back: 1000 + 3700_000, State: SeenChecked},
	}
	if g := GroupSeen(rows); len(g) != 2 {
		t.Fatalf("groups: %+v", g)
	}
}

// A restart not declared, back and not yet judged, is closed (unsettled) when an operation takes the broker: the group is not
// judged worse because of the operation. The same when the journal says a later restart of the broker.
func TestSeenWatchOperationTakesBrokerClosesRow(t *testing.T) {
	f := newFake(2)
	w := NewWatch(nil)
	step := func(at int64, skip func(int32) bool, journal ...SeenJournal) []store.SeenRestart {
		f.at = at
		in := f.input()
		return w.Step(SeenInput{In: in, Snap: TakeSnapshot(in, nil), Interval: 30_000, JournalRead: true, Journal: journal, Skip: skip})
	}
	step(1_000_000, nil)
	step(1_030_000, nil)
	f.stop(7)
	step(1_060_000, nil)
	f.start(false, 7) // back, not in the ISR: catching up
	if got := step(1_090_000, nil); len(got) != 1 || got[0].State != SeenCatching {
		t.Fatalf("catching: %+v", got)
	}
	got := step(1_120_000, func(b int32) bool { return b == 7 })
	if len(got) != 1 || got[0].State != SeenUnsettled {
		t.Fatalf("operation takes the broker: %+v", got)
	}

	// the journal says a later restart of the same broker
	w2 := NewWatch([]store.SeenRestart{{Broker: 7, Down: 500_000, Back: 600_000, State: SeenCatching}})
	f.at = 1_200_000
	in := f.input()
	got = w2.Step(SeenInput{In: in, Snap: TakeSnapshot(in, nil), Interval: 30_000, JournalRead: true, Journal: []SeenJournal{{Broker: 7, Down: 1_100_000, Back: 1_110_000}}})
	if i := slices.IndexFunc(got, func(r store.SeenRestart) bool { return r.Down == 500_000 }); i < 0 || got[i].State != SeenUnsettled {
		t.Fatalf("journal: %+v", got)
	}
}

// A group concluded whose last return is more than 15 min old leaves the memory, with its state before.
func TestSeenWatchPurgesConcludedGroups(t *testing.T) {
	f := newFake(2)
	w := NewWatch(nil)
	step := func(at int64) {
		f.at = at
		in := f.input()
		w.Step(SeenInput{In: in, Snap: TakeSnapshot(in, nil), Interval: 30_000, JournalRead: true})
	}
	for _, at := range []int64{940_000, 970_000, 1_000_000} {
		step(at)
	}
	f.stop(3)
	step(1_030_000)
	f.start(true, 3)
	f.elect()
	step(1_060_000)
	step(1_090_000)
	if len(w.rows) != 1 || !SeenConcluded(w.rows[0].State) || len(w.befores) != 1 {
		t.Fatalf("concluded, still held (back for less than 15 min): %+v %+v", w.rows, w.befores)
	}
	for at := int64(1_120_000); at <= 1_090_000+seenGroupGap+60_000; at += 30_000 {
		step(at)
	}
	if len(w.rows) != 0 || len(w.befores) != 0 {
		t.Fatalf("purged: %+v %+v", w.rows, w.befores)
	}
}

// A restart too short for a capture, with no state before: it is said so, not left catching up for a day.
func TestSeenWatchDeducedWithoutBefore(t *testing.T) {
	w := NewWatch(nil)
	in := newFake(2).input()
	w.Step(SeenInput{In: in, Snap: seenSnap(30_000, 10, 0, 1), Interval: 30_000})
	got := w.Step(SeenInput{In: in, Snap: seenSnap(60_000, 0, 3, 1), Interval: 30_000})
	if len(got) != 1 || got[0].State != SeenNoBefore {
		t.Fatalf("%+v", got)
	}
}

// A broker that is still away once its replicas have been moved off it is not back: the map no longer knows it, the metadata does not
// list it. Only its return to the metadata closes the row.
func TestSeenWatchEmptiedBrokerIsNotBack(t *testing.T) {
	f := newFake(2)
	w := NewWatch(nil)
	step := func(at int64) []store.SeenRestart {
		f.at = at
		in := f.input()
		return w.Step(SeenInput{In: in, Snap: TakeSnapshot(in, nil), Interval: 30_000, JournalRead: true})
	}
	for _, at := range []int64{940_000, 970_000, 1_000_000} {
		step(at)
	}
	f.stop(3)
	step(1_030_000)
	for i := range f.topics[0].Partitions { // the replicas of 3 are moved to 8
		p := &f.topics[0].Partitions[i]
		for j, b := range p.Replicas {
			if b == 3 && !slices.Contains(p.Replicas, 8) {
				p.Replicas[j] = 8
				p.ISR = append(p.ISR, 8)
			}
		}
		p.Replicas = slices.DeleteFunc(p.Replicas, func(b int32) bool { return b == 3 })
	}
	for _, at := range []int64{1_060_000, 1_090_000, 1_120_000} {
		for _, r := range step(at) {
			if r.Back != 0 {
				t.Fatalf("at %d, broker %d is taken for back: %+v", at, r.Broker, r)
			}
		}
	}
	f.start(true, 3)
	got := step(1_150_000)
	if len(got) != 1 || got[0].Broker != 3 || got[0].Back != 1_150_000 {
		t.Fatalf("back with the metadata: %+v", got)
	}
	if rows := w.Rows(); len(rows) != 1 {
		t.Fatalf("one row for one absence: %+v", rows)
	}
}
