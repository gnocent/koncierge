package clusters

// What happened around the gestures of the audit: the alerts, the events and the operations of every cluster where the caller
// has a role, in one answer, and what followed one gesture.

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

const (
	aroundAtOnce = 4
	// aroundAlone bounds the reading of one cluster, which goes on for the next answer when this one does not wait.
	aroundAlone = 30 * time.Second
)

// auditAroundWait is how long an answer waits for the clusters; a variable for the tests.
var auditAroundWait = time.Second

type aroundTold struct {
	lanesTold
	Cluster string `json:"cluster"`
	ID      string `json:"id,omitempty"` // of an event that a link names
}

type aroundAlert struct {
	lanesAlert
	Cluster string `json:"cluster"`
}

type aroundOperation struct {
	lanesOperation
	Cluster string `json:"cluster"`
}

// aroundLink ties the gesture asked to an event (id: a string) or to an alert (id: the episode).
type aroundLink struct {
	To   string `json:"to"`
	ID   any    `json:"id"`
	Link string `json:"link"`
}

type aroundEvents struct {
	Total      int            `json:"total"`
	Severities map[string]int `json:"severities"`
	Kinds      []lanesKind    `json:"kinds"`
	Told       []aroundTold   `json:"told"`
}

type aroundAnswer struct {
	From       int64             `json:"from"`
	To         int64             `json:"to"`
	StepMs     int64             `json:"step_ms"`
	Events     aroundEvents      `json:"events"`
	Alerts     []aroundAlert     `json:"alerts"`
	Operations []aroundOperation `json:"operations"`
	Gaps       []lanesGap        `json:"gaps"` // when none of the clusters read was collected
	Away       []string          `json:"away"` // the clusters not read in time
	Links      []aroundLink      `json:"links"`
	Partial    bool              `json:"partial,omitempty"`
}

func (h *handlers) auditAround(w http.ResponseWriter, r *http.Request) {
	me := h.s.User(r)
	// Who operates nothing has only its own gestures to follow.
	rd, ok := h.s.AuditReader(w, r, api.BoolParam(r, "mine", false) || !me.Operates())
	if !ok {
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	if r.URL.Query().Get("to") == "" { // "now" to the minute, so that the memory of a minute is of use
		up := (to + 59_999) / 60_000 * 60_000
		if r.URL.Query().Get("from") == "" {
			from += up - to
		}
		to = up
	}
	from = max(from, to-auditGesturesDays*24*3600*1000)
	cols, err := api.IntParam(r, "cols", 240, 60, 240)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var entry int64
	if v := r.URL.Query().Get("entry"); v != "" {
		if entry, err = strconv.ParseInt(v, 10, 64); err != nil {
			h.s.Fail(w, r, api.BadRequest("entry is the number of an entry of the journal"))
			return
		}
	}
	read, away := h.aroundRead(r.Context(), me, from, to, int64(cols))
	out := mergeAround(from, to, (to-from+int64(cols)-1)/int64(cols), read)
	out.Away = away
	if entry > 0 {
		if err := h.aroundLinks(r.Context(), rd, me, entry, read, &out); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// aroundRead reads the lanes of the clusters where me has a role, a few at once; away are those not read in time.
func (h *handlers) aroundRead(ctx context.Context, me auth.User, from, to, cols int64) (map[string]*lanesAnswer, []string) {
	type done struct {
		id  string
		ans *lanesAnswer
		err error
	}
	var clusters []*Cluster
	away := []string{}
	for _, c := range h.reg.List() {
		switch {
		case me.RoleOn(c.Cfg.ID) == auth.RoleNone:
		case c.err != nil || c.coll == nil:
			away = append(away, c.Cfg.ID)
		default:
			clusters = append(clusters, c)
		}
	}
	answers := make(chan done, len(clusters))
	turns := make(chan struct{}, aroundAtOnce)
	wait, stop := context.WithTimeout(ctx, auditAroundWait)
	defer stop()
	now := h.s.Now().UnixMilli()
	waiting := map[string]bool{}
	for _, c := range clusters {
		waiting[c.Cfg.ID] = true
		key := c.Cfg.ID + "|" + strconv.FormatInt(from, 10) + "|" + strconv.FormatInt(to, 10) + "|" + strconv.FormatInt(cols, 10)
		go func() {
			ans, err := h.reg.aroundMem.kept(key, now, func() (*lanesAnswer, error) {
				select {
				case turns <- struct{}{}:
				case <-wait.Done():
					return nil, wait.Err()
				}
				defer func() { <-turns }()
				alone, cancel := context.WithTimeout(context.WithoutCancel(ctx), aroundAlone)
				defer cancel()
				return h.lanes(alone, c, from, to, cols, nil, -1, store.EventFilter{}, nil)
			})
			answers <- done{c.Cfg.ID, ans, err}
		}()
	}
	read := map[string]*lanesAnswer{}
	for len(waiting) > 0 {
		select {
		case d := <-answers:
			delete(waiting, d.id)
			if d.err != nil {
				away = append(away, d.id)
			} else {
				read[d.id] = d.ans
			}
		case <-wait.Done():
			away = slices.AppendSeq(away, maps.Keys(waiting))
			waiting = nil
		}
	}
	slices.Sort(away)
	return read, away
}

// mergeAround adds up the lanes of the clusters. What is in them is kept and shared: nothing of it is written to.
func mergeAround(from, to, step int64, read map[string]*lanesAnswer) aroundAnswer {
	out := aroundAnswer{From: from, To: to, StepMs: step, Alerts: []aroundAlert{}, Operations: []aroundOperation{}, Gaps: []lanesGap{},
		Links: []aroundLink{}, Events: aroundEvents{Severities: map[string]int{store.SevSevere: 0, store.SevWarn: 0, store.SevInfo: 0, LevelExpected: 0},
			Kinds: []lanesKind{}, Told: []aroundTold{}}}
	cells := map[string]map[int64]lanesCell{}
	unkept := map[string]bool{}
	var gaps []lanesGap
	first := true
	for _, id := range slices.Sorted(maps.Keys(read)) {
		a := read[id]
		out.Partial = out.Partial || a.Partial
		out.Events.Total += a.Events.Total
		for level, n := range a.Events.Severities {
			out.Events.Severities[level] += n
		}
		for _, k := range a.Events.Kinds {
			if cells[k.Kind] == nil {
				cells[k.Kind], unkept[k.Kind] = map[int64]lanesCell{}, true
			}
			unkept[k.Kind] = unkept[k.Kind] && k.unkept
			for _, c := range k.Cells {
				sum := cells[k.Kind][c[0]]
				sum[0] = c[0]
				for i := 1; i < len(c); i++ {
					sum[i] += c[i]
				}
				cells[k.Kind][c[0]] = sum
			}
		}
		for _, t := range a.Events.Told {
			out.Events.Told = append(out.Events.Told, aroundTold{lanesTold: t, Cluster: id})
		}
		for _, x := range a.Alerts {
			out.Alerts = append(out.Alerts, aroundAlert{x, id})
		}
		for _, x := range a.Operations {
			out.Operations = append(out.Operations, aroundOperation{x, id})
		}
		if first {
			gaps, first = a.Gaps, false
		} else {
			gaps = bothGaps(gaps, a.Gaps)
		}
	}
	out.Gaps = append(out.Gaps, gaps...)
	for _, k := range lanesKinds {
		by, ok := cells[k.name]
		if !ok {
			continue
		}
		line := lanesKind{Kind: k.name, Cells: []lanesCell{}, unkept: unkept[k.name]}
		for _, at := range slices.Sorted(maps.Keys(by)) {
			line.Cells = append(line.Cells, by[at])
			line.Total += int(by[at][1])
		}
		out.Events.Kinds = append(out.Events.Kinds, line)
	}
	slices.SortStableFunc(out.Events.Told, func(a, b aroundTold) int {
		return cmp.Or(cmp.Compare(toldRank(a.Level), toldRank(b.Level)), cmp.Compare(b.Count, a.Count), cmp.Compare(b.Ts, a.Ts))
	})
	out.Events.Told = out.Events.Told[:min(len(out.Events.Told), lanesMostTold)]
	slices.SortStableFunc(out.Alerts, func(a, b aroundAlert) int { return cmp.Compare(a.From, b.From) })
	slices.SortStableFunc(out.Operations, func(a, b aroundOperation) int { return cmp.Compare(a.From, b.From) })
	return out
}

func toldRank(level string) int { return slices.Index(lanesLevels, level) }

// bothGaps keeps the time that is in a hole of both lists.
func bothGaps(a, b []lanesGap) []lanesGap {
	var out []lanesGap
	for _, x := range a {
		for _, y := range b {
			if from, to := max(x.From, y.From), min(x.To, y.To); from < to {
				out = append(out, lanesGap{From: from, To: to, Ongoing: x.Ongoing && y.Ongoing})
			}
		}
	}
	return out
}

// aroundLinks tells what followed one gesture: the events that it made, and the first alert opened on its object within the
// hour, which follows it in time only. A gesture that the reader may not see has no link.
func (h *handlers) aroundLinks(ctx context.Context, rd api.AuditReader, me auth.User, id int64, read map[string]*lanesAnswer, out *aroundAnswer) error {
	e, err := h.gestureEntry(ctx, rd, id)
	var refused *api.HTTPError
	if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	cluster, target, found := strings.Cut(e.Target, "/")
	c, ok := h.reg.Get(cluster)
	if !found || !ok || me.RoleOn(cluster) == auth.RoleNone || c.err != nil || c.coll == nil {
		return nil
	}
	detail, err := h.gestureDetail(ctx, rd, c, id)
	if err != nil {
		return err
	}
	if detail.Result == resultDenied || detail.Result == resultFailed {
		return nil // nothing was written: nothing follows
	}
	// The worst first, then one event of each type and object, a few in all.
	changes := slices.Clone(detail.changes)
	slices.SortStableFunc(changes, func(a, b Change) int {
		return cmp.Or(cmp.Compare(toldRank(a.Severity), toldRank(b.Severity)), cmp.Compare(a.TsHi, b.TsHi))
	})
	linked := map[string]bool{}
	var told []aroundTold
	for _, ch := range changes {
		if len(told) == lanesMostTold || ch.TsHi < out.From || ch.TsHi >= out.To || linked[ch.Type] {
			continue
		}
		linked[ch.Type] = true
		told = append(told, aroundTold{lanesTold: lanesTold{Ts: ch.TsHi, Type: ch.Type, Level: ch.Severity, Subject: ch.Subject, Count: 1},
			Cluster: cluster, ID: ch.ID})
		out.Links = append(out.Links, aroundLink{To: "event", ID: ch.ID, Link: linkEstablished})
	}
	// A linked event takes the place of what tells the same.
	out.Events.Told = slices.DeleteFunc(out.Events.Told, func(t aroundTold) bool {
		return slices.ContainsFunc(told, func(x aroundTold) bool { return x.Cluster == t.Cluster && x.Type == t.Type && x.Subject == t.Subject })
	})
	out.Events.Told = append(told, out.Events.Told...)
	out.Events.Told = out.Events.Told[:min(len(out.Events.Told), lanesMostTold)]
	a := read[cluster]
	if a == nil || target == "" {
		return nil
	}
	for _, x := range a.Alerts { // oldest first
		if x.From >= e.Ts && x.From <= e.Ts+lanesBefore && (x.Object.Name == target || slices.Contains(x.Objects, target)) {
			out.Links = append(out.Links, aroundLink{To: "alert", ID: x.ID, Link: linkTime})
			break
		}
	}
	return nil
}
