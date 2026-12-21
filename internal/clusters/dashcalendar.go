package clusters

import (
	"context"
	"time"

	"koncierge/internal/dashboard"
)

// calendarGrid lays the points (T, V) of a series on the days of the calendar: the days local dates that end today (now,
// in loc), one row each, one cell per local hour: the mean of the points of that hour (null without a point). The hour
// that a change of clock skips has no point, so it stays null; the hour that it doubles holds the mean of both passes.
// The row of today stops at the current hour (it has no cell for the hours to come). from is the first instant of the
// first day (Unix seconds). Points after now are left out.
func calendarGrid(points []CurvePoint, loc *time.Location, now time.Time, days int) (from int64, dates []string, hours [][]*float64) {
	if days < 1 {
		return now.Unix(), []string{}, [][]*float64{}
	}
	const layout = "2006-01-02"
	n := now.In(loc)
	y, mo, d := n.Date()
	dates = make([]string, days)
	hours = make([][]*float64, days)
	row := make(map[string]int, days)
	for i := range dates {
		day := time.Date(y, mo, d-(days-1-i), 12, 0, 0, 0, loc) // noon: whatever the changes of clock of the day
		dates[i] = day.Format(layout)
		row[dates[i]] = i
		cells := 24
		if i == days-1 {
			cells = n.Hour() + 1
		}
		hours[i] = make([]*float64, cells)
	}
	from = time.Date(y, mo, d-(days-1), 0, 0, 0, 0, loc).Unix()
	sum := make([][]float64, days)
	cnt := make([][]int, days)
	for i := range sum {
		sum[i], cnt[i] = make([]float64, len(hours[i])), make([]int, len(hours[i]))
	}
	for _, p := range points {
		if p.T < from || p.T > now.Unix() {
			continue
		}
		l := time.Unix(p.T, 0).In(loc)
		i, ok := row[l.Format(layout)]
		if !ok || l.Hour() >= len(sum[i]) {
			continue
		}
		sum[i][l.Hour()] += p.V
		cnt[i][l.Hour()]++
	}
	for i := range hours {
		for h := range hours[i] {
			if cnt[i][h] > 0 {
				v := sum[i][h] / float64(cnt[i][h])
				hours[i][h] = &v
			}
		}
	}
	return from, dates, hours
}

// calendarData answers a block of the form calendar: the series of the object over the days of the window (7 or 15), read
// as a curve is (the speeds of a counter, the scale of the measure, the keys of a rack or a group folded as the curve
// folds them), averaged by local hour of the server.
func (h *handlers) calendarData(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Calendar = &calendarData{Days: []string{}, Hours: [][]*float64{}}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return out, nil
	}
	out.Calendar.Unit, out.Unit = m.Unit, m.Unit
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
	days := int(dashboard.WindowLen(b.Window) / (24 * time.Hour))
	if days < 1 {
		days = 7
	}
	now := h.reg.clk.Now()
	from, _, _ := calendarGrid(nil, c.usualLocation(), now, days)
	reduce := objectReduce(m)
	// a slot before the first day: the first rate of a counter needs the sample before it (calendarGrid drops the points before from)
	got, err := h.blockSeriesScaled(ctx, c, kind, keys, reduce, from-usualSlot, now.Unix(), false, m.Scale)
	if err != nil {
		return out, err
	}
	out.Calendar.From, out.Calendar.Days, out.Calendar.Hours = calendarGrid(got[reduce], c.usualLocation(), now, days)
	return out, nil
}
