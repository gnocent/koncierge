package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/source"
)

func topoOf(ids ...int32) *source.Topology {
	t := &source.Topology{}
	for _, id := range ids {
		t.Brokers = append(t.Brokers, source.Broker{ID: id})
	}
	return t
}

func activeAgent(name string, at int64, active float64) collector.BrokerAgent {
	a := collector.BrokerAgent{ValuesAt: at, Values: map[brokermetrics.Metric]float64{brokermetrics.ActiveController: active}}
	a.Name = name
	return a
}

// Only fresh readings that say 1 count; a reading older than staleAfter, a 0, and a broker without the gauge do not.
func TestControllersActiveCountsFreshReadingsOnly(t *testing.T) {
	now := int64(10_000_000)
	stale := now - staleAfter.Milliseconds() - 1
	a := collector.Agents{BrokersOn: true, Brokers: []collector.BrokerAgent{
		activeAgent("3", now-1000, 1),
		activeAgent("1", now-1000, 1),
		activeAgent("2", now-1000, 0),
		activeAgent("4", stale, 1),
		{ValuesAt: now - 1000, Values: map[brokermetrics.Metric]float64{}}, // no gauge, no id
		activeAgent("x", now-1000, 1),                                      // not a broker id
	}}
	if got := activeControllers(a, topoOf(1, 2, 3, 4), now); !slices.Equal(got, []int32{1, 3}) {
		t.Errorf("%v", got)
	}
	if got := activeControllers(collector.Agents{}, topoOf(1), now); len(got) != 0 {
		t.Errorf("no agents: %v", got)
	}
}

// The controller falls, a new one takes over 30 s later: the agent of the first keeps its last reading (a 1) for
// minutes, and the next cycle reads the second. Two are not active: nothing. A reading of a broker that the
// topology no longer has does not count either; two readings of the same cycle do.
func TestControllersActiveHandOverIsNotTwo(t *testing.T) {
	now := int64(10_000_000)
	cycle := collector.AgentEvery.Milliseconds()
	// the first fell at now-cycle-20s; its last reading (a 1) is one cycle old; the second reads 1 now
	a := collector.Agents{BrokersOn: true, Brokers: []collector.BrokerAgent{
		activeAgent("1", now-cycle-20_000, 1),
		activeAgent("2", now-1000, 1),
		activeAgent("3", now-1000, 0),
	}}
	if got := activeControllers(a, topoOf(1, 2, 3), now); !slices.Equal(got, []int32{2}) {
		t.Errorf("hand over: %v", got)
	}
	// the first is still read and the topology still has it: two readings of one cycle are two
	a.Brokers[0] = activeAgent("1", now-5000, 1)
	if got := activeControllers(a, topoOf(1, 2, 3), now); !slices.Equal(got, []int32{1, 2}) {
		t.Errorf("same cycle: %v", got)
	}
	// ... but not when the topology no longer has its broker
	if got := activeControllers(a, topoOf(2, 3), now); !slices.Equal(got, []int32{2}) {
		t.Errorf("gone from the topology: %v", got)
	}
}
