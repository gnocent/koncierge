package clusters

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// activityOut is what an object did over a window: the messages produced
// into a topic, or read by a group (its commits, added up over its topics).
type activityOut struct {
	Name     string `json:"name"`
	Messages int64  `json:"messages"`
	// From and To are the first and last measures used (epoch ms): the
	// totals are kept at a 5-minute step.
	From int64 `json:"from"`
	To   int64 `json:"to"`
	// Topics counts the topics a group read in the window.
	Topics int `json:"topics,omitempty"`
}

// activity serves, for every topic (of=topics) or group (of=groups), the
// messages produced into it or read by it between from and to, most active
// first; with topic, only that topic, or what the groups read of it. A count
// adds up the increases between successive measures, so that a reset of the
// offsets of a group backwards does not cancel what it read before; a reset
// forwards counts as read, the commits saying no more.
func (h *handlers) activity(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind := map[string]string{"topics": collector.KindTopicEnd, "groups": collector.KindGroupCommit}[q.Get("of")]
	if kind == "" {
		h.s.Fail(w, r, api.BadRequest("of must be topics or groups"))
		return
	}
	from, to, ok := h.window(w, r, 3600*1000)
	if !ok {
		return
	}
	minimum, err := api.IntParam(r, "min", 0, 0, math.MaxInt)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	byName, err := c.activityTotals(r.Context(), kind, from, to, q.Get("topic"), q.Get("q"))
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	items := make([]activityOut, 0, len(byName))
	for _, o := range byName {
		if o.Messages >= int64(minimum) {
			items = append(items, *o)
		}
	}
	slices.SortFunc(items, func(a, b activityOut) int {
		return cmp.Or(cmp.Compare(b.Messages, a.Messages), cmp.Compare(a.Name, b.Name))
	})
	page, err := api.Paginate(r, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		From int64 `json:"from"`
		To   int64 `json:"to"`
		api.Page[activityOut]
	}{from, to, page})
}

// activityTotals adds up, for every topic or group (by kind) with a measure in
// [from, to] (epoch ms), what it produced or read, keyed by name. A topic
// restricts the count to that topic, needle to the names that contain it.
func (c *Cluster) activityTotals(ctx context.Context, kind string, from, to int64, topic, needle string) (map[string]*activityOut, error) {
	// The count starts at the last measure at or before the start of the
	// window, where the object stood when it began, and one earlier when no
	// measure followed it yet: two measures at least, the dates used saying
	// how far the count reaches. Each key keeps a few numbers, whatever the
	// length of the window; its blocks come in time order, those still in
	// memory last, which may repeat what is stored.
	step := int64(collector.StepAgg)
	start, fromS := from/1000-2*step, from/1000
	type run struct {
		seen           bool
		lastT, lastV   int64
		t1, v1, t2, v2 int64 // the last two measures at or before the start
		before         int   // how many of them, up to 2
		after          bool
		firstT, sum    int64
	}
	runs := map[string]*run{}
	err := c.coll.EachBlock(ctx, kind, collector.StepAgg, start, to/1000, func(key string, b series.Block) {
		// A key is a topic, or group|topic: a topic name has no |.
		if topic != "" && key != topic && !strings.HasSuffix(key, "|"+topic) {
			return
		}
		st := runs[key]
		if st == nil {
			st = &run{}
			runs[key] = st
		}
		for _, p := range b.Points(start, to/1000+1) {
			if st.seen && p.T <= st.lastT {
				continue
			}
			if p.T <= fromS {
				st.t1, st.v1, st.t2, st.v2 = st.t2, st.v2, p.T, p.V
				st.before = min(st.before+1, 2)
			} else {
				if !st.after {
					st.after, st.firstT = true, p.T
					if st.before > 0 {
						st.firstT = st.t2
					}
				}
				if d := p.V - st.lastV; st.seen && d > 0 {
					st.sum += d
				}
			}
			st.seen, st.lastT, st.lastV = true, p.T, p.V
		}
	})
	if err != nil {
		return nil, err
	}
	needle = strings.ToLower(needle)
	byName := map[string]*activityOut{}
	for key, st := range runs {
		if !st.seen {
			continue
		}
		name := key
		if kind == collector.KindGroupCommit {
			// group|topic: a topic name has no |, a group name may.
			name = key[:max(strings.LastIndexByte(key, '|'), 0)]
		}
		if needle != "" && !strings.Contains(strings.ToLower(name), needle) {
			continue
		}
		if !st.after {
			st.firstT, st.sum = st.t2, 0
			if st.before == 2 {
				st.firstT, st.sum = st.t1, max(st.v2-st.v1, 0)
			}
		}
		o := byName[name]
		if o == nil {
			o = &activityOut{Name: name, From: st.firstT * 1000, To: st.lastT * 1000}
			byName[name] = o
		}
		o.Messages += st.sum
		o.From, o.To = min(o.From, st.firstT*1000), max(o.To, st.lastT*1000)
		if kind == collector.KindGroupCommit && st.sum > 0 {
			o.Topics++
		}
	}
	return byName, nil
}
