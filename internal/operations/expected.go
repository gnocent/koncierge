package operations

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// ExpectedAlert is an alert that the operation expected: nothing was sent for it. Kept in the operation, for its report.
type ExpectedAlert struct {
	ID   string   `json:"id"`
	Kind string   `json:"kind"`
	Unit []string `json:"unit"` // the units whose stop explains it
	From int64    `json:"from"`
	To   int64    `json:"to"`
	// Root is the id of the root alert of a linked alert that the operation expects through it (ExpectsLinked); empty otherwise.
	Root string `json:"root,omitempty"`
}

// overlaps says that an episode ran while its alert was expected (To 0: no end kept).
func (e ExpectedAlert) overlaps(ep store.Episode) bool {
	return (e.To == 0 || ep.Opened <= e.To) && (ep.Closed == 0 || ep.Closed >= e.From)
}

// heldOf gives, of the episodes of the window, those of the alerts held back: expected while they ran and never sent. An
// episode is only of an alert that lasted long enough to go out, so a brief one is not counted.
func heldOf(expected []ExpectedAlert, episodes []store.Episode) []store.Episode {
	byID := map[string]ExpectedAlert{}
	for _, e := range expected {
		byID[e.ID] = e
	}
	var out []store.Episode
	for _, ep := range episodes {
		if e, ok := byID[ep.Alert]; ok && ep.Notified == 0 && e.overlaps(ep) {
			out = append(out, ep)
		}
	}
	return out
}

// HeldOfReport gives the alerts an ended operation held back as its report froze them, with the units and the root it kept.
func HeldOfReport(frozen []EpisodeRef, expected []ExpectedAlert) []ExpectedAlert {
	var out []ExpectedAlert
	for _, ref := range frozen {
		x := ExpectedAlert{ID: ref.Alert, Kind: ref.Kind, Unit: []string{}, From: ref.From, To: ref.To}
		if i := slices.IndexFunc(expected, func(e ExpectedAlert) bool { return e.ID == ref.Alert }); i >= 0 {
			x.Unit, x.Root = expected[i].Unit, expected[i].Root
		}
		out = append(out, x)
	}
	return out
}

// heldAlerts gives the alerts held back as the operation keeps them, one per episode, dated by the part of the episode that
// was expected: as many as the report counts.
func heldAlerts(expected []ExpectedAlert, episodes []store.Episode, started int64) []ExpectedAlert {
	out := []ExpectedAlert{} // none held is not "not read"
	for _, ep := range heldOf(expected, episodes) {
		i := slices.IndexFunc(expected, func(e ExpectedAlert) bool { return e.ID == ep.Alert })
		x := expected[i]
		x.From = max(ep.Opened, x.From, started)
		if x.To == 0 || ep.Closed == 0 {
			x.To = ep.Closed
		} else {
			x.To = min(ep.Closed, x.To)
		}
		out = append(out, x)
	}
	return out
}

// eventSlack is how far before the going down of a unit an event may be dated and still be its own: the journal dates an event by
// its capture, which is up to a capture before the moment it was seen.
const eventSlack = 60_000

// coveredKinds are the problems that the stop of a unit causes, and that an operation expects (the rule is strict: arbitrage 4 of
// the plan). broker_mute is added for a broker that leads nothing; leaders_not_preferred is expected all the window long.
var coveredKinds = []string{diag.KindMachineLost, diag.KindBrokerLost, diag.KindRackLost, diag.KindBrokerFenced, diag.KindOutOfISR, diag.KindAgentSilent}

// Expects says whether the operation in progress expects a problem, and the units it is about. It is the rule of what does not
// go to the channels during a maintenance, and the rule is that of a safe operation: a problem is expected only if
//   - its kind is one that the stop of a unit causes (broker_mute: only for a broker that leads nothing now);
//   - every broker it names is in a unit in progress that the declared parallelism covers (those beyond it are not), and that
//     did not stay down too long (State.Overdue);
//   - it puts no partition offline and none under its minimum: a loss that does is never expected.
//
// leaders_not_preferred is expected for the whole window. It never covers partitions_offline, under_min_isr, collection_failed,
// nor anything outside the window.
func Expects(st State, iss *diag.Issue) ([]string, bool) {
	if !st.Op.Active() {
		return nil, false
	}
	if iss.Kind == diag.KindLeadersNotPreferred {
		return []string{}, true
	}
	if iss.Kind == diag.KindBrokersVersionsMixed { // the climb of a version is what a version_upgrade does: no unit explains it
		return []string{}, st.Op.Kind == store.OperationVersionUpgrade
	}
	if iss.Kind == diag.KindLeadershipAway { // the leaders held by a broker set aside before its stop: expected for the brokers the operation covers
		return coveredUnits(st, iss.Focus.Brokers)
	}
	switch {
	case slices.Contains(coveredKinds, iss.Kind):
	case iss.Kind == diag.KindBrokerMute:
		for _, b := range iss.Focus.Brokers {
			if st.Cur.Leaders[b] > 0 {
				return nil, false
			}
		}
	default:
		return nil, false
	}
	if iss.Counts.Offline != 0 || iss.Counts.UnderMinISR != 0 || len(iss.Focus.Brokers) == 0 {
		return nil, false
	}
	overlap := map[string]bool{}
	for _, u := range st.Units {
		overlap[u.Unit] = u.Overlap
	}
	for _, id := range st.Overdue { // no longer the stop that was planned
		overlap[id] = true
	}
	units := map[int32]string{}
	for _, id := range st.Within {
		if overlap[id] { // beyond the parallelism for good: nothing is expected of it, whatever the other units do
			continue
		}
		for _, d := range st.Defs {
			if d.ID == id {
				for _, b := range d.Brokers {
					units[b] = id
				}
			}
		}
	}
	var ids []string
	for _, b := range iss.Focus.Brokers {
		u, ok := units[b]
		if !ok {
			return nil, false
		}
		if !slices.Contains(ids, u) {
			ids = append(ids, u)
		}
	}
	slices.Sort(ids)
	return ids, true
}

// coveredUnits gives the units of the operation (in progress or not: the leaders are taken off before the stop) that hold every
// one of the brokers; none of them in the operation, or no broker, nothing is expected.
func coveredUnits(st State, brokers []int32) ([]string, bool) {
	var ids []string
	for _, b := range brokers {
		found := false
		for _, d := range st.Defs {
			if slices.Contains(d.Brokers, b) && !slices.Contains(st.Overdue, d.ID) {
				found = true
				if !slices.Contains(ids, d.ID) {
					ids = append(ids, d.ID)
				}
			}
		}
		if !found {
			return nil, false
		}
	}
	slices.Sort(ids)
	return ids, len(ids) > 0
}

// linkedKinds are the linked problems that an expected stop causes and that lose nothing: a silent agent and a group that
// rebalances. Every other linked kind of a root that the operation expects rings.
var linkedKinds = []string{diag.KindAgentSilent, diag.KindHostAgentSilent, diag.KindRebalancing}

// ExpectsLinked says whether the operation in progress expects a problem linked to a root that it expects itself (and that the
// reading still shows): its kind is one of linkedKinds, every object of it touches that root, it is no worse than it, and it
// puts no partition offline nor under its minimum. It gives the units of the root.
func ExpectsLinked(st State, root, iss *diag.Issue) ([]string, bool) {
	if root == nil || iss == nil || iss.Link == nil || iss.Link.Root != root.ID || !iss.Link.All() || !slices.Contains(linkedKinds, iss.Kind) ||
		diag.Worse(iss.Severity, root.Severity) || iss.Counts.Offline != 0 || iss.Counts.UnderMinISR != 0 {
		return nil, false
	}
	return Expects(st, root)
}

// ExpectsEvent says whether the operation in progress expects an event of the journal: the leaving, the joining and the restart of the
// brokers of the units that went down (judged at the date of the event, with a margin), and the changes of leader in the window.
// the change of version of a broker during a version_upgrade. Never the others (isr_*, partition_offline).
func ExpectsEvent(st State, ev store.Event, now int64) bool {
	if !st.Op.Active() {
		return false
	}
	switch ev.Type {
	case store.EvBrokerReleaseChanged: // the new version of a broker is the work of a version_upgrade
		return st.Op.Kind == store.OperationVersionUpgrade && ev.TsHi >= st.Op.Started-eventSlack
	case store.EvLeaderChanged:
		return ev.TsHi >= st.Op.Started-eventSlack
	case store.EvBrokerLeft, store.EvBrokerJoined, store.EvBrokerRestarted:
		id, err := strconv.Atoi(ev.Subject)
		if err != nil {
			return false
		}
		for _, u := range st.Units {
			if u.Down == 0 || u.Overlap {
				continue
			}
			for _, d := range st.Defs {
				if d.ID != u.Unit || !slices.Contains(d.Brokers, int32(id)) {
					continue
				}
				end := now
				if over := overAt(u); over > 0 {
					end = over
				}
				if ev.TsHi >= u.Down-eventSlack && ev.TsHi <= end+eventSlack {
					return true
				}
			}
		}
	}
	return false
}

// Expects is the hook of the alert engine for a cluster: the operation in progress and the alert it expects. The set of the alerts
// expected is kept (for the report), written with the next step.
func (r *Runner) Expects(iss *diag.Issue) (int64, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st == nil {
		return 0, "", false
	}
	units, ok := Expects(*r.st, iss)
	if !ok {
		return 0, "", false
	}
	r.keepExpected(iss, units, "")
	return r.st.Op.ID, r.st.Op.Kind, true
}

// ExpectsLinked is the hook of the alert engine for a problem linked to a root: it is kept in the set of the alerts expected, with
// the root it hangs on.
func (r *Runner) ExpectsLinked(root, iss *diag.Issue) (int64, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st == nil {
		return 0, "", false
	}
	units, ok := ExpectsLinked(*r.st, root, iss)
	if !ok {
		return 0, "", false
	}
	r.keepExpected(iss, units, root.ID)
	return r.st.Op.ID, r.st.Op.Kind, true
}

// keepExpected records an alert expected, or refreshes its date (mu held).
func (r *Runner) keepExpected(iss *diag.Issue, units []string, root string) {
	now := r.d.Clock.Now().UnixMilli()
	for i := range r.expected {
		if r.expected[i].ID == iss.ID {
			if r.expected[i].To != now || !slices.Equal(r.expected[i].Unit, units) || r.expected[i].Root != root {
				r.expected[i].To, r.expected[i].Unit, r.expected[i].Root, r.dirty = now, units, root, true
			}
			return
		}
	}
	r.expected = append(r.expected, ExpectedAlert{ID: iss.ID, Kind: iss.Kind, Unit: units, From: now, To: now, Root: root})
	r.dirty = true
}

// ExpectsEvent is the hook of the alert engine for the events of a cluster.
func (r *Runner) ExpectsEvent(ev store.Event) (int64, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st == nil || !ExpectsEvent(*r.st, ev, r.d.Clock.Now().UnixMilli()) {
		return 0, "", false
	}
	return r.st.Op.ID, r.st.Op.Kind, true
}

// saveExpected writes the set of the alerts expected when it changed (mu held).
func (r *Runner) saveExpected(ctx context.Context) error {
	if !r.dirty || r.st == nil {
		return nil
	}
	raw, _ := json.Marshal(r.expected)
	r.dirty = false
	return r.d.Store.SetExpected(ctx, r.st.Op.ID, raw)
}
