package clusters

import (
	"cmp"

	"koncierge/internal/diag"
)

// The slopes of a list of groups, besides those of the catch-up: nothing waits.
const trendUpToDate = "up_to_date"

// trendUnmeasured counts the groups that have no slope: no position, or a speed that is not measured. Not a filter.
const trendUnmeasured = "unmeasured"

// groupTrendOf is the slope of a group as the filter and the counts name it: rising, stable, falling or up_to_date; empty
// for a group with no position (no catch-up) and one whose speed is not measured.
func groupTrendOf(o *groupOut) string {
	switch {
	case o.CatchUp == nil:
		return ""
	case o.CatchUp.State == diag.CatchUpToDate:
		return trendUpToDate
	}
	return o.CatchUp.Trend
}

// lagClassOf is the class of a group: to deal with, draining, or none (a healthy group, one up to date, not judged or
// whose speed is not measured).
func lagClassOf(c *diag.CatchUp, health string) string {
	if c == nil {
		return ""
	}
	return diag.LagClass(c.Trend, health)
}

func classRank(class string) int {
	switch class {
	case diag.ClassAct:
		return 0
	case diag.ClassEasing:
		return 1
	}
	return 2
}

func trendRank(o *groupOut) int {
	switch groupTrendOf(o) {
	case diag.TrendRising:
		return 0
	case diag.TrendStable:
		return 1
	case diag.TrendFalling:
		return 2
	}
	return 3
}

// priorityCmp orders groups by what to deal with first: the class (to deal with, draining, none), then the groups an
// operator marked critical, then those that rise before those that stay, then the lag, the largest first; a group that
// drains goes by its time to empty, the longest first. The name breaks the ties.
func priorityCmp(a, b *groupOut) int {
	if c := cmp.Or(cmp.Compare(classRank(a.Class), classRank(b.Class)), cmp.Compare(boolInt(!a.Critical), boolInt(!b.Critical)), cmp.Compare(trendRank(a), trendRank(b))); c != 0 {
		return c
	}
	if a.Class == diag.ClassEasing && b.Class == diag.ClassEasing {
		if c := cmp.Compare(b.CatchUp.ETA, a.CatchUp.ETA); c != 0 {
			return c
		}
	}
	return cmp.Or(cmp.Compare(orZero(b.Lag), orZero(a.Lag)), cmp.Compare(a.Name, b.Name))
}

// trendCmp orders groups by the speed of their lag, the net one: the one that rises fastest first. A group with no
// figure is put last by sortList.
func trendCmp(a, b *groupOut) int {
	return cmp.Compare(*b.CatchUp.NetRate, *a.CatchUp.NetRate)
}

func noNetRate(o *groupOut) bool { return o.CatchUp == nil || o.CatchUp.NetRate == nil }

// retentionCmp orders groups by the time the retention leaves them: messages already deleted first, then the
// nearest. A group with no figure (a reason, or nothing waiting) is put last by sortList.
func retentionCmp(a, b *groupOut) int { return cmp.Compare(retentionKey(a), retentionKey(b)) }

func retentionKey(o *groupOut) int64 {
	if o.RetentionLeft.Lost {
		return -1
	}
	return *o.RetentionLeft.Ms
}

func noRetentionFigure(o *groupOut) bool {
	r := o.RetentionLeft
	return r == nil || (!r.Lost && r.Ms == nil)
}
