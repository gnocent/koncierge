package clusters

import (
	"context"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
)

// parallelPlace is what a row of brokers says of its broker beside its values.
type parallelPlace struct {
	Rack  string
	Empty bool
}

// dashParallel answers a block of the form parallel: one axis per measure, measure first then measures, and one row per
// object of the selection with its present value on each axis.
func (h *handlers) dashParallel(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	p := &parallelData{Axes: []parallelAxis{}, Rows: []parallelRow{}}
	out.Parallel = p
	var ms []dashboard.Measure
	for _, name := range append([]string{b.Measure}, b.Measures...) {
		m, ok := dashboard.MeasureByName(name)
		if !ok {
			return out, nil
		}
		ms = append(ms, m)
	}
	names, gone, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	var alive []string
	for _, n := range names {
		if !gone[n] {
			alive = append(alive, n)
		}
	}
	kept, more, err := h.capNames(ctx, c, b, alive)
	if err != nil {
		return out, err
	}
	out.More = more
	values := make([]map[string]float64, len(ms))
	for i, m := range ms {
		p.Axes = append(p.Axes, parallelAxis{Measure: m.Name, Unit: m.Unit})
		if values[i], err = h.currentValues(ctx, c, m, kept); err != nil {
			return out, err
		}
	}
	var places map[string]parallelPlace
	if b.Object == dashboard.ObjBroker && c.coll != nil {
		if snap := c.coll.Latest(); snap.Topology != nil {
			in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
			if err != nil {
				return out, err
			}
			places = parallelPlaces(diag.BuildMap(in))
		}
	}
	parallelShape(p, kept, values, places)
	return out, nil
}

// parallelPlaces reads the rack of each broker of the map, and says which holds no replica at all.
func parallelPlaces(mp diag.Map) map[string]parallelPlace {
	out := map[string]parallelPlace{}
	for _, r := range mp.Racks {
		for _, mc := range r.Machines {
			for _, br := range mc.Brokers {
				out[strconv.Itoa(int(br.ID))] = parallelPlace{Rack: r.Name, Empty: br.Replicas == 0 && br.Bytes == 0}
			}
		}
	}
	return out
}

// parallelShape fills the rows of p and the max of its axes from the values of the objects `names`, values[i] being those
// of the axis i. An object with no value on any axis is left out; a missing value stays null. An object leads an axis when
// it alone has its largest value, and that value is positive.
func parallelShape(p *parallelData, names []string, values []map[string]float64, places map[string]parallelPlace) {
	for _, n := range names {
		row := parallelRow{Name: n, Rack: places[n].Rack, Empty: places[n].Empty, Values: make([]*float64, len(p.Axes)), Leads: []int{}}
		known := false
		for i := range p.Axes {
			if v, ok := values[i][n]; ok {
				row.Values[i], known = &v, true
			}
		}
		if known {
			p.Rows = append(p.Rows, row)
		}
	}
	for i := range p.Axes {
		best, first, alone := 0.0, -1, false
		for r, row := range p.Rows {
			switch v := row.Values[i]; {
			case v == nil:
			case *v > best:
				best, first, alone = *v, r, true
			case *v == best:
				alone = false
			}
		}
		p.Axes[i].Max = best
		if alone {
			p.Rows[first].Leads = append(p.Rows[first].Leads, i)
		}
	}
}
