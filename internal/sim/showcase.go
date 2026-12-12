package sim

import (
	"context"
	"time"

	"koncierge/internal/source"
)

// The showcases are three clusters meant for a replay of twelve hours: their
// scripts spread incidents over that span and leave a few open at its end, so
// that every view of Koncierge has something to show. Times count from the
// creation of the cluster, the start of the replay.

// showcase2 is a cloud cluster on two zones of three hosts of two brokers: a
// factor of 3 puts two copies in one zone.
func showcase2() Spec {
	return Spec{
		Seed:              21,
		Racks:             []string{"eu-west-1a", "eu-west-1b"},
		MachinesPerRack:   3,
		BrokersPerMachine: 2,
		DiskPerBroker:     1 << 40,
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 50, Compact: true, Internal: true},
			{Name: "payments.ledger", Partitions: 12, RateMsgsPerSec: 400, MsgBytes: 1024, Age: 30 * 24 * time.Hour},
			// A short retention that a stopped group cannot keep up with.
			{Name: "checkout.sessions", Partitions: 6, RF: 2, MinISR: 1, RateMsgsPerSec: 150, Retention: time.Hour, Age: 72 * time.Hour},
			{Name: "catalog.snapshots", Partitions: 3, Compact: true, Messages: 50_000, MsgBytes: 4096},
			// One copy each, on brokers that the script stops.
			{Name: "legacy.audit", Assignment: [][]int32{{4}, {9}}, MinISR: 1, Messages: 5_000},
		},
		Groups: []GroupSpec{
			{Name: "ledger-writer", Topics: []string{"payments.ledger"}, Members: 3},
			{Name: "sessions-archiver", Topics: []string{"checkout.sessions"}, Behaviour: Stopped},
			{Name: "search-indexer", Topics: []string{"catalog.snapshots", "payments.ledger"}, Behaviour: Growing, RateMsgsPerSec: 300, Lag: 2_000},
		},
		Generate: &Generator{TopicCount: 60, GroupCount: 25, RateMsgsPerSec: 2_500, Domains: []string{"checkout", "catalog", "search", "mobile"}},
		Script: Script{
			{90 * time.Minute, func(c *Cluster) { c.BrokerDown(4) }},
			{125 * time.Minute, func(c *Cluster) { c.BrokerUp(4) }},
			{3 * time.Hour, func(c *Cluster) { c.SetGroupMembers("ledger-writer", 4) }},
			{3*time.Hour + 4*time.Minute, func(c *Cluster) { c.SetGroupMembers("ledger-writer", 3) }},
			{4 * time.Hour, func(c *Cluster) {
				c.CreateTopic(TopicSpec{Name: "checkout.promotions", Partitions: 6, RateMsgsPerSec: 60})
			}},
			{5 * time.Hour, func(c *Cluster) { c.MachineDown("kafka-eu-west-1b-2") }},
			{5*time.Hour + 35*time.Minute, func(c *Cluster) { c.MachineUp("kafka-eu-west-1b-2") }},
			{6 * time.Hour, func(c *Cluster) {
				c.TopicAlter(context.Background(), "payments.ledger", map[string]*string{"retention.ms": setting("1209600000")})
			}},
			{7 * time.Hour, func(c *Cluster) { c.AddPartitions("checkout.promotions", 6) }},
			// A lag that grows for an hour and a half, then caught up at once.
			{8 * time.Hour, func(c *Cluster) { c.SetGroupBehaviour("ledger-writer", Growing) }},
			{9*time.Hour + 30*time.Minute, func(c *Cluster) { c.SetGroupBehaviour("ledger-writer", CaughtUp) }},
			{10 * time.Hour, func(c *Cluster) { c.DeleteTopic("checkout.promotions") }},
			{11 * time.Hour, func(c *Cluster) { c.Reassign("payments.ledger", 0, []int32{2, 8, 3}) }},
		},
	}
}

// showcase3 is the park of three datacenters, two hosts of four brokers in
// each, with a topic of factor 4 and one gathered in a datacenter. Its
// consumers read a copy of their datacenter (KIP-392).
func showcase3() Spec {
	return Spec{
		Seed:              31,
		Racks:             []string{"dc-paris", "dc-lyon", "dc-lille"},
		MachinesPerRack:   2,
		BrokersPerMachine: 4,
		ReplicaSelector:   source.RackAwareSelector,
		// The fullest broker ends near 86 %, the emptiest near half.
		DiskPerBroker: 780 << 30,
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 50, Compact: true, Internal: true},
			{Name: "__transaction_state", Partitions: 50, Compact: true, Internal: true},
			{Name: "billing.invoices", Partitions: 12, RF: 4, MinISR: 3, RateMsgsPerSec: 200, MsgBytes: 2048},
			// All its copies in Paris, two of them on one host.
			{Name: "hot-events", Assignment: [][]int32{{1, 5, 2}, {5, 2, 6}, {2, 6, 1}}, RateMsgsPerSec: 30},
			{Name: "logistics.tracking", Partitions: 24, RateMsgsPerSec: 2_500, MsgBytes: 2048, Age: 30 * 24 * time.Hour},
			{Name: "sales.orders", Partitions: 6, RateMsgsPerSec: 50, Messages: 200_000},
			{Name: "fraud.alerts", Partitions: 3, RateMsgsPerSec: 5},
		},
		Groups: []GroupSpec{
			{Name: "invoice-mailer", Topics: []string{"billing.invoices"}, Members: 2},
			{Name: "analytics-batch", Topics: []string{"sales.orders"}, Behaviour: Stopped, Lag: 40_000},
			{Name: "tracking-etl", Topics: []string{"logistics.tracking"}, Behaviour: Lagging, Members: 3},
			{Name: "fraud-scorer", Topics: []string{"fraud.alerts", "sales.orders"}, Members: 4},
		},
		Generate: &Generator{TopicCount: 150, GroupCount: 60, RateMsgsPerSec: 6_000, Domains: []string{"sales", "billing", "logistics", "fraud", "hr"}},
		Script: Script{
			{time.Hour, func(c *Cluster) { c.SetGroupMembers("fraud-scorer", 5) }},
			{time.Hour + 2*time.Minute, func(c *Cluster) { c.SetGroupMembers("fraud-scorer", 4) }},
			{2 * time.Hour, func(c *Cluster) { c.RackDown("dc-lille") }},
			{2*time.Hour + 25*time.Minute, func(c *Cluster) { c.RackUp("dc-lille") }},
			// Back to the start of the log: the lag jumps.
			{3*time.Hour + 30*time.Minute, func(c *Cluster) {
				c.OffsetsCommit(context.Background(), "analytics-batch", map[string]map[int32]int64{"sales.orders": {0: 0, 1: 0, 2: 0, 3: 0, 4: 0, 5: 0}})
			}},
			{4 * time.Hour, func(c *Cluster) { c.CreateTopic(TopicSpec{Name: "hr.payroll", Partitions: 3, RateMsgsPerSec: 2}) }},
			{5 * time.Hour, func(c *Cluster) {
				c.TopicAlter(context.Background(), "sales.orders", map[string]*string{"retention.ms": setting("259200000")})
			}},
			{6 * time.Hour, func(c *Cluster) { c.MachineDown("kafka-lyon-2") }},
			{6*time.Hour + 20*time.Minute, func(c *Cluster) { c.MachineUp("kafka-lyon-2") }},
			{7 * time.Hour, func(c *Cluster) { c.Reassign("hot-events", 0, []int32{1, 9, 17}) }},
			{8 * time.Hour, func(c *Cluster) { c.SetGroupBehaviour("tracking-etl", Growing) }},
			{9 * time.Hour, func(c *Cluster) { c.AddPartitions("sales.orders", 6) }},
			{10 * time.Hour, func(c *Cluster) { c.DeleteTopic("hr.payroll") }},
			{11 * time.Hour, func(c *Cluster) { c.BrokerDown(13) }},
			{11*time.Hour + 15*time.Minute, func(c *Cluster) { c.BrokerUp(13) }},
		},
	}
}

// showcase5 is a hall of five racks of four hosts of three brokers: more
// racks than copies, and a large topic on the first three racks only, which a
// rebalance evens out across racks. A broker lost near the end stays lost.
func showcase5() Spec {
	return Spec{
		Seed:              51,
		Racks:             []string{"r01", "r02", "r03", "r04", "r05"},
		MachinesPerRack:   4,
		BrokersPerMachine: 3,
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 50, Compact: true, Internal: true},
			{Name: "media.archive", Assignment: archive(48), RateMsgsPerSec: 200, MsgBytes: 8192, Messages: 20_000_000},
			{Name: "telemetry.raw", Partitions: 24, RateMsgsPerSec: 5_000},
			{Name: "ads.clicks", Partitions: 12, RateMsgsPerSec: 800, MsgBytes: 256},
			{Name: "web.pageviews", Partitions: 6, RateMsgsPerSec: 300},
		},
		Groups: []GroupSpec{
			{Name: "archive-indexer", Topics: []string{"media.archive"}, Behaviour: Lagging, Members: 2},
			{Name: "telemetry-sink", Topics: []string{"telemetry.raw"}, Members: 6},
			{Name: "ads-billing", Topics: []string{"ads.clicks"}, Behaviour: Growing, RateMsgsPerSec: 600, Lag: 1_000},
			{Name: "web-reporting", Topics: []string{"web.pageviews"}, Behaviour: Stopped},
		},
		Generate: &Generator{TopicCount: 300, GroupCount: 100, RateMsgsPerSec: 15_000, Domains: []string{"iot", "telemetry", "web", "ads", "media"}},
		Script: Script{
			{45 * time.Minute, func(c *Cluster) { c.SetGroupMembers("telemetry-sink", 8) }},
			{50 * time.Minute, func(c *Cluster) { c.SetGroupMembers("telemetry-sink", 6) }},
			{90 * time.Minute, func(c *Cluster) { c.MachineDown("kafka-r02-3") }},
			{2 * time.Hour, func(c *Cluster) { c.MachineUp("kafka-r02-3") }},
			{3 * time.Hour, func(c *Cluster) { c.RackDown("r04") }},
			{3*time.Hour + 20*time.Minute, func(c *Cluster) { c.RackUp("r04") }},
			{4 * time.Hour, func(c *Cluster) {
				c.CreateTopic(TopicSpec{Name: "iot.firmware", Partitions: 12, RateMsgsPerSec: 100})
				c.CreateTopic(TopicSpec{Name: "iot.ota-test", Partitions: 2, RateMsgsPerSec: 1})
			}},
			{5 * time.Hour, func(c *Cluster) {
				c.TopicAlter(context.Background(), "telemetry.raw", map[string]*string{"retention.ms": setting("86400000")})
			}},
			{6 * time.Hour, func(c *Cluster) { c.SetGroupMembers("telemetry-sink", 5) }},
			{7 * time.Hour, func(c *Cluster) { c.BrokerDown(30) }},
			{7*time.Hour + 10*time.Minute, func(c *Cluster) { c.BrokerUp(30) }},
			{8 * time.Hour, func(c *Cluster) { c.AddPartitions("iot.firmware", 12) }},
			{9 * time.Hour, func(c *Cluster) { c.Reassign("ads.clicks", 0, []int32{2, 26, 50}) }},
			{10 * time.Hour, func(c *Cluster) { c.DeleteTopic("iot.ota-test") }},
			{11*time.Hour + 20*time.Minute, func(c *Cluster) { c.BrokerDown(47) }},
		},
	}
}

// archive places partitions of factor 3 on the first three racks of
// showcase5, one copy in each, on brokers that turn.
func archive(partitions int) [][]int32 {
	const perRack = 12
	out := make([][]int32, partitions)
	for p := range out {
		for k := range 3 {
			rack := (p + k) % 3
			out[p] = append(out[p], int32(rack*perRack+1+(p*5+k*4)%perRack))
		}
	}
	return out
}

func setting(v string) *string { return &v }
