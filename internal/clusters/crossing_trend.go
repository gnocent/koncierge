package clusters

import (
	"net/http"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// trendWindow says what the trend of the partitions of a crossing rests on: the period asked (from and to, Unix ms), how many partitions
// of the topic it was read for (read of of, the cap being heatMaxRead), or why there is none (absent: "past" for a view at a date,
// "share" for a share group, which has no commit to read a speed from, "error" when the series could not be read: the crossing is answered
// all the same, without a trend).
type trendWindow struct {
	// Rising, Stable and Falling count the partitions read, by the trend each carries, so that a screen never counts them itself.
	Rising  int    `json:"rising,omitempty"`
	Stable  int    `json:"stable,omitempty"`
	Falling int    `json:"falling,omitempty"`
	From    int64  `json:"from,omitempty"`
	To      int64  `json:"to,omitempty"`
	Read    int    `json:"read,omitempty"`
	Of      int    `json:"of,omitempty"`
	Absent  string `json:"absent,omitempty"`
}

// crossingTrend gives each partition of a crossing its trend and its net speed, on the speeds averaged over the period [from, to] of the
// grid (never over two readings), by the one rule of the group (diag.PartitionTrend). It runs only when the caller gives from and to
// together: without them nothing is read and the answer is the one it always was. ok is false when the answer has been written (a bad period).
func (h *handlers) crossingTrend(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, g *source.Group, tp *source.Topic, in diag.Input, positions []positionOut) (win *trendWindow, ok bool) {
	q := r.URL.Query()
	if q.Get("from") == "" || q.Get("to") == "" {
		return nil, true
	}
	switch {
	case !v.Live:
		return &trendWindow{Absent: "past"}, true
	case g.Type == "share":
		return &trendWindow{Absent: "share"}, true
	}
	fromMs, toMs, ok := h.window(w, r, 0)
	if !ok {
		return nil, false
	}
	if toMs-fromMs > trendMaxSpan.Milliseconds() {
		fromMs = toMs - trendMaxSpan.Milliseconds()
	}
	first, end := fromMs/1000, toMs/1000+1
	ids := h.heatCandidates(v, g.Name, tp)
	endKeys, commitKeys, ends, commits, err := partitionSeries(r.Context(), c, g.Name, tp.Name, ids, collector.StepCoarse, first, end)
	if err != nil {
		// The trend is an addition: the positions, the verdict and the rest of the crossing do not wait on it.
		return &trendWindow{From: fromMs, To: toMs, Absent: "error"}, true
	}
	at := make(map[int32]int, len(ids))
	for i, id := range ids {
		at[id] = i
	}
	stopped := !diag.GroupReads(g, in.Manual)
	for i := range positions {
		po := &positions[i]
		k, read := at[po.Partition]
		if !read || po.Lag == nil {
			continue
		}
		rd, pr, prOK := commonRates(ends[endKeys[k]], commits[commitKeys[k]], first, end)
		po.Trend, po.NetRate = diag.PartitionTrend(*po.Lag, rd, pr, prOK, !prOK, stopped)
	}
	win = &trendWindow{From: fromMs, To: toMs, Read: len(ids), Of: len(tp.Partitions)}
	for i := range positions {
		switch positions[i].Trend {
		case diag.TrendRising:
			win.Rising++
		case diag.TrendStable:
			win.Stable++
		case diag.TrendFalling:
			win.Falling++
		}
	}
	return win, true
}

// trendMaxSpan caps the period a trend is read over: the longest period of the screen (15 days). A longer one is cut to it, at its end.
const trendMaxSpan = 15 * 24 * time.Hour

// trendMinPoints is how many instants the two series must have in common for a speed to be read from them: two readings are one slope
// drawn through two dots, which says nothing of a period.
const trendMinPoints = 3

// commonRates gives the speed at which the end of a partition rose (produced) and the commits rose (read), msg/s, over the same instants:
// those of the end series where the commits have a measure too, from the first to the last. Both speeds rest on one interval (as the lag
// of the grid does, lagCellsIn); false when fewer than trendMinPoints instants are shared or when a counter went back.
func commonRates(end, commit series.Block, from, to int64) (read, produced float64, ok bool) {
	var t0, t1, e0, e1, c0, c1 int64
	n := 0
	for _, p := range end.Points(from, to) {
		c, has := commit.At(p.T)
		if !has {
			continue
		}
		if n == 0 {
			t0, e0, c0 = p.T, p.V, c
		}
		t1, e1, c1 = p.T, p.V, c
		n++
	}
	if n < trendMinPoints || t1 <= t0 || e1 < e0 || c1 < c0 {
		return 0, 0, false
	}
	span := float64(t1 - t0)
	return float64(c1-c0) / span, float64(e1-e0) / span, true
}
