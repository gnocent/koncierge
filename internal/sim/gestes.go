package sim

// gestesSpec is the preset gestes (v29, lot B2a): small and the cluster of the gestures on a group. billing-sink, three
// members on three machines, reads orders (24 partitions, 218 msg/s) and orders.retry; it is up to date on all the
// partitions but the 19th, which it no longer commits (the verdict designates it, a jump or a reset fixes it, but the
// group must be stopped to write). orders-archive is stopped, behind, to run the gestures; customers is compacted, with
// customers-sync stopped on it (a jump of N offsets crosses fewer messages there); billing-aggregator, stopped, is a Kafka Streams
// application (its internal topics are named after it). B2b (v30) adds three groups: invoices-static (two members, one of them static,
// on orders.retry: the member to remove), legacy-reporting (no member ever seen: its machine scope is unknown) and history-sink, on
// orders.history of 200 partitions, of which the 41st and the 133rd are blocked (the grid of the crossing). The
// end-to-end clusters `gestes` and `gestes-accord` (web/e2e/serve.sh) are this preset, open to actions.
func gestesSpec() Spec {
	s := smallSpec()
	var topics []TopicSpec
	for _, t := range s.Topics {
		if t.Name != "orders" {
			topics = append(topics, t)
		}
	}
	s.Topics = append(topics,
		TopicSpec{Name: "orders", Partitions: 24, RF: 3, RateMsgsPerSec: 218, Messages: 1_500_000},
		TopicSpec{Name: "orders.retry", Partitions: 6, RF: 3, RateMsgsPerSec: 4, Messages: 20_000},
		TopicSpec{Name: "customers", Partitions: 3, RF: 3, Compact: true, Messages: 3_000},
		TopicSpec{Name: "orders.history", Partitions: 200, RF: 3, RateMsgsPerSec: 20, Messages: 400_000},
		// The internal topics of a Kafka Streams application, found by their names (the warning of the gestures on its group).
		TopicSpec{Name: "billing-aggregator-totals-store-changelog", Partitions: 6, RF: 3, Compact: true, Messages: 2_000},
		TopicSpec{Name: "billing-aggregator-by-customer-repartition", Partitions: 6, RF: 3, Messages: 2_000})
	s.Groups = []GroupSpec{
		{Name: "billing-sink", Topics: []string{"orders", "orders.retry"}, Members: 3, Hosts: 3, Behaviour: Lagging, Lag: 900, Frozen: []int32{19}},
		{Name: "orders-archive", Topics: []string{"orders"}, Behaviour: Stopped, Lag: 800},
		{Name: "customers-sync", Topics: []string{"customers"}, Behaviour: Stopped, Lag: 400},
		{Name: "billing-aggregator", Topics: []string{"orders.retry", "billing-aggregator-by-customer-repartition"}, Behaviour: Stopped, Lag: 300},
		{Name: "payments-svc", Topics: []string{"payments"}},
		{Name: "invoices-static", Topics: []string{"orders.retry"}, Members: 2, Hosts: 2, Instances: []string{"", "invoices-pod-2"}},
		// A second group with a static member, that no spec removes (the specs of the removal run on invoices-static).
		{Name: "invoices-pods", Topics: []string{"orders.retry"}, Members: 2, Hosts: 2, Instances: []string{"", "invoices-pod-7"}},
		{Name: "legacy-reporting", Topics: []string{"orders.retry"}, Behaviour: Stopped, Lag: 120},
		{Name: "history-sink", Topics: []string{"orders.history"}, Members: 2, Hosts: 2, Behaviour: Lagging, Lag: 900, Frozen: []int32{41, 133}},
	}
	return s
}
