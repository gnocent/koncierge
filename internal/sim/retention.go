package sim

import "time"

// retentionSpec is small's topics and groups, and the four topics of 2 partitions where a group is
// caught up by the retention at four different dates, and one that is caught up slowly (preset
// retention). It is made to be started 24 hours in the past (sim_replay: 24h): every topic has been
// written for 96 hours at 10 msgs/s (about 18,000 msgs an hour in a partition, from 0.8 to 1.2 times
// that by the weight of the partition), so that its log is full of its retention from the start, and
// the start offset of the log, which follows the end by one retention, goes on rising.
//   - export-sessions: stopped, 9,000 messages a partition behind (half an hour of production). Its
//     position stays where it is while the start of the log rises to it: the start meets it at the
//     retention minus the lag over the rate of the partition, so, 24 h after the start:
//     sessions.brutes, kept 21 h, was overrun about 3 h 30 ago (the crossing is in the window of 24 h);
//     sessions.enrichies, kept 25 h, will be in 20 to 40 min (danger); sessions.agregees, kept 28 h, in
//     about 3 h 30 (risk); sessions.archive, kept 72 h, in about two days (nothing to say);
//   - rapprochement-sessions: on sessions.rapprochees, kept 5 h 30. Two members read 8 msgs/s of the
//     10 produced, 500 messages a partition behind at the start: its position rises, but at four
//     fifths of the start, which catches it between 27 h and 28 h after the start (in about 3 h 30
//     at 24 h: risk);
//   - sessions-temps-reel: healthy. Two members, up to date, on sessions.brutes: nothing is lost.
func retentionSpec() Spec {
	s := smallSpec()
	const age = 96 * time.Hour
	s.Topics = append(s.Topics,
		TopicSpec{Name: "sessions.brutes", Partitions: 2, RF: 3, RateMsgsPerSec: 10, Retention: 21 * time.Hour, Age: age},
		TopicSpec{Name: "sessions.enrichies", Partitions: 2, RF: 3, RateMsgsPerSec: 10, Retention: 25 * time.Hour, Age: age},
		TopicSpec{Name: "sessions.agregees", Partitions: 2, RF: 3, RateMsgsPerSec: 10, Retention: 28 * time.Hour, Age: age},
		TopicSpec{Name: "sessions.archive", Partitions: 2, RF: 3, RateMsgsPerSec: 10, Retention: 72 * time.Hour, Age: age},
		TopicSpec{Name: "sessions.rapprochees", Partitions: 2, RF: 3, RateMsgsPerSec: 10, Retention: 5*time.Hour + 30*time.Minute, Age: age})
	s.Groups = append(s.Groups,
		GroupSpec{Name: "export-sessions", Behaviour: Stopped, Lag: 9000,
			Topics: []string{"sessions.brutes", "sessions.enrichies", "sessions.agregees", "sessions.archive"}},
		GroupSpec{Name: "rapprochement-sessions", Topics: []string{"sessions.rapprochees"}, Members: 2, Behaviour: Growing, RateMsgsPerSec: 8, Lag: 500},
		GroupSpec{Name: "sessions-temps-reel", Topics: []string{"sessions.brutes"}, Members: 2})
	return s
}
