package clusters

import (
	"math"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The grid of a share group (lag-grid?by=all). It has no commit: what is kept of it is by topic, so
// the grid has one line a topic, and none by machine or member, as several read the same partition.

// shareLagSums and shareLagLine are the sums of by=all without `late`: the series by topic do not count
// the late partitions, and a 0 would say there is none.
type shareLagSums struct {
	lagSums
	Late *int `json:"late,omitempty"`
}

type shareLagLine struct {
	LagLine
	Late *int `json:"late,omitempty"`
}

// shareTopics are the topics of the lag of a share group that q keeps: a topic is kept whole when the
// filter of the page keeps one of its partitions, held by any of its members or by none.
func shareTopics(v *view, g *source.Group, lags []diag.GroupLag, families *model.Families, q lagByQuery) []*source.Topic {
	var names []string
	for _, l := range lags {
		if l.Group == g.Name && (q.topic == "" || l.Topic == q.topic) && v.Topology.Topic(l.Topic) != nil {
			names = append(names, l.Topic)
		}
	}
	slices.Sort(names)
	var holders []source.Member
	for _, m := range g.Members {
		if len(m.Assigned) > 0 {
			holders = append(holders, m)
		}
	}
	keep := groupFilter(q.filter, names, families.Topic, holders)
	var out []*source.Topic
	for _, name := range names {
		tp := v.Topology.Topic(name)
		if keep == nil || slices.ContainsFunc(tp.Partitions, func(p source.Partition) bool {
			held := false
			for _, m := range g.Members {
				if slices.Contains(m.Assigned[name], p.ID) {
					held = true
					if keep(name, p.ID, m) {
						return true
					}
				}
			}
			return !held && keep(name, p.ID, source.Member{})
		}) {
			out = append(out, tp)
		}
	}
	return out
}

// sharePart is what the three series of a topic say over the window of q: the greatest lag and age (s) of
// each column, the mean rate written, and the rate acknowledged, which is what is written less the growth
// of the lag, never under 0.
func sharePart(tp *source.Topic, lag, behind, end series.Block, q lagByQuery) heatRanked {
	p := heatRanked{topic: tp.Name, of: len(tp.Partitions), age: noCell, cells: make([]int64, q.cols), behind: make([]int64, q.cols), produced: make([]*float64, q.cols), read: make([]*float64, q.cols)}
	for i := range q.cols {
		p.cells[i], p.behind[i] = noCell, noCell
	}
	column := func(t int64) int { return min(int((t-q.first)/q.colStep), q.cols-1) }
	recent := min(q.to, q.end-1) - 3*speedWindow
	gauge := func(b series.Block, cells []int64, now func(int64)) {
		for _, pt := range b.Points(q.first, q.end) {
			if pt.T < q.first {
				continue
			}
			i := column(pt.T)
			cells[i] = max(cells[i], pt.V)
			if pt.T >= recent {
				now(pt.V)
			}
		}
	}
	gauge(lag, p.cells, func(v int64) { p.now = &v })
	gauge(behind, p.behind, func(v int64) { p.age = v })
	written, acked := make([]float64, q.cols), make([]float64, q.cols)
	nWritten, nAcked := make([]int, q.cols), make([]int, q.cols)
	points := end.Points(q.first-int64(collector.StepAgg), q.end)
	tolerated := noHole(points, 0)
	for i := 1; i < len(points); i++ {
		a, b := points[i-1], points[i]
		if b.V < a.V || b.T <= a.T || b.T < q.first || b.T-a.T > tolerated {
			continue
		}
		k, dt := column(b.T), float64(b.T-a.T)
		speed := float64(b.V-a.V) / dt
		written[k], nWritten[k] = written[k]+speed, nWritten[k]+1
		before, ok := lag.At(a.T)
		if after, found := lag.At(b.T); ok && found {
			acked[k], nAcked[k] = acked[k]+math.Max(0, speed-float64(after-before)/dt), nAcked[k]+1
		}
	}
	for i := range q.cols {
		if nWritten[i] > 0 {
			v := written[i] / float64(nWritten[i])
			p.produced[i] = &v
		}
		if nAcked[i] > 0 {
			v := acked[i] / float64(nAcked[i])
			p.read[i] = &v
		}
	}
	return p
}

// shareLagGrid answers by=all for a share group, in the shape of the other groups. q.lost and q.fine
// do not apply: neither the start of the share nor the partitions are kept over time.
func (h *handlers) shareLagGrid(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, g *source.Group, q lagByQuery) {
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	q.end = min(q.end, h.agesEnd(q.to, q.past)+1) // all its series are kept by slices of five minutes
	families := model.NewFamilies(c.Cfg.Families)
	topics := shareTopics(v, g, in.Lags, families, q)
	pairs, names := make([]string, len(topics)), make([]string, len(topics))
	for i, tp := range topics {
		pairs[i], names[i] = strings.Join([]string{g.Name, tp.Name}, "|"), tp.Name
	}
	parts := make([]heatRanked, len(topics))
	if len(topics) > 0 {
		got, err := seriesByKind(r.Context(), c, []string{collector.KindGroupLag, collector.KindGroupPairBehind, collector.KindTopicEnd},
			[][]string{pairs, pairs, names}, collector.StepAgg, q.first-int64(collector.StepAgg), q.to)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		for i, tp := range topics {
			parts[i] = sharePart(tp, got[0][pairs[i]], got[1][pairs[i]], got[2][names[i]], q)
			parts[i].mean = in.Means[tp.Name] // none at a date
		}
		// Live, what is late now goes by the last measure: a slice of the delay keeps its highest.
		if v.Live && q.end > h.reg.clk.Now().Unix()-int64(collector.StepAgg) {
			latest := c.coll.BehindNow(collector.KindGroupPairBehind, pairs)
			for i := range parts {
				if age, ok := latest[pairs[i]]; ok && parts[i].age != noCell {
					parts[i].age = age
				}
			}
		}
	}
	total := newLagSums(q.cols)
	partitions, measured := 0, 0
	for i := range parts {
		total.add(&parts[i])
		partitions += parts[i].of
		if peak, _ := peakOf(parts[i].cells); peak != noCell {
			measured += parts[i].of
		}
	}
	by, rows := foldLines(parts, byTopic, families, q.cols, q.lines, false)
	lines := struct {
		By   string         `json:"by"`
		Rows []shareLagLine `json:"rows"`
	}{by, make([]shareLagLine, len(rows))}
	for i := range rows {
		lines.Rows[i].LagLine = rows[i]
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At         int64        `json:"at"`
		Live       bool         `json:"live"`
		Group      string       `json:"group"`
		Topic      string       `json:"topic,omitempty"`
		By         string       `json:"by"`
		From       int64        `json:"from"`
		Step       int          `json:"step"`
		Hours      int          `json:"hours"`
		Partitions int          `json:"partitions"`
		Topics     int          `json:"topics"`
		Read       int          `json:"read"`
		Measured   int          `json:"measured"`
		Complete   bool         `json:"complete"`
		Total      shareLagSums `json:"total"`
		Hosts      LagAxis      `json:"hosts"`
		Members    LagAxis      `json:"members"`
		Lines      any          `json:"lines"`
	}{v.At, v.Live, g.Name, q.topic, q.by, q.first, int(q.colStep), q.cols, partitions, len(parts), partitions, measured, true,
		shareLagSums{lagSums: total}, LagAxis{Rows: []LagByRow{}}, LagAxis{Rows: []LagByRow{}}, lines})
}
