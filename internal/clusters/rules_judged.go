package clusters

import (
	"context"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// judgement says what the last pass had to judge a shipped problem on: how many objects of its kind, none when it
// cannot happen here, or Unmeasured when there is something to judge and no value of it. Expected, when set, is how
// many objects should have a value: Watched of them do.
type judgement struct {
	Watched    int
	Expected   int
	Unmeasured bool
}

func watching(n int) judgement { return judgement{Watched: n} }

// valued is the judgement of objects that are there to judge, n of which have a value.
func valued(n int) judgement { return judgement{Watched: n, Unmeasured: n == 0} }

// outOf is n objects judged out of those expected: with some left out, nothing says that all is well.
func outOf(n, expected int) judgement {
	return judgement{Watched: n, Expected: expected, Unmeasured: n == 0 || n < expected}
}

// atLeast is n objects when there are two domains or more to tell apart: with a single one, losing it says nothing.
func atLeast(domains, n int) judgement {
	if domains < 2 {
		return judgement{}
	}
	return watching(n)
}

// judged says, for each shipped problem, what the pass could judge it on.
func (c *Cluster) judged(ctx context.Context, in diag.Input) map[string]judgement {
	topo := in.Topology
	machines, racks := diag.Domains(in)
	brokers, shared := 0, 0
	for _, n := range machines {
		brokers += n
		if n > 1 {
			shared++
		}
	}
	partitions := 0
	for i := range topo.Topics {
		partitions += len(topo.Topics[i].Partitions)
	}
	topics := len(topo.Topics)

	out := map[string]judgement{
		"broker_lost":           watching(brokers),
		"broker_mute":           watching(brokers),
		"broker_fenced":         watching(brokers),
		"machine_lost":          watching(shared),
		"rack_lost":             atLeast(racks, racks),
		"partitions_offline":    watching(partitions),
		"under_min_isr":         watching(partitions),
		"replicas_out_of_isr":   watching(partitions),
		"leaders_not_preferred": watching(partitions),
		"exposed_broker":        atLeast(brokers, topics),
		"exposed_machine":       atLeast(len(machines), topics),
		"exposed_rack":          atLeast(racks, topics),
		"reading_incomplete":    watching(1),
		"reassignment":          watching(1),
		"log_dir_offline":       valued(len(topo.LogDirs)),
	}

	q := topo.Quorum
	if q == nil {
		q = topo.QuorumHeld
	}
	if q == nil && topo.QuorumLost != nil {
		q = topo.QuorumLost.Last
	}
	switch {
	case q != nil:
		out["controller_lost"] = watching(len(q.Voters))
	case topo.QuorumUnreadable != nil:
		out["controller_lost"] = valued(0)
	default: // not KRaft
		out["controller_lost"] = judgement{}
	}

	agents := c.coll.Agents()
	judgedAgents(agents, len(in.ActiveControllers) > 0, out)

	sized := map[int32]bool{}
	for _, d := range topo.LogDirs {
		if d.Total > 0 && d.Usable >= 0 {
			sized[d.Broker] = true
		}
	}
	// One broker without the size of its disks, and nothing says that the disks are fine.
	disks := judgement{Expected: len(topo.Brokers)}
	for _, b := range topo.Brokers {
		if sized[b.ID] {
			disks.Watched++
		}
	}
	disks.Unmeasured = disks.Watched == 0 || disks.Watched < disks.Expected
	out["disk_full"] = disks
	out["disk_imbalance"] = judgement{}
	if brokers > 1 {
		out["disk_imbalance"] = disks
	}

	// A trend needs a day of readings: a disk without one is not judged.
	out["disk_saturation"], out["host_disk_saturation"] = judgement{}, judgement{}
	if c.satDays.Load() > 0 {
		items, _ := c.disks(ctx)
		trends := map[string]int{}
		for _, it := range items {
			if it.Status != diag.StateTooShort {
				trends[it.Scope]++
			}
		}
		out["disk_saturation"] = valued(trends[scopeBroker])
		if agents.HostsOn {
			out["host_disk_saturation"] = valued(trends[scopeHost])
		}
	}
	c.judgedMore(in, out)
	return out
}

// judgedAgents judges the problems read in the agents of the brokers and of the hosts.
func judgedAgents(agents collector.Agents, activeKnown bool, out map[string]judgement) {
	out["agent_silent"], out["controllers_active"], out["request_threads_saturated"], out["network_threads_saturated"] = judgement{}, judgement{}, judgement{}, judgement{}
	if agents.BrokersOn {
		idle, netIdle := 0, 0
		for _, b := range agents.Brokers {
			if b.OK && b.IdleN >= collector.IdleSamples {
				idle++
			}
			if b.OK && b.NetIdleN >= collector.IdleSamples {
				netIdle++
			}
		}
		out["agent_silent"] = valued(len(agents.Brokers))
		out["request_threads_saturated"] = outOf(idle, len(agents.Brokers))
		out["network_threads_saturated"] = outOf(netIdle, len(agents.Brokers))
		out["controllers_active"] = valued(0)
		if activeKnown {
			out["controllers_active"] = watching(len(agents.Brokers))
		}
	}
	out["host_agent_silent"], out["host_disk_full"] = judgement{}, judgement{}
	if agents.HostsOn {
		sized := 0 // the hosts that give the use of a file system
		for _, h := range agents.Hosts {
			for k := range h.Values {
				if h.OK && k.Metric == collector.HostFSUsed {
					sized++
					break
				}
			}
		}
		out["host_agent_silent"] = valued(len(agents.Hosts))
		out["host_disk_full"] = outOf(sized, len(agents.Hosts))
	}
}
