package clusters

import (
	"strconv"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/hostmetrics"
)

// cpuReading is the processor of a broker and of its machine, as numbers of 0 to 1. Process is the share of the processors
// its JVM may use that it takes: a container's quota or cpuset, the whole machine outside one. Several brokers may share a
// machine with a cpuset each, so a broker is judged on its own process, and on its machine only when no agent of its
// own speaks (see Broker). The processor of a machine is only what its own agent says: the shares of the processes there may
// each be of another number of processors, and do not add up.
type cpuReading struct {
	Process, Machine       float64
	HasProcess, HasMachine bool
	// ProcessAt and MachineAt are the dates, in ms, of the readings Process and Machine rest on.
	ProcessAt, MachineAt int64
}

// Broker is the processor of the broker itself: its process, else the busy share of its machine (ofMachine), else
// nothing.
func (r cpuReading) Broker() (value float64, at int64, ofMachine, ok bool) {
	switch {
	case r.HasProcess:
		return r.Process, r.ProcessAt, false, true
	case r.HasMachine:
		return r.Machine, r.MachineAt, true, true
	}
	return 0, 0, false, false
}

// cpuOf reads the processor of every broker the agents speak of. usable says whether a reading of that date, given its
// agent answered, is recent enough for the caller. One function: the lot, the levels, the advice and the ceilings of a rebalance all judge on it.
func cpuOf(agents collector.Agents, usable func(ok bool, at int64) bool) map[int32]cpuReading {
	out := map[int32]cpuReading{}
	own := map[int32]float64{}
	ownAt := map[int32]int64{}
	for _, a := range agents.Brokers {
		id, ok := brokerID(a.Name)
		if !ok || !usable(a.OK, a.ValuesAt) {
			continue
		}
		if v, ok := a.Values[brokermetrics.ProcessCPU]; ok {
			own[id], ownAt[id] = v, a.ValuesAt
		}
	}
	host := map[int32]float64{}
	hostAt := map[int32]int64{}
	for _, a := range agents.Hosts {
		if !usable(a.OK, a.ValuesAt) {
			continue
		}
		if v, ok := a.Values[hostmetrics.Key{Metric: hostmetrics.CPUBusy}]; ok {
			for _, id := range a.Brokers {
				host[id], hostAt[id] = v, a.ValuesAt
			}
		}
	}
	ids := map[int32]bool{}
	for id := range own {
		ids[id] = true
	}
	for id := range host {
		ids[id] = true
	}
	for id := range ids {
		r := cpuReading{}
		r.Process, r.HasProcess = own[id]
		r.ProcessAt = ownAt[id]
		if v, ok := host[id]; ok {
			r.Machine, r.HasMachine, r.MachineAt = v, true, hostAt[id]
		}
		out[id] = r
	}
	return out
}

func brokerID(name string) (int32, bool) {
	id, err := strconv.ParseInt(name, 10, 32)
	return int32(id), err == nil
}
