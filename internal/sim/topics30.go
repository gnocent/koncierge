package sim

import "time"

// Topics30LongTopic is the topic of the preset topics30 whose name has 180 characters (an overflow to see), and
// Topics30LongGroup the long name of a group that reads it.
var Topics30LongTopic = "entreprise.domaine-paiements.flux-temps-reel.transactions-interbancaires.reglements-differes." +
	"environnement-production.region-europe-ouest.version-2026-11-majeure.partition-logiques"

const Topics30LongGroup = "application-de-rapprochement-comptable-des-reglements-interbancaires-europe-ouest"

// Topics30Verdict names, for each topic of the preset topics30 that is made to show one, the verdict of its
// effective retention that it is made for (the cases 2a to 2d of the mock-up).
var Topics30Verdict = map[string]string{
	"paiements.transactions": "size",      // 1a: 7 d and 50 GiB by partition, the size decides
	"commandes.validees":     "time",      // 2a: the time decides, no limit of size
	"fraude.alertes.v2":      "not_yet",   // 2b: younger than its retention, a long way from its size
	"cartes.evenements":      "size_soon", // 2c: the size is about to decide
	"clics.web.bruts":        "size",      // 2d: 96 partitions, most of them by size
	"journal.applicatif":     "unlimited", // no limit at all
	"audit-log":              "compacted", // from small
	"documents.scannes":      "not_yet",   // messages near max.message.bytes
}

// topics30Spec is small and the topics of the screen of the configuration and of the retention of a topic (lot C2 of v30):
//   - one topic for each verdict of the effective retention (Topics30Verdict), with figures of a real cluster: the sizes
//     come from large messages (MsgBytes) and ages of days, the limits by partition from retention.bytes;
//   - clics.web.bruts has 96 partitions (the band instead of the bars);
//   - documents.scannes has messages near max.message.bytes (near_max);
//   - a topic without message (vide.sans-message);
//   - the technical topics: Streams (changelog, repartition), Connect (connect-*, whose family `connect` has nothing else),
//     MirrorMaker 2, others (_schemas), beside those of Kafka;
//   - the long names: a topic of 180 characters, a group of 80, and a list of throttled replicas.
func topics30Spec() Spec {
	s := smallSpec()
	const gib = int64(1) << 30
	day := 24 * time.Hour
	s.Topics = append(s.Topics,
		// 1a: 12 partitions of 20 GiB a day, 7 days and 50 GiB a partition: the size decides after two days and a half.
		TopicSpec{Name: "paiements.transactions", Partitions: 12, RF: 2, MinISR: 1, RateMsgsPerSec: 1958, MsgBytes: 1434, Retention: 7 * day,
			RetentionBytes: 50 * gib, SegmentBytes: gib, Age: 4 * day},
		// 2a: older than its retention, no limit of size: the start moves with time.
		TopicSpec{Name: "commandes.validees", Partitions: 6, RF: 3, RateMsgsPerSec: 200, MsgBytes: 512, Retention: 7 * day, Age: 9 * day},
		// 2b: two days and four hours old, a week of retention, 20 GiB a partition a long way off.
		TopicSpec{Name: "fraude.alertes.v2", Partitions: 6, RF: 3, RateMsgsPerSec: 100, MsgBytes: 1024, Retention: 7 * day,
			RetentionBytes: 20 * gib, SegmentBytes: gib, Age: 2*day + 4*time.Hour},
		// 2c: under its limit, but at its pace the limit comes before the three days.
		TopicSpec{Name: "cartes.evenements", Partitions: 16, RF: 3, RateMsgsPerSec: 770, MsgBytes: 900, Retention: 3 * day,
			RetentionBytes: 10 * gib, SegmentBytes: gib, Age: 2 * day},
		// 2d: 96 partitions, two days of retention, 10 GiB a partition: most of them reach the size before the time.
		TopicSpec{Name: "clics.web.bruts", Partitions: 96, RF: 3, RateMsgsPerSec: 6030, MsgBytes: 1024, Retention: 2 * day,
			RetentionBytes: 10 * gib, SegmentBytes: gib, Age: 3 * day},
		// Messages of 0.92 MiB, near the 1 MiB that Kafka accepts by default.
		TopicSpec{Name: "documents.scannes", Partitions: 6, RF: 3, RateMsgsPerSec: 3, MsgBytes: 964689, Retention: 14 * day,
			RetentionBytes: 1024 * gib, Age: time.Hour},
		// No limit at all.
		TopicSpec{Name: "journal.applicatif", Partitions: 3, RF: 3, RateMsgsPerSec: 612, MsgBytes: 512, Age: day,
			Config: map[string]string{"retention.ms": "-1", "retention.bytes": "-1"}},
		// 6c: a topic that nothing was written to.
		TopicSpec{Name: "vide.sans-message", Partitions: 3, RF: 3, Retention: 7 * day, RetentionBytes: 50 * gib},
		// 6d: the long name, and a long raw value (the replicas that are throttled).
		TopicSpec{Name: Topics30LongTopic, Partitions: 7, RF: 3, RateMsgsPerSec: 40, MsgBytes: 700, Age: day,
			Config: map[string]string{"leader.replication.throttled.replicas": "0:1,0:2,1:2,1:3,2:3,2:1,3:1,3:2,4:2,4:3,5:3,5:1,6:1,6:2"}},
		// The technical topics: Streams, Connect (the names of the example of Kafka Connect), MirrorMaker 2, others.
		TopicSpec{Name: "detection-fraude-scores-store-changelog", Partitions: 12, RF: 3, Compact: true, RateMsgsPerSec: 20, MsgBytes: 256},
		TopicSpec{Name: "detection-fraude-KSTREAM-AGGREGATE-0000000004-repartition", Partitions: 12, RF: 3, RateMsgsPerSec: 15, MsgBytes: 300, Age: day},
		TopicSpec{Name: "connect-offsets", Partitions: 25, RF: 3, Compact: true, Messages: 500},
		TopicSpec{Name: "connect-configs", Partitions: 1, RF: 3, Compact: true, Messages: 30},
		TopicSpec{Name: "connect-status", Partitions: 5, RF: 3, Compact: true, Messages: 90},
		TopicSpec{Name: "mm2-offsets.europe.internal", Partitions: 25, RF: 3, Compact: true, Messages: 200},
		TopicSpec{Name: "_schemas", Partitions: 1, RF: 3, Compact: true, Messages: 40})
	s.Groups = append(s.Groups,
		GroupSpec{Name: "entrepot-chargement", Topics: []string{"paiements.transactions"}, Behaviour: Stopped, Lag: 26_000_000},
		GroupSpec{Name: "fraude-scoring", Topics: []string{"paiements.transactions", "cartes.evenements"}, Members: 2},
		GroupSpec{Name: "reglements-batch", Topics: []string{"paiements.transactions"}},
		GroupSpec{Name: "tableau-de-bord-ventes", Topics: []string{"paiements.transactions", "commandes.validees"}},
		GroupSpec{Name: Topics30LongGroup, Topics: []string{Topics30LongTopic}, Behaviour: Lagging, Lag: 14_200_000 / 7})
	return s
}
