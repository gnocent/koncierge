package operations

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// Dedicated controllers run nobody knows where: a machine or a rack that may hold the majority of them is never plainly ready, and the
// answer says what to check.
func TestReadyVotersOfUnknownPlace(t *testing.T) {
	all := []int32{1, 2, 3}
	tp := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Config: map[string]string{"a": "1"}}, {ID: 2, Config: map[string]string{"a": "1"}}, {ID: 3, Config: map[string]string{"a": "1"}}},
		Topics:  []source.Topic{one("t", 2, rp(0, 2, all, all))},
		Quorum:  &source.Quorum{Voters: []int32{101, 102, 103}, LeaderID: 101},
	}
	for _, kind := range []string{diag.ScopeRack, diag.ScopeMachine} {
		got := Judge(ReadyInput{Topology: tp, Scope: []int32{1}, Kind: kind, Known: all})
		if got.Verdict != ReadyYesBut || got.Quorum != "unknown" || !slices.Equal(got.Reasons, []string{"quorum_unplaced"}) {
			t.Errorf("%s: %+v", kind, got)
		}
	}
	// a broker is not a dedicated controller
	if got := Judge(ReadyInput{Topology: tp, Scope: []int32{1}, Kind: diag.ScopeBroker, Known: all}); got.Verdict != ReadyYes || got.Quorum != "kept" {
		t.Errorf("broker: %+v", got)
	}
	// a refusal stands, whatever the quorum
	if got := Judge(ReadyInput{Topology: tp, Scope: all, Kind: diag.ScopeRack, Known: all}); got.Verdict != ReadyNo || got.Quorum != "unknown" {
		t.Errorf("no: %+v", got)
	}
}

// A copy that a reassignment brings is not a late one.
func TestOthersArrivingCopyIsNotLate(t *testing.T) {
	tp := &source.Topology{Topics: []source.Topic{one("t", 1, source.Partition{Leader: 1, Replicas: []int32{1, 2, 4}, ISR: []int32{1, 2}, Adding: []int32{4}})}}
	got := Others(tp, []int32{1}, nil)
	if len(got) != 2 || got[1].Broker != 4 || got[1].Copies != 1 || got[1].Late != 0 {
		t.Errorf("%+v", got)
	}
}

// A quorum that is not read, on dedicated controllers: a machine or a rack may hold them, a broker whose roles say it is none does not.
func TestReadyQuorumNotRead(t *testing.T) {
	all := []int32{1, 2, 3}
	of := func(cfg map[string]string, unreadable *source.QuorumUnreadable) *source.Topology {
		return &source.Topology{
			Brokers: []source.Broker{{ID: 1, Config: cfg}, {ID: 2, Config: cfg}, {ID: 3, Config: cfg}},
			Topics:  []source.Topic{one("t", 2, rp(0, 2, all, all))}, QuorumUnreadable: unreadable,
		}
	}
	broker := map[string]string{"process.roles": "broker"}
	for _, c := range []struct {
		name string
		tp   *source.Topology
		kind string
		want ReadyVerdict
	}{
		{"machine", of(broker, &source.QuorumUnreadable{Denied: true}), diag.ScopeMachine, ReadyYesBut},
		{"rack, refusal not yet told", of(broker, nil), diag.ScopeRack, ReadyYesBut},
		{"broker without controller", of(broker, &source.QuorumUnreadable{Denied: true}), diag.ScopeBroker, ReadyYes},
		{"broker, roles not read", of(map[string]string{"a": "1"}, &source.QuorumUnreadable{Denied: true}), diag.ScopeBroker, ReadyYesBut},
		{"ZooKeeper", of(map[string]string{"a": "1"}, nil), diag.ScopeRack, ReadyYes},
	} {
		got := Judge(ReadyInput{Topology: c.tp, Scope: []int32{1}, Kind: c.kind, Known: all})
		if got.Verdict != c.want || (c.want == ReadyYesBut) != (got.Quorum == "unknown" && slices.Equal(got.Reasons, []string{"quorum_unplaced"})) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
