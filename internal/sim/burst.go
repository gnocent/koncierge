package sim

import (
	"math"
	"time"
)

// Burst gives a topic a production in bursts: the messages of each period are all written at its
// start, over Lasts, then nothing until the next period. The mean rate of the topic stays its
// RateMsgsPerSec, so a burst is Every/Lasts times faster than that. The noise of the smooth
// profile is not played: the shape is the point, and it is the same on every partition.
//
// It is the production that a lag in seconds is hardest to bound on: a rate cannot date a message
// written in a burst after minutes of silence. Zero fields take the defaults.
type Burst struct {
	// Every is the period; default 10 minutes.
	Every time.Duration
	// Lasts is how long a burst lasts, at most Every; default one minute.
	Lasts time.Duration
	// StopAfter ends the production, for good, that long after the creation of the topic; zero
	// never. With Lasts equal to Every, a production that is steady and then stops.
	StopAfter time.Duration
}

const (
	defaultBurstEvery = 10 * time.Minute
	defaultBurstLasts = time.Minute
)

// burstShape is a Burst with its defaults, in seconds.
type burstShape struct {
	every, lasts, stop float64
}

func (b Burst) shape() *burstShape {
	every, lasts := b.Every, b.Lasts
	if every <= 0 {
		every = defaultBurstEvery
	}
	if lasts <= 0 {
		lasts = min(defaultBurstLasts, every)
	}
	lasts = min(lasts, every)
	return &burstShape{every: every.Seconds(), lasts: lasts.Seconds(), stop: max(b.StopAfter, 0).Seconds()}
}

// messages is the number of messages a partition of the given rate has written secs after the
// creation of its topic: rate times the periods gone, plus the share of the current burst.
func (s *burstShape) messages(secs, rate float64) int64 {
	if s.stop > 0 {
		secs = min(secs, s.stop)
	}
	periods := math.Floor(secs / s.every)
	into := math.Min((secs-periods*s.every)/s.lasts, 1)
	return int64(rate * s.every * (periods + into))
}
