package diag

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

const rebNow = int64(1_800_000_000_000) // the date of the reading, Unix ms

func ago(d time.Duration) int64 { return rebNow - d.Milliseconds() }

// rebInput is a reading at rebNow of one classic group, "app".
func rebInput(r GroupRebalancing) Input {
	return Input{
		Topology:    &source.Topology{At: rebNow, Groups: []source.Group{{Name: "app", Type: "classic", ProtocolType: "consumer", State: "Stable"}}},
		Rebalancing: map[string]GroupRebalancing{"app": r},
	}
}

// streamEvents are n rebalances ten minutes apart, the latest one ten minutes ago, with the given
// member coming at each.
func streamEvents(n int, member string, duration time.Duration) []RebalanceEvent {
	var out []RebalanceEvent
	for i := n; i >= 1; i-- {
		out = append(out, RebalanceEvent{At: ago(time.Duration(i) * 10 * time.Minute), DurationMs: duration.Milliseconds(), Joined: []string{member}})
	}
	return out
}

func TestFiveRebalancesInAnHourRaiseTheProblem(t *testing.T) {
	iss := byKind(Issues(rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: streamEvents(5, "m", 0)})), KindRebalancing)
	if iss == nil || !itemNames(iss)["app"] || iss.Items[0].Value != 5 || iss.Severity != Warn {
		t.Fatalf("5 in an hour: %+v", iss)
	}
	if got := iss.Focus.Groups; len(got) != 1 || got[0] != "app" {
		t.Errorf("focus: %+v", iss.Focus)
	}
}

func TestTheItemOfARebalancingGroupSaysItsLongestRebalance(t *testing.T) {
	ev := streamEvents(5, "m", 48*time.Second)
	iss := byKind(Issues(rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: ev})), KindRebalancing)
	if iss == nil || iss.Items[0].LongestMs != 48_000 {
		t.Fatalf("longest: %+v", iss)
	}
}

func TestFourRebalancesRaiseNothing(t *testing.T) {
	in := rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: streamEvents(4, "m", 30*time.Second)})
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("4 short ones: %+v", iss)
	}
}

func TestOneLongRebalanceRaisesTheProblem(t *testing.T) {
	ev := []RebalanceEvent{{At: ago(20 * time.Minute), DurationMs: (6 * time.Minute).Milliseconds()}}
	if iss := byKind(Issues(rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: ev})), KindRebalancing); iss == nil {
		t.Fatal("6 minutes: not raised")
	}
	ev[0].DurationMs = (5 * time.Minute).Milliseconds()
	if iss := byKind(Issues(rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: ev})), KindRebalancing); iss != nil {
		t.Fatalf("exactly 5 minutes is not longer than 5 minutes: %+v", iss)
	}
}

func TestPreparingRebalanceForSixMinutesRaisesTheProblem(t *testing.T) {
	r := GroupRebalancing{Source: RebalanceStream, State: "PreparingRebalance", StateSince: ago(6 * time.Minute)}
	if iss := byKind(Issues(rebInput(r)), KindRebalancing); iss == nil {
		t.Fatal("PreparingRebalance for 6 minutes: not raised")
	}
	r.StateSince = ago(2 * time.Minute)
	if iss := byKind(Issues(rebInput(r)), KindRebalancing); iss != nil {
		t.Fatalf("for 2 minutes: %+v", iss)
	}
	// Another state held for a long time is no rebalance.
	r = GroupRebalancing{Source: RebalanceStream, State: "Stable", StateSince: ago(time.Hour)}
	if iss := byKind(Issues(rebInput(r)), KindRebalancing); iss != nil {
		t.Fatalf("stable for an hour: %+v", iss)
	}
}

func TestTheProblemIsGoneOnceTheWindowHasPassed(t *testing.T) {
	r := GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: streamEvents(5, "m", 0)}
	in := rebInput(r)
	if byKind(Issues(in), KindRebalancing) == nil {
		t.Fatal("raised first")
	}
	// 35 minutes later the two oldest have left the hour: 3 stay.
	in.Topology.At = rebNow + (35 * time.Minute).Milliseconds()
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("3 left in the hour: %+v", iss)
	}
	// A long one that is out of the window does not count either.
	long := []RebalanceEvent{{At: ago(10 * time.Minute), DurationMs: (9 * time.Minute).Milliseconds()}}
	in = rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: long})
	in.Topology.At = rebNow + (51 * time.Minute).Milliseconds()
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("a long one out of the window: %+v", iss)
	}
}

func TestCapturesSourceHasNoDurationButCounts(t *testing.T) {
	// Seen once each, no duration: five of them in the hour are enough, and no length is said.
	var ev []RebalanceEvent
	for i := 5; i >= 1; i-- {
		ev = append(ev, RebalanceEvent{At: ago(time.Duration(i) * 10 * time.Minute)})
	}
	in := rebInput(GroupRebalancing{Source: RebalanceCaptures, State: "Stable", Events: ev})
	if iss := byKind(Issues(in), KindRebalancing); iss == nil {
		t.Fatal("5 passages seen by the captures: not raised")
	}
	s, ok := in.RebalancesOf("app")
	if !ok || s.Source != RebalanceCaptures || s.Count != 5 || s.LongestMs != 0 || s.TopMember != "" || s.Last != ago(10*time.Minute) {
		t.Fatalf("summary: %+v %v", s, ok)
	}
	if byKind(Issues(rebInput(GroupRebalancing{Source: RebalanceCaptures, State: "Stable", Events: ev[:4]})), KindRebalancing) != nil {
		t.Error("4 passages: raised")
	}
}

func TestSummaryNamesTheMemberThatMovesTheMost(t *testing.T) {
	ev := []RebalanceEvent{
		{At: ago(50 * time.Minute), Baseline: true, Joined: []string{"a", "b", "c"}}, // everyone: no one in particular
		{At: ago(40 * time.Minute), Joined: []string{"c"}},
		{At: ago(30 * time.Minute), Left: []string{"c"}},
		{At: ago(20 * time.Minute), Joined: []string{"a"}, Left: []string{"b"}},
	}
	in := rebInput(GroupRebalancing{Source: RebalanceStream, State: "PreparingRebalance", StateSince: ago(7 * time.Minute), Events: ev})
	s, ok := in.RebalancesOf("app")
	if !ok || s.Count != 4 || s.TopMember != "c" || s.Last != ago(20*time.Minute) || s.Source != RebalanceStream {
		t.Fatalf("summary: %+v %v", s, ok)
	}
	if s.LongestMs != (7 * time.Minute).Milliseconds() {
		t.Errorf("the stay in PreparingRebalance that goes on is the longest: %d", s.LongestMs)
	}
	// Nobody named: no top member.
	in = rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: []RebalanceEvent{{At: ago(time.Minute)}}})
	if s, _ := in.RebalancesOf("app"); s.TopMember != "" || s.Count != 1 {
		t.Errorf("no member: %+v", s)
	}
}

func TestRebalancesAreNotKnownWithoutTheirSource(t *testing.T) {
	in := rebInput(GroupRebalancing{Source: RebalanceStream})
	if _, ok := in.RebalancesOf("other"); ok {
		t.Error("an unknown group")
	}
	in.Rebalancing = nil // a date in the past
	if _, ok := in.RebalancesOf("app"); ok || byKind(Issues(in), KindRebalancing) != nil {
		t.Error("no rebalancing known")
	}
	// A source that nobody gave is not read, whatever the state.
	in = rebInput(GroupRebalancing{Source: "", State: "Assigning", StateSince: ago(time.Hour)})
	if _, ok := in.RebalancesOf("app"); ok || byKind(Issues(in), KindRebalancing) != nil {
		t.Error("no source")
	}
}

// epochInput is a reading of one group of the consumer protocol, "app", with the given epochs.
func epochInput(state string, since int64, samples ...EpochSample) Input {
	return rebInput(GroupRebalancing{Source: RebalanceEpoch, State: state, StateSince: since, Epochs: samples})
}

func TestAnEpochGapOfTenRaisesTheProblem(t *testing.T) {
	// 5 restarts of 2 each: 100 -> 110 in the hour; the first sample is the one before the window.
	in := epochInput("Stable", 0, EpochSample{At: ago(2 * time.Hour), Epoch: 100}, EpochSample{At: ago(30 * time.Minute), Epoch: 106}, EpochSample{At: ago(10 * time.Minute), Epoch: 110})
	iss := byKind(Issues(in), KindRebalancing)
	if iss == nil || !itemNames(iss)["app"] || iss.Items[0].Value != 10 || iss.Severity != Warn {
		t.Fatalf("gap of 10: %+v", iss)
	}
	s, ok := in.RebalancesOf("app")
	if !ok || s.Source != RebalanceEpoch || s.Count != 10 || s.Last != ago(10*time.Minute) || s.TopMember != "" || s.LongestMs != 0 {
		t.Fatalf("summary: %+v %v", s, ok)
	}
	// 9 raise nothing: the number of samples (3 here) is not what counts.
	in = epochInput("Stable", 0, EpochSample{At: ago(2 * time.Hour), Epoch: 100}, EpochSample{At: ago(30 * time.Minute), Epoch: 106}, EpochSample{At: ago(10 * time.Minute), Epoch: 109})
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("gap of 9: %+v", iss)
	}
}

func TestTheEpochGapIsNotTheNumberOfSamples(t *testing.T) {
	// Ten samples in the hour, each one above the one before: 9 rises, the first sample counting 0.
	var ep []EpochSample
	for i := 0; i < 10; i++ {
		ep = append(ep, EpochSample{At: ago(time.Duration(55-i) * time.Minute), Epoch: int32(50 + i)})
	}
	if iss := byKind(Issues(epochInput("Stable", 0, ep...)), KindRebalancing); iss != nil {
		t.Fatalf("10 samples, a gap of 9: %+v", iss)
	}
	// One more sample: 10 rises.
	ep = append(ep, EpochSample{At: ago(40 * time.Minute), Epoch: 60})
	if iss := byKind(Issues(epochInput("Stable", 0, ep...)), KindRebalancing); iss == nil {
		t.Fatal("11 samples, a gap of 10: not raised")
	}
}

func TestTheFirstEpochSampleCountsZero(t *testing.T) {
	// Koncierge sees the group for the first time at epoch 4000: nothing before, no gap.
	in := epochInput("Stable", 0, EpochSample{At: ago(5 * time.Minute), Epoch: 4000})
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("first sample at 4000: %+v", iss)
	}
	if s, ok := in.RebalancesOf("app"); !ok || s.Count != 0 || s.Last != 0 {
		t.Errorf("summary: %+v %v", s, ok)
	}
}

func TestAnEpochThatFallsCountsZero(t *testing.T) {
	// The group was removed and made again: 4000 -> 3, then 3 -> 5. Only the rise counts: 2.
	in := epochInput("Stable", 0, EpochSample{At: ago(40 * time.Minute), Epoch: 4000}, EpochSample{At: ago(20 * time.Minute), Epoch: 3}, EpochSample{At: ago(10 * time.Minute), Epoch: 5})
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("a fall: %+v", iss)
	}
	if s, _ := in.RebalancesOf("app"); s.Count != 2 || s.Last != ago(10*time.Minute) {
		t.Errorf("only the rise counts: %+v", s)
	}
}

func TestEpochsOlderThanTheWindowAreOnlyTheBase(t *testing.T) {
	// A big gap, but two hours ago: out of the hour, only the last sample before it is the base.
	in := epochInput("Stable", 0, EpochSample{At: ago(3 * time.Hour), Epoch: 1}, EpochSample{At: ago(2 * time.Hour), Epoch: 500}, EpochSample{At: ago(20 * time.Minute), Epoch: 502})
	if s, _ := in.RebalancesOf("app"); s.Count != 2 {
		t.Errorf("count: %+v", s)
	}
	if byKind(Issues(in), KindRebalancing) != nil {
		t.Error("raised on a gap out of the window")
	}
}

func TestReconcilingForSixMinutesRaisesTheProblem(t *testing.T) {
	for _, state := range []string{"Assigning", "Reconciling"} {
		in := epochInput(state, ago(6*time.Minute), EpochSample{At: ago(30 * time.Minute), Epoch: 7})
		iss := byKind(Issues(in), KindRebalancing)
		if iss == nil || iss.Items[0].Value != 0 {
			t.Fatalf("%s for 6 minutes: %+v", state, iss)
		}
		if s, _ := in.RebalancesOf("app"); s.LongestMs != (6*time.Minute).Milliseconds() || s.Source != RebalanceEpoch {
			t.Errorf("%s: the stay that goes on is the longest: %+v", state, s)
		}
		// Not longer than 5 minutes: not raised.
		if iss := byKind(Issues(epochInput(state, ago(5*time.Minute), EpochSample{At: ago(30 * time.Minute), Epoch: 7})), KindRebalancing); iss != nil {
			t.Fatalf("%s for 5 minutes: %+v", state, iss)
		}
	}
	// A state held for long that is no rebalance (Stable, Empty), and PreparingRebalance, which is the classic one.
	for _, state := range []string{"Stable", "Empty", "PreparingRebalance"} {
		if iss := byKind(Issues(epochInput(state, ago(time.Hour), EpochSample{At: ago(30 * time.Minute), Epoch: 7})), KindRebalancing); iss != nil {
			t.Fatalf("%s for an hour: %+v", state, iss)
		}
	}
}
