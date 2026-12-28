package diag

import (
	"strings"
	"testing"

	"koncierge/internal/source"
)

// shareInput is a share group "app" on "orders" with the members and the lag the test gives it (a
// lag per row, the first row is the topic "orders").
func shareInput(members int, rows ...GroupLag) Input {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "orders", Partitions: make([]source.Partition, 4)}},
		Groups: []source.Group{{Name: "app", Type: "share", ProtocolType: "share", State: "Stable"}},
	}
	for i := 0; i < members; i++ {
		topo.Groups[0].Members = append(topo.Groups[0].Members, source.Member{ID: "m", Assigned: map[string][]int32{"orders": {0, 1, 2, 3}}})
	}
	if members == 0 {
		topo.Groups[0].State = "Empty"
	}
	for i := range rows {
		rows[i].Group = "app"
		if rows[i].Topic == "" {
			rows[i].Topic = "orders"
		}
	}
	return Input{Topology: topo, Lags: append([]GroupLag{}, rows...), Ends: map[string]int64{"orders": 1000}, Rates: map[string]float64{"orders": 10}}
}

// The four verdicts of a share group: healthy with members and no lag, or a lag that does not grow;
// stopped with no member and messages waiting; idle with no member and nothing waiting; unknown when
// the lag was not read, with the cause.
func TestVerdictsOfAShareGroup(t *testing.T) {
	want(t, verdictOf(t, shareInput(2, GroupLag{Lag: 0})), VerdictHealthy, "up_to_date")

	v := verdictOf(t, shareInput(2, GroupLag{Lag: 1410}))
	want(t, v, VerdictHealthy, "catching_up")
	if p := proofOf(v, "catching_up"); p.num("lag") != 1410 {
		t.Errorf("figures: %+v", p.Values)
	}

	v = verdictOf(t, shareInput(0, GroupLag{Lag: 509}))
	want(t, v, VerdictStopped, "no_member")
	if p := proofOf(v, "no_member"); p.num("lag") != 509 {
		t.Errorf("figures: %+v", p.Values)
	}

	want(t, verdictOf(t, shareInput(0, GroupLag{Lag: 0})), VerdictIdle, "no_member_no_lag")
	want(t, verdictOf(t, shareInput(0)), VerdictIdle, "no_member_no_lag")

	cause := "GROUP_AUTHORIZATION_FAILED: Group authorization failed."
	for _, members := range []int{0, 2} {
		v = verdictOf(t, shareInput(members, GroupLag{Unreadable: cause}))
		want(t, v, VerdictUnknown, "lag_unreadable")
		if p := proofOf(v, "lag_unreadable"); p.Values["cause"] != cause || !strings.Contains(p.Text, cause) {
			t.Errorf("%d members: the cause is not in the proof: %+v", members, p)
		}
	}
	// One topic out of two not read is no total: unknown, whatever the other says.
	v = verdictOf(t, shareInput(0, GroupLag{Lag: 800}, GroupLag{Topic: "other", Unreadable: cause}))
	want(t, v, VerdictUnknown, "lag_unreadable")

	// Positions that are not known at all.
	in := shareInput(2, GroupLag{Lag: 10})
	in.Lags = nil
	want(t, verdictOf(t, in), VerdictUnknown, "positions_unknown")
}

// A share group of which nothing was ever read has no row of lag: the cause comes with the input, and
// the group is unknown, not idle.
func TestAShareGroupNeverReadIsUnknownWithItsCause(t *testing.T) {
	in := shareInput(0)
	in.ShareUnreadable = map[string]string{"app": "UNSUPPORTED_VERSION: not here"}
	v := verdictOf(t, in)
	want(t, v, VerdictUnknown, "lag_unreadable")
	if p := proofOf(v, "lag_unreadable"); p.Values["cause"] != "UNSUPPORTED_VERSION: not here" {
		t.Errorf("%+v", p)
	}
}

// A share group has no position per member: it is never stuck nor on a hot partition, whatever its
// rows or its activity say. A lag that grows with members connected is slow (reframing of 16 November
// 2026: it was undetermined before), by the proof of the share groups.
func TestAShareGroupIsNeverStuckNorHotAndSlowWhenItsLagGrows(t *testing.T) {
	in := shareInput(3, GroupLag{Lag: 5000, Growing: true})
	in.Activity = map[string]Activity{"app": {State: ActivityInactive, Hot: Hot{Partition: 1, Topic: "orders", Lag: 4000, Total: 5000, Counted: 4}}}
	v := verdictOf(t, in)
	switch v.Name {
	case VerdictStuck, VerdictHotPartition:
		t.Fatalf("a share group is %q: %+v", v.Name, v.Proofs)
	}
	want(t, v, VerdictSlow, "lag_not_falling")
}

// The delay of a share group is dated, so the retention can catch it, with members or none, and its
// verdict says so as its problem retention_risk does.
func TestAShareGroupCaughtByTheRetention(t *testing.T) {
	for _, members := range []int{0, 3} {
		in := shareInput(members, GroupLag{Lag: 5000, Growing: true, Retention: 1_000_000, Behind: &Behind{Lo: 900_000, Hi: 900_000, Est: 900_000}})
		want(t, verdictOf(t, in), VerdictRetention, "retention_close")
		in = shareInput(members, GroupLag{Lag: 5000, Lost: true})
		want(t, verdictOf(t, in), VerdictRetention, "retention_lost")
	}
}

// With members, a message that has waited a minute or more makes the group slow, whether the lag
// holds or shrinks; under a minute it does not. Without a member it is stopped, as before.
func TestAShareGroupWithAnOldMessageIsSlow(t *testing.T) {
	old := GroupLag{Lag: 1410, Behind: &Behind{Lo: 90_000, Hi: 90_000, Est: 90_000}}
	v := verdictOf(t, shareInput(2, old))
	want(t, v, VerdictSlow, "oldest_unread")
	if p := proofOf(v, "oldest_unread"); p.num("age_ms") != 90_000 || p.num("lag") != 1410 {
		t.Errorf("figures: %+v", p.Values)
	}
	want(t, verdictOf(t, shareInput(2, GroupLag{Lag: 1410, Behind: &Behind{Lo: 30_000, Hi: 30_000, Est: 30_000}})), VerdictHealthy, "catching_up")
	want(t, verdictOf(t, shareInput(0, old)), VerdictStopped, "no_member")
}

// A classic group has the verdict it always had: the share branch does not touch it.
func TestAClassicGroupKeepsItsVerdicts(t *testing.T) {
	want(t, verdictOf(t, verdictGroup(2, 0, nil)), VerdictHealthy, "up_to_date")
	want(t, verdictOf(t, verdictGroup(0, 120, nil)), VerdictStopped, "no_member")
	want(t, verdictOf(t, verdictGroup(0, 0, nil)), VerdictIdle, "no_member_no_lag")
	in := verdictGroup(2, 2000, nil)
	in.Lags[0].Growing = true
	want(t, verdictOf(t, in), VerdictSlow, "lag_growing")
}

// A share group with no member and messages waiting is a stopped reader of its topic: the problem
// stopped_with_lag, and its topic has a reader (no no_reader). With members it raises neither. A lag
// that was not read is not a lag that waits, and does not say the topic is read by nobody either.
func TestAShareGroupWithoutMemberIsAStoppedReader(t *testing.T) {
	in := shareInput(0, GroupLag{Lag: 509})
	in.Topology.Topics = append(in.Topology.Topics, source.Topic{Name: "lonely", Partitions: make([]source.Partition, 1)})
	in.Ends["lonely"] = 5
	issues := Issues(in)
	if iss := byKind(issues, KindStoppedWithLag); !itemNames(iss)["app"] || iss.Counts.Lag != 509 {
		t.Errorf("stopped_with_lag: %+v", iss)
	}
	if iss := byKind(issues, KindNoReader); iss == nil || itemNames(iss)["orders"] || !itemNames(iss)["lonely"] {
		t.Errorf("no_reader: %+v", iss)
	}

	in = shareInput(2, GroupLag{Lag: 509})
	if iss := byKind(Issues(in), KindStoppedWithLag); iss != nil {
		t.Errorf("members read: %+v", iss)
	}

	cause := "GROUP_AUTHORIZATION_FAILED"
	in = shareInput(0, GroupLag{Unreadable: cause})
	issues = Issues(in)
	if iss := byKind(issues, KindStoppedWithLag); iss != nil {
		t.Errorf("a lag not read is stopped with lag: %+v", iss)
	}
	if iss := byKind(issues, KindNoReader); itemNames(iss)["orders"] {
		t.Errorf("its topic is said unread: %+v", iss)
	}

	// Nothing read of it at all (no row), no member: the topics it reads are not known, so none is said unread.
	in = shareInput(0)
	in.ShareUnreadable = map[string]string{"app": cause}
	if iss := byKind(Issues(in), KindNoReader); iss != nil {
		t.Errorf("a share group of which nothing could be read: %+v", iss)
	}
}

// A lag that was not read is not judged ok, nor 0: no state on the group, no health on its topic, no
// lag on its reader line.
func TestAnUnreadableLagIsNotJudgedHealthy(t *testing.T) {
	cause := "UNKNOWN_SERVER_ERROR"
	in := shareInput(2, GroupLag{Unreadable: cause})
	if st := GroupStates(in); st["app"] != "" {
		t.Errorf("state of the group: %q", st["app"])
	}
	gt := GroupTopics(in, "app")
	if len(gt) != 1 || gt[0].Health != "" || gt[0].Unreadable != cause {
		t.Errorf("topics of the group: %+v", gt)
	}
	rd := TopicReaders(in, "orders")
	if len(rd) != 1 || rd[0].Health != "" || rd[0].Lag != nil || rd[0].Unreadable != cause {
		t.Errorf("readers of the topic: %+v", rd)
	}

	// And a lag that was read is judged as before.
	in = shareInput(2, GroupLag{Lag: 0})
	if gt := GroupTopics(in, "app"); len(gt) != 1 || gt[0].Health != StateOK || gt[0].Unreadable != "" {
		t.Errorf("%+v", gt)
	}
}

// The proof of a share group that has members and messages waiting says what is measured: the lag has not
// risen steadily over the last readings (every value of the second half above the first, see Growing). It
// does not say that the lag "does not grow": a lag that swings up by 85 % in two minutes and back is not
// steady, and such a sentence would be false while the figure beside it rises.
func TestTheProofOfAShareGroupWithALagDoesNotClaimAFlatLag(t *testing.T) {
	p := proofOf(verdictOf(t, shareInput(2, GroupLag{Lag: 14956})), "catching_up")
	if strings.Contains(p.Text, "does not grow") || !strings.Contains(p.Text, "has not risen steadily") {
		t.Errorf("proof: %q", p.Text)
	}
}
