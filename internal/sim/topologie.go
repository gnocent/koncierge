package sim

import (
	"time"
)

// The preset topologie is small and what the screens of the topology of the consumers show (lot B3 of v31):
//   - five subnets (10.10.1, 10.10.2, 10.20.1, 10.20.2, 172.16.4), an IPv6 address, one address that 37 members share (a NAT or a pod
//     network), and a group of 12 members for 6 partitions (six of them idle);
//   - orders-enricher: 3 members for 4 partitions, whose leader takes 14 s to compute the assignment (the share cannot be even);
//   - a group that commits at every message (payments-ledger), whose partition of __consumer_offsets is led by broker 7, which leads 9 of the
//     50 partitions; the other coordinators are spread over the other brokers;
//   - a group of the consumer protocol, a Streams one, a share one, a rebalance timeout of 30 minutes, a name of 80 characters;
//   - broker 11 is set aside 5 s after the start, and leads the partition of the group audit-trail: its coordinator cannot be reached.
const (
	// TopologieBusy is the group that commits at every message, TopologieBusyBroker the broker that coordinates it and
	// TopologieBusyLed how many partitions of __consumer_offsets that broker leads.
	TopologieBusy       = "payments-ledger"
	TopologieBusyBroker = int32(7)
	TopologieBusyLed    = 9
	// TopologieAside is the broker that is set aside and TopologieAsideGroup the group it coordinates.
	TopologieAside      = int32(11)
	TopologieAsideGroup = "audit-trail"
	// TopologieSharedHost is the address of the 37 members, TopologieLongGroup the long name.
	TopologieSharedHost = "10.20.2.99"
	TopologieLongGroup  = "application-de-consolidation-des-evenements-de-livraison-et-de-retour-europe-ouest-v4"
)

// offsetsAssignment is the 50 replicas of __consumer_offsets with the leaders the preset wants: busy and aside are partitions
// that brokers 7 and 11 lead, 9 partitions are led by 7 in all, the others by the other brokers in turn.
func offsetsAssignment(busy, aside int32) [][]int32 {
	const n, brokers = 50, 12
	leaders := make([]int32, n)
	led := map[int32]bool{busy: true}
	for p := int32(0); len(led) < TopologieBusyLed && p < n; p++ { // 9 for broker 7: the busy one and the first others
		if p != aside {
			led[p] = true
		}
	}
	next := int32(0)
	for p := int32(0); p < n; p++ {
		switch {
		case led[p]:
			leaders[p] = TopologieBusyBroker
		case p == aside:
			leaders[p] = TopologieAside
		default:
			id := 1 + next%brokers
			if id == TopologieBusyBroker {
				next++
				id = 1 + next%brokers
			}
			leaders[p] = id
			next++
		}
	}
	out := make([][]int32, n)
	for p, l := range leaders {
		out[p] = []int32{l, 1 + l%brokers, 1 + (l+1)%brokers}
	}
	return out
}

func topologieSpec() Spec {
	s := smallSpec()
	s.Swing = 0.01 // the rates of the partitions of a topic stay within a few per cent of each other (with Even): the options of an even share are told
	busy := javaAbsHash(TopologieBusy) % 50
	aside := javaAbsHash(TopologieAsideGroup) % 50
	for i := range s.Topics {
		if s.Topics[i].Name == "__consumer_offsets" {
			s.Topics[i] = TopicSpec{Name: "__consumer_offsets", Assignment: offsetsAssignment(busy, aside), Compact: true, Internal: true}
		}
	}
	s.Topics = append(s.Topics,
		TopicSpec{Name: "commandes", Partitions: 4, RF: 3, RateMsgsPerSec: 80, MsgBytes: 600, Even: true},
		TopicSpec{Name: "notifications", Partitions: 6, RF: 3, RateMsgsPerSec: 120, MsgBytes: 400},
		TopicSpec{Name: "payments-ledger-events", Partitions: 12, RF: 3, RateMsgsPerSec: 600, MsgBytes: 300},
		TopicSpec{Name: "livraisons", Partitions: 8, RF: 3, RateMsgsPerSec: 30, MsgBytes: 800},
		TopicSpec{Name: "stock", Partitions: 6, RF: 3, RateMsgsPerSec: 25, MsgBytes: 200},
		TopicSpec{Name: "traces", Partitions: 4, RF: 3, RateMsgsPerSec: 15, MsgBytes: 700},
		TopicSpec{Name: "emails", Partitions: 6, RF: 3, RateMsgsPerSec: 10, MsgBytes: 900},
	)
	s.Groups = append(s.Groups,
		// 3 members for 4 partitions: one gets two; its leader (the second member) takes 14 s to compute the assignment.
		GroupSpec{Name: "orders-enricher", Topics: []string{"commandes"}, Members: 3, Hosts: 3, Host: "10.10.1.21", Leader: 1, AssignTook: 14 * time.Second},
		// 12 members for 6 partitions: six have nothing.
		GroupSpec{Name: "notifications-dispatcher", Topics: []string{"notifications"}, Members: 12, Hosts: 4, Host: "10.10.2.40"},
		// Commits at every message of 12 partitions, which broker 7 coordinates.
		GroupSpec{Name: TopologieBusy, Topics: []string{"payments-ledger-events"}, Members: 4, Hosts: 2, Host: "10.20.1.10", CommitEvery: 250 * time.Millisecond},
		// 37 members on one address.
		GroupSpec{Name: "livraisons-sync", Topics: []string{"livraisons"}, Members: 37, Hosts: 1, Host: TopologieSharedHost},
		GroupSpec{Name: "edge-gateway", Topics: []string{"traces"}, Members: 2, Hosts: 1, Host: "fd00:10:5::17"},
		GroupSpec{Name: "inventory-sync", Topics: []string{"stock"}, Members: 3, Hosts: 2, Host: "172.16.4.30", Consumer: true},
		GroupSpec{Name: "delivery-streams", Type: "streams", Topics: []string{"livraisons"}, Members: 2, Host: "172.16.4.60"},
		GroupSpec{Name: "mail-queue", Type: "share", Topics: []string{"emails"}, Members: 2, Host: "10.10.2.70", ShareLag: 900},
		// A rebalance timeout of 30 minutes, which Kafka allows and which a rebalance can take whole.
		GroupSpec{Name: "report-builder", Topics: []string{"stock"}, Members: 2, Hosts: 2, Host: "10.20.2.12", RebalanceTimeout: 30 * time.Minute, SessionTimeout: 90 * time.Second},
		GroupSpec{Name: TopologieAsideGroup, Topics: []string{"traces"}, Members: 1, Host: "10.20.1.200"},
		GroupSpec{Name: TopologieLongGroup, Topics: []string{"livraisons"}, Members: 2, Host: "10.10.1.150"},
		// no member
		GroupSpec{Name: "archive-loader", Topics: []string{"orders"}, Behaviour: Stopped, Lag: 1200},
	)
	s.Script = Script{{5 * time.Second, func(c *Cluster) { _ = c.Mute(TopologieAside) }}}
	return s
}
