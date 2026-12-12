// Package operations follows an operation that a person declared on a cluster (a rolling restart, patches of the systems, an
// upgrade): which units are down, catching up or checked, what to advise, what to expect of the alerts. It is pure where it
// can be (Track, Advise, Check, Report), and writes nothing to the cluster.
package operations

import (
	"slices"

	"koncierge/internal/diag"
)

// The two keys of the configuration of a broker that tell whether its leaders come back by themselves.
const (
	KeyAutoRebalance  = "auto.leader.rebalance.enable"
	KeyRebalanceCheck = "leader.imbalance.check.interval.seconds"
)

// ClusterState is what the cluster as a whole says of itself.
type ClusterState struct {
	Brokers         int `json:"brokers"`
	Offline         int `json:"offline"`
	UnderMinISR     int `json:"under_min_isr"`
	UnderReplicated int `json:"under_replicated"`
}

// Snapshot is the state of a cluster at a moment, kept at the start of an operation and compared with the state after each
// restart: leaders, preferred leaders, replicas and replicas out of the ISR by broker, the compact configuration, the agents.
type Snapshot struct {
	At        int64                       `json:"at"`
	Leaders   map[int32]int               `json:"leaders"`
	Preferred map[int32]int               `json:"preferred"` // the leaders that are the first of their replicas
	Replicas  map[int32]int               `json:"replicas"`
	OutOfISR  map[int32]int               `json:"out_of_isr"`
	Config    map[int32]map[string]string `json:"config"`
	ConfigAt  map[int32]int64             `json:"config_at"`
	Agents    map[int32]bool              `json:"agents"` // the brokers whose agent answers
	Cluster   ClusterState                `json:"cluster"`
}

// TakeSnapshot reads the state out of one capture. agents lists the brokers whose agent answers (nil: none).
func TakeSnapshot(in diag.Input, agents map[int32]bool) Snapshot {
	t := in.Topology
	s := Snapshot{At: t.At, Leaders: map[int32]int{}, Preferred: map[int32]int{}, Replicas: map[int32]int{}, OutOfISR: map[int32]int{},
		Config: map[int32]map[string]string{}, ConfigAt: map[int32]int64{}, Agents: map[int32]bool{}}
	for id, up := range agents {
		if up {
			s.Agents[id] = true
		}
	}
	s.Cluster.Brokers = len(t.Brokers)
	for _, b := range t.Brokers {
		if len(b.Config) > 0 {
			s.Config[b.ID] = cloneConfig(b.Config)
		}
		s.ConfigAt[b.ID] = b.ConfigAt
	}
	for i := range t.Topics {
		tp := &t.Topics[i]
		minISR := int(max(tp.MinISR, 1))
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			switch {
			case p.Leader < 0 || len(p.ISR) == 0:
				s.Cluster.Offline++
			case len(p.ISR) < minISR:
				s.Cluster.UnderMinISR++
			}
			if len(p.ISR) < len(p.Replicas) {
				s.Cluster.UnderReplicated++
			}
			if p.Leader >= 0 {
				s.Leaders[p.Leader]++
				if len(p.Replicas) > 0 && p.Replicas[0] == p.Leader {
					s.Preferred[p.Leader]++
				}
			}
			for _, r := range p.Replicas {
				s.Replicas[r]++
				if !slices.Contains(p.ISR, r) && !slices.Contains(p.Adding, r) {
					s.OutOfISR[r]++
				}
			}
		}
	}
	return s
}

func cloneConfig(c map[string]string) map[string]string {
	out := make(map[string]string, len(c))
	for k, v := range c {
		out[k] = v
	}
	return out
}
