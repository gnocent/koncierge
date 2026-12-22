package clusters

import (
	"context"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/series"
)

const (
	deviationHour = int64(3600)
	deviationStep = 3 * deviationHour // the cell of 7 days
)

// dashDeviation answers a block of the form deviation: for each object (1 to 30) a row of cells, an hour each over 24 h
// and 72 h, 3 h over 7 d, the last one ending with the local hour now. A cell holds the mean of its points, the usual
// band of its hours (for 3 h, the mean of the bounds of those that have one) and where the mean stands against it, with
// the tolerance of the band of a curve. An object that has no usual value (a measure that is a sum of series, a kind
// without one, a name that has left) or a cell without a point or without a band is `none`.
func (h *handlers) dashDeviation(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Deviation = &deviationData{Rows: []deviationRow{}}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return out, api.BadRequest("unknown measure " + b.Measure)
	}
	if c.coll == nil {
		return out, nil
	}
	names, gone, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	if names, out.More, err = h.capNames(ctx, c, b, names); err != nil {
		return out, err
	}
	step := deviationHour
	if b.Window == "7d" {
		step = deviationStep
	}
	span := int64(dashboard.WindowLen(b.Window) / time.Second)
	if span == 0 {
		span = 24 * deviationHour
	}
	n := int(span / step)
	loc := c.usualLocation()
	now := h.reg.clk.Now()
	end := hourStart(now.Unix(), loc) + deviationHour
	from := end - span
	d := &deviationData{From: from, Step: step, Unit: m.Unit, Rows: make([]deviationRow, 0, len(names))}
	out.Deviation = d
	kind, keysOf := memberKeys(c, m, names)
	for _, name := range names {
		row := deviationRow{Name: name, Cells: make([]deviationCell, n)}
		for i := range row.Cells {
			row.Cells[i].S = "none"
		}
		d.Rows = append(d.Rows, row)
		if gone[name] || len(keysOf[name]) != 1 {
			continue
		}
		key := keysOf[name][0]
		rate, known := usualIsRate(kind, key)
		if !known {
			continue
		}
		h.deviationFill(ctx, c, m, kind, key, rate, now, from, end, step, loc, d.Rows[len(d.Rows)-1].Cells)
	}
	return out, nil
}

// deviationFill sets the cells of a row from the series of a key. A read that fails leaves the cells `none`.
func (h *handlers) deviationFill(ctx context.Context, c *Cluster, m dashboard.Measure, kind, key string, rate bool, now time.Time, from, end, step int64, loc *time.Location, cells []deviationCell) {
	pts, err := h.deviationPoints(ctx, c, m, kind, key, from, now.Unix())
	if err != nil {
		return
	}
	// the days before the first hour, and a slot more for the first rate of a counter (as usualData)
	y, mo, dd := time.Unix(from, 0).In(loc).Date()
	start := time.Date(y, mo, dd-usualDays, 0, 0, 0, 0, loc).Unix() - usualSlot
	blk, err := c.coll.Series(ctx, kind, key, collector.StepAgg, start, now.Unix())
	if err != nil {
		return
	}
	over := (now.Unix()-int64(relGrace.Seconds()))/usualSlot*usualSlot - usualSlot
	if k := int((over-blk.Start)/usualSlot) + 1; k >= 0 && k < len(blk.Vals) {
		blk.Vals = blk.Vals[:k]
	}
	hours := usualBand([]series.Block{blk}, rate, time.Unix(from, 0), time.Unix(end, 0), loc)
	k := 1 / usualScale(kind)
	if m.Scale != 0 && m.Scale != 1 {
		k *= m.Scale
	}
	type sum struct {
		v, lo, hi float64
		nv, nb    int
	}
	acc := make([]sum, len(cells))
	for _, p := range pts {
		if i := int((p.T - from) / step); p.T >= from && i < len(acc) {
			acc[i].v += p.V
			acc[i].nv++
		}
	}
	for _, uh := range hours {
		if i := int((uh.Start - from) / step); uh.Start >= from && i < len(acc) && uh.Known {
			acc[i].lo += uh.Lo * k
			acc[i].hi += uh.Hi * k
			acc[i].nb++
		}
	}
	for i, a := range acc {
		cell := &cells[i]
		if a.nv > 0 {
			v := a.v / float64(a.nv)
			cell.V = &v
		}
		if a.nb == 0 {
			continue
		}
		lo, hi := a.lo/float64(a.nb), a.hi/float64(a.nb)
		cell.Lo, cell.Hi = &lo, &hi
		switch {
		case cell.V == nil:
		case *cell.V > hi*(1+usualTolerance):
			cell.S = "above"
		case *cell.V < lo*(1-usualTolerance):
			cell.S = "below"
		default:
			cell.S = "in"
		}
	}
}

// deviationPoints reads [from, to] in slices of at most curveWidth steps, so that no point is the peak of an interval
// of a reduction to curveWidth points (which would push the mean of a gauge above its usual band over 72 h and 7 d),
// and joins them. A slice starts a step early so that the first rate of a counter is not lost.
func (h *handlers) deviationPoints(ctx context.Context, c *Cluster, m dashboard.Measure, kind, key string, from, to int64) ([]CurvePoint, error) {
	var out []CurvePoint
	for lo := from; lo <= to; {
		step := int64(h.gridStep(c, kind, lo))
		hi := min(lo+(curveWidth-2)*step, to)
		got, err := h.blockSeriesScaled(ctx, c, kind, []string{key}, "each", max(from, lo-step), hi, false, m.Scale)
		if err != nil {
			return nil, err
		}
		for _, p := range got[key] {
			if p.T >= from && (len(out) == 0 || p.T > out[len(out)-1].T) {
				out = append(out, p)
			}
		}
		if hi == to {
			break
		}
		lo = hi + 1
	}
	return out, nil
}
