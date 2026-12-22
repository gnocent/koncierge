package clusters

import (
	"context"
	"sort"
	"time"

	"koncierge/internal/dashboard"
)

// dashRankingMax is the most objects of a ranking.
const dashRankingMax = 10

// dashRanking answers a block of the form ranking: per object (10 at most) the mean of its series per slice of time
// (an hour up to 72 h, 6 h over 7 days, a day over 15 days) and its rank among the objects of the block in each slice.
func (h *handlers) dashRanking(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Ranking = &rankingData{Rows: []rankingRow{}}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok || c.coll == nil {
		return out, nil
	}
	out.Ranking.Unit = m.Unit
	names, _, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, err
	}
	if names, out.More, err = h.capNames(ctx, c, b, names); err != nil {
		return out, err
	}
	kind, keysOf := memberKeys(c, m, names)
	if kind == "" || m.Name == dashboard.TopicGrowth {
		return out, notYet("a curve of the measure " + b.Measure)
	}
	if len(names) == 0 {
		return out, nil
	}
	now := h.reg.clk.Now()
	starts, step := rankingSlices(now, c.usualLocation(), dashboard.WindowLen(b.Window))
	from, to := starts[0], now.Unix()
	pts := map[string][]CurvePoint{}
	if grouped(m) {
		for _, n := range names {
			if len(keysOf[n]) == 0 {
				continue
			}
			got, err := h.blockSeriesScaled(ctx, c, kind, keysOf[n], objectReduce(m), from, to, false, m.Scale)
			if err != nil {
				return out, err
			}
			pts[n] = got[objectReduce(m)]
		}
	} else {
		keys := make([]string, len(names))
		for i, n := range names {
			keys[i] = keysOf[n][0]
		}
		got, err := h.blockSeriesScaled(ctx, c, kind, keys, "each", from, to, false, m.Scale)
		if err != nil {
			return out, err
		}
		for i, n := range names {
			pts[n] = got[keys[i]]
		}
	}
	out.Ranking = rankingGrid(starts, step, m.Unit, names, func(n string) []CurvePoint { return pts[n] })
	return out, nil
}

// rankingSlices gives the starts (Unix seconds) of the slices of a window that ends now, and the step in seconds: an
// hour up to 72 h, 6 h up to 7 days, a day beyond. The bounds are those of the local clock (whole hours; 0, 6, 12 and
// 18 h; midnight), the last slice is the one that holds now, so it is partial. The count is the window over the step.
func rankingSlices(now time.Time, loc *time.Location, window time.Duration) (starts []int64, step int64) {
	if loc == nil {
		loc = time.UTC
	}
	n := 1
	local := now.In(loc)
	var cur time.Time
	var next func(t time.Time, k int) time.Time
	switch {
	case window <= 72*time.Hour:
		step = 3600
		cur = time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, loc)
		next = func(t time.Time, k int) time.Time { return t.Add(time.Duration(k) * time.Hour) }
		n = int(window / time.Hour)
	case window <= 7*24*time.Hour:
		step = 6 * 3600
		cur = time.Date(local.Year(), local.Month(), local.Day(), local.Hour()/6*6, 0, 0, 0, loc)
		next = func(t time.Time, k int) time.Time { return t.Add(time.Duration(k) * 6 * time.Hour) }
		n = int(window / (6 * time.Hour))
	default:
		step = 86400
		cur = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
		next = func(t time.Time, k int) time.Time { return t.AddDate(0, 0, k) }
		n = int(window / (24 * time.Hour))
	}
	n = max(n, 1)
	starts = make([]int64, n)
	for i := range starts {
		starts[i] = next(cur, i-(n-1)).Unix()
	}
	return starts, step
}

// rankingGrid takes the mean of the points of each slice (slice i runs from starts[i] to the next start, the last one
// has no end) and ranks the objects in each: rank 1 is the largest value, a tie goes by name; a slice with no point is
// null, with no rank.
func rankingGrid(starts []int64, step int64, unit string, names []string, series func(string) []CurvePoint) *rankingData {
	n := len(starts)
	out := &rankingData{Step: step, Unit: unit, Rows: make([]rankingRow, len(names))}
	if n > 0 {
		out.From = starts[0]
	}
	for i, name := range names {
		sum := make([]float64, n)
		cnt := make([]int, n)
		for _, p := range series(name) {
			k := sort.Search(n, func(j int) bool { return starts[j] > p.T }) - 1
			if k < 0 {
				continue
			}
			sum[k] += p.V
			cnt[k]++
		}
		row := rankingRow{Name: name, Ranks: make([]*int, n), Values: make([]*float64, n)}
		for k := range n {
			if cnt[k] > 0 {
				v := sum[k] / float64(cnt[k])
				row.Values[k] = &v
			}
		}
		out.Rows[i] = row
	}
	order := make([]int, 0, len(names))
	for k := range n {
		order = order[:0]
		for i, r := range out.Rows {
			if r.Values[k] != nil {
				order = append(order, i)
			}
		}
		sort.SliceStable(order, func(a, b int) bool {
			va, vb := *out.Rows[order[a]].Values[k], *out.Rows[order[b]].Values[k]
			if va != vb {
				return va > vb
			}
			return out.Rows[order[a]].Name < out.Rows[order[b]].Name
		})
		for rank, i := range order {
			r := rank + 1
			out.Rows[i].Ranks[k] = &r
		}
	}
	return out
}
