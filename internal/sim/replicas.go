package sim

import (
	"fmt"
	"time"
)

// The presets of the tab Replicas of a broker. In both, the copies that ReplicasFollower takes from ReplicasSource
// stall ReplicasStallAfter after the creation:
//   - replicas-isr: 12 brokers, five copies late, and the broker ReplicasEmpty holding nothing;
//   - replicas-crowd: 36 brokers of about 3,000 replicas each, 1,480 topics in 40 families, 74 copies late: the size
//     at which a line by topic no longer fits.
const (
	ReplicasStallAfter = 60 * time.Second
	ReplicasEmpty      = int32(12)

	ReplicasSource, ReplicasFollower           = int32(1), int32(11)
	ReplicasCrowdSource, ReplicasCrowdFollower = int32(14), int32(1)
)

// interleaved lists brokers 1..3*perRack one rack after the other, as they are numbered rack by rack: three
// neighbours are in three racks.
func interleaved(perRack int) []int32 {
	out := make([]int32, 3*perRack)
	for i := range out {
		out[i] = int32((i%3)*perRack + i/3 + 1)
	}
	return out
}

func stallAt(source, follower int32) Script {
	return Script{{ReplicasStallAfter, func(c *Cluster) { _ = c.StallFrom(source, follower) }}}
}

func replicasISRSpec() Spec {
	// The assignments are written out so that nothing lands on ReplicasEmpty. The source and the follower are too far
	// apart in this order to share a partition but in the topic that is there for it.
	order := interleaved(4)[:11]
	place := func(name string, partitions int) TopicSpec {
		ts := TopicSpec{Name: name}
		for i := range partitions {
			ts.Assignment = append(ts.Assignment, []int32{order[i%11], order[(i+1)%11], order[(i+2)%11]})
		}
		return ts
	}
	var topics []TopicSpec
	for _, name := range []string{offsetsTopic, "__transaction_state"} {
		ts := place(name, 50)
		ts.Compact, ts.Internal = true, true
		topics = append(topics, ts)
	}
	for i, name := range []string{"orders.created", "orders.paid", "payments.captured", "clickstream.web", "clickstream.app", "audit.events"} {
		ts := place(name, 12+6*(i%3))
		ts.RateMsgsPerSec, ts.Messages = float64(40+25*i), 20_000
		topics = append(topics, ts)
	}
	late := TopicSpec{Name: "shipments.tracking", RateMsgsPerSec: 90, Messages: 30_000}
	for i := range 5 {
		late.Assignment = append(late.Assignment, []int32{ReplicasSource, ReplicasFollower, int32(5 + i%4)})
	}
	return Spec{
		Seed:   41,
		Topics: append(topics, late),
		Groups: []GroupSpec{
			{Name: "billing", Topics: []string{"orders.created", "orders.paid"}, Members: 3},
			{Name: "tracking", Topics: []string{late.Name}, Members: 2},
		},
		Script: stallAt(ReplicasSource, ReplicasFollower),
	}
}

// replicasCrowdServices name the families of replicas-crowd, "<service>.events".
var replicasCrowdServices = []string{
	"erp", "crm", "billing", "orders", "payments", "inventory", "logistics", "catalog", "pricing", "hr",
	"support", "loyalty", "marketing", "returns", "suppliers", "fraud", "stores", "identity", "search", "consent",
	"gifts", "tax", "kiosk", "vouchers", "shipping", "carriers", "claims", "contracts", "quotes", "ledger",
	"treasury", "audit", "devices", "sessions", "content", "delivery", "warehouse", "booking", "rating", "alerts",
}

func replicasCrowdSpec() Spec {
	const topicsByFamily, partitions, brokers, lateEvery = 37, 24, 36, 20
	order := interleaved(brokers / 3)
	var topics []TopicSpec
	var names []string
	n := 0 // partitions placed
	for f, service := range replicasCrowdServices {
		for t := range topicsByFamily {
			ts := TopicSpec{
				Name:           fmt.Sprintf("%s.events.%02d", service, t),
				RateMsgsPerSec: float64(2 + (f+t*7)%50), MsgBytes: 600, Messages: 24_000,
			}
			for i := range partitions {
				// The followers move from one round of the brokers to the next, and stay in the two other racks.
				lead, round := n%brokers, n/brokers
				n++
				replicas := []int32{order[lead], order[(lead+1+3*(round%12))%brokers], order[(lead+2+3*(round/12%12))%brokers]}
				// One partition in every twentieth topic is late, 74 in all; no other has that leader and that follower.
				if i == 0 && (f*topicsByFamily+t)%lateEvery == 0 {
					replicas = []int32{ReplicasCrowdSource, ReplicasCrowdFollower, 25 + int32(f%12)}
				} else if replicas[0] == ReplicasCrowdSource {
					for k := 1; k < len(replicas); k++ {
						if replicas[k] == ReplicasCrowdFollower {
							replicas[k]++ // its neighbour in the same rack
						}
					}
				}
				ts.Assignment = append(ts.Assignment, replicas)
			}
			topics, names = append(topics, ts), append(names, ts.Name)
		}
	}
	topics = append(topics, TopicSpec{Name: offsetsTopic, Partitions: 50, Compact: true, Internal: true})
	return Spec{
		Seed:            42,
		MachinesPerRack: 3,
		Topics:          topics,
		Groups: []GroupSpec{
			{Name: "warehouse-loader", Topics: names[:40], Members: 12},
			{Name: "lakehouse-sink", Topics: names[40:80], Members: 6},
		},
		Script: stallAt(ReplicasCrowdSource, ReplicasCrowdFollower),
	}
}
