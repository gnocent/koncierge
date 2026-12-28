package clusters

import (
	"slices"

	"koncierge/internal/diag"
)

// usualFigure is the usual value of the pass, as the rule of diag.LagContext reads it.
func usualFigure(u *UsualOut) diag.UsualFigure {
	if u == nil {
		return diag.UsualFigure{Reason: diag.UsualNoSeries}
	}
	f := diag.UsualFigure{Now: u.Now, Value: u.Value, Reason: u.Reason}
	if u.AgeDays != nil {
		f.AgeDays = *u.AgeDays
	}
	return f
}

// lagContextOf says what coincides with the rise of the lag of a group to deal with, live: what is produced into the topic
// that decides, and what the group reads, each against its habit of this hour (diag.LagContext). Nil for any other group (one
// that drains or is healthy has nothing to explain), at a date, and while the pass of the usual values is not there. Nothing is
// read from the cluster, nothing kept.
func lagContextOf(p *usualPass, o *groupOut) *diag.LagContextOut {
	if p == nil || o.Class != diag.ClassAct || o.CatchUp == nil || o.CatchUp.Topic == "" {
		return nil
	}
	// What the pass does not have is said so (no_series), never taken for a calm figure.
	produced, read := diag.UsualFigure{Reason: diag.UsualNoSeries}, diag.UsualFigure{Reason: diag.UsualNoSeries}
	if t := p.topic(o.CatchUp.Topic); t != nil {
		produced = usualFigure(t.Rate)
	}
	if g := p.group(o.Name); g != nil {
		read = usualFigure(g.Read)
	}
	out := diag.LagContext(produced, read)
	return &out
}

// drainHours gives the objects of the problems of the lag the hour they empty at: the date of the reading of the offsets that their
// figures stand on (the date of the view at a date) plus the time. Nothing is extrapolated: an old reading gives an old hour.
func drainHours(v *view, items []diag.Issue) {
	base := v.At
	if v.Live {
		base = offsetsAtOf(v)
	}
	if base == 0 {
		return
	}
	for i := range items {
		if !isLagKind(items[i].Kind) {
			continue
		}
		for j := range items[i].Items {
			if it := &items[i].Items[j]; it.DrainMs > 0 {
				it.DrainAt = base + it.DrainMs
			}
		}
	}
}

// alertLagObject is what the live problem of the cluster says of one object of an alert of the lag, a group: the slope, the
// net speed, since when it rises, the time to empty, and what coincides with the rise. Nothing is kept: it is read when the
// alert is listed.
type alertLagObject struct {
	Name       string              `json:"name"`
	Trend      string              `json:"trend,omitempty"`
	NetPct     *float64            `json:"net_pct,omitempty"`
	Since      int64               `json:"since,omitempty"`
	DrainMs    int64               `json:"drain_ms,omitempty"`
	DrainAt    int64               `json:"drain_at,omitempty"`
	Stopped    bool                `json:"stopped,omitempty"`
	LagContext *diag.LagContextOut `json:"lag_context,omitempty"`
}

// lagAlert is what the memo of the fleet says of the lag problems of a cluster (fleet.go): the pass of the alerts made it, every 30 s,
// and the list of the alerts only reads it. It never makes the diagnosis again: that would step the follow of the thresholds
// (ruleIssues) from a route of reading.
type lagAlert struct {
	issues   []FleetIssue
	contexts map[string]*diag.LagContextOut
}

// lagAlertOf reads the memo; nil when the cluster has none yet or was not read.
func (c *Cluster) lagAlertOf() *lagAlert {
	m := c.fleetNow()
	if m == nil || m.State != StateOK {
		return nil
	}
	return &lagAlert{issues: m.Issues, contexts: m.LagContexts}
}

// lagContextsOf says what coincides with the rise of each group that a problem of the lag names and that is to deal with, on the
// input of the pass of the alerts; the memo keeps it. A group with nothing to say, or while the pass of the usual values is not
// there, has no entry.
func (c *Cluster) lagContextsOf(items []diag.Issue, in diag.Input) map[string]*diag.LagContextOut {
	names := map[string]bool{}
	for _, is := range items {
		if isLagKind(is.Kind) {
			for _, it := range is.Items {
				names[it.Name] = true
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	pass := c.usualPassNow()
	if pass == nil {
		return nil
	}
	catch, health := diag.GroupCatchUps(in), diag.GroupStates(in)
	out := map[string]*diag.LagContextOut{}
	for name := range names {
		cu := catch[name]
		if cu == nil {
			continue
		}
		row := groupOut{Name: name, CatchUp: cu, Class: lagClassOf(cu, health[name])}
		if lc := lagContextOf(pass, &row); lc != nil {
			out[name] = lc
		}
	}
	return out
}

// objects gives what the problem of the kind says of the named groups; a group that is no longer in the problem is left out, and
// nothing is said of it.
func (l *lagAlert) objects(kind string, names []string) []alertLagObject {
	if l == nil {
		return nil
	}
	var items []diag.Item
	for _, iss := range l.issues {
		if iss.Kind == kind {
			items = iss.Items
		}
	}
	var out []alertLagObject
	for _, name := range names {
		i := slices.IndexFunc(items, func(it diag.Item) bool { return it.Name == name })
		if i < 0 {
			continue
		}
		it := items[i]
		out = append(out, alertLagObject{Name: name, Trend: it.Trend, NetPct: it.NetPct, Since: it.Since, DrainMs: it.DrainMs, DrainAt: it.DrainAt, Stopped: it.Stopped, LagContext: l.contexts[name]})
	}
	return out
}

// isLagKind says that a kind of problem is one of the lag, whose objects are groups.
func isLagKind(kind string) bool {
	return kind == diag.KindGrowingLag || kind == diag.KindGroupLate || kind == diag.KindStoppedWithLag || kind == diag.KindRetentionRisk
}
