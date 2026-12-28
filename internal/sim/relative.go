package sim

import (
	"math"
	"time"
)

// The rules that compare a measure with itself an hour or a day before (alerts.rules, vs) need a
// production that has a rhythm and a few dates where it breaks. The preset kafka4 has both: six
// topics of the families prod and web whose production follows the day (high in the afternoon, low
// at night, by the UTC hour of the simulated clock) and, at dates counted from the start of the
// cluster (the start of the replay, sim_replay), episodes that leave the rhythm: drops, peaks and a
// hole in the series of one topic. The rules themselves are declared in the configuration, not
// here: chute-production (topic.produced, vs 1d, -50 %, floor 10, match ^prod\.) and a peak rule
// (vs 1h, +100 %, match ^web\.), as web/e2e/serve.sh does for its cluster kafka4.
//
// The rate is set every rhythmStep by a script step (SetTopicRate), so that a slice of 5 minutes
// of the series has a steady rate, exactly the one of the day before: outside
// the episodes a topic is at 100 % of its reference, and the only crossings are the planned ones.

// rhythmStep is the time between two settings of the rates, the length of a slice of the series;
// every episode starts and ends on one.
const rhythmStep = 5 * time.Minute

// rhythmSpan is how far the script goes: past it a cluster that is left running keeps the last rate.
const rhythmSpan = 20 * 24 * time.Hour

// Kafka4Topic is a topic of the preset kafka4 whose production has the rhythm of the day.
type Kafka4Topic struct {
	Name       string
	Partitions int
	// Peak is the rate at the top of the day, in msgs/s; the night is at a third of it.
	Peak float64
}

// Kafka4Topics are the topics of the rhythm. prod.audit stays under the 10 msgs/s of the floor of
// chute-production: its drop is one that the rule ignores. prod.referentiel is the topic of the hole.
var Kafka4Topics = []Kafka4Topic{
	{"prod.commandes", 6, 90},
	{"prod.paiements", 6, 60},
	{"prod.stocks", 3, 40},
	{"prod.referentiel", 3, 36},
	{"prod.audit", 1, 8},
	{"web.pages", 6, 120},
}

// Kafka4Episode is a planned break of the rhythm of a topic: its production is Factor times what
// the rhythm gives, from From to To, both counted from the start of the cluster.
type Kafka4Episode struct {
	Kind   string // "drop" (Factor under 0.5) or "peak"
	Topic  string
	From   time.Duration
	To     time.Duration
	Factor float64
}

// Kafka4Episodes are the episodes of the preset, in date order. The first ones fall in the first
// three days (the replay of the test server); the others only in a replay of 15 days (360h).
//   - 30h and 46h: two drops of an hour of a topic of prod, against the day before. The test server reads its history up to 5 min 38 s apart,
//     so that one slice of 5 minutes in eight is empty: a drop of 20 minutes rang or not by the minute at which the server started;
//   - 40h: a peak of web.pages, four times the rate for 40 minutes, against the hour before;
//   - 52h: a drop of prod.audit, whose reference is under the floor: the rule ignores it;
//   - 66h to 78h: prod.stocks falls to a fifth for half a day (a producer that is down): it is
//     still crossing at the end of a replay of 72 h, and for the six hours that follow;
//   - 130h, 200h and 250h: a drop, a peak and a drop again, for the 15 days;
//   - 355h to 370h: a drop of prod.paiements that is still going on at the end of a replay of 15 days
//     (360h), so that the demo has a relative rule crossed now.
//
// Only the drops of prod are crossings of chute-production, and only the peaks of web are
// crossings of the peak rule. A day after an episode the same hour is compared with it, which can
// only make a rise for the drops of prod, and a fall for the peaks of web: no crossing either.
var Kafka4Episodes = []Kafka4Episode{
	{"drop", "prod.commandes", 30 * time.Hour, 31 * time.Hour, 0.2},
	{"peak", "web.pages", 40 * time.Hour, 40*time.Hour + 40*time.Minute, 4},
	{"drop", "prod.paiements", 46 * time.Hour, 47 * time.Hour, 0.25},
	{"drop", "prod.audit", 52 * time.Hour, 52*time.Hour + 30*time.Minute, 0.2},
	{"drop", "prod.stocks", 66 * time.Hour, 78 * time.Hour, 0.2},
	{"drop", "prod.commandes", 130 * time.Hour, 131 * time.Hour, 0.3},
	{"peak", "web.pages", 200 * time.Hour, 200*time.Hour + 30*time.Minute, 3},
	{"drop", "prod.paiements", 250 * time.Hour, 251 * time.Hour, 0.1},
	{"drop", "prod.paiements", 355 * time.Hour, 370 * time.Hour, 0.2},
}

// Kafka4Gap is the hole in the series of a topic. The simulator cannot silence the collection
// without taking every broker down, so the topic is deleted and made again half an hour later, from
// zero: its series has nothing for the time it is away, nor for the slice that follows (a rate
// needs the slice before it). A day later, at 68h, the rules have no reference for it: in a replay of
// 72 hours that is in the last day, which a curve of 24 hours shows.
var Kafka4Gap = struct {
	Topic    string
	From, To time.Duration
}{"prod.referentiel", 44 * time.Hour, 44*time.Hour + 30*time.Minute}

// kafka4Shape is the share of its peak a topic is written at, at a time of the UTC day: 1 at
// 14:00, a third at 02:00, a smooth curve between (an hour changes it by 14 % at most).
func kafka4Shape(t time.Time) float64 {
	h := float64(t.Hour()) + float64(t.Minute())/60
	return 2.0/3 + 1.0/3*math.Cos(2*math.Pi*(h-14)/24)
}

// Kafka4Rate is the rate in msgs/s that the preset gives a topic at a date, `after` being the time
// since the start of the cluster; false for a topic that is not one of the rhythm.
func Kafka4Rate(topic string, t time.Time, after time.Duration) (float64, bool) {
	for _, kt := range Kafka4Topics {
		if kt.Name != topic {
			continue
		}
		rate := kt.Peak * kafka4Shape(t)
		for _, e := range Kafka4Episodes {
			if e.Topic == topic && after >= e.From && after < e.To {
				rate *= e.Factor
			}
		}
		return rate, true
	}
	return 0, false
}

// kafka4Rules gives the preset kafka4 the topics of the rhythm and the script that plays it: the
// rates, the episodes and the hole.
func kafka4Rules(s *Spec) {
	for _, kt := range Kafka4Topics {
		s.Topics = append(s.Topics, TopicSpec{Name: kt.Name, Partitions: kt.Partitions, RF: 3, RateMsgsPerSec: kt.Peak * 2 / 3})
	}
	for after := time.Duration(0); after <= rhythmSpan; after += rhythmStep {
		s.Script = append(s.Script, Step{after, func(c *Cluster) {
			now := c.stepTime()
			for _, kt := range Kafka4Topics {
				rate, _ := Kafka4Rate(kt.Name, now, after)
				_ = c.SetTopicRate(kt.Name, rate) // the topic of the hole is away for half an hour
			}
		}})
	}
	s.Script = append(s.Script,
		Step{Kafka4Gap.From, func(c *Cluster) { _ = c.DeleteTopic(Kafka4Gap.Topic) }},
		Step{Kafka4Gap.To, func(c *Cluster) {
			rate, _ := Kafka4Rate(Kafka4Gap.Topic, c.stepTime(), Kafka4Gap.To)
			for _, kt := range Kafka4Topics {
				if kt.Name == Kafka4Gap.Topic {
					_ = c.CreateTopic(TopicSpec{Name: kt.Name, Partitions: kt.Partitions, RF: 3, RateMsgsPerSec: rate})
				}
			}
		}})
}

// stepTime is the date of the script step being played.
func (c *Cluster) stepTime() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now()
}
