package sim

import (
	"fmt"
	"sort"
	"time"
)

// ratePhase is the production of a partition from a date on: its end offset then, and the
// steady rate that follows (SetTopicRate). The first phase answers for all that comes after it;
// what came before it is the production the topic was made with.
type ratePhase struct {
	from time.Time
	end  int64   // the generated end offset at from
	rate float64 // msgs/s
}

// phaseAt is the phase in force at t, nil before the first.
func (p *partition) phaseAt(t time.Time) *ratePhase {
	i := sort.Search(len(p.phases), func(i int) bool { return p.phases[i].from.After(t) })
	if i == 0 {
		return nil
	}
	return &p.phases[i-1]
}

// SetTopicRate changes the production of a topic from now on, in msgs/s over all its
// partitions, which keep their share of it: 0 stops the producers. The offsets go on from where
// they stand, steadily (a burst, or the noise of the smooth profile, is not played any more),
// and the groups keep their positions at the old rate. It is the producer that stops, or
// restarts, on a topic whose history is already written, for the problem producer_silent.
func (c *Cluster) SetTopicRate(name string, rate float64) error {
	if rate < 0 {
		return fmt.Errorf("sim: topic %q: negative rate %g", name, rate)
	}
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	tp := c.byName[name]
	if tp == nil {
		return fmt.Errorf("sim: unknown topic %q", name)
	}
	now := c.now()
	for _, g := range c.groupsOf(name) {
		c.reanchor(g, now)
	}
	old := tp.rate
	for i := range tp.parts {
		p := &tp.parts[i]
		p.phases = append(p.phases, ratePhase{from: now, end: p.generatedAt(now)})
		if old > 0 {
			p.rate *= rate / old
		} else {
			p.rate = rate / float64(len(tp.parts))
		}
		p.phases[len(p.phases)-1].rate = p.rate
	}
	tp.rateSpec = rate * float64(tp.initial) / float64(len(tp.parts))
	c.recomputeRate(tp)
	return nil
}

// SilentTopicName is the topic of the preset silent that stops being written to.
const SilentTopicName = "paiements.autorisations.v2"

// silentAfter is how long the production of SilentTopicName goes on: the 7 days that the problem
// producer_silent needs to know a topic as usually written to. A cluster started a few hours more
// than that in the past (sim_replay) finds it silent for those hours.
const silentAfter = 7 * 24 * time.Hour

// silentSpec is small and a topic of 12 partitions written to at 10 msgs/s, whose producers stop
// after exactly 7 days (preset silent): started 7 days and 2 hours in the past it has been silent for
// 2 hours, past the default silence of an hour. Nothing else changes.
func silentSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics, TopicSpec{Name: SilentTopicName, Partitions: 12, RF: 3, RateMsgsPerSec: 10})
	s.Script = Script{{silentAfter, func(c *Cluster) { _ = c.SetTopicRate(SilentTopicName, 0) }}}
	return s
}
