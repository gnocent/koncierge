package operations

import (
	"bytes"
	"encoding/json"
	"koncierge/internal/diag"
	"slices"

	"koncierge/internal/store"
)

// States of a restart that no operation declared (store.SeenRestart.State).
const (
	SeenDown       = "down"        // the broker is away
	SeenCatching   = "catching_up" // back, not judged yet
	SeenChecked    = "checked"     // judged, not worse
	SeenWorse      = "worse"       // judged, worse than before
	SeenNoBefore   = "no_before"   // Koncierge had no state before to compare with
	SeenUnsettled  = "unsettled"   // not concluded after 24 h, or when the broker left again
	seenGroupGap   = 15 * 60_000   // a departure this soon after the last return joins the group
	seenGroupSpan  = 12 * 3600_000 // a group lasts 12 h at most (an operation)
	seenSettleIn   = 24 * 3600_000 // a check not concluded then is `unsettled`
	seenLeadersFor = 15 * 60_000   // the leaders are awaited this long after the full ISR, whatever the automatic rebalance
)

// SeenConcluded says that a restart is no longer followed.
func SeenConcluded(state string) bool {
	return state != SeenDown && state != SeenCatching
}

// GroupSeen gathers restarts in groups (a machine of four brokers, a rolling restart nobody declared make one). A departure joins
// the open group if one of its brokers is still away at that moment, or if it follows its last return by less than 15 min; a
// group spans 12 h at most. The same function serves the follow-up and the reading of the list. The rows may come in any order.
func GroupSeen(rows []store.SeenRestart) [][]store.SeenRestart {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b store.SeenRestart) int {
		if a.Down != b.Down {
			return int(a.Down - b.Down)
		}
		return int(a.Broker - b.Broker)
	})
	var groups [][]store.SeenRestart
	for _, r := range rows {
		if n := len(groups); n > 0 && joinsSeen(groups[n-1], r) {
			groups[n-1] = append(groups[n-1], r)
			continue
		}
		groups = append(groups, []store.SeenRestart{r})
	}
	return groups
}

func joinsSeen(g []store.SeenRestart, r store.SeenRestart) bool {
	if r.Down-g[0].Down > seenGroupSpan {
		return false
	}
	var lastBack int64
	for _, m := range g {
		if m.Back == 0 && m.State == SeenUnsettled {
			continue // never seen back and given up (unsettled): not away for good
		}
		if m.Back == 0 || m.Back > r.Down {
			return true // still away
		}
		lastBack = max(lastBack, m.Back)
	}
	return r.Down-lastBack < seenGroupGap
}

// SeenCheck is Check for a restart that no operation declared, with the point of the leaders written again: leaders not given back
// are awaited 15 min after the full ISR whatever the automatic rebalance says (waiting for it, then worse); given back, as good.
// The verdict is worked out again from the points.
func SeenCheck(before, now Snapshot, broker int32, back, synced int64) Checks {
	c := Check(before, now, UnitDef{ID: "", Kind: "broker", Brokers: []int32{broker}}, back, synced)
	bl, nl := before.Leaders[broker], now.Leaders[broker]
	p := Point{Name: PointLeaders, Verdict: VerdictSame, Before: bl, Now: nl}
	switch {
	case nl < bl && synced > 0 && now.At-synced > seenLeadersFor:
		p.Verdict, p.Detail = VerdictWorse, "not_back"
	case nl < bl:
		p.Verdict = VerdictWait
	case nl > bl:
		p.Verdict = VerdictNotWorse
	}
	c.Verdict = VerdictSame
	for i := range c.Points {
		if c.Points[i].Name == PointLeaders {
			c.Points[i] = p
		}
		if q := c.Points[i]; rank(q.Verdict) > rank(c.Verdict) {
			c.Verdict = q.Verdict
		}
	}
	return c
}

// SeenJournal is a restart that the journal of the metadata says (a `broker_restarted` event).
type SeenJournal struct {
	Broker int32
	Down   int64
	Back   int64
}

// SeenInput is one capture for Watch.Step.
type SeenInput struct {
	In       diag.Input
	Snap     Snapshot
	Interval int64            // the rhythm of the captures in force, ms
	Skip     func(int32) bool // brokers that an operation follows: not followed here
	// Journal is what the journal of the metadata says of restarts since the last step; JournalRead says that it was read (without
	// it, a restart too short for a capture is deduced from the leaders and the ISR, at 10 leaders at least).
	Journal     []SeenJournal
	JournalRead bool
}

// seenMinLeaders is the number of leaders a broker must have had to be taken for restarted without having been seen away.
const seenMinLeaders = 10

// Watch follows the restarts that no operation declared, capture after capture. It holds what is needed in memory: the snapshots
// (kept by duration: always one older than 60 s), the brokers present at the last capture, the open rows and the state before of
// each group (a Koncierge restarted has none: no_before). It writes nothing: Step gives the rows to write.
type Watch struct {
	snaps    []Snapshot
	prev     map[int32]bool // present at the last capture
	prevAt   int64
	rows     []store.SeenRestart
	befores  map[int64]Snapshot // by the first departure of the group; At == 0: none
	hasPrior bool
}

// NewWatch resumes with the rows kept (those not concluded, and those back for less than 15 min).
func NewWatch(rows []store.SeenRestart) *Watch {
	return &Watch{rows: slices.Clone(rows), befores: map[int64]Snapshot{}}
}

// Rows gives the rows held.
func (w *Watch) Rows() []store.SeenRestart { return slices.Clone(w.rows) }

// away lists the brokers that the capture does not have in its metadata (lost or fenced; a stale reading alone does not count).
func away(in diag.Input) map[int32]bool {
	out := map[int32]bool{}
	for _, r := range diag.BuildMap(in).Racks {
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				if b.Lost || b.Fenced {
					out[b.ID] = true
				}
			}
		}
	}
	return out
}

// Away lists the brokers that a capture does not have in its metadata.
func Away(in diag.Input) map[int32]bool { return away(in) }

// beforeFor gives the state before of a departure at `at`: the latest snapshot taken 60 s before at least.
func (w *Watch) beforeFor(at int64) Snapshot {
	for i := len(w.snaps) - 1; i >= 0; i-- {
		if w.snaps[i].At <= at-60_000 {
			return w.snaps[i]
		}
	}
	return Snapshot{}
}

// open adds a row for a departure and says to which group it belongs: the state before is the one of the group, taken at its first
// departure.
func (w *Watch) open(r store.SeenRestart) {
	w.rows = append(w.rows, r)
	for _, g := range GroupSeen(w.rows) {
		if !slices.ContainsFunc(g, func(m store.SeenRestart) bool { return m.Broker == r.Broker && m.Down == r.Down }) {
			continue
		}
		first := g[0].Down
		if _, ok := w.befores[first]; !ok && first == r.Down {
			w.befores[first] = w.beforeFor(r.Down)
		}
	}
}

// Adopt follows a broker that is away already; false when a row follows it.
func (w *Watch) Adopt(r store.SeenRestart) bool {
	if w.followed(r.Broker) {
		return false
	}
	w.open(r)
	return true
}

// Step moves the restarts along one capture and gives the rows that changed (to write).
func (w *Watch) Step(x SeenInput) []store.SeenRestart {
	if w.befores == nil {
		w.befores = map[int64]Snapshot{}
	}
	old := slices.Clone(w.rows)
	cur, now := away(x.In), x.Snap.At
	// The map knows an absent broker by its replicas only: one emptied of them leaves it. A broker is back when the metadata lists it.
	listed := map[int32]bool{}
	for _, b := range x.In.Topology.Brokers {
		listed[b.ID] = true
	}
	for _, r := range w.rows {
		if r.Back == 0 && !listed[r.Broker] {
			cur[r.Broker] = true
		}
	}
	skip := func(b int32) bool { return x.Skip != nil && x.Skip(b) }
	valid := w.prevAt > 0 && now-w.prevAt <= 3*max(x.Interval, 1)
	prev := Snapshot{}
	if len(w.snaps) > 0 {
		prev = w.snaps[len(w.snaps)-1]
	}
	// An operation that takes a broker closes its row not concluded: the group is not judged on what the operation does.
	for i := range w.rows {
		if r := &w.rows[i]; !SeenConcluded(r.State) && r.Back != 0 && skip(r.Broker) {
			r.State = SeenUnsettled
		}
	}
	// Unsettled after 24 h; back: the broker is in the metadata again.
	for i := range w.rows {
		r := &w.rows[i]
		if SeenConcluded(r.State) {
			if r.Back == 0 && !cur[r.Broker] && w.latestOf(*r) { // unsettled while away, now back: dated, the state stays
				r.Back = now
			}
			continue
		}
		switch {
		case r.Back == 0 && !cur[r.Broker]:
			r.Back, r.State = now, SeenCatching
			if b := w.befores[w.firstOf(*r)]; b.At == 0 {
				r.State = SeenNoBefore
			}
		case now-r.Down >= seenSettleIn:
			r.State = SeenUnsettled
		}
	}
	if valid {
		for b := range w.prev { // present at the last capture
			if skip(b) {
				continue
			}
			switch {
			case cur[b]:
				w.leave(b, now, false)
			case !x.JournalRead && !w.followed(b) && sum(prev.Leaders, []int32{b}) >= seenMinLeaders && deduced(UnitDef{Brokers: []int32{b}}, prev, x.Snap):
				w.leave(b, now, true) // restarted between two captures
			}
		}
	}
	w.fromJournal(x, now)
	w.judge(x.Snap)
	w.prev, w.prevAt = map[int32]bool{}, now
	for _, b := range x.In.Topology.Brokers {
		if !cur[b.ID] {
			w.prev[b.ID] = true
		}
	}
	w.snaps = append(w.snaps, x.Snap)
	for len(w.snaps) > 1 && w.snaps[1].At <= now-60_000 {
		w.snaps = w.snaps[1:]
	}
	out := changedSeen(old, w.rows)
	w.purge(now)
	return out
}

// purge forgets the groups concluded whose last return is more than 15 min old (no departure joins them any more), with their
// state before. A row concluded never seen back stays: its return may still come.
func (w *Watch) purge(now int64) {
	for _, g := range GroupSeen(w.rows) {
		done := true
		for _, m := range g {
			if m.Back != 0 && (!SeenConcluded(m.State) || now-m.Back <= seenGroupGap) || m.Back == 0 && !SeenConcluded(m.State) {
				done = false
			}
		}
		if !done {
			continue
		}
		w.rows = slices.DeleteFunc(w.rows, func(r store.SeenRestart) bool {
			return r.Back != 0 && slices.ContainsFunc(g, func(m store.SeenRestart) bool { return m.Broker == r.Broker && m.Down == r.Down })
		})
		delete(w.befores, g[0].Down)
	}
}

// latestOf says that no later row exists for the broker of a row.
func (w *Watch) latestOf(r store.SeenRestart) bool {
	return !slices.ContainsFunc(w.rows, func(o store.SeenRestart) bool { return o.Broker == r.Broker && o.Down > r.Down })
}

// followed says whether a broker has a row that is not concluded.
func (w *Watch) followed(b int32) bool {
	return slices.ContainsFunc(w.rows, func(r store.SeenRestart) bool { return r.Broker == b && !SeenConcluded(r.State) })
}

// firstOf gives the first departure of the group of a row.
func (w *Watch) firstOf(r store.SeenRestart) int64 {
	for _, g := range GroupSeen(w.rows) {
		if slices.ContainsFunc(g, func(m store.SeenRestart) bool { return m.Broker == r.Broker && m.Down == r.Down }) {
			return g[0].Down
		}
	}
	return r.Down
}

// leave opens the row of a broker that was present and is not any more; a row of the same broker not concluded is unsettled.
func (w *Watch) leave(b int32, now int64, short bool) {
	for i := range w.rows {
		if w.rows[i].Broker == b && !SeenConcluded(w.rows[i].State) {
			w.rows[i].State = SeenUnsettled
		}
	}
	r := store.SeenRestart{Broker: b, Down: now, State: SeenDown}
	if short { // back already, in the same capture
		r.Back, r.State, r.Deduced = now, SeenCatching, true
	}
	w.open(r)
}

// changedSeen gives the rows of cur that are not in old or differ from it.
func changedSeen(old, cur []store.SeenRestart) []store.SeenRestart {
	var out []store.SeenRestart
	for _, r := range cur {
		i := slices.IndexFunc(old, func(o store.SeenRestart) bool { return o.Broker == r.Broker && o.Down == r.Down })
		if i < 0 || old[i].Back != r.Back || old[i].Synced != r.Synced || old[i].State != r.State || old[i].Deduced != r.Deduced || !bytes.Equal(old[i].Checks, r.Checks) {
			out = append(out, r)
		}
	}
	return out
}

// fromJournal opens the row of a restart that the journal says and that no row covers (windows that overlap, to max(60 s, rhythm)).
func (w *Watch) fromJournal(x SeenInput, now int64) {
	if !x.JournalRead {
		return
	}
	tol := max(60_000, x.Interval)
	for _, j := range x.Journal {
		if x.Skip != nil && x.Skip(j.Broker) {
			continue
		}
		covered := slices.ContainsFunc(w.rows, func(r store.SeenRestart) bool {
			end := r.Back
			if end == 0 && r.State == SeenUnsettled {
				return false // given up, never seen back: it covers nothing
			}
			if end == 0 {
				end = now
			}
			return r.Broker == j.Broker && r.Down <= j.Back+tol && j.Down <= end+tol
		})
		if covered {
			continue
		}
		for i := range w.rows { // a later restart of the broker closes the one before
			if w.rows[i].Broker == j.Broker && !SeenConcluded(w.rows[i].State) {
				w.rows[i].State = SeenUnsettled
			}
		}
		w.open(store.SeenRestart{Broker: j.Broker, Down: j.Down, Back: j.Back, State: SeenCatching, Deduced: true})
		if w.befores[w.firstOf(w.rows[len(w.rows)-1])].At == 0 {
			w.rows[len(w.rows)-1].State = SeenNoBefore
		}
	}
}

// judge dates the full ISR of the brokers back, then judges each group in which no broker is away or catching up: against the one
// state before of the group, at this capture only.
func (w *Watch) judge(cur Snapshot) {
	for i := range w.rows {
		if r := &w.rows[i]; r.State == SeenCatching && r.Synced == 0 && cur.OutOfISR[r.Broker] == 0 {
			r.Synced = cur.At
		}
	}
	for _, g := range GroupSeen(w.rows) {
		var synced int64
		ready := true
		for _, m := range g {
			synced = max(synced, m.Synced)
			ready = ready && (SeenConcluded(m.State) || m.State == SeenCatching && m.Synced > 0)
		}
		before := w.befores[g[0].Down]
		for _, m := range g {
			if m.State != SeenCatching || !ready && before.At != 0 {
				continue
			}
			i := slices.IndexFunc(w.rows, func(r store.SeenRestart) bool { return r.Broker == m.Broker && r.Down == m.Down })
			r := &w.rows[i]
			if before.At == 0 { // nothing to compare with, ever
				r.State = SeenNoBefore
				continue
			}
			c := SeenCheck(before, cur, r.Broker, r.Back, synced)
			var was Checks
			if json.Unmarshal(r.Checks, &was) != nil || was.Verdict != c.Verdict || !slices.Equal(was.Points, c.Points) {
				r.Checks, _ = json.Marshal(c)
			}
			switch c.Verdict {
			case VerdictWorse:
				r.State = SeenWorse
			case VerdictWait:
			default:
				r.State = SeenChecked
			}
		}
	}
}

// Drop forgets the rows of the brokers an operation now follows that are still away (not back): an operation that starts with a
// broker absent takes it, and its row goes. It gives the rows dropped (to delete).
func (w *Watch) Drop(skip func(int32) bool) []store.SeenRestart {
	var out []store.SeenRestart
	w.rows = slices.DeleteFunc(w.rows, func(r store.SeenRestart) bool {
		if r.Back == 0 && !SeenConcluded(r.State) && skip(r.Broker) {
			out = append(out, r)
			return true
		}
		return false
	})
	return out
}
