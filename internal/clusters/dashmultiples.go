package clusters

import (
	"context"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/dashboard"
)

const (
	// multiplesMax is the most objects the form multiples draws; the rest is counted in More.
	multiplesMax = 30
	// multiplesPoints is the most points a small curve keeps.
	multiplesPoints = 48
)

// multiplesData answers a block of the form multiples (one small curve per object). The names are resolved and not capped, gone says which have left.
// One series per object over the window, thinned to multiplesPoints, the present value in Value; the brokers carry their rack in Group and are
// ranged by rack (the racks by name, "no rack" last) then by id, the gone ones last; the other objects keep the order of the selection.
// With the selection all, a stopped broker stays, gone, with the curve it had. Beyond multiplesMax objects the first ones are kept and
// the rest is counted in More.
func (h *handlers) multiplesData(ctx context.Context, c *Cluster, b dashboard.Block, m dashboard.Measure, names []string, gone map[string]bool, out blockData) (blockData, error) {
	var group map[string]string
	if b.Object == dashboard.ObjBroker {
		group = brokerRacks(c)
		names = slices.Clone(names)
		if b.Select.Mode == "all" { // the stopped brokers too, as gone: the selection resolves only those the metadata lists
			stopped, err := stoppedBrokers(ctx, c)
			if err != nil {
				return out, err
			}
			was := gone
			gone = map[string]bool{}
			for n, g := range was {
				gone[n] = g
			}
			for id, rack := range stopped {
				if !slices.Contains(names, id) {
					names = append(names, id)
				}
				gone[id], group[id] = true, rack
			}
		}
		slices.SortStableFunc(names, func(x, y string) int { return compareBrokers(x, y, group, gone) })
	}
	if len(names) > multiplesMax {
		out.More = len(names) - multiplesMax
		names = names[:multiplesMax]
	}
	if len(names) == 0 {
		return out, nil
	}
	now := h.reg.clk.Now().Unix()
	span := dashboard.WindowLen(b.Window)
	if span == 0 {
		span = time.Hour // "now" draws the last hour of a curve
	}
	from := now - int64(span/time.Second)
	kind, keysOf := memberKeys(c, m, names)
	canCurve := kind != "" && m.Name != dashboard.TopicGrowth
	vals, err := h.valuesOf(ctx, c, b, m, names)
	if err != nil {
		return out, err
	}
	grouped := grouped(m)
	pts := map[string][]CurvePoint{}
	if canCurve {
		if grouped {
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
	}
	for _, n := range names {
		o := dataObject{Name: n, Gone: gone[n], Group: group[n]}
		if x, ok := vals[n]; ok && !o.Gone {
			o.setValue(x)
		}
		if canCurve {
			o.withPoints(thinTo(multiplesPoints, pts[n]))
		}
		if o.Gone && canCurve {
			if o.LastAt, err = h.lastAt(ctx, c, m, n, now); err != nil {
				return out, err
			}
		}
		out.Objects = append(out.Objects, o)
	}
	return out, nil
}

// brokerRacks is the rack of each broker id of the cluster, "" for a broker with none.
func brokerRacks(c *Cluster) map[string]string {
	out := map[string]string{}
	if c.coll == nil {
		return out
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return out
	}
	for _, r := range layoutWith(snap.Topology, c.Cfg.Hosts, snap.Stale).Racks {
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				out[strconv.Itoa(int(b.ID))] = r.Name
			}
		}
	}
	return out
}

// compareBrokers orders broker ids by rack (named racks by name, no rack after them), then by number; a gone broker comes last.
func compareBrokers(x, y string, rack map[string]string, gone map[string]bool) int {
	if gone[x] != gone[y] {
		if gone[x] {
			return 1
		}
		return -1
	}
	rx, ry := rack[x], rack[y]
	if rx != ry {
		switch {
		case rx == "":
			return 1
		case ry == "":
			return -1
		case rx < ry:
			return -1
		}
		return 1
	}
	nx, ex := strconv.Atoi(x)
	ny, ey := strconv.Atoi(y)
	if ex != nil || ey != nil {
		return compareStrings(x, y)
	}
	return nx - ny
}

func compareStrings(x, y string) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// thinTo keeps one point out of N so that at most limit remain, the last one always; p as is when it already fits.
func thinTo(limit int, p []CurvePoint) []CurvePoint {
	if len(p) <= limit {
		return p
	}
	n := (len(p) + limit - 1) / limit
	out := make([]CurvePoint, 0, limit)
	for i := len(p) - 1; i >= 0 && len(out) < limit; i -= n {
		out = append(out, p[i])
	}
	slices.Reverse(out)
	return out
}
