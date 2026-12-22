package clusters

import (
	"context"
	"math"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
)

// dashHorizonCols is the most columns of a horizon (the step is the window over this, or the step of the series).
const dashHorizonCols = 120

// dashHorizonMax is the most objects of a horizon.
const dashHorizonMax = 30

// dashHorizon answers a block of the form horizon: per object (30 at most) the mean of its series per column, the grid
// aligned on from like the heat map, and the largest absolute value of the block as the scale the rows share.
func (h *handlers) dashHorizon(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Horizon = &horizonData{Rows: []horizonRow{}}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok || c.coll == nil {
		return out, nil
	}
	out.Horizon.Unit = m.Unit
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
	now := h.reg.clk.Now().Unix()
	span := dashboard.WindowLen(b.Window)
	if span == 0 {
		span = time.Hour
	}
	secs := int64(span / time.Second)
	// a column is no finer than the step of the series, or some columns would stay empty
	eff := int64(h.gridStep(c, kind, now-secs))
	if grouped(m) {
		eff = max(eff, int64(collector.StepAgg))
	}
	step := max(secs/dashHorizonCols, eff, 1)
	cols := int(min(max(secs/step, 1), dashHorizonCols))
	from := now - int64(cols)*step
	pts := map[string][]CurvePoint{}
	if grouped(m) {
		for _, n := range names {
			if len(keysOf[n]) == 0 {
				continue
			}
			got, err := h.blockSeriesScaled(ctx, c, kind, keysOf[n], objectReduce(m), from, now, false, m.Scale)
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
		got, err := h.blockSeriesScaled(ctx, c, kind, keys, "each", from, now, false, m.Scale)
		if err != nil {
			return out, err
		}
		for i, n := range names {
			pts[n] = got[keys[i]]
		}
	}
	out.Horizon = horizonGrid(from, step, cols, m.Unit, names, func(n string) []CurvePoint { return pts[n] })
	return out, nil
}

// horizonGrid bins the series of the objects into cols columns of step seconds from from (the mean of the points of a
// column, null where it has none) and takes the largest absolute value as the scale of all the rows.
func horizonGrid(from, step int64, cols int, unit string, names []string, series func(string) []CurvePoint) *horizonData {
	heat := dashHeatGrid(from, step, cols, namedObjects(names), series)
	out := &horizonData{From: from, Step: step, Unit: unit, Rows: make([]horizonRow, 0, len(heat.Rows))}
	for _, r := range heat.Rows {
		for _, v := range r.Cells {
			if v != nil {
				out.Max = max(out.Max, math.Abs(*v))
			}
		}
		out.Rows = append(out.Rows, horizonRow{Name: r.Name, Values: r.Cells})
	}
	return out
}

func namedObjects(names []string) []dataObject {
	out := make([]dataObject, len(names))
	for i, n := range names {
		out[i] = dataObject{Name: n}
	}
	return out
}
