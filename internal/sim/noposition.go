package sim

// NoPosition is a group whose members are present and assigned its topics, and that has never committed a position
// on them: a consumer that stays on a topic deleted and made again, whose commits the broker refuses, or one that
// never commits. Kafka sees it Stable with its members, and holds no offset for it, so Koncierge reads no lag; the
// stream of __consumer_offsets sees no commit of it either. It is for a group created so by a spec (preset
// noposition); the state is permanent, nothing makes it commit.
const NoPosition Behaviour = "no_position"

// nopositionSpec is small and a topic written to (commandes.validees.v3, 40 msg/s), read by three groups:
//   - commandes-notifications: three members assigned the topic that have no position on it (no_position): the
//     problem group_no_position once the grace of 5 minutes has passed on the clock of the collector;
//   - commandes-facturation: two members that commit, up to date, on the same topic: never told;
//   - audit-lecteur: a member assigned audit-log, which nobody writes to, with no position: a topic that is silent
//     says nothing, never told.
//
// The grace is counted on the clock of the collector, so a cluster replayed from the past (sim_replay, sim_speed)
// passes it in seconds: the e2e server starts it 15 minutes behind and replays them in 30 s.
func nopositionSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics, TopicSpec{Name: "commandes.validees.v3", Partitions: 6, RF: 3, RateMsgsPerSec: 40})
	s.Groups = append(s.Groups,
		GroupSpec{Name: "commandes-notifications", Topics: []string{"commandes.validees.v3"}, Members: 3, Behaviour: NoPosition},
		GroupSpec{Name: "commandes-facturation", Topics: []string{"commandes.validees.v3"}, Members: 2},
		GroupSpec{Name: "audit-lecteur", Topics: []string{"audit-log"}, Members: 1, Behaviour: NoPosition})
	return s
}
