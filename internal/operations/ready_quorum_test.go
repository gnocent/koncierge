package operations

import (
	"testing"

	"koncierge/internal/source"
)

// An answer "unknown" for a quorum not read says so of the quorum, never "not concerned".
func TestReadyQuorumUnreadSaid(t *testing.T) {
	roles := func(r string) []source.Broker {
		return []source.Broker{{ID: 1, Config: map[string]string{"process.roles": r}}}
	}
	combined := Judge(ReadyInput{Topology: &source.Topology{Brokers: roles("broker,controller")}, Scope: []int32{1}, Kind: "broker"})
	old := Judge(ReadyInput{Topology: &source.Topology{Brokers: roles("broker")}, Scope: []int32{1}, Kind: "machine", Unreachable: true})
	if combined.Verdict != ReadyUnknown || combined.Quorum != "unknown" || old.Verdict != ReadyUnknown || old.Quorum != "unknown" {
		t.Errorf("%+v %+v", combined, old)
	}
}
