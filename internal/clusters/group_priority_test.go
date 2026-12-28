package clusters

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"koncierge/internal/diag"
)

func prioRow(name, health, trend string, lag int64, eta int64, critical bool) groupOut {
	c := &diag.CatchUp{State: diag.CatchNever, Trend: trend, NetRate: ptr(1.0)}
	switch trend {
	case diag.TrendFalling:
		c.State, c.ETA = diag.CatchEta, eta
	case diag.TrendStable:
		c.State = diag.CatchKeepingPace
	}
	o := groupOut{Name: name, Health: health, Lag: &lag, CatchUp: c, Critical: critical}
	o.Class = lagClassOf(c, health)
	return o
}

// The priority: the class (to deal with, draining, none), then critical, then rising before stable, then the lag; a
// group that drains goes by its time to empty. A healthy group with a small lag that stays has no class.
func TestThePriorityOrdersSevenGroups(t *testing.T) {
	rows := []groupOut{
		prioRow("up-to-date", diag.StateOK, "", 0, 0, false),
		prioRow("healthy-small", diag.StateOK, diag.TrendStable, 1200, 0, false),
		prioRow("falling-short", diag.StateWarn, diag.TrendFalling, 90_000, 60_000, false),
		prioRow("stable", diag.StateWarn, diag.TrendStable, 300_000, 0, false),
		prioRow("rising", diag.StateBad, diag.TrendRising, 50_000, 0, false),
		prioRow("falling-long", diag.StateBad, diag.TrendFalling, 20_000, 3_000_000, false),
		prioRow("critical", diag.StateWarn, diag.TrendStable, 10, 0, true),
	}
	rows[0].CatchUp = &diag.CatchUp{State: diag.CatchUpToDate}
	slices.SortStableFunc(rows, func(a, b groupOut) int { return priorityCmp(&a, &b) })
	var got []string
	for _, r := range rows {
		got = append(got, r.Name)
	}
	want := []string{"critical", "rising", "stable", "falling-long", "falling-short", "healthy-small", "up-to-date"}
	if !slices.Equal(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
	for _, r := range rows {
		if (r.Name == "healthy-small" || r.Name == "up-to-date") && r.Class != "" {
			t.Errorf("%s has no class: %q", r.Name, r.Class)
		}
	}
}

func TestTheTrendFilterAndTheCountsOfTheClasses(t *testing.T) {
	rows := []groupOut{
		prioRow("a", diag.StateBad, diag.TrendRising, 5, 0, false),
		prioRow("b", diag.StateOK, diag.TrendRising, 5, 0, false),
		prioRow("c", diag.StateWarn, diag.TrendFalling, 5, 100, false),
		prioRow("d", diag.StateOK, "", 0, 0, false),
		{Name: "e"}, // no position
	}
	rows[3].CatchUp = &diag.CatchUp{State: diag.CatchUpToDate}
	run := func(query string) (kept []string, c groupCounts) {
		t.Helper()
		f, err := groupFiltersOf(httptest.NewRequest(http.MethodGet, "/groups?"+query, nil))
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		c = newGroupCounts()
		for i := range rows {
			if f.keep(&rows[i], &c) {
				kept = append(kept, rows[i].Name)
			}
		}
		return kept, c
	}
	kept, c := run("trend=rising")
	if !slices.Equal(kept, []string{"a", "b"}) {
		t.Errorf("rising: %v", kept)
	}
	if c.Trend[diag.TrendRising] != 2 || c.Trend[diag.TrendFalling] != 1 || c.Trend[trendUpToDate] != 1 || c.Trend[diag.TrendStable] != 0 {
		t.Errorf("the block of a slope counts with its own filter off: %v", c.Trend)
	}
	if c.Trend[trendUnmeasured] != 1 {
		t.Errorf("the group with no position is counted apart, so that the blocks add up: %v", c.Trend)
	}
	if c.Class[diag.ClassAct] != 1 || c.Class[diag.ClassEasing] != 0 {
		t.Errorf("the classes count with every filter on: %v", c.Class)
	}
	if _, c = run(""); c.Class[diag.ClassAct] != 1 || c.Class[diag.ClassEasing] != 1 {
		t.Errorf("classes: %v", c.Class)
	}
	// The groups with no class are counted, so that the three counts add up to the groups listed.
	if kept, c = run(""); c.Class[classNone]+c.Class[diag.ClassAct]+c.Class[diag.ClassEasing] != len(kept) || c.Class[classNone] != len(kept)-2 {
		t.Errorf("the groups without a class: %v of %d", c.Class, len(kept))
	}
	if _, err := groupFiltersOf(httptest.NewRequest(http.MethodGet, "/groups?trend=sideways", nil)); err == nil {
		t.Error("a slope that does not exist is a 400")
	}
}

// On the preset retard: the list by priority, by slope and by retention, and the class of each group.
func TestTheListOfGroupsByPriorityTrendAndRetention(t *testing.T) {
	r, groups := retardRig(t)
	names := func(query string) []string {
		t.Helper()
		var l struct {
			Items  []groupOut  `json:"items"`
			Counts groupCounts `json:"counts"`
		}
		if s := r.get("/api/v1/clusters/demo/groups?limit=200&"+query, &l); s != 200 {
			t.Fatalf("%s: %d", query, s)
		}
		var out []string
		for _, o := range l.Items {
			out = append(out, o.Name)
		}
		return out
	}
	prio := names("sort=priority")
	pos := func(n string) int { return slices.Index(prio, n) }
	if pos("ledger-writer") < 0 || pos("ledger-writer") > pos("search-indexer") || pos("search-indexer") > pos("reindex-nightly") || pos("reindex-nightly") > pos("pricing-feed") {
		t.Errorf("priority: %v", prio)
	}
	if g := groups["ledger-writer"]; g.Class != diag.ClassAct || g.CatchUp == nil {
		t.Errorf("ledger-writer is to deal with: %+v", g.Class)
	}
	if g := groups["reindex-nightly"]; g.Class != diag.ClassEasing {
		t.Errorf("reindex-nightly drains: %q", g.Class)
	}
	if g := groups["pricing-feed"]; g.Class != "" || g.CatchUp == nil || g.CatchUp.Trend != diag.TrendStable {
		t.Errorf("a healthy group with a small lag that stays has a slope and no class: %q %+v", g.Class, g.CatchUp)
	}
	for _, n := range names("trend=falling") {
		if groups[n].CatchUp == nil || groups[n].CatchUp.Trend != diag.TrendFalling {
			t.Errorf("trend=falling keeps %s: %+v", n, groups[n].CatchUp)
		}
	}
	if tr := names("sort=trend&desc=true"); len(tr) == 0 || tr[0] == "" {
		t.Errorf("trend: %v", tr)
	}
	// By the age of the oldest unread message: every row carries it, those without one are last both ways.
	for _, dir := range []string{"", "&desc=true"} {
		var last int64 = -1
		unknown := false
		for _, n := range names("sort=behind" + dir) {
			b := groups[n].Behind
			if b == nil {
				unknown = true
				continue
			}
			if unknown || (last >= 0 && (dir == "" && b.Age() < last || dir != "" && b.Age() > last)) {
				t.Errorf("sort=behind%s: %s is out of order", dir, n)
			}
			last = b.Age()
		}
		if last < 0 {
			t.Errorf("sort=behind%s: no row carries its delay", dir)
		}
	}
	ret := names("sort=retention")
	if ret[0] != "session-export" {
		t.Errorf("the group nearest its retention comes first: %v", ret[:3])
	}
	left := groups["session-export"].RetentionLeft
	if left == nil || left.Ms == nil || left.Topic != "retard.sessions" || left.RetentionMs != 3*3600*1000 {
		t.Errorf("session-export: %+v", left)
	}
	t.Logf("session-export retention_left: ms %v", ptrOr(left.Ms))
	if s := r.get("/api/v1/clusters/demo/groups?sort=bogus", nil); s != 400 {
		t.Errorf("an unknown sort is refused: %d", s)
	}
}

func ptrOr(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}

// The measure that the plan asks for: on the bench (small), what share of the healthy groups that rise or stay, the ones
// that will have no class.
func TestMeasureOfTheHealthyGroupsThatRiseOrStay(t *testing.T) {
	r := newRig(t)
	r.run(12)
	var l struct {
		Items []groupOut `json:"items"`
	}
	if s := r.get("/api/v1/clusters/demo/groups?limit=200", &l); s != 200 {
		t.Fatalf("groups: %d", s)
	}
	var healthy, noClass int
	for _, o := range l.Items {
		if o.Health != diag.StateOK {
			continue
		}
		healthy++
		if o.CatchUp != nil && (o.CatchUp.Trend == diag.TrendRising || o.CatchUp.Trend == diag.TrendStable) {
			noClass++
		}
	}
	t.Logf("measure on the preset small (the bench): %d groups listed, %d healthy, of which %d rise or stay and will have no class", len(l.Items), healthy, noClass)
}
