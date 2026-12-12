package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

const oneDay = 24 * 3_600_000

func remedTopo(topic string, partitions int, groups ...source.Group) *source.Topology {
	tp := source.Topic{Name: topic, RetentionMs: 3 * oneDay, RetentionBytes: 10 << 30}
	for i := 0; i < partitions; i++ {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(i), Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}})
	}
	return &source.Topology{Topics: []source.Topic{tp}, Groups: groups}
}

func members(n int) []source.Member {
	out := make([]source.Member, n)
	for i := range out {
		out[i] = source.Member{ID: fmt.Sprint("m", i)}
	}
	return out
}

func remedyOf(t *testing.T, class, kind string, in diag.Input, items ...diag.Item) Remedy {
	t.Helper()
	is := FleetIssue{Issue: diag.Issue{ID: kind, Kind: kind, Items: items, Total: len(items)}, Class: class}
	rs := buildRemedies([]FleetIssue{is}, in, 0, "")
	if len(rs) != 1 {
		t.Fatalf("%d remedies", len(rs))
	}
	return rs[0]
}

func remedEntry(r Remedy, code string) *RemedyEntry {
	for i := range r.Entries {
		if r.Entries[i].Code == code {
			return &r.Entries[i]
		}
	}
	return nil
}

// A retention of 3 days that a group is about to meet: 5 days (half as long again, to the oneDay above), and the retention in bytes
// follows. The lag that rises gives no time missing; when it empties, the time missing is added.
func TestRemedRetentionRiskExtendsToTheDayAbove(t *testing.T) {
	in := diag.Input{
		Topology: remedTopo("orders", 12, source.Group{Name: "billing"}),
		Lags:     []diag.GroupLag{{Group: "billing", Topic: "orders", Lag: 100, Retention: 3 * oneDay, Behind: &diag.Behind{Lo: 5 * oneDay / 2, Hi: 5 * oneDay / 2}}},
		Rates:    map[string]float64{"orders": 10}, Means: map[string]int64{"orders": 1000},
	}
	r := remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, diag.Item{Name: "billing", Value: 2 * oneDay, Trend: diag.TrendRising})
	e := remedEntry(r, "retention_risk.extend")
	if e == nil || len(e.Gestures) != 1 {
		t.Fatalf("no gesture: %+v", r.Entries)
	}
	g := e.Gestures[0]
	if got := *g.Body.Config["retention.ms"]; got != fmt.Sprint(5*oneDay) {
		t.Errorf("retention.ms = %s, want %d", got, 5*oneDay)
	}
	if got := *g.Body.Config["retention.bytes"]; got != fmt.Sprint(int64(10<<30)*5/3+1) && got != fmt.Sprint(int64(10<<30)*5/3) {
		t.Errorf("retention.bytes = %s", got)
	}
	if _, ok := g.Params["missing_ms"]; ok {
		t.Errorf("a rising lag has no time missing: %v", g.Params)
	}
	if _, ok := g.Params["extra_bytes"]; !ok {
		t.Errorf("rate and size known: the room is estimated: %v", g.Params)
	}
	if g.Body.Config["local.retention.ms"] != nil {
		t.Error("local.retention.ms is never touched")
	}
	// It empties in 4 days with 1 oneDay left: 3 days missing, 4.5 days added to 3 days: 7.5, to the oneDay above 8.
	r = remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, diag.Item{Name: "billing", DrainMs: 4 * oneDay, Trend: diag.TrendFalling})
	if got := *remedEntry(r, "retention_risk.extend").Gestures[0].Body.Config["retention.ms"]; got != fmt.Sprint(9*oneDay) {
		t.Errorf("with a time missing: %s, want %d", got, 9*oneDay)
	}
	// A risk puts the workaround before the fix.
	if r.Entries[2].Layer != "workaround" {
		t.Errorf("order: %+v", r.Entries)
	}
}

func TestRemedFiveGesturesAndTheOthersCounted(t *testing.T) {
	var groups []source.Group
	var lags []diag.GroupLag
	var items []diag.Item
	for i := 0; i < 7; i++ {
		n := fmt.Sprint("g", i)
		groups = append(groups, source.Group{Name: n})
		lags = append(lags, diag.GroupLag{Group: n, Topic: "orders", Lag: 1, Retention: 3 * oneDay, Behind: &diag.Behind{Lo: 5 * oneDay / 2, Hi: 5 * oneDay / 2}})
		items = append(items, diag.Item{Name: n})
	}
	in := diag.Input{Topology: remedTopo("orders", 4, groups...), Lags: lags}
	e := remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, items...), "retention_risk.extend")
	if len(e.Gestures) != 5 || e.More != 2 {
		t.Errorf("%d gestures, more %d", len(e.Gestures), e.More)
	}
	// An object that the pass has not seen yet has the text and no values.
	e = remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, diag.Item{Name: "new"}), "retention_risk.extend")
	if len(e.Gestures) != 1 || e.Gestures[0].Reason != reasonNotSeen || e.Gestures[0].Body != nil {
		t.Errorf("%+v", e.Gestures)
	}
}

func TestRemedGrowingLagDoublesPartitionsOnlyWithEnoughMembers(t *testing.T) {
	lag := func(g string) []diag.GroupLag {
		return []diag.GroupLag{{Group: g, Topic: "orders", Lag: 5, Growing: true}}
	}
	for name, c := range map[string]struct {
		grp  source.Group
		want bool
	}{
		"3 members for 12 partitions": {source.Group{Name: "a", Members: members(3)}, false},
		"12 members for 12":           {source.Group{Name: "a", Members: members(12)}, true},
		"a share group":               {source.Group{Name: "a", Type: "share", Members: members(12)}, false},
	} {
		in := diag.Input{Topology: remedTopo("orders", 12, c.grp), Lags: lag("a")}
		e := remedEntry(remedyOf(t, ClassProblem, diag.KindGrowingLag, in, diag.Item{Name: "a"}), "growing_lag.partitions")
		if (e != nil) != c.want {
			t.Errorf("%s: entry %v, want %v", name, e != nil, c.want)
		}
		if e != nil && e.Gestures[0].Body.Partitions != 24 {
			t.Errorf("%s: %d partitions", name, e.Gestures[0].Body.Partitions)
		}
	}
}

func TestRemedStuckSkipsTheOldestStalledPartition(t *testing.T) {
	p := int32(7)
	in := diag.Input{
		Topology: remedTopo("orders", 12, source.Group{Name: "a", Members: members(2)}),
		Activity: map[string]diag.Activity{"a": {Stalled: []diag.Stall{{Topic: "orders", Partition: &p, Since: 1}}}},
	}
	e := remedEntry(remedyOf(t, ClassProblem, diag.KindGroupStuck, in, diag.Item{Name: "a"}), "group_stuck.skip")
	b := e.Gestures[0].Body
	if b.Kind != "offsets.skip" || b.Parts[0].Partitions[0] != 7 || b.To != "shift:+1" || e.Gestures[0].Page != "g/a/t/orders" {
		t.Errorf("%+v", e.Gestures[0])
	}
	// Judged by the captures alone: a topic, no partition: no gesture.
	in.Activity = map[string]diag.Activity{"a": {Stalled: []diag.Stall{{Topic: "orders"}}}}
	if remedEntry(remedyOf(t, ClassProblem, diag.KindGroupStuck, in, diag.Item{Name: "a"}), "group_stuck.skip") != nil {
		t.Error("no partition, no gesture")
	}
}

func TestRemedStoppedGroupDeletedOnlyWhenAbandoned(t *testing.T) {
	for _, abandoned := range []bool{true, false} {
		in := diag.Input{Topology: remedTopo("orders", 2, source.Group{Name: "a"}), Lags: []diag.GroupLag{{Group: "a", Topic: "orders", Lag: 5, Abandoned: abandoned}}}
		e := remedEntry(remedyOf(t, ClassProblem, diag.KindStoppedWithLag, in, diag.Item{Name: "a"}), "stopped_with_lag.delete")
		if (e != nil) != abandoned {
			t.Errorf("abandoned=%v: entry %v", abandoned, e != nil)
		}
	}
}

func TestRemedBytesPerSecondPrefersTheRateOfTheLast24Hours(t *testing.T) {
	rc := &remedyCtx{in: diag.Input{Rates: map[string]float64{"a": 100}, Means: map[string]int64{"a": 10}}, rates24: map[string]float64{"a": 5}}
	if got := bytesPerSecond(rc, "a"); got != 50 {
		t.Errorf("24 h rate: %v", got)
	}
	rc.rates24 = nil
	if got := bytesPerSecond(rc, "a"); got != 1000 {
		t.Errorf("last readings: %v", got)
	}
}
