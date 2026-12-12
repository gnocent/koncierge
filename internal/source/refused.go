package source

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/kafkaclient"
)

// refusedFor is how long an object that a broker refused is left alone: asked again once an hour, not at each cycle. Every question that
// is refused is a line in the log of the broker, and a refusal by the ACLs is not something that a cycle later undoes. A person who has just
// granted the right does not wait that hour: "recheck now" (Rechecker) forgets what was refused, and the next cycle asks again.
const refusedFor = time.Hour

// Rechecker is implemented by the sources that stop asking for what a broker refused: it makes them ask again at the next cycle.
type Rechecker interface {
	RecheckRefused()
}

// refusedMemo remembers, by kind of object (a group, a topic), what a broker refused and when, and the refusal it gave. What it holds stays
// in the errors of the topology (the caller gives the remembered refusal back as if it had just come), so that the count of the objects
// refused, and the "source refused" that the health of Koncierge reads there, hold for the whole hour and do not vanish between two askings.
type refusedMemo struct {
	mu sync.Mutex
	by map[string]map[string]refusedObject
}

type refusedObject struct {
	at  time.Time
	err error
}

// held gives the refusal of an object refused less than an hour ago.
func (m *refusedMemo) held(kind, name string, now time.Time) (error, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.by[kind][name]
	if !ok || now.Sub(o.at) >= refusedFor {
		return nil, false
	}
	return o.err, true
}

// note remembers the refusals of an asking (and lets go of those that are older than the hour, whatever the object became).
func (m *refusedMemo) note(kind string, refused map[string]error, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.by == nil {
		m.by = map[string]map[string]refusedObject{}
	}
	if m.by[kind] == nil {
		m.by[kind] = map[string]refusedObject{}
	}
	for name, o := range m.by[kind] {
		if now.Sub(o.at) >= refusedFor {
			delete(m.by[kind], name)
		}
	}
	for name, err := range refused {
		m.by[kind][name] = refusedObject{at: now, err: err}
	}
}

// unnote forgets an object that is not refused any more.
func (m *refusedMemo) unnote(kind string, names ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range names {
		delete(m.by[kind], n)
	}
}

// forget lets go of everything: the next cycle asks for all of it again.
func (m *refusedMemo) forget() {
	m.mu.Lock()
	m.by = nil
	m.mu.Unlock()
}

const (
	kindGroup = "group"
	kindTopic = "topic"
)

// authorizationRefused keeps, of the errors per group, those that say that the ACLs refuse (not a coordinator that moved, not a timeout).
func authorizationRefused(errs map[string]error) map[string]error {
	var out map[string]error
	for name, err := range errs {
		if errors.Is(err, kerr.GroupAuthorizationFailed) {
			if out == nil {
				out = map[string]error{}
			}
			out[name] = err
		}
	}
	return out
}

// RecheckRefused makes the next cycle ask again for the groups and the topics that were refused.
func (k *Kafka) RecheckRefused() { k.refused.forget() }

var _ Rechecker = (*Kafka)(nil)

type memberReader func(context.Context, map[string]int32) (map[string]kafkaclient.GroupView, map[string]error, error)

// readMembers reads the members of groups with read, asking only for the groups that were not refused less than an hour ago; those that were
// come back in the refusals with the error they had. A group refused now is remembered.
func (k *Kafka) readMembers(ctx context.Context, read memberReader, groups map[string]int32) (map[string]kafkaclient.GroupView, map[string]error, error) {
	now := k.opts.Clock.Now()
	ask := make(map[string]int32, len(groups))
	var kept map[string]error
	for name, coord := range groups {
		if err, ok := k.refused.held(kindGroup, name, now); ok {
			if kept == nil {
				kept = map[string]error{}
			}
			kept[name] = err
			continue
		}
		ask[name] = coord
	}
	views, refused, err := read(ctx, ask)
	k.refused.note(kindGroup, authorizationRefused(refused), now)
	if len(kept) > 0 {
		if refused == nil {
			refused = map[string]error{}
		}
		for name, e := range kept {
			refused[name] = e
		}
	}
	return views, refused, err
}

// commitsOf reads the commits of groups, leaving out the groups that were refused less than an hour ago (their refusal is given back in the
// errors of the groups).
func (k *Kafka) commitsOf(ctx context.Context, groups []string) (kafkaclient.GroupCommits, map[string]error, error) {
	now := k.opts.Clock.Now()
	ask := make([]string, 0, len(groups))
	var kept map[string]error
	for _, name := range groups {
		if err, ok := k.refused.held(kindGroup, name, now); ok {
			if kept == nil {
				kept = map[string]error{}
			}
			kept[name] = err
			continue
		}
		ask = append(ask, name)
	}
	commits, gerrs, err := k.cl.Commits(ctx, ask)
	k.refused.note(kindGroup, authorizationRefused(gerrs), now)
	if len(kept) > 0 {
		if gerrs == nil {
			gerrs = map[string]error{}
		}
		for name, e := range kept {
			gerrs[name] = e
		}
	}
	return commits, gerrs, err
}
