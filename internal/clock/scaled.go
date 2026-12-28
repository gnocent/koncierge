package clock

import (
	"sync"
	"sync/atomic"
	"time"
)

// Scaled starts in the past and runs at factor times its base clock until it
// has caught up with it, then follows it. A simulated cluster uses it to
// replay a stretch of history in seconds at startup, and stays live after.
type Scaled struct {
	base   Clock
	origin atomic.Pointer[time.Time] // base time at creation, or at Release; nil while held
	start  time.Time                 // scaled time at creation
	factor float64

	mu  sync.RWMutex // guards origin moves done by Cap, and cap
	cap *time.Time   // the shown time never goes past it; nil: no ceiling
}

// NewScaled returns a clock that starts back behind base and catches up at
// factor times the speed of base. A factor of 1 or less never catches up, so
// it is raised to 2.
func NewScaled(base Clock, back time.Duration, factor float64) *Scaled {
	if factor <= 1 {
		factor = 2
	}
	now := base.Now()
	s := &Scaled{base: base, start: now.Add(-back), factor: factor}
	s.origin.Store(&now)
	return s
}

// Hold stops the clock at its start, where it shows the same date whatever the base clock does: what lies between the creation of the clock
// and the first thing that reads it (the opening of the other clusters, the setup of the server) is not replayed, and the first slices of
// the replay keep their 30 s. Release lets it run.
func (s *Scaled) Hold() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.origin.Store(nil)
}

// Release starts a held clock from its start, now; a clock that runs already is left as it is.
func (s *Scaled) Release() {
	now := s.base.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.origin.CompareAndSwap(nil, &now)
}

// Cap sets a ceiling: the shown time does not go past at (it never goes back either: a ceiling behind the shown time holds it where it is).
// The time spent at the ceiling is a pause of the replay: at the next Cap the origin moves on by as much, so the clock sets off again from
// the ceiling without a jump, and CaughtUp turns true only when the replay has really caught up. The ceiling never goes down. Once the
// clock has caught up with its base, Cap does nothing more.
func (s *Scaled) Cap(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.origin.Load()
	if o == nil {
		return
	}
	real := s.base.Now()
	raw := s.raw(*o, real)
	if !raw.Before(real) && s.cap == nil {
		return
	}
	if s.cap != nil {
		if raw.After(*s.cap) {
			reached := o.Add(time.Duration(float64(s.cap.Sub(s.start)) / s.factor))
			n := o.Add(real.Sub(reached))
			s.origin.Store(&n)
			o = &n
			raw = s.raw(*o, real)
		}
		if !raw.Before(real) {
			s.cap = nil
			return
		}
	}
	c := at
	if raw.After(c) && (s.cap == nil || raw.Before(*s.cap)) {
		c = raw
	}
	if s.cap == nil || c.After(*s.cap) {
		s.cap = &c
	}
}

// raw is the scaled time without its limits. The product is held at 146 years: a clock at 200,000 times its base would
// overflow a duration after thirteen hours, long after it caught up, and jump three centuries back.
func (s *Scaled) raw(o, real time.Time) time.Time {
	return s.start.Add(time.Duration(min(float64(real.Sub(o))*s.factor, 1<<62)))
}

// Now is the scaled time, never ahead of the base clock.
func (s *Scaled) Now() time.Time {
	real := s.base.Now()
	if t := s.at(real); t.Before(real) {
		return t
	}
	return real
}

// ShownAt gives the date that the scaled clock showed at a time of the base clock (never ahead of it): the inverse of RealAt. A date
// stamped by the base clock, such as an entry of the audit trail, is brought to the scaled clock of a cluster that replays its past with it.
func (s *Scaled) ShownAt(real time.Time) time.Time {
	if t := s.at(real); t.Before(real) {
		return t
	}
	return real
}

// After waits d of scaled time: d/factor on the base clock while catching
// up, d once caught up. Both times come from one reading of the base clock:
// two readings differ, and the second would always find it behind.
func (s *Scaled) After(d time.Duration) <-chan time.Time {
	if real := s.base.Now(); s.at(real).Before(real) {
		d = time.Duration(float64(d) / s.factor)
	}
	return s.base.After(d)
}

// CaughtUp says whether the clock has reached its base clock: what it replayed is over, and it follows
// the base now.
func (s *Scaled) CaughtUp() bool {
	real := s.base.Now()
	return !s.at(real).Before(real)
}

// at is the scaled time at a time of the base clock, ahead of it once caught
// up.
func (s *Scaled) at(real time.Time) time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o := s.origin.Load()
	if o == nil {
		return s.start
	}
	t := s.raw(*o, real)
	if s.cap != nil && t.After(*s.cap) {
		return *s.cap
	}
	return t
}

// RealAt gives the date, on the base clock, at which the scaled clock showed t: while it catches up, a stretch of scaled time lasted
// factor times less on the base clock; once caught up, the two are the same. A date that the scaled clock never showed (ahead of it) is
// given as it is.
func (s *Scaled) RealAt(t time.Time) time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o := s.origin.Load()
	if o == nil {
		return t
	}
	real := o.Add(time.Duration(float64(t.Sub(s.start)) / s.factor))
	if real.Before(t) {
		return t
	}
	return real
}
