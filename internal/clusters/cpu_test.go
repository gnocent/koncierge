package clusters

import (
	"testing"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
)

func cpuAgents(process map[string]float64, busy float64, ids []int32) collector.Agents {
	var agents collector.Agents
	for name, v := range process {
		a := collector.BrokerAgent{ValuesAt: 1000, Values: map[brokermetrics.Metric]float64{brokermetrics.ProcessCPU: v}}
		a.Name, a.OK = name, true
		agents.Brokers = append(agents.Brokers, a)
	}
	if busy >= 0 {
		host := collector.HostAgent{Brokers: ids, ValuesAt: 1000, Values: map[hostmetrics.Key]float64{{Metric: hostmetrics.CPUBusy}: busy}}
		host.OK = true
		agents.Hosts = []collector.HostAgent{host}
	}
	return agents
}

// Four brokers of one machine at 90, 10, 10 and 10 % of their own, the machine at 30 %: the first is red and over a ceiling
// of 80 %, the three others are neither; the machine is said beside, and is what the machine itself is judged on.
func TestABrokerIsJudgedOnItsOwnProcess(t *testing.T) {
	ids := []int32{1, 2, 3, 4}
	agents := cpuAgents(map[string]float64{"1": 0.90, "2": 0.10, "3": 0.10, "4": 0.10}, 0.30, ids)
	got := cpuOf(agents, func(ok bool, _ int64) bool { return ok })

	var brokers []diag.LotBroker
	for _, id := range ids {
		v, _, ofMachine, ok := got[id].Broker()
		if !ok || ofMachine || got[id].Machine != 0.30 {
			t.Fatalf("broker %d: %+v", id, got[id])
		}
		if over := v > 0.80; over != (id == 1) {
			t.Errorf("broker %d at %.2f against a ceiling of 0.80", id, v)
		}
		cell, _ := cpuCell(got[id])
		brokers = append(brokers, diag.LotBroker{ID: id, Rack: "a", Machine: "m", State: diag.LotOK, Cells: map[string]diag.LotCell{"cpu": cell}})
	}
	res := diag.BrokerLots(brokers, 0)
	for _, b := range res.Brokers {
		if want := map[bool]string{true: diag.LevelBad, false: ""}[b.ID == 1]; b.Cells["cpu"].Level != want {
			t.Errorf("broker %d level %q, want %q", b.ID, b.Cells["cpu"].Level, want)
		}
	}
	// The machine of the four is one value, whatever they take: the rack and the machine are judged on it.
	groups := diag.GroupLots(res.Brokers, func(b diag.LotBroker) string { return b.Machine })
	if c := groups.Groups[0].Cells["cpu"]; c.Value != 0.30 || c.Partial {
		t.Errorf("machine: %+v", c)
	}
}

// Without its own agent a broker shows the busy share of its machine, and says so; without that either it shows nothing.
func TestABrokerWithoutItsOwnAgentFallsBackOnItsMachineOnly(t *testing.T) {
	ids := []int32{1, 2}
	use := func(ok bool, _ int64) bool { return ok }

	withHost := cpuOf(cpuAgents(map[string]float64{"1": 0.22}, 0.60, ids), use)
	if v, _, ofMachine, ok := withHost[2].Broker(); !ok || !ofMachine || v != 0.60 {
		t.Errorf("broker 2 with the host agent: %+v", withHost[2])
	}
	if cell, ok := cpuCell(withHost[2]); !ok || !cell.OfMachine || cell.Value != 0.60 {
		t.Errorf("cell of broker 2: %+v", cell)
	}

	noHost := cpuOf(cpuAgents(map[string]float64{"1": 0.22}, -1, ids), use)
	if _, _, _, ok := noHost[2].Broker(); ok {
		t.Errorf("broker 2 shows a sum of processes: %+v", noHost[2])
	}
	// The share of a process may be of a cpuset: it says nothing of its machine.
	if one := noHost[1]; one.HasMachine || one.Process != 0.22 {
		t.Errorf("broker 1 gives its machine a processor: %+v", one)
	}
}
