package clusters

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
)

// balanceBand is the half width of the grey band around the mean, as a fraction of it: a mark to read the gaps by, not a judgment
// (the brokers that stand out are those of diag.Lot).
const balanceBand = 0.2

// dashBalance answers a block of the form balance: the brokers by rack around the mean of those that run. The selection is
// "all": every broker of the map, the lost ones too.
func (h *handlers) dashBalance(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Balance = &balanceData{Band: balanceBand, Racks: []balanceRack{}}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return out, api.BadRequest("unknown measure " + b.Measure)
	}
	out.Balance.Unit, out.Unit = m.Unit, m.Unit
	if c.coll == nil || b.Object != dashboard.ObjBroker {
		return out, nil
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return out, nil
	}
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return out, err
	}
	mp := diag.BuildMap(in)
	names, _, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	names = slices.Clone(names)
	for _, r := range mp.Racks {
		for _, mc := range r.Machines {
			for _, br := range mc.Brokers {
				if id := strconv.Itoa(int(br.ID)); !slices.Contains(names, id) {
					names = append(names, id)
				}
			}
		}
	}
	vals, err := h.valuesOf(ctx, c, b, m, names)
	if err != nil {
		return out, err
	}
	out.Balance = balanceOf(mp, vals, m.Unit)
	return out, nil
}

// balanceOf lays the brokers of the map out by rack (named racks by name, the rack with no name last) then id. The mean is
// that of the brokers that run and have a value; off is the ratio of a value to the mean minus one, absent for a stopped
// broker, a broker with no value or a null mean.
func balanceOf(mp diag.Map, vals map[string]float64, unit string) *balanceData {
	racks := slices.Clone(mp.Racks)
	slices.SortStableFunc(racks, func(a, b diag.MapRack) int {
		switch {
		case a.Name == b.Name:
			return 0
		case a.Name == "":
			return 1
		case b.Name == "":
			return -1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	out := &balanceData{Unit: unit, Band: balanceBand, Racks: []balanceRack{}}
	sum, n := 0.0, 0
	for _, r := range racks {
		row := balanceRack{Name: r.Name, Brokers: []balanceBroker{}}
		for _, mc := range r.Machines {
			for _, br := range mc.Brokers {
				bb := balanceBroker{ID: int(br.ID), Up: !br.Lost}
				if v, ok := vals[strconv.Itoa(int(br.ID))]; ok {
					bb.Value = &v
					if bb.Up {
						sum += v
						n++
					}
				}
				row.Brokers = append(row.Brokers, bb)
			}
		}
		if len(row.Brokers) == 0 {
			continue
		}
		slices.SortFunc(row.Brokers, func(a, b balanceBroker) int { return cmp.Compare(a.ID, b.ID) })
		out.Racks = append(out.Racks, row)
	}
	if n > 0 {
		out.Mean = sum / float64(n)
	}
	if out.Mean == 0 {
		return out
	}
	// The lot is that of the gaps screen (diag.LotOf, Judge): the brokers that run and hold something, the empty ones apart.
	var counted []float64
	for _, r := range out.Racks {
		for _, bb := range r.Brokers {
			if bb.Up && bb.Value != nil && *bb.Value > 0 {
				counted = append(counted, *bb.Value)
			}
		}
	}
	lot := diag.LotOf(counted, 0)
	for _, r := range out.Racks {
		for i := range r.Brokers {
			if bb := &r.Brokers[i]; bb.Up && bb.Value != nil {
				off := *bb.Value/out.Mean - 1
				bb.Off = &off
				if *bb.Value <= 0 {
					bb.Empty = true
				} else {
					_, bb.Out = lot.Judge(*bb.Value)
				}
			}
		}
	}
	return out
}
