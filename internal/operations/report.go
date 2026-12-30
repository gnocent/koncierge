package operations

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"koncierge/internal/alerts"
	"koncierge/internal/store"
)

// Kinds of a moment of the sequence of a report.
const (
	SeqDown    = "down"
	SeqBack    = "back"
	SeqSynced  = "synced"
	SeqChecked = "checked"
	SeqDeduced = "deduced"
	SeqMarked  = "marked"
)

// Kinds of a moment at risk.
const (
	RiskUnderMinISR = "under_min_isr" // an episode of partitions under their minimum in the window
	RiskOffline     = "partitions_offline"
	RiskLossSent    = "loss_sent" // the alert of a loss went out: it carried partitions under their minimum or the broker led
	RiskOverlap     = "overlap"   // a unit went down beyond the declared parallelism
	RiskEarly       = "early"     // a unit went down while the advice was to wait
)

// SeqEvent is a moment of the operation: what happened to a unit, and when.
type SeqEvent struct {
	At      int64   `json:"at"`
	Unit    string  `json:"unit"`
	Kind    string  `json:"kind"`
	Verdict Verdict `json:"verdict,omitempty"`
}

// Risk is a moment at risk of the window.
type Risk struct {
	Kind  string `json:"kind"`
	Unit  string `json:"unit,omitempty"`
	Alert string `json:"alert,omitempty"` // the id of the alert of the episode
	From  int64  `json:"from"`
	To    int64  `json:"to,omitempty"` // 0: still going on at the end
}

// EpisodeRef is an episode of the window, in the report: what was expected, under a silence, or sent.
type EpisodeRef struct {
	ID      int64  `json:"id"`
	Alert   string `json:"alert"`
	Kind    string `json:"kind"`
	Subject string `json:"subject,omitempty"`
	From    int64  `json:"from"`
	To      int64  `json:"to,omitempty"`
}

// Report is what an operation says of itself once it ended, frozen: what was done, forgotten, risked, what went to the channels
// and what did not, and the cluster after it face to the cluster before.
type Report struct {
	Start    int64      `json:"start"`
	End      int64      `json:"end"`
	Duration int64      `json:"duration"`
	EndedBy  string     `json:"ended_by"`
	Sequence []SeqEvent `json:"sequence"`
	Restarts int        `json:"restarts"` // every restart counts, those of a unit restarted twice both
	// Forgotten are the units that were not seen stopped (and no one said them done): the operation did not touch them, or it
	// went by between two captures.
	Forgotten []string `json:"forgotten"`
	// Unseen are the units a person marked done though none was seen stopped.
	Unseen []string `json:"unseen"`
	Risks  []Risk   `json:"risks"`
	// Expected are the alerts the operation expected (nothing was sent), Silenced those that a silence of the cluster held back,
	// Sent those that went out.
	Expected []EpisodeRef `json:"expected"`
	Silenced []EpisodeRef `json:"silenced"`
	Sent     []EpisodeRef `json:"sent"`
	// Unsent are the episodes that carry a date of notification though no channel received them nor holds them in its queue:
	// the channels were none, or all of them filtered the alert out. An older report has none.
	Unsent []EpisodeRef `json:"unsent"`
	// Linked are the alerts linked to a root, held back with it: nothing was sent for them yet (a root of the operation, or of
	// another problem), and they are neither expected nor silenced.
	Linked []EpisodeRef `json:"linked"`
	Before ClusterState `json:"before"`
	After  ClusterState `json:"after"`
	// Leaders gives the leaders by broker before the operation and at its end; NotPreferred is how many partitions are led by a
	// replica that is not their preferred one at the end: the election of the preferred leaders is proposed when it is above 0.
	LeadersBefore map[int32]int `json:"leaders_before"`
	LeadersAfter  map[int32]int `json:"leaders_after"`
	NotPreferred  int           `json:"not_preferred"`
	// NotPreferredWaiting is how many of NotPreferred have a preferred replica out of the ISR: the election is proposed only for the others.
	NotPreferredWaiting int                   `json:"not_preferred_waiting,omitempty"`
	Units               []store.OperationUnit `json:"units"`
}

// ReportInput is what a report is made of.
type ReportInput struct {
	Op       store.Operation
	End      int64
	State    State
	Expected []ExpectedAlert
	Episodes []store.Episode
	Silences []store.Silence
	// Unsent are the episodes dated as notified that no channel received; nil: all went out.
	Unsent map[int64]bool
}

// BuildReport makes the report of an operation (pure).
func BuildReport(in ReportInput) Report {
	op := in.Op
	rp := Report{Start: op.Started, End: in.End, Duration: in.End - op.Started, EndedBy: op.EndedBy, Units: in.State.Units,
		Before: in.State.Before.Cluster, After: in.State.Cur.Cluster, LeadersBefore: in.State.Before.Leaders, LeadersAfter: in.State.Cur.Leaders,
		Sequence: []SeqEvent{}, Forgotten: []string{}, Unseen: []string{}, Risks: []Risk{}, Expected: []EpisodeRef{}, Silenced: []EpisodeRef{}, Sent: []EpisodeRef{}, Unsent: []EpisodeRef{}, Linked: []EpisodeRef{}}
	for _, u := range in.State.Units {
		rp.Restarts += u.Restarts
		if u.Restarts == 0 {
			if u.State == store.UnitMarked {
				rp.Unseen = append(rp.Unseen, u.Unit)
			} else {
				rp.Forgotten = append(rp.Forgotten, u.Unit)
			}
		}
		if u.Deduced && u.Back > 0 {
			rp.Sequence = append(rp.Sequence, SeqEvent{At: u.Back, Unit: u.Unit, Kind: SeqDeduced})
		} else if u.Down > 0 {
			rp.Sequence = append(rp.Sequence, SeqEvent{At: u.Down, Unit: u.Unit, Kind: SeqDown})
			if u.Back > 0 {
				rp.Sequence = append(rp.Sequence, SeqEvent{At: u.Back, Unit: u.Unit, Kind: SeqBack})
			}
		}
		if u.Synced > 0 {
			rp.Sequence = append(rp.Sequence, SeqEvent{At: u.Synced, Unit: u.Unit, Kind: SeqSynced})
		}
		if len(u.Checks) > 0 && (u.State == store.UnitChecked || u.State == store.UnitWorse) {
			var c Checks
			if json.Unmarshal(u.Checks, &c) == nil {
				rp.Sequence = append(rp.Sequence, SeqEvent{At: c.At, Unit: u.Unit, Kind: SeqChecked, Verdict: c.Verdict})
			}
		}
		if u.Overlap {
			rp.Risks = append(rp.Risks, Risk{Kind: RiskOverlap, Unit: u.Unit, From: u.Down})
		}
		if u.Early {
			rp.Risks = append(rp.Risks, Risk{Kind: RiskEarly, Unit: u.Unit, From: u.Down})
		}
	}
	slices.SortStableFunc(rp.Sequence, func(a, b SeqEvent) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Unit, b.Unit)) })
	held := map[int64]bool{}
	for _, ep := range heldOf(in.Expected, in.Episodes) {
		held[ep.ID] = true
	}
	for _, ep := range in.Episodes {
		ref := EpisodeRef{ID: ep.ID, Alert: ep.Alert, Kind: ep.Kind, Subject: ep.Subject, From: max(ep.Opened, op.Started), To: ep.Closed}
		switch ep.Kind {
		case "under_min_isr":
			rp.Risks = append(rp.Risks, Risk{Kind: RiskUnderMinISR, Alert: ep.Alert, From: ref.From, To: ref.To})
		case "partitions_offline":
			rp.Risks = append(rp.Risks, Risk{Kind: RiskOffline, Alert: ep.Alert, From: ref.From, To: ref.To})
		}
		switch {
		case ep.Notified > 0 && !in.Unsent[ep.ID]:
			rp.Sent = append(rp.Sent, ref)
			if slices.Contains(coveredKinds, ep.Kind) {
				rp.Risks = append(rp.Risks, Risk{Kind: RiskLossSent, Alert: ep.Alert, From: ref.From, To: ref.To})
			}
		case held[ep.ID]:
			rp.Expected = append(rp.Expected, ref)
		case overlapping(in.Silences, ep, cmp.Or(ep.Closed, in.End)):
			rp.Silenced = append(rp.Silenced, ref)
		case ep.Root != 0:
			rp.Linked = append(rp.Linked, ref)
		case ep.Notified > 0:
			rp.Unsent = append(rp.Unsent, ref)
		}
	}
	slices.SortStableFunc(rp.Risks, func(a, b Risk) int { return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.Kind, b.Kind)) })
	rp.NotPreferred = NotPreferred(in.State.Cur)
	rp.NotPreferredWaiting = NotPreferredWaiting(in.State.Cur)
	return rp
}

// NotPreferredWaiting is how many of NotPreferred wait for their preferred replica to be in the ISR: an election gives nothing to them.
func NotPreferredWaiting(s Snapshot) int {
	if s.Away == nil {
		return 0
	}
	return s.Away.Waiting
}

// NotPreferred is how many partitions of a state are led by a replica that is not their preferred one, those that wait for their
// preferred replica included (NotPreferredWaiting): by source.Partition.Away when the snapshot has it.
func NotPreferred(s Snapshot) (out int) {
	if s.Away != nil {
		return s.Away.Fixable + s.Away.Waiting
	}
	for b, n := range s.Leaders {
		out += n - s.Preferred[b]
	}
	return out
}

// overlapping says whether silences covered ep at some instant from its opening to end. Only those running together
// count: one silence per object covers nothing when one was lifted before the next was made.
func overlapping(silences []store.Silence, ep store.Episode, end int64) bool {
	// What covers can only start to at the opening, or when a silence is made.
	instants := []int64{ep.Opened}
	for _, s := range silences {
		if s.Created > ep.Opened && s.Created < end {
			instants = append(instants, s.Created)
		}
	}
	return slices.ContainsFunc(instants, func(at int64) bool {
		running := slices.DeleteFunc(slices.Clone(silences), func(s store.Silence) bool { return s.Created > at || s.Until <= at })
		return alerts.Silenced(running, ep.Kind, ep.Subject, ep.Items, ep.Total)
	})
}

// buildReport gathers what the report needs from the base and freezes it as JSON; nil for an operation that never started.
func (r *Runner) buildReport(ctx context.Context, op store.Operation, st State, end int64) json.RawMessage {
	if op.Started == 0 {
		return nil
	}
	op.EndedBy = r.endedBy
	eps, err := r.d.Store.EpisodesBetween(ctx, []string{r.d.Cluster}, op.Started, end)
	if err != nil {
		r.d.Log.Error("operations: report episodes", "cluster", r.d.Cluster, "err", err)
	}
	sil, err := r.d.Store.Silences(ctx, r.d.Cluster, op.Started)
	if err != nil {
		r.d.Log.Error("operations: report silences", "cluster", r.d.Cluster, "err", err)
	}
	var unsent map[int64]bool
	for _, ep := range eps {
		if ep.Notified == 0 {
			continue
		}
		sent, err := r.d.Store.StartStands(ctx, ep.ID, "")
		if err != nil {
			// Unknown: the episode stays told.
			r.d.Log.Error("operations: report sending", "cluster", r.d.Cluster, "episode", ep.ID, "err", err)
			continue
		}
		if !sent {
			if unsent == nil {
				unsent = map[int64]bool{}
			}
			unsent[ep.ID] = true
		}
	}
	raw, _ := json.Marshal(BuildReport(ReportInput{Op: op, End: end, State: st, Expected: r.expected, Episodes: eps, Silences: sil, Unsent: unsent}))
	return raw
}
