package sim

import "time"

// Split31Day is one topic of the preset split31 with what a day of production of it is: the mean rate over the 24 hours that the
// seed of the end-to-end tests writes in the history before the server starts (web/e2e/seed), and the weights of its partitions.
type Split31Day struct {
	Topic string
	// Rate is the messages written per second over the day, all the partitions together.
	Rate float64
	// Weights are the shares of the partitions (nil: equal).
	Weights []float64
}

// Split31Long is the topic of the preset split31 whose name is long (an overflow to see).
const Split31Long = "entreprise.domaine-paiements.flux-temps-reel.transactions-interbancaires.reglements-differes.region-europe-ouest"

// Split31Plan lists the topics that the preset makes to show a verdict, with the figures of their day. The sim writes at the rate of
// its topic, and the seed writes the same rate in the series, so that the day's mean (writeRates) is what the preset says.
func Split31Plan() []Split31Day {
	return []Split31Day{
		{Topic: "clics.web", Rate: 8000, Weights: []float64{1, 1, 1, 1, 1, 3}},
		{Topic: "audit.connexions", Rate: 3},
		{Topic: "commandes.validees", Rate: 2410, Weights: []float64{6, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}},
		{Topic: "rapprochement.lots", Rate: 420},
		{Topic: "fraude.alertes", Rate: 5200},
		{Topic: "profils.clients", Rate: 90},
		{Topic: "profils.evenements", Rate: 60},
		{Topic: "referentiel.agences", Rate: 1},
		{Topic: "correct.equilibre", Rate: 600},
		{Topic: "hors-regle.demandes", Rate: 120},
		{Topic: "gros.volume", Rate: 400},
		{Topic: Split31Long, Rate: 30},
	}
}

// split31Spec is small and the topics of the screens of the distribution and of the number of partitions (lot C3a of v31), 12 brokers in 3 racks:
//   - clics.web: 6 partitions, one heavier, a group of 6 members whose lag grows (under partitioned, three terms of the proposal);
//   - audit.connexions: 240 partitions that carry almost nothing (over partitioned, a copy to 12);
//   - commandes.validees: 12 partitions and one of them six times the others (a skew over x4);
//   - rapprochement.lots: 48 partitions held by four brokers (concentrated);
//   - fraude.alertes: one partition that carries 5,200 msg/s (the warning of the single partition);
//   - profils.clients and profils.evenements: compacted, and read together by a Kafka Streams group (co-partitioned) of as many members
//     as partitions whose lag grows (under partitioned: the rate in bytes cannot be judged, a compacted topic has no mean size);
//   - referentiel.agences: compacted, one message a second;
//   - hors-regle.demandes: three replicas in the same rack (the rule of the racks is not kept);
//   - correct.equilibre: 12 partitions evenly loaded (fine);
//   - gros.volume: 400 partitions (the band instead of the bars);
//   - the long name;
//   - a group that assigns its partitions itself (assign()) and has a position on only two of the six partitions it reads, and a group
//     that the account may not describe.
func split31Spec() Spec {
	s := smallSpec()
	const mib = int64(1) << 20
	day := 24 * time.Hour
	heldByFour := make([][]int32, 48)
	for i := range heldByFour {
		heldByFour[i] = []int32{int32(i%4) + 1, int32((i+1)%4) + 1, int32((i+2)%4) + 1}
	}
	sameRack := [][]int32{{1, 2, 3}, {2, 3, 4}, {3, 4, 1}}
	plan := map[string]Split31Day{}
	for _, d := range Split31Plan() {
		plan[d.Topic] = d
	}
	topic := func(name string, n, rf int, bytes int64, ts TopicSpec) TopicSpec {
		d := plan[name]
		ts.Name, ts.Partitions, ts.RF, ts.MsgBytes, ts.RateMsgsPerSec, ts.Weights, ts.Age = name, n, rf, bytes, d.Rate, d.Weights, 3*day
		if ts.Messages == 0 {
			ts.Messages = int64(d.Rate * 3 * 24 * 3600)
		}
		return ts
	}
	s.Topics = append(s.Topics,
		topic("clics.web", 6, 3, 1024*2, TopicSpec{Messages: 50_000_000}),
		topic("audit.connexions", 240, 3, 512, TopicSpec{Messages: 2_000_000}),
		topic("commandes.validees", 12, 3, 4096, TopicSpec{Messages: 120_000_000}),
		topic("rapprochement.lots", 48, 3, 2048, TopicSpec{Assignment: heldByFour, Messages: 40_000_000}),
		topic("fraude.alertes", 1, 3, 4096, TopicSpec{Messages: 30_000_000}),
		topic("profils.clients", 8, 3, 512, TopicSpec{Compact: true, Messages: 5_000_000}),
		topic("profils.evenements", 8, 3, 512, TopicSpec{Compact: true, Messages: 5_000_000}),
		topic("referentiel.agences", 3, 3, 256, TopicSpec{Compact: true, Messages: 20_000}),
		topic("correct.equilibre", 12, 3, 1024, TopicSpec{Messages: 20_000_000}),
		topic("hors-regle.demandes", 3, 3, 1024, TopicSpec{Assignment: sameRack, Messages: 4_000_000}),
		topic("gros.volume", 400, 3, 1024, TopicSpec{Messages: 50_000_000}),
		topic(Split31Long, 7, 3, 700, TopicSpec{Messages: 2_000_000}))
	_ = mib
	s.Groups = append(s.Groups,
		GroupSpec{Name: "clics-agregation", Topics: []string{"clics.web"}, Members: 6, Behaviour: Growing, RateMsgsPerSec: 4000, Lag: 40_000},
		GroupSpec{Name: "audit-lecteur", Topics: []string{"audit.connexions"}, Members: 4},
		GroupSpec{Name: "rapprochement-appli", Topics: []string{"rapprochement.lots"}, Members: 3},
		GroupSpec{Name: "profils-jointure", Topics: []string{"profils.clients", "profils.evenements"}, Members: 8, Protocol: "stream", Behaviour: Growing, RateMsgsPerSec: 40, Lag: 5_000},
		GroupSpec{Name: "flink-manuel", Topics: []string{"correct.equilibre"}, Manual: true, Frozen: []int32{2, 3, 4, 5, 6, 7, 8, 9, 10, 11}},
		GroupSpec{Name: "fraude-refuse", Topics: []string{"fraude.alertes"}, Members: 2},
		GroupSpec{Name: "lecteur-long", Topics: []string{Split31Long}, Members: 2})
	s.RefusedGroups = []string{"fraude-refuse"}
	return s
}
