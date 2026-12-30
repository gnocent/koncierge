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

// The topic that is lengthened is the one with the least time left, the purge by size included; when it keeps no limit by time
// there is nothing to lengthen, and no button.
func TestRemedExtendTakesTheNearestTopicBySizeToo(t *testing.T) {
	topo := remedTopo("orders", 12, source.Group{Name: "billing"})
	other := topo.Topics[0]
	other.Name = "payments"
	topo.Topics = append(topo.Topics, other)
	behind := &diag.Behind{Lo: oneDay, Hi: oneDay}
	lags := []diag.GroupLag{
		{Group: "billing", Topic: "orders", Lag: 100, Retention: 3 * oneDay, Behind: behind, Projected: true},
		{Group: "billing", Topic: "payments", Lag: 100, Retention: 3 * oneDay, Behind: behind, BytesToo: true, Projected: true,
			Next: &diag.Deadline{Topic: "payments", At: 1_000_000 + 600_000}, NextFrom: 1_000_000},
	}
	in := diag.Input{Topology: topo, Lags: lags, Rates: map[string]float64{"orders": 10, "payments": 10}, Means: map[string]int64{"orders": 1000, "payments": 1000}}
	e := remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, diag.Item{Name: "billing", Value: 2 * oneDay, Trend: diag.TrendRising}), "retention_risk.extend")
	if e == nil || len(e.Gestures) != 1 || e.Gestures[0].Body.Topic != "payments" {
		t.Fatalf("the purge by size in ten minutes is the nearest: %+v", e)
	}
	// The only topic in danger has no limit by time: no button.
	in.Lags = []diag.GroupLag{{Group: "billing", Topic: "orders", Lag: 100, Retention: -1, BytesToo: true, Projected: true,
		Next: &diag.Deadline{Topic: "orders", At: 2_000_000}, NextFrom: 1_000_000}}
	if e := remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, diag.Item{Name: "billing", Value: 2 * oneDay}), "retention_risk.extend"); e != nil && len(e.Gestures) > 0 {
		t.Errorf("a gesture for a topic with no limit by time: %+v", e)
	}
}

// The purge by size is what catches the group: the gesture lengthens retention.bytes alone, to what the partition receives over the
// time missing (half as much again), and leaves retention.ms and a topic with no limit by time to it.
func TestRemedExtendLengthensTheSizeWhenTheSizePurges(t *testing.T) {
	const gib = int64(1 << 30)
	topo := remedTopo("orders", 12, source.Group{Name: "billing"})
	// 10 GiB per partition filled in 2 hours: 10 GiB / 7200 s per partition, 12 partitions.
	bps := float64(10*gib) / 7200 * 12
	row := diag.GroupLag{Group: "billing", Topic: "orders", Lag: 100, Retention: 7 * oneDay, BytesToo: true, Projected: true,
		Behind: &diag.Behind{Lo: oneDay, Hi: oneDay}, Next: &diag.Deadline{Topic: "orders", At: 1_000_000 + 600_000, BySize: true}, NextFrom: 1_000_000}
	in := diag.Input{Topology: topo, Lags: []diag.GroupLag{row}, Rates: map[string]float64{"orders": bps / 1000}, Means: map[string]int64{"orders": 1000}}
	item := diag.Item{Name: "billing", DrainMs: 10 * 3_600_000, Trend: diag.TrendFalling}
	g := remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, item), "retention_risk.extend").Gestures[0]
	if _, ok := g.Body.Config["retention.ms"]; ok || len(g.Body.Config) != 1 {
		t.Errorf("retention.bytes alone: %v", g.Body.Config)
	}
	var to int64
	fmt.Sscan(*g.Body.Config["retention.bytes"], &to)
	if to%gib != 0 || float64(to) < float64(10*gib)/2*10 { // at least 10 hours of log at 5 GiB an hour
		t.Errorf("retention.bytes = %d", to)
	}
	if g.Params["from_bytes"] != 10*gib || g.Params["to_bytes"] != to || g.Params["extra_bytes"] != (to-10*gib)*12*3 || g.Params["missing_ms"] == nil {
		t.Errorf("params: %v", g.Params)
	}
	// A limit that only the broker sets is the one in force.
	topo.Topics[0].RetentionBytes = 0
	topo.Brokers = []source.Broker{{ID: 1, Config: map[string]string{"log.retention.bytes": fmt.Sprint(4 * gib)}}}
	g = remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, item), "retention_risk.extend").Gestures[0]
	if g.Params["from_bytes"] != 4*gib {
		t.Errorf("limit of the broker: %v", g.Params)
	}
	topo.Topics[0].RetentionBytes = 10 * gib
	// No time limit: a button anyway.
	in.Lags[0].Retention = -1
	if e := remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, item), "retention_risk.extend"); e == nil || len(e.Gestures) != 1 || e.Gestures[0].Body == nil {
		t.Errorf("no time limit, a size limit: %+v", e)
	}
	// Rate unknown, or a lag that rises: half as much again, to the GiB.
	in.Rates = nil
	g = remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, item), "retention_risk.extend").Gestures[0]
	if g.Params["to_bytes"] != 15*gib {
		t.Errorf("rate unknown: %v", g.Params)
	}
	in.Rates = map[string]float64{"orders": bps / 1000}
	g = remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, diag.Item{Name: "billing", Trend: diag.TrendRising}), "retention_risk.extend").Gestures[0]
	if g.Params["to_bytes"] != 15*gib || g.Params["missing_ms"] != nil {
		t.Errorf("rising lag: %v", g.Params)
	}
	// Time decides, the topic far from its limit: retention.bytes stays.
	in.Lags[0] = diag.GroupLag{Group: "billing", Topic: "orders", Lag: 100, Retention: 3 * oneDay, BytesToo: true, Behind: &diag.Behind{Lo: 5 * oneDay / 2, Hi: 5 * oneDay / 2}}
	g = remedEntry(remedyOf(t, ClassRisk, diag.KindRetentionRisk, in, diag.Item{Name: "billing", Trend: diag.TrendRising}), "retention_risk.extend").Gestures[0]
	if _, ok := g.Body.Config["retention.bytes"]; ok || g.Body.Config["retention.ms"] == nil {
		t.Errorf("time decides: %v", g.Body.Config)
	}
}
