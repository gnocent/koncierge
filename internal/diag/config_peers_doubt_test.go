package diag

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

func stdBroker(id int32, value, def string) source.Broker {
	b := peerBroker(id, 5, "a", value)
	b.Defaults = map[string]source.BrokerDefault{"a": {Value: &def}}
	return b
}

// During an upgrade, a broker at the default of its release is not set apart from a majority at its own.
func TestADefaultOfAnotherReleaseIsNotApart(t *testing.T) {
	brokers := []source.Broker{stdBroker(1, "1", "1"), stdBroker(2, "1", "1"), stdBroker(3, "1", "1"),
		stdBroker(4, "2", "2"), stdBroker(5, "2", "2"), stdBroker(6, "3", "1")}
	p := ComparePeers(brokers, 0)
	if len(p.Gaps) != 1 || len(p.Gaps[0].Differ) != 1 || p.Gaps[0].Differ[0].Broker != 6 {
		t.Fatalf("%+v", p.Gaps)
	}
	if at := p.Gaps[0].AtDefault; len(at) != 2 || at[0].Broker != 4 || at[1].Broker != 5 || at[0].Value != "2" {
		t.Errorf("at their default: %+v", at)
	}
	if s := ConfigStates(p, brokers[3])["a"]; s != ConfigAtStd {
		t.Errorf("state of broker 4: %s", s)
	}
}

// The default of all is not told when the one of a broker compared has not been read.
func TestADefaultUnreadIsNotTheDefaultOfAll(t *testing.T) {
	p := ComparePeers([]source.Broker{stdBroker(1, "1", "1"), peerBroker(2, 5, "a", "2")}, 0)
	if len(p.Gaps) != 1 || p.Gaps[0].Default != nil {
		t.Errorf("%+v", p.Gaps)
	}
}

// Nothing is told the same as on the others without a comparison.
func TestNoSameWithoutAComparison(t *testing.T) {
	alone := []source.Broker{stdBroker(1, "2", "1"), peerBroker(2, 0)}
	p := ComparePeers(alone, 0)
	if s := ConfigStates(p, alone[0])["a"]; s != ConfigUncompared {
		t.Errorf("one broker read: %s", s)
	}
	two := []source.Broker{stdBroker(1, "2", "1"), peerBroker(2, 5, "b", "1")}
	past := ComparePastPeers(two, 0)
	if !slices.Contains(past.Unsure, "a") {
		t.Fatalf("unsure: %v", past.Unsure)
	}
	if s := ConfigStates(past, two[0])["a"]; s != ConfigUncompared {
		t.Errorf("unsure key: %s", s)
	}
}
