package clusters

import (
	"context"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
)

// candleShape is the width in seconds and the number of the candles of a window.
func candleShape(window string) (step int64, n int) {
	switch window {
	case "72h":
		return 3 * 3600, 24
	case "7d":
		return 6 * 3600, 28
	case "15d":
		return 12 * 3600, 30
	}
	return 3600, 24
}

// candlesOf groups points (sorted by time) into the n candles of step seconds that start at first (Unix seconds); a
// candle without point is null. The slice of step before first is grouped too and thrown away: it only gives the open of
// the first candle. A candle opens where the one before closed, or at its first point after a slice without point; its
// lowest and highest include the open. Points after now are left out.
func candlesOf(points []CurvePoint, first, step int64, n int, now int64) []*candleCell {
	all := make([]*candleCell, n+1) // the first is the slice before first
	for _, p := range points {
		if p.T < first-step || p.T > now || p.T >= first+int64(n)*step {
			continue
		}
		i := (p.T - first + step) / step
		c := all[i]
		if c == nil {
			open := p.V
			if i > 0 && all[i-1] != nil {
				open = all[i-1].C
			}
			c = &candleCell{O: open, Lo: open, Hi: open}
			all[i] = c
		}
		c.C, c.Lo, c.Hi = p.V, min(c.Lo, p.V), max(c.Hi, p.V)
	}
	return all[1:]
}

// dashCandles answers a block of the form candles: the measure of one object, read as the calendar reads it, in candles
// whose bounds fall on the hours of the server.
func (h *handlers) dashCandles(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Candles = &candlesData{Cells: []*candleCell{}}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return out, nil
	}
	out.Candles.Unit, out.Unit = m.Unit, m.Unit
	out.Candles.Worse = dashboard.Worse(m.Name)
	names := b.Select.Names
	if b.Object == dashboard.ObjCluster && len(b.Clusters) > 0 {
		names = b.Clusters[:1] // a measure of the cluster: its selection is not asked for, the block names it
	}
	if c.coll == nil || !m.Series || len(names) != 1 {
		return out, nil
	}
	kind, keysOf := memberKeys(c, m, names)
	keys := keysOf[names[0]]
	if kind == "" || len(keys) == 0 {
		return out, nil
	}
	step, n := candleShape(b.Window)
	now := h.reg.clk.Now()
	// The offset in force now: across a change of clock the oldest candles are an hour off the local hours.
	_, offset := now.In(c.usualLocation()).Zone()
	off := int64(offset)
	first := (now.Unix()+off)/step*step - off - int64(n-1)*step
	// The extra slice, then one of 5 min: the first rate of a counter needs the sample before it.
	from := first - step - usualSlot
	// The finer series are kept for a while only. The extra slice, of which only the end matters, is cut short rather
	// than reading the whole window at 5 min. The clock is read again to choose the step: a minute of margin keeps from
	// inside the retention then.
	if edge := now.Add(-c.Cfg.Retention.Coarse).Unix(); from < edge && edge <= first {
		from = min(edge+60, first)
	}
	reduce := objectReduce(m)
	got, err := h.blockSeriesScaled(ctx, c, kind, keys, reduce, from, now.Unix(), false, m.Scale)
	if err != nil {
		return out, err
	}
	points := got[reduce]
	// All the keys of a sum may not have written the slice in progress yet: it would dig a hole that is not there.
	if k := len(points); len(keys) > 1 && k > 0 && points[k-1].T+usualSlot > now.Unix() {
		points = points[:k-1]
	}
	switch read := int64(h.gridStep(c, kind, from)); {
	case read < usualSlot:
		out.Candles.Points = "peak"
	case m.Agent != "" || kind == collector.KindGroupCommits: // the 5 min series of both holds means
		out.Candles.Points = "mean"
	}
	out.Candles.From, out.Candles.Step = first, step
	out.Candles.Cells = candlesOf(points, first, step, n, now.Unix())
	return out, nil
}
