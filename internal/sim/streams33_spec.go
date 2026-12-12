package sim

import "time"

// Names of the topics of the preset streams33 (screens of Kafka Streams of v33, lot E4).
const (
	streams33App       = "orders-enricher"
	streams33OldRepart = "orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition"
	streams33NewRepart = "orders-enricher-KSTREAM-AGGREGATE-0000000009-repartition"
	streams33Growing   = "orders-enricher-KSTREAM-AGGREGATE-0000000011-repartition"
	streams33Dedup     = "orders-enricher-orders-dedup-store-changelog"
)

// streams33Spec is a cluster of twelve topics replayed over 72 hours (e2e) or eight days (Go, the same dates), for the screens of Kafka Streams of v33:
//   - orders-enricher, four instances of two threads; at 12 h its topology changes (the old repartition and the changelog
//     dedup are left, a new repartition is read, another that nobody reads grows), at 40 h the instance of rank 1 leaves
//     (its partitions go to two receivers) and ten minutes later their state is rebuilt: "4 before" and a recovery seen;
//   - fraud-scoring-stream, two members, whose changelog has no compact policy;
//   - a changelog of one copy (orders-by-customer), a repartition and a changelog of an application that never had a group
//     (billing-rollup, left for more than seven days) and a topic that is no one's (audit-changelog, never listed).
func streams33Spec() Spec {
	s := Spec{
		Seed: 33,
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 50, RF: 3, Compact: true, Internal: true},
			{Name: "orders.v2.events", Partitions: 12, RF: 3, RateMsgsPerSec: 40, MsgBytes: 1024},
			{Name: "payments.card-auth", Partitions: 12, RF: 3, RateMsgsPerSec: 30, MsgBytes: 1024},
			{Name: streams33OldRepart, Partitions: 12, RF: 3, RateMsgsPerSec: 20, MsgBytes: 1024, Retention: 90 * 24 * time.Hour},
			{Name: "orders-enricher-orders-store-changelog", Partitions: 12, RF: 3, Compact: true, RateMsgsPerSec: 10, MsgBytes: 1024},
			{Name: streams33Dedup, Partitions: 12, RF: 3, Compact: true, RateMsgsPerSec: 10, MsgBytes: 1024},
			{Name: "orders-enricher-orders-by-customer-store-changelog", Partitions: 12, RF: 1, MinISR: 1, Compact: true, RateMsgsPerSec: 5, MsgBytes: 1024},
			{Name: "fraud-scoring-stream-scores-store-changelog", Partitions: 6, RF: 3, RateMsgsPerSec: 5, MsgBytes: 1024},
			{Name: "billing-rollup-KSTREAM-AGGREGATE-0000000003-repartition", Partitions: 6, RF: 3, Messages: 3000},
			{Name: "audit-changelog", Partitions: 3, RF: 3, Compact: true, Messages: 100},
		},
		Groups: []GroupSpec{
			{Name: streams33App, Protocol: "stream", Members: 8, Threads: 2, Hosts: 4, Host: "10.33.1.1", Behaviour: Lagging, Lag: 40,
				Topics: []string{"orders.v2.events", "payments.card-auth", streams33OldRepart}},
			{Name: "fraud-scoring-stream", Protocol: "stream", Members: 2, Behaviour: Lagging, Lag: 20,
				Topics: []string{"payments.card-auth"}},
		},
	}
	s.Script = Script{
		{12 * time.Hour, func(c *Cluster) {
			_ = c.ChangeTopology(streams33App, []string{streams33OldRepart, streams33Dedup}, []TopicSpec{
				{Name: streams33NewRepart, Partitions: 12, RF: 3, RateMsgsPerSec: 20, MsgBytes: 1024, Retention: 12 * time.Hour},
				{Name: "orders-enricher-orders-v2-store-changelog", Partitions: 12, RF: 3, Compact: true, RateMsgsPerSec: 10, MsgBytes: 1024},
				GrowingRepartition(streams33Growing, 12, 60),
			}, []string{streams33NewRepart})
		}},
		{40 * time.Hour, func(c *Cluster) { _ = c.LeaveInstance(streams33App, 1) }},
		{40*time.Hour + 10*time.Minute, func(c *Cluster) { _ = c.ResumeInstance(streams33App) }},
	}
	return s
}
