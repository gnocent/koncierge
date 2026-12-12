package sim

import "time"

// The preset racine is small and the loss of a rack (lot D3b of the v32): the rack dc-b goes down RacineAfter after the creation. What
// follows is what the alerts group under the root rack_lost: the agents of its brokers and of its machines go silent, the groups that read
// topics of factor 2 and 3 fall behind or stop, and the replicas of dc-b leave the ISR. A simulated Connect (configuration of the cluster)
// adds its connectors. Nothing else is wrong with it.
const (
	// RacineRack is the rack that goes down, and RacineAfter the time since the creation at which it does.
	RacineRack  = "dc-b"
	RacineAfter = 60 * time.Second
	// RacineTopic is a topic of factor 3 read by the groups, RacineTopic2 one of factor 2.
	RacineTopic  = "racine.orders"
	RacineTopic2 = "racine.events"
)

func racineSpec() Spec {
	s := smallSpec()
	// Two machines of two brokers a rack: a rack that stops is then a rack lost, not a machine lost (diag.causes).
	s.MachinesPerRack, s.BrokersPerMachine = 2, 2
	s.Topics = append(s.Topics,
		TopicSpec{Name: RacineTopic, Partitions: 12, RF: 3, RateMsgsPerSec: 80, Messages: 50_000},
		TopicSpec{Name: RacineTopic2, Partitions: 12, RF: 2, RateMsgsPerSec: 40, Messages: 20_000},
	)
	s.Groups = append(s.Groups,
		GroupSpec{Name: "racine-billing", Topics: []string{RacineTopic}, Members: 3, Behaviour: Growing, RateMsgsPerSec: 40, Lag: 2_000},
		GroupSpec{Name: "racine-search", Topics: []string{RacineTopic}, Members: 2, Behaviour: Lagging, Lag: 1_500},
		GroupSpec{Name: "racine-export", Topics: []string{RacineTopic2}, Members: 2, Behaviour: Growing, RateMsgsPerSec: 15, Lag: 800},
		GroupSpec{Name: "racine-archive", Topics: []string{RacineTopic2}, Behaviour: Stopped, Lag: 600},
	)
	s.Script = append(s.Script, Step{After: RacineAfter, Do: func(c *Cluster) { _ = c.RackDown(RacineRack) }})
	return s
}
