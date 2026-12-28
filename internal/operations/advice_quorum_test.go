package operations

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// Dedicated controllers and a quorum not read: a machine or a rack may hold them, a broker whose roles are read cannot.
func TestCandidateQuorumNotReadWithDedicatedControllers(t *testing.T) {
	top := cluster(dedic, nil, one("t", 2, rp(0, 2, trio, trio)))
	top.QuorumUnreadable = &source.QuorumUnreadable{}
	for i := range top.Brokers {
		top.Brokers[i].Host, top.Brokers[i].Rack = "h"+string(rune('0'+top.Brokers[i].ID)), "r"+string(rune('0'+top.Brokers[i].ID))
	}
	in := diag.Input{Topology: top}
	if c := candidate(in, UnitDef{ID: "r1", Kind: diag.ScopeRack, Brokers: []int32{1}}); !c.Safe || c.Unknown || !c.QuorumUnplaced {
		t.Errorf("rack: %+v", c)
	}
	if c := candidate(in, UnitDef{ID: "1", Kind: diag.ScopeBroker, Brokers: []int32{1}}); !c.Safe || c.Unknown || c.QuorumUnplaced {
		t.Errorf("broker: %+v", c)
	}
}

// One rule for both readings: a unit that "ready to restart?" answers "yes, but" for is never refused by the advice.
func TestCandidateAndJudgeAgreeOnAQuorumNotRead(t *testing.T) {
	top := cluster(dedic, nil, one("t", 2, rp(0, 2, trio, trio)))
	top.QuorumUnreadable = &source.QuorumUnreadable{}
	for i := range top.Brokers {
		top.Brokers[i].Host = "h" + string(rune('0'+top.Brokers[i].ID))
	}
	c := candidate(diag.Input{Topology: top}, UnitDef{ID: "h1", Kind: diag.ScopeMachine, Brokers: []int32{1}})
	r := Judge(ReadyInput{Topology: top, Kind: diag.ScopeMachine, Scope: []int32{1}, Now: top.At})
	if r.Verdict != ReadyYesBut || !c.Safe || !c.QuorumUnplaced {
		t.Errorf("judge %+v, candidate %+v", r, c)
	}
}

// A broker of the unit whose configuration is not read: unknown for both readings, never a "go".
func TestCandidateBrokerConfigUnreadAsJudge(t *testing.T) {
	top := cluster(combo, quorum, one("t", 2, rp(0, 2, trio, trio)))
	top.Brokers[0].Config = nil
	for i := range top.Brokers {
		top.Brokers[i].Host = "h" + string(rune('0'+top.Brokers[i].ID))
	}
	for _, d := range []UnitDef{{ID: "1", Kind: diag.ScopeBroker, Brokers: []int32{1}}, {ID: "h1", Kind: diag.ScopeMachine, Brokers: []int32{1}}} {
		if c := candidate(diag.Input{Topology: top}, d); c.Safe || !c.Unknown {
			t.Errorf("%s: %+v", d.Kind, c)
		}
		if r := Judge(ReadyInput{Topology: top, Kind: d.Kind, Scope: d.Brokers}); r.Verdict != ReadyUnknown {
			t.Errorf("%s judged %v", d.Kind, r.Verdict)
		}
	}
}
