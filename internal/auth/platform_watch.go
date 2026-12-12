package auth

import (
	"sync"
	"time"

	"koncierge/internal/clock"
)

// The refusals of people by a platform access, remembered for the brakes (see ResolvePlatform):
//   - per couple (access, person): a person who is refused again and again (an employee in no group
//     who keeps asking the shared agent) is answered 429 for herself alone. Her refusals cost nothing
//     more and tell an attacker nothing more (the answer of the directory is kept, see person), and the
//     other people go on being served;
//   - per access: the number of DISTINCT people refused is what an enumeration looks like. Past
//     platformEnumerationPeople of them within platformEnumerationWindow an episode starts (one line
//     of the audit trail), and for its delay only the people not yet known as authorized are braked:
//     one who was served lately (see knownAuthorized) is never braked by the refusals of others.
//
// 30 people in 10 minutes: a company has few people who are refused and ask the agent within the same
// ten minutes (and each of them is told so by the screen, not by retrying with other names), while an
// enumeration tries names by the hundred; at about 3 new names a minute a stolen secret still learns
// at most a few hundred names a day, every one in the audit trail (platform.refused_person).
// The price of a false alarm is small and short: the people who are new to the agent are answered 429
// for a minute at first (doubling while the episode goes on, up to platformBrakeMax).
const (
	// platformPersonRefusals refusals of one person in platformPersonWindow start her brake, like the
	// one of the logins: from 2 seconds, doubling at each further refusal, up to platformBrakeMax.
	platformPersonRefusals = 10
	platformPersonWindow   = time.Minute

	platformEnumerationPeople = 30
	platformEnumerationWindow = 10 * time.Minute
	platformEnumerationDelay  = time.Minute

	// maxRefusedPerAccess bounds what is remembered per access (the names come from a client), well
	// above platformEnumerationPeople: an access that has so many is in an episode, whose brake does
	// not need the names it could not keep.
	maxRefusedPerAccess = 512
)

type platformWatch struct {
	clock    clock.Clock
	mu       sync.Mutex
	accesses map[string]*accessWatch
}

type accessWatch struct {
	people map[string]*refusedPerson
	// until is the end of the delay of the episode that brakes the unknown people; strikes counts
	// the delays of this episode (it is over when fewer than platformEnumerationPeople remain).
	until   time.Time
	strikes int
}

type refusedPerson struct {
	first, last, until time.Time
	count, strikes     int
}

func newPlatformWatch(clk clock.Clock) *platformWatch {
	return &platformWatch{clock: clk, accesses: map[string]*accessWatch{}}
}

// personBraked says whether the person is braked for herself.
func (w *platformWatch) personBraked(access, person string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if a := w.accesses[access]; a != nil {
		if p := a.people[person]; p != nil {
			return w.clock.Now().Before(p.until)
		}
	}
	return false
}

// enumerating says whether an episode of enumeration is braking the unknown people of the access.
func (w *platformWatch) enumerating(access string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.accesses[access]
	return a != nil && w.clock.Now().Before(a.until)
}

// refused records the refusal of a person (not one of a directory that did not answer). It returns
// the number of distinct people refused lately, and whether this refusal starts an episode.
func (w *platformWatch) refused(access, person string) (people int, started bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.clock.Now()
	a := w.accesses[access]
	if a == nil {
		a = &accessWatch{people: map[string]*refusedPerson{}}
		w.accesses[access] = a
	}
	for k, p := range a.people { // what is left is what is recent: a brake never outlasts the window
		if now.Sub(p.last) >= platformEnumerationWindow {
			delete(a.people, k)
		}
	}
	p := a.people[person]
	if p == nil {
		p = &refusedPerson{first: now}
		if len(a.people) < maxRefusedPerAccess {
			a.people[person] = p
		}
	}
	p.last = now
	if now.Sub(p.first) > platformPersonWindow && !now.Before(p.until) {
		p.first, p.count = now, 0
	}
	if p.count++; p.count >= platformPersonRefusals {
		p.strikes++
		p.until = now.Add(min(2*time.Second<<min(p.strikes-1, 20), platformBrakeMax))
	}
	people = len(a.people)
	if people < platformEnumerationPeople {
		a.strikes = 0
		return people, false
	}
	if now.Before(a.until) {
		return people, false
	}
	a.strikes++
	a.until = now.Add(min(platformEnumerationDelay<<min(a.strikes-1, 20), platformBrakeMax))
	return people, a.strikes == 1
}
