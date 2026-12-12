package operations

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// The reader of the error of a stopped broker is the producer's own: the error that the simulator writes for a broker
// that is down is the one that "ready to restart?" counts as the stop, not as a reading that failed.
func TestReadyAStoppedBrokerOfTheSourceIsNotAReadError(t *testing.T) {
	spec, err := sim.Preset("rolling")
	if err != nil {
		t.Fatal(err)
	}
	spec.Runs = true
	c := sim.NewSpec(spec, clock.NewManual(time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)))
	if err := c.StopBroker(2); err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(topo.Errors) == 0 || !source.IsBrokerDown(topo.Errors[0], 2) {
		t.Fatalf("the simulator does not tell the stop as the source does: %v", topo.Errors)
	}
	if got := unexplained(topo.Errors, []int32{2}); len(got) != 0 {
		t.Errorf("a stopped broker is explained: %v", got)
	}
	if got := unexplained(topo.Errors, []int32{3}); len(got) != len(topo.Errors) {
		t.Errorf("another broker's stop explains nothing here: %v", got)
	}
}

// Only the exact error of a broker that is down is explained by its stop, never another error of that broker.
func TestReadyOnlyTheErrorOfTheStopIsExplainedByTheStop(t *testing.T) {
	down := source.BrokerDown(2, "h", 9092)
	other := "broker 2 (h:9092) refused the request"
	if got := unexplained([]string{down, other}, []int32{2}); len(got) != 1 || got[0] != other {
		t.Errorf("unexplained %v", got)
	}
	if source.IsBrokerDown(source.BrokerDown(12, "h", 9092), 2) {
		t.Error("broker 12 is not broker 2")
	}
}

// The cases of unknown of 16b that the table does not hold: a stop is not an error, a broker of the scope that the capture
// does not know is a configuration unread, and each unknown names its own reason.
func TestReadyUnknownCasesEach(t *testing.T) {
	good := one("t", 2, rp(0, 2, trio, trio))
	down := cluster(combo, quorum, good)
	down.Errors = []string{source.BrokerDown(3, "h", 9092)}
	if got := Judge(ReadyInput{Topology: down, Scope: []int32{1}, Stopped: []int32{3}}); got.Verdict == ReadyUnknown {
		t.Errorf("a stopped broker made the verdict unknown: %v", got.Reasons)
	}
	if got := Judge(ReadyInput{Topology: down, Scope: []int32{1}}); got.Verdict != ReadyUnknown {
		t.Errorf("an error of a broker not counted as stopped is a read error: %s", got.Verdict)
	}
	if got := Judge(ReadyInput{Topology: cluster(combo, quorum, good), Scope: []int32{1, 9}}); got.Verdict != ReadyUnknown || !contains(got.Reasons, "broker_config_unread") {
		t.Errorf("a broker of the scope unknown to the capture: %s %v", got.Verdict, got.Reasons)
	}
	if got := Judge(ReadyInput{Topology: cluster(combo, quorum, good), Scope: []int32{1}, Unreachable: true, Now: 1000 + 3001, Rhythm: 1000}); !contains(got.Reasons, "unreachable") || !contains(got.Reasons, "capture_old") {
		t.Errorf("both reasons are told: %v", got.Reasons)
	}
	if got := Judge(ReadyInput{Topology: cluster(combo, quorum, good), Scope: []int32{1}, Now: 1000 + 999999, Rhythm: 0}); got.Verdict == ReadyUnknown {
		t.Errorf("rhythm 0: the age is not judged: %v", got.Reasons)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
