package auth

import (
	"slices"
	"sync"
	"time"

	"koncierge/internal/clock"
)

// Limiter throttles login attempts: after `free` failures for a key (user
// name or client address) within `window`, the next attempts are refused
// for an exponentially growing delay (capped at `maxBlock`). A success
// clears the key.
type Limiter struct {
	clock    clock.Clock
	free     int
	window   time.Duration
	maxBlock time.Duration
	maxKeys  int // hard cap on the keys kept

	mu   sync.Mutex
	keys map[string]*attempts
}

type attempts struct {
	failures int
	first    time.Time
	until    time.Time
	// prev is the block before the last attempt counted, last the one it set: Release gives prev back.
	prev, last time.Time
}

// maxLimiterKeys bounds the memory of a limiter under a spraying attack.
const maxLimiterKeys = 100000

// NewLimiter returns a limiter with the defaults: 5 free failures in 15
// minutes, blocks from 2 s doubling up to 15 minutes.
func NewLimiter(clk clock.Clock) *Limiter {
	return &Limiter{clock: clk, free: 5, window: 15 * time.Minute, maxBlock: 15 * time.Minute, maxKeys: maxLimiterKeys, keys: map[string]*attempts{}}
}

// Allowed reports whether every key may try now; when not, it returns how
// long to wait.
func (l *Limiter) Allowed(keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	wait := l.wait(l.clock.Now(), keys)
	return wait == 0, wait
}

func (l *Limiter) wait(now time.Time, keys []string) time.Duration {
	var wait time.Duration
	for _, k := range keys {
		if a := l.keys[k]; a != nil && now.Before(a.until) {
			wait = max(wait, a.until.Sub(now))
		}
	}
	return wait
}

// Reserve is Allowed and Failure in one step: the attempt is counted before
// the password is checked, so that parallel attempts cannot exceed the free
// quota. The caller clears the keys with Success, or gives the attempt back
// with Release when no password was checked after all.
func (l *Limiter) Reserve(keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	if wait := l.wait(now, keys); wait > 0 {
		return false, wait
	}
	l.makeRoom(now, keys)
	l.fail(now, keys)
	return true, 0
}

// makeRoom keeps the table under the cap before the keys of the attempt come in:
// it purges the keys out of their window, then evicts down to 90 % of the cap the
// keys that do not block anyone (the oldest by first), and only then the blocked
// ones. The keys of the attempt are never evicted. A new key is never refused: that
// would block every first login during an attack; evicting gives the attacker back
// only a few tries per key sown, and a blocked key is the last to go.
func (l *Limiter) makeRoom(now time.Time, keys []string) {
	adding := len(keys)
	if len(l.keys)+adding <= l.maxKeys {
		return
	}
	for k, a := range l.keys {
		if now.Sub(a.first) > l.window && now.After(a.until) {
			delete(l.keys, k)
		}
	}
	// Down to 90 % of the cap, so the sort below runs once per tenth of the
	// cap sown, not on every attempt once the table is full.
	excess := len(l.keys) + adding - l.maxKeys*9/10
	if excess <= 0 {
		return
	}
	type aged struct {
		k       string
		first   time.Time
		blocked bool
	}
	all := make([]aged, 0, len(l.keys))
	for k, a := range l.keys {
		if slices.Contains(keys, k) {
			continue
		}
		all = append(all, aged{k, a.first, now.Before(a.until)})
	}
	slices.SortFunc(all, func(x, y aged) int {
		if x.blocked != y.blocked {
			if x.blocked {
				return 1
			}
			return -1
		}
		return x.first.Compare(y.first)
	})
	for _, e := range all[:min(excess, len(all))] {
		delete(l.keys, e.k)
	}
}

// Release gives back an attempt counted by Reserve.
func (l *Limiter) Release(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		a := l.keys[k]
		if a == nil {
			continue
		}
		if a.failures--; a.failures <= 0 {
			delete(l.keys, k)
		} else if a.failures < l.free {
			a.until = time.Time{}
		} else if a.until.Equal(a.last) {
			a.until = a.prev // the block of before the attempt, not the one the attempt set
		}
	}
}

// Failure records a failed attempt for every key.
func (l *Limiter) Failure(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fail(l.clock.Now(), keys)
}

func (l *Limiter) fail(now time.Time, keys []string) {
	for _, k := range keys {
		a := l.keys[k]
		if a == nil || now.Sub(a.first) > l.window {
			a = &attempts{first: now}
			l.keys[k] = a
		}
		a.failures++
		a.prev = a.until
		if over := a.failures - l.free + 1; over > 0 { // the (free+1)th attempt waits
			d := 2 * time.Second << min(over-1, 20)
			a.until = now.Add(min(d, l.maxBlock))
		}
		a.last = a.until
	}
	// Forget old entries (bounded memory under a password-spraying attack).
	if len(l.keys) > 10000 {
		for k, a := range l.keys {
			if now.Sub(a.first) > l.window && now.After(a.until) {
				delete(l.keys, k)
			}
		}
	}
}

// Success clears the keys.
func (l *Limiter) Success(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		delete(l.keys, k)
	}
}
