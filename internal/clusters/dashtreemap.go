package clusters

import (
	"context"
	"time"

	"koncierge/internal/dashboard"
)

// treemapMax is the number of cells of a treemap, the "others" cell included.
const treemapMax = 30

// treemapData answers a block of the form treemap (the area and the growth of the topics). The names are resolved and not capped, gone says which have left.
// The objects come by decreasing value, each with its growth; past treemapMax the biggest ones stay and the rest is folded into Others.
func (h *handlers) treemapData(ctx context.Context, c *Cluster, b dashboard.Block, m dashboard.Measure, names []string, gone map[string]bool, out blockData) (blockData, error) {
	live := make([]string, 0, len(names))
	for _, n := range names {
		if !gone[n] {
			live = append(live, n)
		}
	}
	vals, err := h.currentValues(ctx, c, m, live)
	if err != nil {
		return out, err
	}
	// the colour is always the growth of the size of the topic, whatever the measure of the area
	sizes := vals
	if m.Name != "topic_size" {
		sm, ok := dashboard.MeasureByName("topic_size")
		if !ok {
			return out, nil
		}
		if sizes, err = h.currentValues(ctx, c, sm, live); err != nil {
			return out, err
		}
	}
	span := dashboard.WindowLen(b.Window)
	if span == 0 {
		span = 24 * time.Hour // the catalogue refuses "now" for this form
	}
	now := h.reg.clk.Now().Unix()
	deltas, err := h.growthOf(ctx, c, live, now-int64(span/time.Second), now)
	if err != nil {
		return out, err
	}
	out.Objects, out.Others = treemapCells(live, vals, sizes, deltas)
	return out, nil
}

// treemapCells builds the objects of a treemap from the topics still in the topology: by decreasing value (those with no value last, by name), the growth
// being delta / (size - delta), absent when the topic has no size or no point in the window or when the size before is not above zero. Past
// treemapMax, the treemapMax-1 first stay and the others are counted, with the sum of their values.
func treemapCells(names []string, vals, sizes, deltas map[string]float64) ([]dataObject, *dataOthers) {
	ranked := rankNames(names, vals)
	var others *dataOthers
	if len(ranked) > treemapMax {
		others = &dataOthers{Count: len(ranked) - (treemapMax - 1)}
		for _, n := range ranked[treemapMax-1:] {
			others.Value += vals[n]
		}
		ranked = ranked[:treemapMax-1]
	}
	objs := make([]dataObject, 0, len(ranked))
	for _, n := range ranked {
		o := dataObject{Name: n}
		if v, ok := vals[n]; ok {
			o.setValue(v)
		}
		if d, ok := deltas[n]; ok {
			if size, ok := sizes[n]; ok && size-d > 0 {
				g := d / (size - d)
				o.Growth = &g
			}
		}
		objs = append(objs, o)
	}
	return objs, others
}
