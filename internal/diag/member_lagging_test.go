package diag

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

// memberLagInput is a reading at rebNow of one group of the consumer protocol, "app", whose member m has been behind for d.
func memberLagInput(d time.Duration, r GroupRebalancing) Input {
	r.Source, r.Described = RebalanceEpoch, true
	r.Lagging = map[string]int64{"m": ago(d)}
	return Input{
		Topology:    &source.Topology{At: rebNow, Groups: []source.Group{{Name: "app", Type: "consumer", State: "Stable"}}},
		Rebalancing: map[string]GroupRebalancing{"app": r},
	}
}

func TestAMemberBehindForAMinuteRaisesTheProblem(t *testing.T) {
	if iss := byKind(Issues(memberLagInput(59*time.Second, GroupRebalancing{})), KindMemberLagging); iss != nil {
		t.Fatalf("59 s: %+v", iss)
	}
	iss := byKind(Issues(memberLagInput(60*time.Second, GroupRebalancing{})), KindMemberLagging)
	if iss == nil || iss.Severity != Warn || len(iss.Items) != 1 {
		t.Fatalf("60 s: %+v", iss)
	}
	it := iss.Items[0]
	if it.Name != "app" || it.Value != 1 || it.Since != ago(60*time.Second) || (*it.Lagging)["m"] != ago(60*time.Second) {
		t.Errorf("item: %+v", it)
	}
	in := memberLagInput(60*time.Second, GroupRebalancing{})
	if lv := LevelsOf(in, Issues(in), nil); lv.Groups["app"].State != LevelWarn {
		t.Errorf("level of the group: %+v, want warn", lv.Groups["app"])
	}
	if got := ItemsOf(KindMemberLagging); got != ItemsGroups {
		t.Errorf("items of the kind: %q", got)
	}
	if !HasLinkClass(KindMemberLagging) {
		t.Error("no link class")
	}
}

func TestOnlyTheMembersBehindForAMinuteAreCarried(t *testing.T) {
	in := memberLagInput(2*time.Minute, GroupRebalancing{})
	in.Rebalancing["app"].Lagging["recent"] = ago(10 * time.Second)
	iss := byKind(Issues(in), KindMemberLagging)
	if iss == nil || iss.Items[0].Value != 1 || len(*iss.Items[0].Lagging) != 1 {
		t.Fatalf("members: %+v", iss)
	}
}

func TestALongRebalanceWinsOverAMemberBehind(t *testing.T) {
	// The group stays in Reconciling for longer than rebalanceLong: group_rebalancing stands, group_member_lagging does not.
	r := GroupRebalancing{State: stateReconciling, StateSince: ago(6 * time.Minute)}
	issues := Issues(memberLagInput(6*time.Minute, r))
	if byKind(issues, KindRebalancing) == nil {
		t.Fatal("group_rebalancing not raised")
	}
	if iss := byKind(issues, KindMemberLagging); iss != nil {
		t.Fatalf("both raised: %+v", iss)
	}
}

func TestAGroupNotDescribedInTheReadingRaisesNothing(t *testing.T) {
	in := memberLagInput(5*time.Minute, GroupRebalancing{})
	if byKind(Issues(in), KindMemberLagging) == nil {
		t.Fatal("not raised for a described group")
	}
	r := in.Rebalancing["app"]
	r.Described = false // its dates are kept, but this reading did not describe it
	in.Rebalancing["app"] = r
	if iss := byKind(Issues(in), KindMemberLagging); iss != nil {
		t.Fatalf("raised for a group not described: %+v", iss)
	}
}
