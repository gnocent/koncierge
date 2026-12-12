package sim

import "time"

// The preset retard is small and what the screens of the lag show (lot B1 of the v30): a group for each slope (it rises, it
// stays, it falls), a healthy one with a small lag that stays, a burst of production, a
// slow reader, a sink of Connect (the group connect-warehouse-sink of the simulated Connect), two Streams groups (one with the
// assignor stream, one of KIP-1071), a name too long, a group close to the retention of its topic, three groups whose state
// Kafka reports is Assigning, Reconciling and one that Koncierge does not know, and one healthy near the end. The slope and the
// classes of the groups read the speeds of the collection: they are there a minute after the start (a replay gives them at once).
const (
	// RetardTopic is the topic most of the groups read, produced at 100 msg/s.
	RetardTopic = "retard.orders"
	// RetardLongGroup is the group whose name is too long for a column.
	RetardLongGroup = "analytics.customer-lifetime-value-recomputation-batch-job-eu-west-1-production-v12"
	// RetardUnknownState is the state that the group legacy-importer reports and that Koncierge does not list.
	RetardUnknownState = "Sleepy"
)

func retardSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics,
		TopicSpec{Name: RetardTopic, Partitions: 6, RF: 3, RateMsgsPerSec: 100, Messages: 400_000},
		TopicSpec{Name: "retard.ledger", Partitions: 3, RF: 3, RateMsgsPerSec: 50, Messages: 100_000},
		TopicSpec{Name: "retard.bursts", Partitions: 4, RF: 3, RateMsgsPerSec: 60, Messages: 100_000, Burst: &Burst{Every: 10 * time.Minute, Lasts: time.Minute}},
		// 3 hours of retention, the log is 3 hours old: its oldest messages go within minutes for a group that reads none.
		TopicSpec{Name: "retard.sessions", Partitions: 2, RF: 3, RateMsgsPerSec: 10, Retention: 3 * time.Hour, Age: 3 * time.Hour, Messages: 100_000},
	)
	s.Groups = append(s.Groups,
		// Rises: it reads 30 msg/s of the 50 produced (+40 %), its delay is over five minutes.
		GroupSpec{Name: "ledger-writer", Topics: []string{"retard.ledger"}, Members: 2, Behaviour: Growing, RateMsgsPerSec: 30, Lag: 6_000},
		// Stays: a lag of 18,000 messages, 3 minutes of delay, that it keeps.
		GroupSpec{Name: "search-indexer", Topics: []string{RetardTopic}, Members: 3, Behaviour: Lagging, Lag: 3_000},
		// Falls, in about half an hour: it reads 160 msg/s of the 100 produced.
		GroupSpec{Name: "reindex-nightly", Topics: []string{RetardTopic}, Members: 2, Behaviour: Draining, RateMsgsPerSec: 160, Lag: 20_000},
		// Healthy, with a small lag that stays: no class, but a slope.
		GroupSpec{Name: "pricing-feed", Topics: []string{"retard.ledger"}, Members: 1, Behaviour: Lagging, Lag: 5},
		// A topic that is written in bursts, and a group that reads less than what a burst brings.
		GroupSpec{Name: "burst-consumer", Topics: []string{"retard.bursts"}, Members: 2, Behaviour: Growing, RateMsgsPerSec: 40, Lag: 3_000},
		// Reads a third of the production.
		GroupSpec{Name: "invoice-mailer", Topics: []string{RetardTopic}, Members: 1, Behaviour: Growing, RateMsgsPerSec: 35, Lag: 4_000},
		// The group of the sink warehouse-sink of the simulated Connect (connect-<name>).
		GroupSpec{Name: "connect-warehouse-sink", Topics: []string{RetardTopic}, Members: 2, Behaviour: Growing, RateMsgsPerSec: 70, Lag: 5_000},
		// Kafka Streams: the assignor stream of the classic protocol, and a group of KIP-1071.
		GroupSpec{Name: "orders-enricher-retard", Protocol: "stream", Topics: []string{"retard.ledger"}, Members: 2, Behaviour: Growing, RateMsgsPerSec: 20, Lag: 2_000},
		GroupSpec{Name: "fraud-streams-kip1071", Type: "streams", Topics: []string{"retard.ledger"}, Members: 2, Behaviour: Lagging, Lag: 20},
		GroupSpec{Name: RetardLongGroup, Topics: []string{RetardTopic}, Members: 1, Behaviour: Growing, RateMsgsPerSec: 60, Lag: 3_000},
		// Stopped, behind by about 2 h 30 on a topic that keeps 3 hours.
		GroupSpec{Name: "session-export", Topics: []string{"retard.sessions"}, Behaviour: Stopped, Lag: 45_000},
		// The states of Kafka: Assigning and Reconciling (the consumer protocol) and a name that Koncierge does not list.
		GroupSpec{Name: "assigning-app", Topics: []string{"retard.ledger"}, Members: 1, State: "Assigning", Consumer: true},
		GroupSpec{Name: "reconciling-app", Topics: []string{"retard.ledger"}, Members: 1, State: "Reconciling", Consumer: true},
		GroupSpec{Name: "legacy-importer", Topics: []string{"retard.ledger"}, Members: 1, State: RetardUnknownState},
		// Healthy, close to the end.
		GroupSpec{Name: "notifier", Topics: []string{"retard.ledger"}, Members: 1},
	)
	return s
}
