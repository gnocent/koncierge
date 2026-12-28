package collector

import (
	"maps"
	"slices"
	"sync"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

const (
	// statePreparing is the state of a classic group that waits for its members to join again.
	statePreparing = "PreparingRebalance"
	// stateEmpty is the state of a group without member.
	stateEmpty = "Empty"
	// maxPassages and maxEpochSamples bound what is kept of a group over the window: far more than
	// what the problem of the rebalances needs to judge, for a group that never stops.
	maxPassages     = 60
	maxEpochSamples = 100
)

// rebalanceWatch follows, capture after capture, how the groups rebalance, for what the stream does
// not tell: the passages of a classic group in PreparingRebalance when the stream does not hold it,
// the state of every group, and the epoch of the groups of the consumer protocol (KIP-848). It is
// in memory: a restart starts it again, so it never says more than it saw.
type rebalanceWatch struct {
	mu     sync.Mutex
	groups map[string]*groupWatch
	// gone are the groups that left a whole list while empty, with the date (ms) they were first seen so, and when they left.
	gone map[string]goneGroup
	// from is the date (ms) of its first capture, and streamFrom the first one after the stream was not read or lost data:
	// what the watch holds of the stream is whole from the later of them, of the captures from the first. Before, the journal
	// is the only memory of the rebalances.
	from, streamFrom int64
}

// markUncovered says that the stream did not cover the capture that ends at at (ms): what it held before is not the whole
// of what happened, so the window is whole only from there.
func (w *rebalanceWatch) markUncovered(at int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.streamFrom = max(w.streamFrom, at)
}

// goneGroup is what is kept of an empty group that Kafka forgot: Kafka deletes it when its positions are all expired.
type goneGroup struct{ since, left int64 }

// goneFor is how long the date of a group that left is kept (ms).
const goneFor = int64(60 * 60_000)

type groupWatch struct {
	// consumer: the group of the consumer protocol, followed by its epoch; a classic one by its state.
	consumer bool
	state    string
	since    int64 // the first capture that saw the state, without a break
	// passages are the times in PreparingRebalance, the oldest first; the last is open while the group
	// is still in that state.
	passages []diag.RebalanceEvent
	open     bool
	epochs   []diag.EpochSample
	// lagging is, for a member of a group of the consumer protocol that is behind, the date (ms) of the first capture
	// that saw it so, without a break; a member that is up to date has no entry.
	lagging map[string]int64
	// stable is, for each member of a group of the consumer protocol, what it was last reported to hold while it was not
	// behind (the map of the capture, not copied: it is never changed). giveUp is, for each member that is behind and whose
	// last stable assignment is known, what it must still give up: that assignment less its target. A member behind with no
	// stable assignment seen (the first capture finds it so, Koncierge started during the move) is not in giveUp: unknown.
	stable map[string]map[string][]int32
	giveUp map[string]map[string][]int32
	// described: the last capture described the group (it was listed and its members are known). The dates of lagging
	// are kept through a capture that does not, but then they are not judged.
	described bool
}

// observe takes a capture of the groups. Only the classic groups and those of the consumer protocol
// are followed (the others rebalance by other means). A group missing from a whole list is gone and
// forgotten; the list of a capture that is not whole says nothing of the groups it lacks.
func (w *rebalanceWatch) observe(topo *source.Topology) {
	at := topo.At
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.from == 0 {
		w.from = at
	}
	if w.groups == nil {
		w.groups = map[string]*groupWatch{}
	}
	for _, gw := range w.groups {
		gw.described = false
	}
	listed := make(map[string]bool, len(topo.Groups))
	for i := range topo.Groups {
		g := &topo.Groups[i]
		if g.Type != "consumer" && !classic(g) {
			continue
		}
		listed[g.Name] = true
		delete(w.gone, g.Name)
		consumer := g.Type == "consumer"
		gw := w.groups[g.Name]
		if gw == nil || gw.consumer != consumer { // new, or made again with the other protocol
			gw = &groupWatch{consumer: consumer}
			w.groups[g.Name] = gw
		}
		prev, prevSince := gw.state, gw.since // the state of the capture before and since when ("" for a group seen the first time)
		if g.State != gw.state || gw.since == 0 {
			// Assigning then Reconciling is one stay in the move of an assignment (KIP-848): it keeps its start.
			if gw.since == 0 || !(moving(g.State) && moving(gw.state)) {
				gw.since = at
			}
			gw.state = g.State
		}
		switch {
		case consumer:
			// An undescribed group has no epoch to give; 0 is the epoch of a group that was never changed.
			if n := len(gw.epochs); !g.Undescribed && (n == 0 || gw.epochs[n-1].Epoch != g.Epoch) {
				gw.epochs = append(gw.epochs, diag.EpochSample{At: at, Epoch: g.Epoch, Empty: len(g.Members) == 0})
			}
			gw.followLagging(g, at)
			gw.described = !g.Undescribed
		case g.State == statePreparing:
			if !gw.open {
				// A group that was empty and has members joining again: a consumer that starts, or restarts. The
				// diagnosis tells them by how long the group was empty (the first capture that saw it so: at least that).
				p := diag.RebalanceEvent{At: at}
				if prev == stateEmpty && prevSince > 0 {
					p.FromEmpty, p.EmptyMs = true, at-prevSince
				}
				gw.passages, gw.open = append(gw.passages, p), true
			} else {
				last := &gw.passages[len(gw.passages)-1]
				last.DurationMs = at - last.At // what the captures saw of it: at least that
			}
		default:
			if gw.open && g.State == stateEmpty { // the passage ended with no member left
				gw.passages[len(gw.passages)-1].ToEmpty = true
			}
			gw.open = false
		}
		gw.trim(at)
	}
	if !topo.GroupsIncomplete {
		for name := range w.groups {
			if !listed[name] && !topo.GroupUnread(name) { // a group whose partition has no leader is not forgotten
				if gw := w.groups[name]; gw.state == stateEmpty && gw.since > 0 {
					if w.gone == nil {
						w.gone = map[string]goneGroup{}
					}
					w.gone[name] = goneGroup{since: gw.since, left: at}
				}
				delete(w.groups, name)
			}
		}
	}
	for name, g := range w.gone {
		if at-g.left > goneFor {
			delete(w.gone, name)
		}
	}
}

// followLagging dates, for each member of a group of the consumer protocol, the capture that first saw it behind
// (at, ms), and forgets it as soon as it is not. A member is behind when its epoch is under that of the target
// assignment of the group (TargetEpoch): a member that holds a partition it must give up is told by that epoch alone, as
// the broker leaves such a partition out of what it reports the member holds. A capture that does not describe the group
// says nothing of its members: the dates stay as they are.
func (gw *groupWatch) followLagging(g *source.Group, at int64) {
	if g.Undescribed {
		return
	}
	var now map[string]int64
	var stable, giveUp map[string]map[string][]int32
	if len(g.Members) > 0 {
		stable = make(map[string]map[string][]int32, len(g.Members))
	}
	for i := range g.Members {
		m := &g.Members[i]
		if !isBehind(g, m) {
			stable[m.ID] = m.Assigned
			continue
		}
		if now == nil {
			now = map[string]int64{}
		}
		if since, ok := gw.lagging[m.ID]; ok {
			now[m.ID] = since
		} else {
			now[m.ID] = at
		}
		// The broker leaves out of the assignment of a member behind the partitions it awaits to revoke: they are in what
		// it held when it was last up to date, and no longer in its target.
		last, known := gw.stable[m.ID]
		if !known || m.Target == nil {
			continue
		}
		stable[m.ID] = last
		if giveUp == nil {
			giveUp = map[string]map[string][]int32{}
		}
		giveUp[m.ID] = without(last, *m.Target)
	}
	gw.lagging, gw.stable, gw.giveUp = now, stable, giveUp
}

// without gives the partitions of held that are not in target, by topic (the topics with none left out), sorted.
func without(held, target map[string][]int32) map[string][]int32 {
	out := map[string][]int32{}
	for t, ps := range held {
		var rest []int32
		for _, p := range ps {
			if !slices.Contains(target[t], p) {
				rest = append(rest, p)
			}
		}
		if len(rest) > 0 {
			slices.Sort(rest)
			out[t] = rest
		}
	}
	return out
}

// isBehind says that a member of a group of the consumer protocol is behind: see followLagging. A negative epoch is a
// member that has left (-1), or a static one that left and keeps its place until its session times out (-2): it is not.
func isBehind(g *source.Group, m *source.Member) bool {
	return m.MemberEpoch != nil && *m.MemberEpoch >= 0 && *m.MemberEpoch < g.TargetEpoch()
}

// emptySince gives the first capture that saw the group empty, without a break: the group is empty now, or was when it
// left the list.
func (w *rebalanceWatch) emptySince(name string) (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	gw := w.groups[name]
	if gw == nil {
		g, ok := w.gone[name]
		return time.UnixMilli(g.since), ok
	}
	if gw.state != stateEmpty || gw.since == 0 {
		return time.Time{}, false
	}
	return time.UnixMilli(gw.since), true
}

// trim drops what is older than the window at the date now (ms): the passages (the one in progress
// stays) and the epochs, but the last before the window, which the first change of the window is
// read against.
func (gw *groupWatch) trim(now int64) {
	cut := now - diag.RebalanceWindow.Milliseconds()
	keep := len(gw.passages)
	if gw.open {
		keep--
	}
	drop := 0
	for drop < keep && gw.passages[drop].At < cut {
		drop++
	}
	drop = max(drop, len(gw.passages)-maxPassages)
	if drop > 0 {
		gw.passages = slices.Clone(gw.passages[drop:])
	}
	base := 0
	for base+1 < len(gw.epochs) && gw.epochs[base+1].At < cut {
		base++
	}
	base = max(base, len(gw.epochs)-maxEpochSamples)
	if base > 0 {
		gw.epochs = slices.Clone(gw.epochs[base:])
	}
}

// rebalancing is what is known of how the groups rebalance, for the diagnosis: the stream's own
// rebalances for a classic group that it is live to tell, the passages of the captures for the
// others, the epoch for a group of the consumer protocol. The stream tells a group when it is live
// and reads its metadata (FromStream), not when it holds a seed or leaves its metadata (a version
// it does not know).
func (c *Cluster) rebalancing(s OffsetStream) map[string]diag.GroupRebalancing {
	now := c.clk.Now()
	live := false
	if s != nil {
		live = s.Status().State == offsetstream.Live
	}
	w := &c.rebal
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make(map[string]diag.GroupRebalancing, len(w.groups))
	for name, gw := range w.groups {
		gw.trim(now.UnixMilli())
		r := diag.GroupRebalancing{State: gw.state, StateSince: gw.since, Lagging: maps.Clone(gw.lagging), Described: gw.described, CoveredFrom: w.from}
		switch {
		case gw.consumer:
			r.Source, r.Epochs = diag.RebalanceEpoch, slices.Clone(gw.epochs)
		case live && streamTells(s, name):
			gi, _ := s.Group(name)
			r.Source, r.Events = diag.RebalanceStream, streamEvents(gi.Rebalances, now)
			r.CoveredFrom = max(w.from, w.streamFrom)
		default:
			r.Source, r.Events = diag.RebalanceCaptures, slices.Clone(gw.passages)
		}
		out[name] = r
	}
	return out
}

// LaggingSince gives, for a group of the consumer protocol, the members that are behind the epoch of the group or hold
// partitions that are no longer in their target, with the date of the first capture that saw each so, without a break.
// It is what the collector saw since it started: nil for a group it does not follow, or whose members are all up to date.
func (c *Cluster) LaggingSince(group string) map[string]time.Time {
	w := &c.rebal
	w.mu.Lock()
	defer w.mu.Unlock()
	gw := w.groups[group]
	if gw == nil || len(gw.lagging) == 0 {
		return nil
	}
	out := make(map[string]time.Time, len(gw.lagging))
	for id, ms := range gw.lagging {
		out[id] = time.UnixMilli(ms)
	}
	return out
}

// ToGiveUp gives, for a group of the consumer protocol, what each member that is behind must still give up, by topic and
// partition (sorted): the last assignment the collector saw it hold while it was up to date, less its target of the last
// capture. A member behind that is not in the map is one whose last stable assignment was never seen (the collector started
// during the move): unknown, where an empty map is nothing to give up. nil for a group it does not follow.
func (c *Cluster) ToGiveUp(group string) map[string]map[string][]int32 {
	w := &c.rebal
	w.mu.Lock()
	defer w.mu.Unlock()
	gw := w.groups[group]
	if gw == nil || len(gw.giveUp) == 0 {
		return nil
	}
	return maps.Clone(gw.giveUp)
}

// streamTells says that the stream reads the metadata of the group, so that its rebalances are all
// there.
func streamTells(s OffsetStream, name string) bool {
	gi, held := s.Group(name)
	return held && gi.FromStream && !gi.MembersUntracked
}

// streamEvents are the rebalances of the window that the stream read, the oldest first.
func streamEvents(list []offsetstream.Rebalance, now time.Time) []diag.RebalanceEvent {
	cut := now.Add(-diag.RebalanceWindow)
	var out []diag.RebalanceEvent
	for i, r := range list {
		if r.At.Before(cut) {
			continue
		}
		// Before: the members after it, less those that came, plus those that went (not known on a baseline).
		e := diag.RebalanceEvent{At: r.At.UnixMilli(), DurationMs: r.Duration.Milliseconds(), Baseline: r.Baseline,
			FromEmpty: !r.Baseline && r.Members-len(r.Joined)+len(r.Left) == 0, ToEmpty: r.Members == 0,
			Joined: identities(r.Joined), Left: identities(r.Left)}
		// The group was emptied by the rebalance before this one, if it was the one the stream has seen; else the stay is unknown.
		if e.FromEmpty && i > 0 && list[i-1].Members == 0 {
			e.EmptyMs = r.At.Sub(list[i-1].At).Milliseconds()
		}
		out = append(out, e)
	}
	return out
}

// identities names members as the journal does: a static member by its instance id (its member id
// changes at each restart), the member id otherwise.
func identities(ms []offsetstream.Member) []string {
	if len(ms) == 0 {
		return nil
	}
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		if m.InstanceID != "" {
			out = append(out, m.InstanceID)
		} else {
			out = append(out, m.ID)
		}
	}
	return out
}

// moving says that a KIP-848 group is moving its assignment: Assigning or Reconciling.
func moving(state string) bool { return state == "Assigning" || state == "Reconciling" }
