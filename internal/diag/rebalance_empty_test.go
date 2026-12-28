package diag

import (
	"testing"
	"time"
)

// cronRuns are n runs of a consumer started every ten minutes: each is two generations, the
// group made of one member then made of none.
func cronRuns(n int) []RebalanceEvent {
	var out []RebalanceEvent
	for i := n; i >= 1; i-- {
		at := ago(time.Duration(i) * 10 * time.Minute)
		out = append(out,
			RebalanceEvent{At: at, FromEmpty: true, EmptyMs: (9 * time.Minute).Milliseconds(), Joined: []string{"job"}},
			RebalanceEvent{At: at + 60_000, ToEmpty: true, Left: []string{"job"}})
	}
	return out
}

// A consumer started by cron makes two generations a run, from and to a group without member: no
// problem, however many runs the hour holds.
func TestACronConsumerIsNoRebalanceLoop(t *testing.T) {
	in := rebInput(GroupRebalancing{Source: RebalanceStream, State: "Empty", Events: cronRuns(6)})
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("a run every 10 minutes: %+v", iss)
	}
	if s, ok := in.RebalancesOf("app"); !ok || s.Count != 0 || s.Over {
		t.Errorf("summary %+v (%v), want none counted", s, ok)
	}
	// The same through the captures: passages that start from an empty group.
	var passages []RebalanceEvent
	for i := 6; i >= 1; i-- {
		passages = append(passages, RebalanceEvent{At: ago(time.Duration(i) * 10 * time.Minute), FromEmpty: true})
	}
	in = rebInput(GroupRebalancing{Source: RebalanceCaptures, State: "Empty", Events: passages})
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("passages from an empty group: %+v", iss)
	}
}

// A real loop (members that go and come back, the group never empty) is still raised, and the runs
// of a cron job beside it are not counted.
func TestARealLoopIsStillRaisedBesideCronRuns(t *testing.T) {
	events := append(cronRuns(3), restartEvents(5, "m", 0)...)
	in := rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: events})
	s, ok := in.RebalancesOf("app")
	if !ok || s.Count != 5 || !s.Over {
		t.Fatalf("summary %+v (%v), want 5 counted and over", s, ok)
	}
	if byKind(Issues(in), KindRebalancing) == nil {
		t.Fatal("not raised")
	}
}

// loneRestarts are n restarts of the only consumer of a group, every 20 s: it leaves (the group is
// empty) and comes back 5 s later.
func loneRestarts(n int) []RebalanceEvent {
	var out []RebalanceEvent
	for i := n; i >= 1; i-- {
		at := ago(time.Duration(i) * 20 * time.Second)
		out = append(out,
			RebalanceEvent{At: at, ToEmpty: true, Left: []string{"app-1"}},
			RebalanceEvent{At: at + 5000, FromEmpty: true, EmptyMs: 5000, Joined: []string{"app-1"}})
	}
	return out
}

// A consumer alone that restarts in a loop is a real case: the group is empty a few seconds each
// time, and the way back is counted (the way out never is). A group left empty for minutes is a cron.
func TestALoneConsumerThatRestartsInALoopIsRaised(t *testing.T) {
	in := rebInput(GroupRebalancing{Source: RebalanceStream, State: "Stable", Events: loneRestarts(6)})
	s, ok := in.RebalancesOf("app")
	if !ok || s.Count != 6 || !s.Over {
		t.Fatalf("6 restarts: %+v (%v), want 6 counted and over", s, ok)
	}
	if byKind(Issues(in), KindRebalancing) == nil {
		t.Fatal("not raised")
	}
	// The same stays under the threshold when the group stays empty for a minute: that is a job.
	for i := range in.Rebalancing["app"].Events {
		if e := &in.Rebalancing["app"].Events[i]; e.FromEmpty {
			e.EmptyMs = 60_000
		}
	}
	if s, _ := in.RebalancesOf("app"); s.Count != 0 {
		t.Errorf("an empty stay of 60 s: %+v, want none counted", s)
	}
	// A stay that nothing dates does not count either.
	for i := range in.Rebalancing["app"].Events {
		in.Rebalancing["app"].Events[i].EmptyMs = 0
	}
	if s, _ := in.RebalancesOf("app"); s.Count != 0 {
		t.Errorf("an unknown empty stay: %+v, want none counted", s)
	}
}

// KIP-848: the same case. A lone consumer that restarts every 20 s is seen empty, then back; the rise
// that leaves the empty group counts when the group stayed empty for less than 60 s, the one that
// reaches it never does.
func TestAnEpochLoopOfALoneConsumerIsRaised(t *testing.T) {
	var samples []EpochSample
	epoch := int32(100)
	for i := 24; i >= 1; i-- { // a sample every 20 s, empty one time in two; the epoch rises by 1
		samples = append(samples, EpochSample{At: ago(time.Duration(i) * 20 * time.Second), Epoch: epoch, Empty: i%2 == 0})
		epoch++
	}
	in := epochInput("Stable", 0, samples...)
	if s, _ := in.RebalancesOf("app"); s.Count != 12 || !s.Over {
		t.Fatalf("24 samples: %+v, want 12 counted (the rises from an empty sample) and over", s)
	}
	if byKind(Issues(in), KindRebalancing) == nil {
		t.Fatal("not raised")
	}
	// Empty for two samples in a row: the stay is counted from the first, 40 s here, still short...
	short := epochInput("Stable", 0, EpochSample{At: ago(5 * time.Minute), Epoch: 1, Empty: true}, EpochSample{At: ago(5*time.Minute - 20*time.Second), Epoch: 2, Empty: true},
		EpochSample{At: ago(5*time.Minute - 40*time.Second), Epoch: 5})
	if s, _ := short.RebalancesOf("app"); s.Count != 3 {
		t.Errorf("empty for 20 s, then back: %+v, want the rise of 3 counted", s)
	}
	// ... and a minute is a job.
	long := epochInput("Stable", 0, EpochSample{At: ago(5 * time.Minute), Epoch: 1, Empty: true}, EpochSample{At: ago(5*time.Minute - 30*time.Second), Epoch: 2, Empty: true},
		EpochSample{At: ago(5*time.Minute - 60*time.Second), Epoch: 5})
	if s, _ := long.RebalancesOf("app"); s.Count != 0 {
		t.Errorf("empty for 60 s: %+v, want none counted", s)
	}
}

// The groups of Kafka Connect change generation at each connector added: never judged.
func TestAConnectGroupIsNeverJudged(t *testing.T) {
	in := rebInput(GroupRebalancing{Source: RebalanceStream, State: "PreparingRebalance", StateSince: ago(time.Hour), Events: streamEvents(9, "w", 10*time.Minute)})
	in.Topology.Groups[0].ProtocolType = "connect"
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("a connect group: %+v", iss)
	}
	if s, ok := in.RebalancesOf("app"); ok {
		t.Errorf("a summary for a connect group: %+v", s)
	}
	// A group of the consumer protocol of KIP-848 is judged whatever its protocol type says.
	in = epochInput("Stable", 0, EpochSample{At: ago(30 * time.Minute), Epoch: 100}, EpochSample{At: ago(10 * time.Minute), Epoch: 112})
	in.Topology.Groups[0].Type, in.Topology.Groups[0].ProtocolType = "consumer", ""
	if byKind(Issues(in), KindRebalancing) == nil {
		t.Fatal("a KIP-848 group is not judged")
	}
}

// KIP-848: a rise of the epoch from or to a group without member is a consumer that starts or
// ends; a rise between two samples with members is a move.
func TestEpochRisesFromOrToAnEmptyGroupCountZero(t *testing.T) {
	var samples []EpochSample
	epoch := int32(100)
	for i := 6; i >= 1; i-- { // a run every 10 minutes: the epoch rises by 2, the group is empty in the samples
		samples = append(samples, EpochSample{At: ago(time.Duration(i) * 10 * time.Minute), Epoch: epoch, Empty: i%2 == 0})
		epoch += 2
	}
	in := epochInput("Empty", 0, samples...)
	if s, _ := in.RebalancesOf("app"); s.Count != 0 || s.Over {
		t.Fatalf("cron: %+v", s)
	}
	if iss := byKind(Issues(in), KindRebalancing); iss != nil {
		t.Fatalf("cron: %+v", iss)
	}
	loop := epochInput("Stable", 0, EpochSample{At: ago(2 * time.Hour), Epoch: 100}, EpochSample{At: ago(30 * time.Minute), Epoch: 106}, EpochSample{At: ago(10 * time.Minute), Epoch: 110})
	if s, _ := loop.RebalancesOf("app"); s.Count != 10 || !s.Over {
		t.Fatalf("loop: %+v", s)
	}
}
