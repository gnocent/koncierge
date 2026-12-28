package diag

import (
	"maps"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

const (
	hour = int64(3600 * 1000)
	min5 = int64(5 * 60 * 1000)
)

// verdictGroup: a coordinated group "app" with members on "orders" (4 partitions), the lag that the
// test gives it, and the judgement the collector would give (nil: none).
func verdictGroup(members int, lag int64, a *Activity) Input {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "orders", Partitions: make([]source.Partition, 4)}},
		Groups: []source.Group{{Name: "app", Type: "classic", ProtocolType: "consumer", State: "Stable"}},
	}
	for i := 0; i < members; i++ {
		topo.Groups[0].Members = append(topo.Groups[0].Members, source.Member{ID: "m", Assigned: map[string][]int32{"orders": {0, 1, 2, 3}}})
	}
	if members == 0 {
		topo.Groups[0].State = "Empty"
	}
	in := Input{Topology: topo, Lags: []GroupLag{{Group: "app", Topic: "orders", Lag: lag}}, Ends: map[string]int64{"orders": 1000}, Rates: map[string]float64{"orders": 10}}
	if a != nil {
		if a.Source == "" {
			a.Source = SourceStream
		}
		if a.Window == 0 {
			a.Window = activeFloor
		}
		in.Activity = map[string]Activity{"app": *a}
	}
	return in
}

// manualGroup is verdictGroup for a consumer that assigns its partitions itself: no member, no protocol.
func manualGroup(lag int64, a *Activity) Input {
	in := verdictGroup(0, lag, a)
	in.Topology.Groups[0].ProtocolType = ""
	if a != nil {
		in.Manual = in.Activity
	}
	return in
}

func verdictOf(t *testing.T, in Input) Verdict {
	t.Helper()
	v, ok := Verdicts(in, 100*hour)["app"]
	if !ok {
		t.Fatalf("no verdict for app")
	}
	return v
}

func proofOf(v Verdict, code string) *Proof {
	for i := range v.Proofs {
		if v.Proofs[i].Code == code {
			return &v.Proofs[i]
		}
	}
	return nil
}

func (p *Proof) num(key string) int64 {
	switch n := p.Values[key].(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return -1
}

// want fails unless the verdict has the name and a proof of each code, each with a text.
func want(t *testing.T, v Verdict, name string, codes ...string) {
	t.Helper()
	if v.Name != name {
		t.Fatalf("verdict %q (%+v), want %q", v.Name, v.Proofs, name)
	}
	for _, c := range codes {
		if p := proofOf(v, c); p == nil || p.Text == "" {
			t.Errorf("%s: no proof %q with a text in %+v", name, c, v.Proofs)
		}
	}
}

// A group whose retention has caught the reading (a commit before the start of the log) or is about to
// is caught by the retention, with how far it has gone.
func TestVerdictRetention(t *testing.T) {
	in := verdictGroup(2, 500, &Activity{State: ActivityActive})
	in.Lags[0].Lost = true
	want(t, verdictOf(t, in), VerdictRetention, "retention_lost")

	// Not lost yet: its delay uses 90 % of a retention of 3 days, three hours to go.
	in = verdictGroup(2, 500, &Activity{State: ActivityActive})
	ret := 72 * hour
	in.Lags[0].Retention, in.Lags[0].Behind = ret, &Behind{Lo: ret - 3*hour, Hi: ret - 3*hour}
	v := verdictOf(t, in)
	want(t, v, VerdictRetention, "retention_close")
	if p := proofOf(v, "retention_close"); p.num("age_ms") != ret-3*hour || p.num("retention_ms") != ret || p.num("remaining_ms") != 3*hour || p.Values["topic"] != "orders" {
		t.Errorf("figures: %+v", p.Values)
	}

	// 70 % of it: not at risk.
	in.Lags[0].Behind = &Behind{Lo: ret * 7 / 10, Hi: ret * 7 / 10}
	if v := verdictOf(t, in); v.Name == VerdictRetention {
		t.Errorf("70 %% of the retention: %+v", v)
	}
}

// Of two topics at risk, the one named is the one with the least time left (retention minus delay), not
// the oldest; on a tie, the first by name.
func TestVerdictRetentionNamesTheMostUrgentTopic(t *testing.T) {
	in := verdictGroup(2, 500, &Activity{State: ActivityActive})
	// "orders" is the oldest (60 h of 72 h, 12 h left); "audit" has 1 h left (10 h of 11 h).
	in.Lags[0].Retention, in.Lags[0].Behind = 72*hour, &Behind{Lo: 60 * hour, Hi: 60 * hour}
	in.Lags = append(in.Lags, GroupLag{Group: "app", Topic: "audit", Lag: 20, Retention: 11 * hour, Behind: &Behind{Lo: 10 * hour, Hi: 10 * hour}})
	p := proofOf(verdictOf(t, in), "retention_close")
	if p == nil || p.Values["topic"] != "audit" || p.num("age_ms") != 10*hour || p.num("remaining_ms") != hour || p.num("topics") != 2 {
		t.Fatalf("%+v", p)
	}
	// The same time left: the first by name.
	in.Lags[1].Topic = "zeta"
	in.Lags[1].Retention, in.Lags[1].Behind = 62*hour, &Behind{Lo: 50 * hour, Hi: 50 * hour}
	if p := proofOf(verdictOf(t, in), "retention_close"); p.Values["topic"] != "orders" {
		t.Errorf("tie: %+v", p.Values)
	}
}

// The count by age is exact for a group that stopped; for one that reads, the corridor says: its
// deadline when it projects one, else only how close the oldest message is. The other proofs stay.
func TestAlignRetention(t *testing.T) {
	in := verdictGroup(2, 500, &Activity{State: ActivityActive})
	ret := 72 * hour
	in.Lags[0].Retention, in.Lags[0].Behind = ret, &Behind{Lo: ret - 3*hour, Hi: ret - 3*hour}
	in.Lags = append(in.Lags, GroupLag{Group: "app", Topic: "audit", Lost: true, Lag: 7, Retention: hour})
	v := verdictOf(t, in)
	if len(v.Proofs) != 2 || proofOf(v, "retention_lost") == nil || proofOf(v, "retention_close") == nil {
		t.Fatalf("setup: %+v", v.Proofs)
	}
	now := int64(1_000_000)
	next := &Deadline{Topic: "orders", Partition: 3, At: now + 3*hour + hour/4}

	// A deadline: the proof of the corridor, reading or not.
	for _, reads := range []bool{true, false} {
		got := AlignRetention(v, next, reads, now)
		if got.Name != v.Name || len(got.Proofs) != 2 || got.Proofs[0].Code != "retention_lost" || got.Proofs[0].Text != v.Proofs[0].Text {
			t.Fatalf("reads %v: %+v", reads, got)
		}
		p := proofOf(got, "retention_deadline")
		if p == nil || proofOf(got, "retention_close") != nil || p.Values["topic"] != "orders" || p.num("partition") != 3 || p.num("at") != next.At || p.num("remaining_ms") != 3*hour+hour/4 {
			t.Fatalf("reads %v: %+v", reads, got.Proofs)
		}
		if want := "At the current pace, the retention reaches the position of the group on orders partition 3 in about 3 h 15 min: messages will be lost before being read."; p.Text != want {
			t.Errorf("text %q", p.Text)
		}
	}
	// A deadline that has come: no negative countdown.
	if p := proofOf(AlignRetention(v, &Deadline{Topic: "orders", At: now - 5}, false, now), "retention_deadline"); p.num("remaining_ms") != 0 {
		t.Errorf("past: %+v", p.Values)
	}

	// No deadline and a group that reads: how close it is, no countdown.
	got := AlignRetention(v, nil, true, now)
	p := proofOf(got, "retention_near")
	if p == nil || proofOf(got, "retention_close") != nil || p.Values["topic"] != "orders" || p.num("topics") != 1 || p.num("age_ms") != ret-3*hour || p.num("retention_ms") != ret || p.num("lag") != 500 {
		t.Fatalf("%+v", got.Proofs)
	}
	if _, has := p.Values["remaining_ms"]; has {
		t.Errorf("a countdown: %+v", p.Values)
	}
	if want := "The oldest message not read on orders is 2 d 21 h old, for a retention of 3 d 0 h: little margin before messages are lost."; p.Text != want {
		t.Errorf("text %q", p.Text)
	}
	if got.Proofs[0].Code != "retention_lost" || got.Proofs[0].Text != v.Proofs[0].Text {
		t.Errorf("the other proofs moved: %+v", got.Proofs)
	}

	// No deadline and a group that does not read: the count by age, as it is.
	if got := AlignRetention(v, nil, false, now); proofOf(got, "retention_close") == nil || proofOf(got, "retention_deadline") != nil || proofOf(got, "retention_near") != nil {
		t.Errorf("stopped: %+v", got.Proofs)
	}
	// Nothing to align: a verdict without retention_close is returned as it is, and v is not modified.
	healthy := Verdict{Name: VerdictHealthy, Proofs: []Proof{{Code: "up_to_date", Text: "x"}}}
	if got := AlignRetention(healthy, next, true, now); got.Proofs[0].Code != "up_to_date" || len(got.Proofs) != 1 {
		t.Errorf("healthy: %+v", got)
	}
	if proofOf(v, "retention_close") == nil {
		t.Errorf("the verdict given was modified: %+v", v.Proofs)
	}
}

// Members present, a partition that lags and does not move: stuck, with the partitions frozen out of
// those held, since when, and the lag.
func TestVerdictStuck(t *testing.T) {
	in := stuckInput(6, 4, Activity{State: ActivityActive, LastAdvance: 900})
	v := verdictOf(t, in)
	want(t, v, VerdictStuck, "frozen_partitions", "members_present")
	p := proofOf(v, "frozen_partitions")
	if p.num("stalled") != 4 || p.num("of") != 6 || p.num("since") != 1000 || p.num("lag") != 500 || p.Values["unit"] != "partitions" {
		t.Errorf("figures: %+v", p.Values)
	}
	if p := proofOf(v, "members_present"); p.num("members") != 1 {
		t.Errorf("members: %+v", p.Values)
	}
}

// Nobody reads and messages wait: stopped, whether the group is coordinated and lost its members or a
// manual consumer whose commits stopped; a manual one judged on the captures alone cannot be told.
func TestVerdictStopped(t *testing.T) {
	in := verdictGroup(0, 18700, &Activity{State: ActivityInactive, LastAdvance: 90 * hour})
	v := verdictOf(t, in)
	want(t, v, VerdictStopped, "no_member")
	if p := proofOf(v, "no_member"); p.num("lag") != 18700 || p.num("last_advance") != 90*hour {
		t.Errorf("figures: %+v", p.Values)
	}
	// A coordinated group with no judgement at all (a view at a date) and no member: stopped too.
	if v := verdictOf(t, verdictGroup(0, 18700, nil)); v.Name != VerdictStopped {
		t.Errorf("no judgement, no member: %+v", v)
	}

	v = verdictOf(t, manualGroup(18700, &Activity{State: ActivityInactive, LastAdvance: 97 * hour}))
	want(t, v, VerdictStopped, "manual_inactive")
	if p := proofOf(v, "manual_inactive"); p.num("lag") != 18700 || p.num("last_advance") != 97*hour {
		t.Errorf("figures: %+v", p.Values)
	}

	// Judged on the captures: stopped, stuck or slow to commit look alike.
	v = verdictOf(t, manualGroup(3200, &Activity{State: ActivityInactive, LastAdvance: 98 * hour, Source: SourceCaptures}))
	want(t, v, VerdictUnknown, "indiscernible")
}

// A partition that holds more than half of the lag of a group of three partitions or more.
func TestVerdictHotPartition(t *testing.T) {
	hot := Hot{Topic: "orders", Partition: 3, Lag: 38200, Total: 41900, Counted: 12}
	in := verdictGroup(2, 41900, &Activity{State: ActivityActive, Hot: hot})
	v := verdictOf(t, in)
	want(t, v, VerdictHotPartition, "hot_partition")
	p := proofOf(v, "hot_partition")
	if p.num("partition") != 3 || p.num("lag") != 38200 || p.num("total") != 41900 || p.num("share") != 91 || p.num("partitions") != 12 || p.Values["topic"] != "orders" {
		t.Errorf("figures: %+v", p.Values)
	}
	// the member that holds the partition, with its client.id, machine and rack (the text is the same)
	in.Topology.Groups[0].Members[0] = source.Member{ID: "m-9", ClientID: "app-9", ClientHost: "/10.0.3.14", Rack: "dc-b", Assigned: map[string][]int32{"orders": {3}}}
	vv := verdictOf(t, in)
	hp := proofOf(vv, "hot_partition")
	if hp.Values["member"] != "m-9" || hp.Values["client_id"] != "app-9" || hp.Values["host"] != "10.0.3.14" || hp.Values["rack"] != "dc-b" || hp.Text != p.Text {
		t.Errorf("holder: %+v", hp)
	}
	for i := range in.Topology.Groups[0].Members { // nobody holds the partition: no holder, nothing invented
		in.Topology.Groups[0].Members[i].Assigned = map[string][]int32{"orders": {0}}
	}
	if hp := proofOf(verdictOf(t, in), "hot_partition"); hp.Values["member"] != nil || hp.Values["host"] != nil {
		t.Errorf("no holder: %+v", hp.Values)
	}
	for name, h := range map[string]Hot{
		"half exactly":   {Topic: "orders", Lag: 50, Total: 100, Counted: 4},
		"two partitions": {Topic: "orders", Lag: 90, Total: 100, Counted: 2},
		"no lag":         {Topic: "orders", Counted: 4},
	} {
		if v := verdictOf(t, verdictGroup(2, 100, &Activity{State: ActivityActive, Hot: h})); v.Name == VerdictHotPartition {
			t.Errorf("%s: %+v", name, v)
		}
	}
}

// The lag grows while the group reads: slow, with what it reads against what is produced.
func TestVerdictSlow(t *testing.T) {
	in := verdictGroup(2, 90000, &Activity{State: ActivityActive})
	in.Lags[0].Growing, in.Lags[0].Since, in.Lags[0].Rate = true, 100*hour-40*60*1000, 1200
	in.Rates["orders"] = 1850
	v := verdictOf(t, in)
	want(t, v, VerdictSlow, "lag_growing")
	p := proofOf(v, "lag_growing")
	if p.num("lag") != 90000 || p.num("since") != 100*hour-40*60*1000 || p.num("read") != 1200 || p.num("produced") != 1850 || p.Values["topic"] != "orders" {
		t.Errorf("figures: %+v", p.Values)
	}
	// The speed of reading not measured yet is not said.
	in.Lags[0].RateUnknown = true
	if p := proofOf(verdictOf(t, in), "lag_growing"); p == nil || p.Values["read"] != nil {
		t.Errorf("an unknown speed: %+v", p)
	}
}

// A group that reads and whose oldest unread message has waited DelayWarn or more is slow, whether its lag grows, holds or shrinks.
func TestVerdictSlowByAge(t *testing.T) {
	old := func(ms int64) *Behind { return &Behind{Lo: ms, Hi: ms, Est: ms} }
	lagging := func(members int, rate float64, b *Behind) Input {
		in := verdictGroup(members, 6000, &Activity{State: ActivityActive})
		in.Lags[0].Rate, in.Lags[0].Behind = rate, b
		return in
	}
	want(t, verdictOf(t, lagging(2, 10, old(59000))), VerdictHealthy, "keeping_pace")

	v := verdictOf(t, lagging(2, 10, old(60000)))
	want(t, v, VerdictSlow, "oldest_unread")
	p := proofOf(v, "oldest_unread")
	if p.num("age_ms") != 60000 || p.num("lag") != 6000 || p.num("topics") != 1 || p.Values["topic"] != "orders" || p.Values["steady"] != true ||
		p.num("read") != 10 || p.num("produced") != 10 || p.Values["open"] != nil || p.Values["eta_ms"] != nil {
		t.Errorf("stable: %+v", p.Values)
	}

	p = proofOf(verdictOf(t, lagging(2, 60, old(2*hour))), "oldest_unread") // 50 msg/s faster than produced: two minutes
	if p == nil || p.num("eta_ms") != 120000 || p.num("read") != 60 || p.Values["steady"] != nil {
		t.Errorf("catching up: %+v", p)
	}

	p = proofOf(verdictOf(t, lagging(2, 10, &Behind{Lo: 2 * hour, Open: true})), "oldest_unread")
	if p == nil || p.Values["open"] != true || p.num("age_ms") != 2*hour {
		t.Errorf("open: %+v", p)
	}

	// The oldest topic is named, those not judged are not counted.
	in := lagging(2, 10, old(90000))
	in.Lags = append(in.Lags, GroupLag{Group: "app", Topic: "payments", Lag: 5, Rate: 10, Behind: old(120000)},
		GroupLag{Group: "app", Topic: "dead", Lag: 5, Abandoned: true, Behind: old(9 * hour)},
		GroupLag{Group: "app", Topic: "denied", Lag: 5, Unreadable: "denied", Behind: old(9 * hour)})
	p = proofOf(verdictOf(t, in), "oldest_unread")
	if p == nil || p.Values["topic"] != "payments" || p.num("topics") != 2 || p.num("age_ms") != 120000 {
		t.Errorf("two topics: %+v", p)
	}

	// The speeds are those of the topic the catch-up rests on: not said of another one.
	in = lagging(2, 10, old(90000))
	in.Lags = append(in.Lags, GroupLag{Group: "app", Topic: "payments", Lag: 5, Rate: 10, Behind: old(120000)})
	if p = proofOf(verdictOf(t, in), "oldest_unread"); p == nil || p.Values["topic"] != "payments" || p.Values["read"] != nil || p.Values["produced"] != nil {
		t.Errorf("the speeds of another topic: %+v", p)
	}
	// An age that is not known changes nothing.
	want(t, verdictOf(t, lagging(2, 10, nil)), VerdictHealthy, "keeping_pace")
	// A lag that grows is said once.
	in = lagging(2, 10, old(2*hour))
	in.Lags[0].Growing = true
	if v = verdictOf(t, in); v.Name != VerdictSlow || proofOf(v, "lag_growing") == nil || proofOf(v, "oldest_unread") != nil {
		t.Errorf("growing: %+v", v)
	}
	// Stuck, and no member: as before.
	in = stuckInput(6, 4, Activity{State: ActivityActive, LastAdvance: 900})
	for i := range in.Lags {
		in.Lags[i].Behind = old(2 * hour)
	}
	if v = verdictOf(t, in); v.Name != VerdictStuck || proofOf(v, "oldest_unread") != nil {
		t.Errorf("stuck: %+v", v)
	}
	if v = verdictOf(t, lagging(0, 0, old(2*hour))); v.Name != VerdictStopped || proofOf(v, "oldest_unread") != nil {
		t.Errorf("no member: %+v", v)
	}
}

// The colour (GroupStates) and the word (Verdicts) of a group that reads do not contradict each other.
func TestVerdictAgreesWithTheState(t *testing.T) {
	for name, rate := range map[string]float64{"faster": 1000, "stable": 10, "catching up": 60} {
		for _, age := range []int64{0, 59, 60, 299, 300} {
			in := verdictGroup(2, 6000, &Activity{State: ActivityActive})
			ms := age * 1000
			in.Lags[0].Rate, in.Lags[0].Behind = rate, &Behind{Lo: ms, Hi: ms, Est: ms}
			state, v := GroupStates(in)["app"], verdictOf(t, in)
			if (state == StateWarn || state == StateBad) == (v.Name == VerdictHealthy) {
				t.Errorf("%s, %d s: state %q, verdict %q", name, age, state, v.Name)
			}
		}
	}
}

// Up to date, or catching up: healthy.
func TestVerdictHealthy(t *testing.T) {
	want(t, verdictOf(t, verdictGroup(2, 0, &Activity{State: ActivityActive})), VerdictHealthy, "up_to_date")

	in := verdictGroup(2, 6000, &Activity{State: ActivityActive})
	in.Lags[0].Rate, in.Rates["orders"] = 60, 10 // 50 msg/s faster than produced: two minutes
	v := verdictOf(t, in)
	want(t, v, VerdictHealthy, "catching_up")
	if p := proofOf(v, "catching_up"); p.num("lag") != 6000 || p.num("eta_ms") != 120000 {
		t.Errorf("figures: %+v", p.Values)
	}

	// A manual consumer that commits, up to date or not.
	want(t, verdictOf(t, manualGroup(0, &Activity{State: ActivityActive, LastAdvance: 99 * hour})), VerdictHealthy, "up_to_date")

	// Members and no position at all (a worker, a registry): nothing to compare, nothing wrong.
	in = verdictGroup(2, 0, &Activity{State: ActivityUnknown})
	in.Lags = []GroupLag{}
	want(t, verdictOf(t, in), VerdictHealthy, "no_position")
}

// Nobody in the group and nothing to read: idle.
func TestVerdictIdle(t *testing.T) {
	want(t, verdictOf(t, verdictGroup(0, 0, nil)), VerdictIdle, "no_member_no_lag")
	// No position at all, but a list that is known.
	in := verdictGroup(0, 0, nil)
	in.Lags = []GroupLag{}
	want(t, verdictOf(t, in), VerdictIdle, "no_member_no_lag")
}

// What cannot be told: a manual group not judged, a judgement with fewer than two advances seen while
// messages wait, positions not read, a group not described.
func TestVerdictUnknown(t *testing.T) {
	want(t, verdictOf(t, manualGroup(120, nil)), VerdictUnknown, "not_judged")
	want(t, verdictOf(t, manualGroup(120, &Activity{State: ActivityUnknown})), VerdictUnknown, "no_advance_seen")

	v := verdictOf(t, verdictGroup(2, 3200, &Activity{State: ActivityUnknown}))
	want(t, v, VerdictUnknown, "no_advance_seen")
	if p := proofOf(v, "no_advance_seen"); p.num("lag") != 3200 || p.num("members") != 2 {
		t.Errorf("figures: %+v", p.Values)
	}
	// Up to date: nothing waits, nothing to say.
	if v := verdictOf(t, verdictGroup(2, 0, &Activity{State: ActivityUnknown})); v.Name != VerdictHealthy {
		t.Errorf("up to date and unjudged: %+v", v)
	}

	in := verdictGroup(2, 3200, nil)
	in.Lags = nil
	want(t, verdictOf(t, in), VerdictUnknown, "positions_unknown")

	in = verdictGroup(0, 3200, nil)
	in.Topology.Groups[0].Undescribed = true
	want(t, verdictOf(t, in), VerdictUnknown, "not_described")
}

// A group past the end of the log is never healthy: the lag of zero says nothing of its reading. It
// gets the verdict that applies otherwise, or unknown with the proof of it.
func TestVerdictBeyondTheEndIsNeverHealthy(t *testing.T) {
	// Members, nothing else to say: unknown.
	v := verdictOf(t, verdictGroup(2, 0, &Activity{State: ActivityActive, BeyondEnd: 3}))
	want(t, v, VerdictUnknown, "beyond_end")
	if p := proofOf(v, "beyond_end"); p.num("partitions") != 3 {
		t.Errorf("figures: %+v", p.Values)
	}
	// Catching up while one partition stands past the end: unknown too.
	in := verdictGroup(2, 40, &Activity{State: ActivityActive, BeyondEnd: 1})
	want(t, verdictOf(t, in), VerdictUnknown, "beyond_end")

	// A group that is stuck, stopped or slow stays so, and says it too.
	in = stuckInput(3, 3, Activity{State: ActivityActive, LastAdvance: 900, BeyondEnd: 1})
	want(t, verdictOf(t, in), VerdictStuck, "frozen_partitions", "beyond_end")
	in = verdictGroup(0, 500, &Activity{State: ActivityInactive, LastAdvance: 10, BeyondEnd: 1})
	want(t, verdictOf(t, in), VerdictStopped, "no_member", "beyond_end")
	in = verdictGroup(2, 500, &Activity{State: ActivityActive, BeyondEnd: 1})
	in.Lags[0].Growing = true
	want(t, verdictOf(t, in), VerdictSlow, "lag_growing", "beyond_end")

	// Nobody there and nothing to read: idle, with the proof.
	want(t, verdictOf(t, verdictGroup(0, 0, &Activity{State: ActivityInactive, BeyondEnd: 1})), VerdictIdle, "no_member_no_lag", "beyond_end")
}

// One verdict per group, the worst that applies, in the order: retention, stuck, stopped, hot partition,
// slow, healthy, idle, unknown.
func TestVerdictOrder(t *testing.T) {
	// Stuck and at risk of the retention: retention.
	in := stuckInput(3, 3, Activity{State: ActivityActive, LastAdvance: 900})
	in.Lags[0].Lost = true
	v := verdictOf(t, in)
	want(t, v, VerdictRetention, "retention_lost")
	// The rest stays in the proofs.
	if proofOf(v, "frozen_partitions") == nil {
		t.Errorf("the stall is not kept in the proofs: %+v", v.Proofs)
	}

	// Stuck and hot: stuck.
	in = stuckInput(3, 3, Activity{State: ActivityActive, LastAdvance: 900, Hot: Hot{Topic: "orders", Lag: 9000, Total: 10000, Counted: 3}})
	if v := verdictOf(t, in); v.Name != VerdictStuck {
		t.Errorf("stuck and hot: %q", v.Name)
	}
	// Stopped and at risk: retention; stopped and hot: stopped.
	in = verdictGroup(0, 500, &Activity{State: ActivityInactive, LastAdvance: 10, Hot: Hot{Topic: "orders", Lag: 9000, Total: 10000, Counted: 3}})
	if v := verdictOf(t, in); v.Name != VerdictStopped {
		t.Errorf("stopped and hot: %q", v.Name)
	}
	in.Lags[0].Lost = true
	if v := verdictOf(t, in); v.Name != VerdictRetention {
		t.Errorf("stopped and at risk: %q", v.Name)
	}
	// Hot and slow: hot.
	in = verdictGroup(2, 100, &Activity{State: ActivityActive, Hot: Hot{Topic: "orders", Lag: 9000, Total: 10000, Counted: 3}})
	in.Lags[0].Growing = true
	if v := verdictOf(t, in); v.Name != VerdictHotPartition {
		t.Errorf("hot and slow: %q", v.Name)
	}
	// A manual group judged unknown, with lag, is unknown and not stopped, though it is in stopped_with_lag.
	in = manualGroup(500, &Activity{State: ActivityUnknown})
	if iss := byKind(Issues(in), KindStoppedWithLag); iss == nil {
		t.Fatal("stopped_with_lag expected for the test to mean something")
	}
	if v := verdictOf(t, in); v.Name != VerdictUnknown {
		t.Errorf("manual, unjudged, with lag: %q", v.Name)
	}
}

// The verdict agrees with the problems of the home screen: every group of group_stuck, growing_lag,
// stopped_with_lag (judged) and retention_risk has the verdict of that problem, or a worse one.
func TestVerdictsFollowTheProblems(t *testing.T) {
	in := stuckInput(3, 3, Activity{State: ActivityActive, LastAdvance: 900})
	in.Topology.Groups = append(in.Topology.Groups,
		source.Group{Name: "slow", Type: "classic", ProtocolType: "consumer", State: "Stable", Members: []source.Member{{ID: "s", Assigned: map[string][]int32{"orders": {0}}}}},
		source.Group{Name: "gone", Type: "classic", ProtocolType: "consumer", State: "Empty"},
		source.Group{Name: "ok", Type: "classic", ProtocolType: "consumer", State: "Stable", Members: []source.Member{{ID: "o", Assigned: map[string][]int32{"orders": {0}}}}})
	in.Lags = append(in.Lags,
		GroupLag{Group: "slow", Topic: "orders", Lag: 70, Growing: true, Since: 900},
		GroupLag{Group: "gone", Topic: "orders", Lag: 9},
		GroupLag{Group: "ok", Topic: "orders", Lag: 0})
	in.Activity["slow"] = Activity{State: ActivityActive, Source: SourceStream, Window: activeFloor}
	in.Activity["gone"] = Activity{State: ActivityInactive, Source: SourceStream, Window: activeFloor}
	in.Activity["ok"] = Activity{State: ActivityActive, Source: SourceStream, Window: activeFloor}
	got := map[string]string{}
	for name, v := range Verdicts(in, 100*hour) {
		got[name] = v.Name
	}
	for name, v := range map[string]string{"app": VerdictStuck, "slow": VerdictSlow, "gone": VerdictStopped, "ok": VerdictHealthy} {
		if got[name] != v {
			t.Errorf("%s: %q, want %q (all: %v)", name, got[name], v, got)
		}
	}
}

// Each group of stopped_with_lag says its verdict, the one the list of the groups gives it, and the
// issue counts them: a manual group that is not judged, or caught by the retention, stays in the
// card without being stopped.
func TestStoppedWithLagSaysTheVerdictOfEachGroup(t *testing.T) {
	in := verdictGroup(0, 100, &Activity{State: ActivityInactive, LastAdvance: 900})
	in.Topology.Groups = append(in.Topology.Groups,
		source.Group{Name: "caught", Type: "classic", ProtocolType: "consumer", State: "Empty"},
		source.Group{Name: "manual", Type: "classic", State: "Empty"})
	in.Lags = append(in.Lags,
		GroupLag{Group: "caught", Topic: "orders", Lag: 50, Lost: true, Retention: 3600_000},
		GroupLag{Group: "manual", Topic: "orders", Lag: 7})
	in.Activity["caught"] = Activity{State: ActivityInactive, Source: SourceStream, Window: activeFloor}
	in.Manual = map[string]Activity{"manual": {State: ActivityUnknown, Source: SourceStream, Window: activeFloor}}
	iss := byKind(Issues(in), KindStoppedWithLag)
	if iss == nil {
		t.Fatal("no stopped_with_lag")
	}
	all := Verdicts(in, 100*hour)
	if iss.Total != 3 {
		t.Errorf("the card keeps its three groups: %d", iss.Total)
	}
	for _, it := range iss.Items {
		if it.Verdict != all[it.Name].Name {
			t.Errorf("%s: the card says %q, the list %q", it.Name, it.Verdict, all[it.Name].Name)
		}
	}
	want := map[string]int{VerdictStopped: 1, VerdictRetention: 1, VerdictUnknown: 1}
	if !maps.Equal(iss.ByVerdict, want) {
		t.Errorf("by verdict: %v, want %v", iss.ByVerdict, want)
	}
	if g := byKind(Issues(in), KindGrowingLag); g != nil && g.ByVerdict != nil {
		t.Errorf("only stopped_with_lag counts by verdict: %v", g.ByVerdict)
	}
}

// The names, from the worst to the best, rank in that order; a name that is not one ranks last.
func TestVerdictRank(t *testing.T) {
	want := []string{VerdictRetention, VerdictStuck, VerdictStopped, VerdictHotPartition, VerdictSlow, VerdictUnsettled, VerdictHealthy, VerdictIdle, VerdictUnknown}
	if !slices.Equal(VerdictNames, want) {
		t.Fatalf("names: %v", VerdictNames)
	}
	for i, n := range want {
		if VerdictRank(n) != i {
			t.Errorf("rank of %s: %d", n, VerdictRank(n))
		}
	}
	if VerdictRank("") != len(want) {
		t.Errorf("rank of nothing: %d", VerdictRank(""))
	}
}

// A group that assigns its partitions itself, whose advances are not seen yet and whose lag is concentrated on one
// partition: the verdict is the hot partition (worse than unknown), with the proof of the unknown kept.
func TestVerdictUnknownDoesNotPassHotPartition(t *testing.T) {
	in := manualGroup(10000, &Activity{State: ActivityUnknown, Hot: Hot{Topic: "orders", Lag: 9000, Total: 10000, Counted: 3}})
	v := verdictOf(t, in)
	want(t, v, VerdictHotPartition, "hot_partition", "no_advance_seen")
}

// A group that would be healthy and rebalances too often is unsettled; a group late keeps its verdict of lag.
func TestVerdictUnsettledWhenItRebalancesTooOften(t *testing.T) {
	events := make([]RebalanceEvent, rebalancesMany)
	for i := range events {
		events[i] = RebalanceEvent{At: ago(time.Duration(i+1) * time.Minute), DurationMs: 48000, Left: []string{"m"}, Joined: []string{"m"}}
	}
	in := verdictGroup(2, 0, &Activity{State: ActivityActive})
	in.Topology.At = rebNow
	in.Rebalancing = map[string]GroupRebalancing{"app": {Source: RebalanceStream, Events: events}}
	v := verdictOf(t, in)
	want(t, v, VerdictUnsettled, "rebalancing_often")
	if p := proofOf(v, "rebalancing_often"); p.num("count") != rebalancesMany || p.num("longest_ms") != 48000 {
		t.Errorf("figures: %+v", p.Values)
	}
	in.Lags[0].Lag, in.Lags[0].Growing = 100, true
	if v := verdictOf(t, in); v.Name != VerdictSlow {
		t.Errorf("late: %q", v.Name)
	}
}

// A member behind the epoch of its group for a minute or more, and the partitions that nobody holds, make it unsettled.
func TestVerdictUnsettledWhenAMemberLags(t *testing.T) {
	in := verdictGroup(1, 0, &Activity{State: ActivityActive})
	in.Topology.At = rebNow
	in.Topology.Groups[0].Type = "consumer"
	in.Topology.Groups[0].Members[0].Assigned = map[string][]int32{"orders": {0, 1, 2}}
	r := GroupRebalancing{Source: RebalanceEpoch, Described: true, Lagging: map[string]int64{"m": ago(59 * time.Second)}}
	in.Rebalancing = map[string]GroupRebalancing{"app": r}
	if v := verdictOf(t, in); v.Name != VerdictHealthy {
		t.Fatalf("59 s: %+v", v)
	}
	r.Lagging["m"] = ago(12 * time.Minute)
	v := verdictOf(t, in)
	want(t, v, VerdictUnsettled, "member_lagging")
	if p := proofOf(v, "member_lagging"); p.num("members") != 1 || p.num("since") != ago(12*time.Minute) || p.num("unread") != 1 {
		t.Errorf("figures: %+v", p.Values)
	}
}
