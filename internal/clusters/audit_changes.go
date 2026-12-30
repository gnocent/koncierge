package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The changes that the collection saw on the clusters, read for the page of the journal of audit as one list: what the history of
// each cluster holds of the types of store.ChangeTypes, merged by date.

// changeReaders bounds how many histories one page reads at the same time.
const changeReaders = 8

// ChangeBudget is how many events of the history of a cluster one call reads when it searches a text.
const ChangeBudget = 50_000

// ChangeHistory is what the page reads of the history of a cluster (store.History).
type ChangeHistory interface {
	SearchEventsBudget(ctx context.Context, from, to int64, f store.EventFilter, limit int, before *store.EventCursor) ([]store.Event, *store.EventCursor, bool, error)
}

// ChangeSource is a cluster whose changes are read. A nil History is a cluster that has none yet (not opened): it is skipped.
type ChangeSource struct {
	ID      string
	History ChangeHistory
}

// Change is one change that the collection saw.
type Change struct {
	// ID names it: <cluster>/<week>/<id>. The id of an event is only unique in its week, so the week it comes from is part of it,
	// for an event of the archive too: the name does not change when the week is archived.
	ID      string
	Cluster string
	store.Event
}

// ChangeQuery is what the page asks of the changes.
type ChangeQuery struct {
	Families []string // the families of the "kind" filter (empty: all)
	Object   string   // an object, with its partitions when it is a topic
	Text     string   // a part of the subject or of the details
	From, To int64    // ms, both included (0: no bound)
	Limit    int
	After    *ChangeCursor
}

// ChangeCursor is the place of a change in the list: newest first, then by cluster, then by id, the newest first. It is the
// cursor of the next page ("cbefore").
type ChangeCursor struct {
	TS      int64
	Cluster string
	ID      int64
}

func (c ChangeCursor) String() string { return fmt.Sprintf("%d/%d/%s", c.TS, c.ID, c.Cluster) }

// ParseChangeCursor reads what String wrote.
func ParseChangeCursor(s string) (ChangeCursor, error) {
	parts := strings.SplitN(s, "/", 3)
	if len(parts) != 3 || parts[2] == "" {
		return ChangeCursor{}, fmt.Errorf("invalid cursor %q", s)
	}
	ts, err1 := strconv.ParseInt(parts[0], 10, 64)
	id, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || ts < 0 || id < 0 {
		return ChangeCursor{}, fmt.Errorf("invalid cursor %q", s)
	}
	return ChangeCursor{TS: ts, Cluster: parts[2], ID: id}, nil
}

// before orders the list: a is before b when it comes first (newer; at the same date the smaller cluster; then the greater id).
func (a ChangeCursor) before(b ChangeCursor) bool {
	if a.TS != b.TS {
		return a.TS > b.TS
	}
	if a.Cluster != b.Cluster {
		return a.Cluster < b.Cluster
	}
	return a.ID > b.ID
}

// ChangePage is a page of changes. Stopped says that a search of a text used its budget on one of the clusters before the page
// was full: Cursor is where to go on. Missing lists the clusters that were not read (no history yet, or an error).
type ChangePage struct {
	Changes []Change
	Stopped bool
	Cursor  *ChangeCursor
	Missing []string
}

func (c Change) cursorOf() ChangeCursor {
	return ChangeCursor{TS: c.TsHi, Cluster: c.Cluster, ID: c.Event.ID}
}

// cursorFor is where the history of a cluster goes on, for a cursor of the merged list: the events before the cursor in the
// order of the list.
func cursorFor(cluster string, after *ChangeCursor) *store.EventCursor {
	switch {
	case after == nil:
		return nil
	case cluster < after.Cluster:
		return &store.EventCursor{TS: after.TS, ID: 0} // the dates before, those of the date having been told
	case cluster == after.Cluster:
		return &store.EventCursor{TS: after.TS, ID: after.ID}
	}
	return &store.EventCursor{TS: after.TS + 1, ID: 0} // up to the date, included
}

// ReadChanges reads the page of changes of some clusters, newest first. A cluster whose history cannot be read does not stop the
// others: it is in Missing.
func ReadChanges(ctx context.Context, sources []ChangeSource, q ChangeQuery) (ChangePage, error) {
	page := ChangePage{Changes: []Change{}}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	types := store.ChangeTypesOf(q.Families)
	if len(types) == 0 {
		return page, nil
	}
	to := q.To
	if to == 0 {
		to = 1<<62 - 1
	}
	f := store.EventFilter{Types: types, Subject: q.Object, Text: q.Text}
	if q.Text != "" {
		f.Budget = ChangeBudget
	}
	// The histories are separate files: they are read together, a few at a time, each into its own place, then merged in the order of
	// the sources (the result does not depend on who finished first).
	type result struct {
		evs     []store.Event
		next    *store.EventCursor
		stopped bool
		err     error
		skipped bool
	}
	results := make([]result, len(sources))
	var wg sync.WaitGroup
	slots := make(chan struct{}, changeReaders)
	for i, src := range sources {
		if src.History == nil {
			results[i].skipped = true
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			r := &results[i]
			r.evs, r.next, r.stopped, r.err = src.History.SearchEventsBudget(ctx, q.From, to, f, limit, cursorFor(src.ID, q.After))
		}()
	}
	wg.Wait()
	var all []Change
	var floor *ChangeCursor // the first of the points where a search of a text stopped
	for i, src := range sources {
		r := results[i]
		if r.skipped {
			page.Missing = append(page.Missing, src.ID)
			continue
		}
		if r.err != nil {
			if ctx.Err() != nil {
				return page, ctx.Err()
			}
			page.Missing = append(page.Missing, src.ID)
			continue
		}
		for _, ev := range r.evs {
			all = append(all, Change{ID: src.ID + "/" + ev.Ref().Week + "/" + strconv.FormatInt(ev.ID, 10), Cluster: src.ID, Event: ev})
		}
		if r.stopped && r.next != nil {
			stop := ChangeCursor{TS: r.next.TS, Cluster: src.ID, ID: r.next.ID}
			if floor == nil || stop.before(*floor) {
				floor = &stop
			}
		}
	}
	slices.SortStableFunc(all, func(a, b Change) int {
		switch {
		case a.cursorOf() == b.cursorOf():
			return cmp.Compare(a.Ref().Week, b.Ref().Week) * -1
		case a.cursorOf().before(b.cursorOf()):
			return -1
		}
		return 1
	})
	// What lies after the point where a search stopped may be missing: it is read on the next call.
	if floor != nil {
		kept := all[:0]
		for _, c := range all {
			if !floor.before(c.cursorOf()) { // up to the stop, the event of the stop included (its search read it)
				kept = append(kept, c)
			}
		}
		all = kept
	}
	switch {
	case len(all) >= limit:
		// A full page: there may be more, and the next one begins after its last change.
		all = all[:limit]
		last := all[limit-1].cursorOf()
		page.Cursor = &last
	case floor != nil:
		page.Stopped, page.Cursor = true, floor
	}
	page.Changes = all
	return page, nil
}

// ChangeSources lists the clusters of ids (all when none is given) as sources of changes, in the order of the registry.
func (r *Registry) ChangeSources(ids []string) []ChangeSource {
	var out []ChangeSource
	for _, c := range r.List() {
		if len(ids) > 0 && !slices.Contains(ids, c.Cfg.ID) {
			continue
		}
		src := ChangeSource{ID: c.Cfg.ID}
		if h := c.History(); h != nil {
			src.History = h
		}
		out = append(out, src)
	}
	return out
}

// GestureReader is what the matching reads of the journal: the gestures that went through on some clusters in a period
// (store.Store).
type GestureReader interface {
	AuditNearPage(ctx context.Context, clusters []string, from, to int64) ([]store.AuditEntry, error)
}

// gestureFor says which gesture of Koncierge made each type of change that has no author in its details: the kind of the action
// (after "action."). A type missing from it is matched by its own audit_id when it has one (the ACL, the positions pushed
// back, the connectors), or not at all.
var gestureFor = map[string][]string{
	store.EvTopicCreated:       {"topic.create"},
	store.EvTopicDeleted:       {"topic.delete"},
	store.EvTopicConfigChanged: {"topic.config"},
	store.EvPartitionsAdded:    {"topic.partitions"},
	store.EvGroupDeleted:       {"offsets.delete", "group.delete"},
}

const (
	gestureLead  = 2 * time.Minute // the clock of the cluster may run ahead of the journal's
	gestureSlack = time.Minute     // the capture is not instant, nor the line of the journal
)

// A change dated by two captures (TsLo: the last one that read the old state, TsHi: the first that read the new) happened somewhere
// between them: a configuration is read every 10 minutes on a large cluster, so TsLo may be far from TsHi. What can explain it is a
// gesture of Koncierge that went through in that interval, plus a margin: before TsLo by gestureLead (the clocks), after TsHi by one
// capture interval and gestureSlack (the line of the journal is written when the gesture ends, the capture may have seen the effect
// just before).
func gestureSpan(c Change, interval time.Duration) (lo, hi int64) {
	from := c.TsLo
	if from <= 0 || from > c.TsHi {
		from = c.TsHi // a change dated by one capture only
	}
	return from - gestureLead.Milliseconds(), c.TsHi + (interval + gestureSlack).Milliseconds()
}

// span is a stretch of time, in ms, both ends included.
type span struct{ lo, hi int64 }

// MatchGestures ties the changes of a page to the gestures of Koncierge that explain them, and says for each the id of the entry
// of the journal (by the identifier of the change). The tie is only made when the cluster, the object and the kind agree and the
// gesture lies in the interval of the change (see gestureSpan). A change that carries its own audit_id (the collection tied it)
// keeps it, and one it says made "outside" is never tied. interval gives the capture interval of a cluster. The changes whose
// intervals are close are read together, one query of the journal for each group: a page of changes made at about the same time
// reads once, and one that spans a year does not read the year. This is a correlation, not a proof: the page says "by Koncierge"
// with the link to the gesture, to check.
func MatchGestures(ctx context.Context, src GestureReader, changes []Change, interval func(cluster string) time.Duration) (map[string]int64, error) {
	out := map[string]int64{}
	type pending struct {
		c Change
		span
	}
	var todo []pending
	for _, c := range changes {
		var d struct {
			By      string `json:"by"`
			AuditID int64  `json:"audit_id"`
		}
		json.Unmarshal(c.Details, &d)
		switch {
		case d.AuditID > 0:
			out[c.ID] = d.AuditID
			continue
		case d.By != "":
			continue // the collection looked and said who: outside Koncierge
		case len(gestureFor[c.Type]) == 0:
			continue
		}
		lo, hi := gestureSpan(c, interval(c.Cluster))
		todo = append(todo, pending{c, span{lo, hi}})
	}
	// Groups of changes whose spans overlap, each read by one query.
	slices.SortFunc(todo, func(a, b pending) int { return cmp.Compare(a.lo, b.lo) })
	for i := 0; i < len(todo); {
		j, win := i+1, todo[i].span
		for j < len(todo) && todo[j].lo <= win.hi {
			win.hi = max(win.hi, todo[j].hi)
			j++
		}
		group := todo[i:j]
		clusters := map[string]bool{}
		for _, p := range group {
			clusters[p.c.Cluster] = true
		}
		gestures, err := src.AuditNearPage(ctx, slices.Sorted(maps.Keys(clusters)), win.lo, win.hi)
		if err != nil {
			return out, err
		}
		for _, p := range group {
			var best store.AuditEntry
			var bestGap int64 = -1
			for _, g := range gestures {
				if g.Target != p.c.Cluster+"/"+p.c.Subject || g.Ts < p.lo || g.Ts > p.hi {
					continue
				}
				if !slices.Contains(gestureFor[p.c.Type], store.AuditActionKind(g.Action)) {
					continue
				}
				// The closest to the interval of the change, the later one when two are as close (it holds the last value).
				gap := max(p.c.TsLo-g.Ts, g.Ts-p.c.TsHi, 0)
				if bestGap < 0 || gap <= bestGap {
					best, bestGap = g, gap
				}
			}
			if bestGap >= 0 {
				out[p.c.ID] = best.ID
			}
		}
		i = j
	}
	return out, nil
}

// captureInterval is how long the collection of a cluster may take to see a change: the slowest of its two readings that dates one,
// the topology (every 30 s by default) and the configurations (set by the cluster, or advised by its size).
func captureInterval(c config.Collect) time.Duration {
	return max(cmp.Or(c.TopologyInterval, 30*time.Second), c.ConfigInterval)
}

// readAuditChanges is the reader of changes of the page of the journal (api.Server.SetAuditChanges): the history of the clusters
// the caller operates, merged, with each change tied to the gesture that explains it.
func (h *handlers) readAuditChanges(ctx context.Context, req api.AuditChangeRequest) (api.AuditChangePage, error) {
	var after *ChangeCursor
	if req.After != "" {
		c, err := ParseChangeCursor(req.After)
		if err != nil {
			return api.AuditChangePage{}, api.BadRequest("invalid cbefore=" + req.After)
		}
		after = &c
	}
	var sources []ChangeSource
	for _, src := range h.reg.ChangeSources(req.Clusters) {
		if req.Operates == nil || req.Operates(src.ID) {
			sources = append(sources, src)
		}
	}
	page, err := ReadChanges(ctx, sources, ChangeQuery{Families: req.Families, Object: req.Object, Text: req.Text, From: req.From, To: req.To, Limit: req.Limit, After: after})
	if err != nil {
		return api.AuditChangePage{}, err
	}
	interval := func(id string) time.Duration {
		if c, ok := h.reg.Get(id); ok {
			return captureInterval(c.Cfg.Collect)
		}
		return 30 * time.Second
	}
	tied, err := MatchGestures(ctx, h.s.Store(), page.Changes, interval)
	if err != nil {
		return api.AuditChangePage{}, err
	}
	jobs, err := MatchMoveJobs(ctx, h.s.Store(), page.Changes, interval)
	if err != nil {
		return api.AuditChangePage{}, err
	}
	out := api.AuditChangePage{Changes: make([]api.AuditChange, 0, len(page.Changes)), Stopped: page.Stopped, Missing: page.Missing}
	for _, c := range page.Changes {
		ch := api.AuditChange{ID: c.ID, Cluster: c.Cluster, Event: c.Event, Gesture: tied[c.ID], Cursor: c.cursorOf().String()}
		if j, ok := jobs[c.ID]; ok {
			ch.Gesture = 0 // a throttle is the job's, not that of a gesture on the settings of the topic made meanwhile
			ch.Job, ch.JobKind, ch.JobTarget, ch.JobActor = j.ID, j.Kind, j.Target, j.Actor
			ch.JobAway = awayOfRequest(j.Kind, j.Request)
		}
		out.Changes = append(out.Changes, ch)
	}
	if page.Cursor != nil {
		out.Cursor, out.StopTS = page.Cursor.String(), page.Cursor.TS
	}
	return out, nil
}
