package clusters

// The gestures of the lanes: what the journal holds of the cluster over the period, for its operators.

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// lanesMostGestures bounds the gestures listed one by one.
const lanesMostGestures = 200

// lanesGestureCell is [at, n, failed, denied, unsure]: n is everything, failed leaves out the unsure ones.
type lanesGestureCell [5]int64

type lanesGestures struct {
	Total   int                `json:"total"`
	Natures map[string]int     `json:"natures"`
	Cells   []lanesGestureCell `json:"cells"` // outside the focus
	Inner   []lanesGestureCell `json:"inner,omitempty"`
	Items   []lanesGesture     `json:"items"`
}

type lanesGesture struct {
	ID     int64  `json:"id"` // 0: a change that the collection saw
	Change string `json:"change_id,omitempty"`
	Ts     int64  `json:"ts"`
	Actor  string `json:"actor"`
	Action string `json:"action"`
	Target string `json:"target,omitempty"` // without the cluster
	// Leaders says which election of leaders this was: "balance" or "away"; absent: the preferred ones, or another action.
	Leaders string `json:"leaders,omitempty"`
	// Cluster is given by the audit of every cluster only.
	Cluster string `json:"cluster,omitempty"`
	// Rescue says that a connection was by the rescue account.
	Rescue bool `json:"rescue,omitempty"`
	// Off says that the entry is outside the usual hours of its account; absent: not judged.
	Off    *bool  `json:"off,omitempty"`
	Nature string `json:"nature"`
	Failed bool   `json:"failed,omitempty"`
	// Unsure says that a failed entry has no answer from Kafka: it may have been done. It is counted apart from the failures.
	Unsure bool `json:"unsure,omitempty"`
}

// leadersSaid tells a balance of the leaders, or their removal from brokers, from the election of the preferred ones: the
// action is the same, the details say which.
func leadersSaid(e store.AuditEntry) string {
	if store.AuditActionKind(e.Action) != "placement.leaders" {
		return ""
	}
	var d struct {
		Away  any `json:"away"`
		After struct {
			Spread any `json:"leader_spread"`
		} `json:"after"`
	}
	_ = json.Unmarshal(e.Details, &d) // unreadable details say nothing
	switch away := d.Away.(type) {
	case bool:
		if away {
			return "away"
		}
	case []any:
		if len(away) > 0 {
			return "away"
		}
	}
	if d.After.Spread != nil {
		return "balance"
	}
	return ""
}

// gestureFailed says that an action was tried and did not do all it was asked; a refusal is told apart, by its nature.
func gestureFailed(e store.AuditEntry) bool {
	nature, _ := store.ClassifyAudit(e.Action, e.Details)
	return nature != store.NatureDenied && (strings.HasPrefix(e.Action, "action.failed.") || strings.HasPrefix(e.Action, "action.partial."))
}

// gestureUnsure says that a failed action has no answer from the system it wrote to: it is to check, not known to have failed.
func gestureUnsure(e store.AuditEntry) bool {
	if !gestureFailed(e) {
		return false
	}
	var d struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(e.Details, &d)
	return d.State == resultUnknown
}

// lanesGestures counts the journal of the cluster in the columns of the events, and lists the refusals and the failures,
// then what the focus holds, then the newest. f gives the object and the text asked for.
func (h *handlers) lanesGestures(ctx context.Context, rd api.AuditReader, parts []lanesPart, f store.EventFilter) (*lanesGestures, bool, error) {
	st := h.s.Store()
	out := &lanesGestures{Natures: map[string]int{}, Cells: []lanesGestureCell{}, Items: []lanesGesture{}}
	query := rd.Query(store.AuditQuery{Object: f.Subject, Text: f.Search})
	partial := false
	find := func(q store.AuditQuery) ([]store.AuditEntry, error) {
		page, err := st.AuditsFind(ctx, q)
		partial = partial || page.Stopped
		return page.Entries, err
	}
	var bad, framed, newest []store.AuditEntry
	for _, p := range parts {
		q := query
		q.From, q.To = p.from, p.to-1
		offset := (p.width - p.from%p.width) % p.width
		counts, err := st.AuditCounts(ctx, q, store.AuditCountsOptions{Width: p.width, Offset: offset, Keep: rd.Keep})
		if err != nil {
			return nil, false, err
		}
		out.Total += counts.Total
		for nature, n := range counts.Natures {
			out.Natures[nature] += n
		}
		// The failures: their prefix is searched as a text, and what only holds it elsewhere is left out.
		var failed []store.AuditEntry
		for _, prefix := range []string{"action.failed.", "action.partial."} {
			fq := q
			if fq.Text == "" {
				fq.Text = prefix
			}
			got, err := find(fq)
			if err != nil {
				return nil, false, err
			}
			partial = partial || len(got) >= store.MaxAuditPage
			for _, e := range got {
				if strings.HasPrefix(e.Action, prefix) && gestureFailed(e) {
					failed = append(failed, e)
				}
			}
		}
		denied := q
		denied.Nature, denied.Limit = store.NatureDenied, lanesMostGestures
		refused, err := find(denied)
		if err != nil {
			return nil, false, err
		}
		q.Limit = lanesMostGestures
		last, err := find(q)
		if err != nil {
			return nil, false, err
		}
		bad = append(append(bad, refused...), failed...)
		if p.inner {
			framed = append(framed, last...)
		} else {
			newest = append(newest, last...)
		}
		failures, unsure := map[int64]int64{}, map[int64]int64{}
		for _, e := range failed {
			by := failures
			if gestureUnsure(e) {
				by = unsure
			}
			by[(e.Ts+offset)/p.width*p.width-offset]++
		}
		for _, col := range counts.Columns {
			cell := lanesGestureCell{col.Start, int64(col.Total), failures[col.Start], int64(col.Natures[store.NatureDenied]), unsure[col.Start]}
			if p.inner {
				out.Inner = append(out.Inner, cell)
			} else {
				out.Cells = append(out.Cells, cell)
			}
		}
	}
	latest := func(a, b store.AuditEntry) int { return cmp.Or(cmp.Compare(b.Ts, a.Ts), cmp.Compare(b.ID, a.ID)) }
	listed := map[int64]bool{}
	for _, list := range [][]store.AuditEntry{bad, framed, newest} {
		slices.SortFunc(list, latest)
		for _, e := range list {
			if listed[e.ID] || len(out.Items) >= lanesMostGestures {
				continue
			}
			listed[e.ID] = true
			nature, _ := store.ClassifyAudit(e.Action, e.Details)
			_, target, _ := strings.Cut(e.Target, "/")
			out.Items = append(out.Items, lanesGesture{ID: e.ID, Ts: e.Ts, Actor: e.Actor, Action: e.Action, Leaders: leadersSaid(e), Target: target,
				Nature: nature, Failed: gestureFailed(e), Unsure: gestureUnsure(e)})
		}
	}
	slices.SortFunc(out.Items, func(a, b lanesGesture) int { return cmp.Or(cmp.Compare(a.Ts, b.Ts), cmp.Compare(a.ID, b.ID)) })
	return out, partial, nil
}
