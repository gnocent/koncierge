package clusters

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
)

// beforeAfterMin is the change (a ratio) under which an object is not named, it is counted in the others.
const beforeAfterMin = 0.25

// dashBeforeAfter answers a block of the form beforeafter: for each object, its mean over the first hour of the window
// against its mean over the last hour. A new object (no or null mean before) comes first; those that moved by less than
// 25 % are counted in the others, and an object with no mean after is counted apart: nothing says that it did not move.
func (h *handlers) dashBeforeAfter(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.BeforeAfter = &beforeAfterData{Rows: []beforeAfterRow{}}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return out, api.BadRequest("unknown measure " + b.Measure)
	}
	out.BeforeAfter.Unit = m.Unit
	if c.coll == nil {
		return out, nil
	}
	names, _, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	if names, out.More, err = h.capNames(ctx, c, b, names); err != nil {
		return out, err
	}
	span := dashboard.WindowLen(b.Window)
	if span < 2*time.Hour {
		span = 24 * time.Hour // "now" has no before: the day is the default
	}
	now := h.reg.clk.Now().Unix()
	from := now - int64(span/time.Second)
	const hour = int64(3600)
	bef, aft := [2]int64{from, from + hour}, [2]int64{now - hour, now}
	out.BeforeAfter.Before, out.BeforeAfter.After = bef, aft
	kind, keysOf := memberKeys(c, m, names)
	if kind == "" || !m.Series || len(names) == 0 {
		return out, nil
	}
	pts := map[string][]CurvePoint{}
	if grouped(m) {
		for _, n := range names {
			if len(keysOf[n]) == 0 {
				continue
			}
			got, err := h.blockSeriesFine(ctx, c, kind, keysOf[n], objectReduce(m), from, now, m.Scale, nil)
			if err != nil {
				return out, err
			}
			pts[n] = got[objectReduce(m)]
		}
	} else {
		keys := make([]string, 0, len(names))
		for _, n := range names {
			if len(keysOf[n]) > 0 {
				keys = append(keys, keysOf[n][0])
			}
		}
		got, err := h.blockSeriesFine(ctx, c, kind, keys, "each", from, now, m.Scale, nil)
		if err != nil {
			return out, err
		}
		for _, n := range names {
			if len(keysOf[n]) > 0 {
				pts[n] = got[keysOf[n][0]]
			}
		}
	}
	var fresh, moved []beforeAfterRow
	others, unread := 0, 0
	for _, n := range names {
		after, okA := spanMean(pts[n], aft)
		if !okA {
			unread++
			continue
		}
		before, okB := spanMean(pts[n], bef)
		row := beforeAfterRow{Name: n, After: &after}
		if !okB || before == 0 {
			if okB {
				row.Before = &before
			}
			fresh = append(fresh, row)
			continue
		}
		ch := after/before - 1
		row.Before, row.Change = &before, &ch
		if math.Abs(ch) < beforeAfterMin {
			others++
			continue
		}
		moved = append(moved, row)
	}
	slices.SortFunc(fresh, func(a, z beforeAfterRow) int { return strings.Compare(a.Name, z.Name) })
	slices.SortFunc(moved, func(a, z beforeAfterRow) int {
		if d := math.Abs(*z.Change) - math.Abs(*a.Change); d != 0 {
			if d > 0 {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Name, z.Name)
	})
	out.BeforeAfter.Rows = append(append(out.BeforeAfter.Rows, fresh...), moved...)
	out.BeforeAfter.Others, out.BeforeAfter.Unread = others, unread
	return out, nil
}

// spanMean is the mean of the points that fall in [span[0], span[1]], false when there is none.
func spanMean(pts []CurvePoint, span [2]int64) (float64, bool) {
	sum, n := 0.0, 0
	for _, p := range pts {
		if p.T >= span[0] && p.T <= span[1] {
			sum += p.V
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}
