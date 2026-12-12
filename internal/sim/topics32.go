package sim

import "time"

// Topics32Future is the topic of the preset topics32 whose partition 3 holds a message dated in 2031, and Topics32Denied the one that the
// account of Koncierge may not describe.
const (
	Topics32Future = "paiements.transactions"
	Topics32Denied = "rh.paie"
	// Topics32Undescribable is the one that the account may no longer describe (Describe lost: A10b of v34).
	Topics32Undescribable = "compta.restreint"
)

// topics32Spec is small and the topics of the screens of the largest timestamp (lot C3b of v32):
//   - paiements.transactions: 6 partitions, the third holds a message dated four years ahead; no limit of advance (message.timestamp.after.max.ms
//     as Kafka 3.9 has it), a retention of 7 days;
//   - capteurs.iot: 8 partitions, the first and the last hold a message dated twelve years ahead (two partitions held);
//   - referentiel.compact: compacted only, a message in the future that holds nothing back (not reported);
//   - archive-2023 and journal.audit: nothing written for months, a retention longer than their age (the default of 7 days would empty them), the last timestamp is all that is known (the clock of the producer, then the one
//     of the broker, LogAppendTime); essais.vide: never written;
//   - ventes.limite: the limit of an hour is already set, the last message is older than it;
//   - rh.paie: the right Describe is refused, no partition answers.
func topics32Spec() Spec {
	s := smallSpec()
	const day = 24 * time.Hour
	const year = 365 * day
	all := func(n int, sh NewestShape) map[int]NewestShape {
		m := map[int]NewestShape{}
		for i := range n {
			m[i] = sh
		}
		return m
	}
	s.Topics = append(s.Topics,
		TopicSpec{Name: Topics32Future, Partitions: 6, RF: 3, MsgBytes: 1024, RateMsgsPerSec: 120, Age: 20 * day, Messages: 120 * 20 * 86400,
			Retention: 7 * day, RetentionBytes: 48 << 30, Newest: map[int]NewestShape{3: {Ahead: 4 * year}}, Batches: map[int]BatchShape{2: {Denied: true}}},
		TopicSpec{Name: "capteurs.iot", Partitions: 8, RF: 3, MsgBytes: 256, RateMsgsPerSec: 300, Age: 20 * day, Messages: 300 * 20 * 86400,
			Newest:  map[int]NewestShape{0: {Ahead: 12 * year}, 7: {Ahead: 12 * year}},
			Batches: map[int]BatchShape{0: {PerBatch: 1}, 1: {PerBatch: 5}, 2: {PerBatch: 150}}},
		TopicSpec{Name: "referentiel.compact", Partitions: 3, RF: 3, MsgBytes: 512, RateMsgsPerSec: 1, Age: 3 * day, Messages: 10_000, Compact: true,
			Newest: map[int]NewestShape{1: {Ahead: 6 * year}}},
		TopicSpec{Name: "archive-2023", Partitions: 4, RF: 3, MsgBytes: 512, Age: 400 * day, Messages: 800_000, Retention: 2 * year, Newest: all(4, NewestShape{Ahead: -270 * day})},
		TopicSpec{Name: "journal.audit", Partitions: 4, RF: 3, MsgBytes: 512, Age: 90 * day, Messages: 200_000, Retention: year,
			Config: map[string]string{"message.timestamp.type": "LogAppendTime"}, Newest: all(4, NewestShape{Ahead: -50 * day})},
		TopicSpec{Name: "essais.vide", Partitions: 2, RF: 3},
		TopicSpec{Name: "ventes.limite", Partitions: 3, RF: 3, MsgBytes: 512, RateMsgsPerSec: 5, Age: 20 * day, Messages: 5 * 20 * 86400,
			Config: map[string]string{"message.timestamp.after.max.ms": "3600000"}, Newest: map[int]NewestShape{0: {Ahead: -2 * day}}},
		TopicSpec{Name: Topics32Denied, Partitions: 3, RF: 3, MsgBytes: 512, RateMsgsPerSec: 1, Age: 3 * day, Messages: 20_000, Newest: all(3, NewestShape{Denied: true})},
		TopicSpec{Name: Topics32Undescribable, Partitions: 2, RF: 3, MsgBytes: 512, RateMsgsPerSec: 1, Age: 3 * day, Messages: 5_000, Undescribable: true})
	return s
}
