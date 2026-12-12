package source

import (
	"cmp"
	"context"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"koncierge/internal/kafkaclient"
)

// Fenced is a broker that the metadata does not list and that still answers when it is reached
// directly: it runs, and the controller has set it aside (a network cut between it and the
// quorum, a disk of its metadata, an expired session). One that was stopped is lost, not fenced:
// nothing answers at its address.
type Fenced struct {
	ID int32
	// Host and Port are the last address at which the metadata listed it.
	Host string
	Port int32
	Rack string
	// Since is the date (ms) of the first reading that did not list it.
	Since int64
	// IsFenced is what DescribeCluster says of it, asked of a broker that is in the cluster: nil
	// when it could not say (Kafka 3.9 answers without the field, or the request failed). It only
	// confirms: a broker that was stopped is marked fenced the same.
	IsFenced *bool
}

// fencedAfter is how long a broker absent from the metadata must have answered the probes, with no
// failure, before it is isolated, counted from the first reading that did not list it. A broker that a
// controlled stop takes out of the metadata goes on answering ApiVersions for a few seconds (2 to 8 s at
// the bench), and one that restarts answers before the controller lists it again: neither is isolated.
// Before that delay the broker is lost, as any broker that the metadata does not list. At least two
// probes must have answered in that run, the last one after the delay.
const fencedAfter = 30 * time.Second

// probeParallel bounds the probes of one reading.
const probeParallel = 8

// probeBudget is the time that the probes of one reading have altogether: a rack that is lost (a hundred
// brokers that the metadata no longer lists, and nothing that refuses the connection) would else hold the
// reading for as many times the delay of a probe, divided by probeParallel. The brokers that were not probed
// in that time are those probed first at the next reading (the longest unprobed first), and a probe that was
// not made, or was cut by the budget, is not a probe that failed: it changes nothing of what is known.
const probeBudget = 6 * time.Second

// A broker absent from the metadata that has not answered a probe for probeQuiet is one that was
// removed for good: it is then probed once every probeSlow, and at every reading again as soon as
// it answers.
const (
	probeQuiet = time.Hour
	probeSlow  = 10 * time.Minute
)

// absent is a broker that was in the metadata and no longer is.
type absent struct {
	broker     Broker
	since      int64
	answers    int       // the probes in a row that it answered
	run        time.Time // the first of them
	lastAnswer time.Time // the last probe it answered, or the start of its absence
	probedAt   time.Time // the last probe sent to it
}

// watch is what the source keeps of the brokers between two readings. The readings are one at a
// time (Kafka.reading), so it needs no lock.
type watch struct {
	seen   map[int32]Broker // the brokers of the last reading, at their last address
	absent map[int32]*absent
}

// watchBrokers sets Fenced on a topology that has just been read: the brokers it no longer lists,
// among those of the reading before, are reached at their last address, and the ones that have answered
// every probe for fencedAfter (two at least) are isolated. It asks nothing when every broker is
// listed. A probe that fails says nothing but "not isolated", and starts the delay again: the topology
// never fails for it.
//
// A probe proves who answers, not only that something does (Reach with the identity of the broker: its
// cluster and its ID): a broker removed whose address another broker, or another cluster, has taken is not
// isolated. Only the readings of the collection probe (an action reads the topology at any time, and must
// not wait for them), within probeBudget.
//
// What a broker of the cluster says of it (DescribeCluster, version 2) counts: a broker that it does not
// list at all has been unregistered, it is not isolated; one that it marks fenced is confirmed.
func (k *Kafka) watchBrokers(ctx context.Context, t *Topology) {
	w := &k.watch
	now := k.opts.Clock.Now()
	listed := make(map[int32]bool, len(t.Brokers))
	for _, b := range t.Brokers {
		listed[b.ID] = true
		delete(w.absent, b.ID) // back: nothing left to follow
	}
	for id, b := range w.seen {
		if _, tracked := w.absent[id]; !listed[id] && !tracked {
			if w.absent == nil {
				w.absent = map[int32]*absent{}
			}
			w.absent[id] = &absent{broker: b, since: t.At, lastAnswer: now}
		}
	}
	w.seen = make(map[int32]Broker, len(t.Brokers))
	for _, b := range t.Brokers {
		w.seen[b.ID] = b
	}
	if len(w.absent) == 0 {
		return
	}
	if kafkaclient.InCycle(ctx) {
		k.probe(ctx, t, now)
	}

	var ids []int32
	for id := range w.absent {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		a := w.absent[id]
		if a.answers >= 2 && now.Sub(a.run) >= fencedAfter {
			t.Fenced = append(t.Fenced, Fenced{ID: id, Host: a.broker.Host, Port: a.broker.Port, Rack: a.broker.Rack, Since: a.since})
		}
	}
	if len(t.Fenced) == 0 {
		return
	}
	// What a broker of the cluster says of them costs one request at most (the one the cycle read to check
	// the broker that gave the metadata, when it did), and only while a broker is isolated.
	reg, ok := kafkaclient.CycleRegistry(ctx)
	if !ok {
		var err error
		if reg, err = k.cl.Registry(ctx); err != nil {
			return
		}
	}
	if !reg.Known {
		return // Kafka 3.9: no field, and a broker that is not listed is no proof
	}
	t.Fenced = slices.DeleteFunc(t.Fenced, func(f Fenced) bool {
		if slices.Contains(reg.Listed, f.ID) {
			return false
		}
		// Unregistered: it is not an isolated broker but one that has been taken out of the cluster. It is
		// lost, and the delay starts over if it answers again.
		a := w.absent[f.ID]
		a.answers, a.run = 0, time.Time{}
		return true
	})
	for i := range t.Fenced {
		is := slices.Contains(reg.Fenced, t.Fenced[i].ID)
		t.Fenced[i].IsFenced = &is
	}
}

// probe reaches the brokers that the metadata does not list, at their last address, within probeBudget, and
// notes what each answer says of them.
func (k *Kafka) probe(ctx context.Context, t *Topology, now time.Time) {
	w := &k.watch
	// A broker that has been silent for an hour is probed once every ten minutes only. The ones that were
	// probed the longest ago go first: what a budget leaves out, the next reading takes.
	var ids []int32
	for id, a := range w.absent {
		if now.Sub(a.lastAnswer) >= probeQuiet && now.Sub(a.probedAt) < probeSlow {
			continue
		}
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(x, y int32) int {
		if c := w.absent[x].probedAt.Compare(w.absent[y].probedAt); c != 0 {
			return c
		}
		return cmp.Compare(x, y)
	})
	type result struct{ done, answered bool }
	results := make([]result, len(ids))
	bctx, cancel := context.WithTimeout(ctx, cmp.Or(k.probeFor, probeBudget))
	defer cancel()
	var wg sync.WaitGroup
	gate := make(chan struct{}, probeParallel)
launch:
	for i, id := range ids {
		select {
		case gate <- struct{}{}:
		case <-bctx.Done():
			break launch
		}
		b := w.absent[id].broker
		pctx := kafkaclient.WithIdentity(bctx, kafkaclient.Identity{ClusterID: t.ClusterID, BrokerID: id})
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-gate }()
			ok := k.reach(pctx, net.JoinHostPort(b.Host, strconv.Itoa(int(b.Port))))
			// A probe that the budget cut short says nothing.
			results[i] = result{done: ok || bctx.Err() == nil, answered: ok}
		}()
	}
	wg.Wait()

	for i, id := range ids {
		if !results[i].done {
			continue
		}
		a := w.absent[id]
		a.probedAt = now
		if results[i].answered {
			if a.answers == 0 {
				a.run = now
			}
			a.answers++
			a.lastAnswer = now
		} else {
			a.answers, a.run = 0, time.Time{}
		}
	}
}
