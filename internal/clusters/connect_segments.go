package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"sort"

	"koncierge/internal/api"
	"koncierge/internal/connect"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/store"
)

// The segments of the frise of a connector: what it was, in each stretch of the window, from the events of its history.
// Each event leaves the whole state it ends in (its "after"), so that the state at any date is that of the last event before
// it. What is not known is said so, and never filled in with the state before.

// The kinds of segment.
const (
	segState     = "state"      // the connector was in the state the segment gives
	segUnknown   = "unknown"    // before the first event of the history of the Connect cluster: nothing is known
	segPartial   = "partial"    // between the first event and the first complete reading: only the failures were written
	segNotLoaded = "not_loaded" // before the oldest event the answer holds (a window of more than historyEventsMax events)
	segGap       = "gap"        // Connect did not answer, or Koncierge did not read
	segAbsent    = "absent"     // the connector did not exist yet, or no longer
)

// connectSegment is a stretch of the frise.
type connectSegment struct {
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Kind   string `json:"kind"`
	State  string `json:"state,omitempty"`
	Worker string `json:"worker,omitempty"`
	// Tasks are those of the connector in a stretch that holds a state.
	Tasks  []connecthistory.TaskAfter `json:"tasks,omitempty"`
	Reason string                     `json:"reason,omitempty"`
}

// segEvent is an event as the frise reads it: when it was seen, and the state it leaves (nil for an event of the first
// versions, which wrote only a failure and its end).
type segEvent struct {
	Type           string
	ReadLo, ReadHi int64
	After          *connecthistory.After
}

// segInput is what the frise is made of.
type segInput struct {
	From, To int64
	// JournalFrom is the date of the oldest event of the Connect cluster, CompleteFrom the first complete reading (0: none).
	JournalFrom, CompleteFrom int64
	// Events are those of the window, oldest first (by the reading that saw them).
	Events []segEvent
	// Initial is the state at From (nil: not known) and InitialFailed says that an event of the first versions left the connector
	// failed before From.
	Initial       *connecthistory.After
	InitialFailed bool
	// NotLoaded: the window holds more events than the answer, and the oldest are not there.
	NotLoaded bool
	Gaps      []connectGapOut
}

// buildSegments makes the segments of the frise, oldest first.
func buildSegments(in segInput) []connectSegment {
	// The state after the first i events.
	type state struct {
		after  *connecthistory.After
		failed bool // failed, by an event of the first versions
		absent bool
		loaded bool
	}
	states := make([]state, len(in.Events)+1)
	states[0] = state{after: in.Initial, failed: in.InitialFailed, loaded: !in.NotLoaded}
	for i, e := range in.Events {
		s := states[i]
		s.loaded = true
		switch {
		case e.After != nil:
			s.after, s.failed, s.absent = e.After, false, false
		case e.Type == store.EvConnectorFailed:
			s.failed = true
		case e.Type == store.EvConnectorRecovered:
			s.failed = false
		}
		switch e.Type {
		case store.EvConnectorDeleted:
			s.absent = true
		case store.EvConnectorCreated:
			s.absent = false
		}
		states[i+1] = s
	}
	cuts := []int64{in.From, in.To}
	add := func(t int64) {
		if t > in.From && t < in.To {
			cuts = append(cuts, t)
		}
	}
	for _, e := range in.Events {
		add(e.ReadHi)
	}
	add(in.JournalFrom)
	add(in.CompleteFrom)
	for _, g := range in.Gaps {
		add(g.From)
		add(g.To)
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	var out []connectSegment
	for k := 0; k+1 < len(cuts); k++ {
		a, b := cuts[k], cuts[k+1]
		seg := connectSegment{From: a, To: b}
		n := sort.Search(len(in.Events), func(i int) bool { return in.Events[i].ReadHi > a })
		st := states[n]
		var gap *connectGapOut
		for i := range in.Gaps {
			if in.Gaps[i].From <= a && a < in.Gaps[i].To {
				gap = &in.Gaps[i]
			}
		}
		period := segUnknown
		switch {
		case in.CompleteFrom > 0 && a >= in.CompleteFrom:
			period = segState
		case in.JournalFrom > 0 && a >= in.JournalFrom:
			period = segPartial
		}
		switch {
		case gap != nil:
			seg.Kind, seg.Reason = segGap, gap.Reason
		case !st.loaded:
			seg.Kind = segNotLoaded
		case period == segUnknown:
			seg.Kind = segUnknown
		case st.absent:
			seg.Kind = segAbsent
		case period == segPartial:
			seg.Kind = segPartial
			if st.failed || (st.after != nil && st.after.Failed()) {
				seg.State = "FAILED"
			}
		case st.after == nil && !st.failed:
			seg.Kind = segAbsent // in the complete period a connector that no event and no first reading holds is not there yet
		case st.after == nil:
			seg.Kind, seg.State = segPartial, "FAILED"
		default:
			seg.Kind, seg.State, seg.Worker, seg.Tasks = segState, st.after.State, st.after.Worker, st.after.Tasks
		}
		if last := len(out) - 1; last >= 0 && sameSegment(out[last], seg) {
			out[last].To = seg.To
			continue
		}
		out = append(out, seg)
	}
	return out
}

func sameSegment(a, b connectSegment) bool {
	return a.Kind == b.Kind && a.State == b.State && a.Worker == b.Worker && a.Reason == b.Reason && slices.Equal(a.Tasks, b.Tasks)
}

// connectFrise reads what the frise of a connector needs besides the events of the window (the oldest event of the history of
// its Connect cluster, the first complete reading, the state before the window, the first reading of the connector) and puts
// it, with the segments, into the answer. evs are the events of the window, newest first.
func (c *Cluster) connectFrise(ctx context.Context, cc *connectCluster, name string, filter store.EventFilter, evs []store.Event, out *connectHistoryOut) error {
	journalFrom, found, err := c.hist.OldestEvent(ctx, store.EventFilter{Types: connectorEventTypes, Subject: cc.cfg.Name})
	if err != nil {
		return err
	}
	if found {
		out.JournalFrom = journalFrom
	}
	read, _, err := c.hist.ConnectReadOf(ctx, cc.cfg.Name)
	if err != nil {
		return err
	}
	out.CompleteFrom = read.SinceMs
	row, present, err := c.hist.ConnectStateOf(ctx, cc.cfg.Name, name)
	if err != nil {
		return err
	}
	if present {
		out.ObservedSince, out.CreatedSeen = row.FirstMs, row.Created
	}
	in := segInput{From: out.From, To: out.To, JournalFrom: out.JournalFrom, CompleteFrom: out.CompleteFrom, NotLoaded: out.Truncated}
	// The events of the window, oldest first.
	for i := len(evs) - 1; i >= 0; i-- {
		e := segEventOf(evs[i])
		if e.ReadHi <= out.To {
			in.Events = append(in.Events, e)
		}
	}
	slices.SortStableFunc(in.Events, func(a, b segEvent) int { return cmp.Compare(a.ReadHi, b.ReadHi) })
	if out.Truncated && len(in.Events) > 0 {
		out.LoadedFrom = in.Events[0].ReadHi
	}
	var before []store.Event
	if !out.Truncated {
		if before, _, err = c.hist.SearchEvents(ctx, 0, out.From-1, filter, 1, nil); err != nil {
			return err
		}
	}
	seenBefore := len(before) > 0
	seedSegments(&in, row, present, before)
	// A connector that is gone: the history knows when, who did it, and until when it stays readable. Its removal may be older than
	// the window: it is looked for in the whole journal.
	if !present {
		gone := slices.IndexFunc(evs, func(e store.Event) bool { return e.Type == store.EvConnectorDeleted })
		var del *store.Event
		if gone >= 0 {
			del = &evs[gone]
		} else {
			found, _, err := c.hist.SearchEvents(ctx, 0, c.clk.Now().UnixMilli(), store.EventFilter{Types: []string{store.EvConnectorDeleted}, Subject: filter.Subject}, 1, nil)
			if err != nil {
				return err
			}
			if len(found) > 0 {
				del = &found[0]
			}
		}
		if del != nil {
			var d struct {
				ReadHi  int64  `json:"read_hi"`
				FirstMs int64  `json:"first_ms"`
				Type    string `json:"type"`
				Group   string `json:"group"`
				By      string `json:"by"`
				Actor   string `json:"actor"`
				AuditID int64  `json:"audit_id"`
			}
			json.Unmarshal(del.Details, &d)
			at := cmp.Or(d.ReadHi, del.TsHi)
			out.Deleted = &connectDeleted{At: at, FirstMs: d.FirstMs, Type: d.Type, Group: d.Group, By: d.By, Actor: d.Actor, AuditID: d.AuditID,
				ReadableUntil: at + c.Cfg.Retention.EventsKept().Milliseconds()}
		}
	}
	if gap, ok := c.liveGap(cc, read, out.To); ok {
		out.Gaps = append(out.Gaps, gap)
		slices.SortFunc(out.Gaps, func(a, b connectGapOut) int { return cmp.Compare(b.From, a.From) })
	}
	in.Gaps = slices.Clone(out.Gaps)
	slices.Reverse(in.Gaps)
	if !present && len(evs) == 0 && !seenBefore && cc.snapshot().tried && !slices.ContainsFunc(cc.snapshot().list, func(x connect.Connector) bool { return x.Name == name }) {
		return api.NotFound("unknown connector")
	}
	out.Segments = buildSegments(in)
	return nil
}

// seedSegments gives the frise what stands before the events of its window: the state at its start, from the last event
// before it (before, newest first; not read when the events were not all loaded) or what the first reading saw, and the
// first reading of the connector when it falls in the window.
func seedSegments(in *segInput, row store.ConnectState, present bool, before []store.Event) {
	var first *connecthistory.After
	if present {
		first = firstStateOf(row)
	}
	if !in.NotLoaded {
		switch {
		case len(before) > 0:
			e := segEventOf(before[0])
			switch {
			case e.After != nil && e.Type != store.EvConnectorDeleted:
				in.Initial = e.After
			case e.After == nil && e.Type == store.EvConnectorFailed:
				in.InitialFailed = true
			}
			// An event of the first versions (a failure or its end, with no state) comes before the first reading of v30, which
			// has seen the connector since: from then on its state is the one it kept, never an empty frise for a connector that runs.
			if e.After == nil && present && !row.Created && first != nil && row.FirstMs <= in.From {
				in.Initial, in.InitialFailed = first, false
			}
		case present && row.FirstMs <= in.From:
			in.Initial = first
		}
	}
	// A connector there at the first reading has its state from then on.
	if present && !row.Created && first != nil && row.FirstMs > in.From && row.FirstMs <= in.To {
		in.Events = append(in.Events, segEvent{Type: "first", ReadLo: row.FirstMs, ReadHi: row.FirstMs, After: first})
		slices.SortStableFunc(in.Events, func(a, b segEvent) int { return cmp.Compare(a.ReadHi, b.ReadHi) })
	}
}

// liveGap is the gap that no event says yet: a Connect that does not answer now, from its last successful reading.
func (c *Cluster) liveGap(cc *connectCluster, read store.ConnectRead, to int64) (connectGapOut, bool) {
	now := c.clk.Now().UnixMilli()
	if read.DownMs <= 0 || read.OkMs <= 0 || read.OkMs >= to || now-read.OkMs <= connecthistory.GapAfter.Milliseconds() {
		return connectGapOut{}, false
	}
	reason := connecthistory.ReasonUnreachable
	if rd := cc.snapshot(); rd.err != nil {
		reason = connecthistory.Reason(rd.err)
	}
	return connectGapOut{From: read.OkMs, To: min(now, to), DurationMs: now - read.OkMs, Reason: reason}, true
}

// firstStateOf gives the state a connector had at its first reading, or the one of its last reading when the first does not read.
func firstStateOf(row store.ConnectState) *connecthistory.After {
	p, err := connecthistory.Decode(row)
	if err != nil {
		var a connecthistory.After
		if json.Unmarshal([]byte(row.FirstState), &a) != nil {
			return nil
		}
		return &a
	}
	if p.First.State != "" {
		return &p.First
	}
	if p.After.State != "" {
		return &p.After
	}
	return nil
}

// segEventOf reads an event of the journal as the frise does.
func segEventOf(e store.Event) segEvent {
	var d struct {
		ReadLo int64                 `json:"read_lo"`
		ReadHi int64                 `json:"read_hi"`
		After  *connecthistory.After `json:"after"`
	}
	json.Unmarshal(e.Details, &d)
	return segEvent{Type: e.Type, ReadLo: d.ReadLo, ReadHi: cmp.Or(d.ReadHi, e.TsHi), After: d.After}
}
