package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// growthEvery is what the two ends of a growth are rounded down to: the sizes are a point an hour, so a live screen reads no series
// at each refresh.
const (
	growthEvery = 15 * time.Minute
	growthKept  = 8
	// replicaTopLimit bounds top=.
	replicaTopLimit = 20
)

// sharedMemo keeps the last reads by key. The lock covers the lookup only: a key is read once, by the first who asks, the others of
// the same key wait for it, and the other keys do not.
type sharedMemo[K comparable, V any] struct {
	mu      sync.Mutex
	entries []*sharedEntry[K, V] // the oldest first
	reads   int
}

type sharedEntry[K comparable, V any] struct {
	key   K
	done  chan struct{}
	value V
	err   error
}

// get gives the value of key, kept among kept at most; a read that fails is not kept. The read outlives the request that started it.
func (m *sharedMemo[K, V]) get(ctx context.Context, key K, kept int, read func(context.Context) (V, error)) (V, error) {
	m.mu.Lock()
	i := slices.IndexFunc(m.entries, func(e *sharedEntry[K, V]) bool { return e.key == key })
	if i >= 0 {
		e := m.entries[i]
		m.mu.Unlock()
		select {
		case <-e.done:
			return e.value, e.err
		case <-ctx.Done():
			var zero V
			return zero, ctx.Err()
		}
	}
	m.reads++
	e := &sharedEntry[K, V]{key: key, done: make(chan struct{})}
	if len(m.entries) >= kept {
		m.entries = slices.Delete(m.entries, 0, len(m.entries)-kept+1)
	}
	m.entries = append(m.entries, e)
	m.mu.Unlock()
	e.value, e.err = read(context.WithoutCancel(ctx))
	if e.err != nil {
		m.mu.Lock()
		m.entries = slices.DeleteFunc(m.entries, func(x *sharedEntry[K, V]) bool { return x == e })
		m.mu.Unlock()
	}
	close(e.done)
	return e.value, e.err
}

// memoKept is the bound of the memos of the tab: a read a broker.
func (c *Cluster) memoKept() int {
	if l := c.coll.Latest(); l.Topology != nil {
		return max(growthKept, len(l.Topology.Brokers))
	}
	return growthKept
}

type lateKey struct {
	broker int32
	at     int64
	keys   string
}

type growthKey struct {
	broker    int32
	then, now int64
}

// comparison is a broker against an earlier date: before and growth are nil when no capture holds that date.
type comparison struct {
	oldest int64
	before map[source.PartitionRef]bool // true: led then
	now    int64                        // the date of the end of the growth, rounded down
	growth map[source.PartitionRef]int64
	gone   map[source.PartitionRef]int64 // the size then of the replicas held then and no longer
	topics map[string]topicWeight
}

// topicWeight is what a broker held of a topic then and holds now; unknown when a size is missing at either date.
type topicWeight struct {
	before, now int64
	unknown     bool
}

// comparisonOf compares broker id in topo, at the date now, with the date then (ms). exact says that then was asked as such, not
// deduced from now.
func (c *Cluster) comparisonOf(ctx context.Context, topo *source.Topology, id int32, then, now int64, exact bool) (comparison, error) {
	q := growthEvery.Milliseconds()
	key := growthKey{id, then, now - now%q}
	if !exact {
		key.then = then - then%q
	}
	return c.replicaGrowth.get(ctx, key, c.memoKept(), func(ctx context.Context) (comparison, error) {
		return c.compare(ctx, topo, id, then, key)
	})
}

// compare reads the history for comparisonOf.
func (c *Cluster) compare(ctx context.Context, topo *source.Topology, id int32, then int64, key growthKey) (comparison, error) {
	out := comparison{now: key.now}
	old, _, err := c.hist.StateAt(ctx, then)
	if err != nil {
		return out, err
	}
	if old == nil {
		if out.oldest, err = c.hist.FirstCapture(ctx); err != nil {
			return out, err
		}
	} else {
		out.before, out.growth = map[source.PartitionRef]bool{}, map[source.PartitionRef]int64{}
		for i := range old.Topics {
			for _, p := range old.Topics[i].Partitions {
				if slices.Contains(p.Replicas, id) {
					out.before[source.PartitionRef{Topic: old.Topics[i].Name, Partition: p.ID}] = p.Leader == id
				}
			}
		}
		// Both ends are estimated alike, each shared by the replicas of its date: never an exact size minus an estimate.
		sizeNow, err := c.estimatedSizes(ctx, topo, id, key.now)
		if err != nil {
			return out, err
		}
		held := map[source.PartitionRef]bool{}
		for i := range topo.Topics {
			for _, p := range topo.Topics[i].Partitions {
				if slices.Contains(p.Replicas, id) {
					held[source.PartitionRef{Topic: topo.Topics[i].Name, Partition: p.ID}] = true
				}
			}
		}
		sizeThen, err := c.sizesAt(ctx, old, key.then, func(ref source.PartitionRef, p *source.Partition) bool {
			return held[ref] || slices.Contains(p.Replicas, id)
		})
		if err != nil {
			return out, err
		}
		moving := map[source.PartitionRef]bool{}
		for _, t := range []*source.Topology{old, topo} {
			for i := range t.Topics {
				for _, p := range t.Topics[i].Partitions {
					if len(p.Adding)+len(p.Removing) > 0 {
						moving[source.PartitionRef{Topic: t.Topics[i].Name, Partition: p.ID}] = true
					}
				}
			}
		}
		out.gone = map[source.PartitionRef]int64{}
		_, left := diag.ReplicaChanges(old, topo)
		for _, ref := range left[id] {
			if b, known, _ := sizeThen(ref.Topic, ref.Partition); known {
				out.gone[ref] = b
			}
		}
		for ref := range held {
			a, known, _ := sizeNow(ref.Topic, ref.Partition)
			b, knownThen, _ := sizeThen(ref.Topic, ref.Partition)
			if known && knownThen && !moving[ref] {
				out.growth[ref] = a - b
			}
		}
		out.topics = map[string]topicWeight{}
		for ref := range held {
			w := out.topics[ref.Topic]
			b, known, _ := sizeNow(ref.Topic, ref.Partition)
			w.now, w.unknown = w.now+b, w.unknown || !known
			out.topics[ref.Topic] = w
		}
		for ref := range out.before {
			w := out.topics[ref.Topic]
			b, known, _ := sizeThen(ref.Topic, ref.Partition)
			w.before, w.unknown = w.before+b, w.unknown || !known
			out.topics[ref.Topic] = w
		}
	}
	return out, nil
}

// The tab Replicas of a broker, in one answer. Read from what the collection kept, never from the cluster.

func registerBrokerReplicas(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}/replicas", api.Reader, h.brokerReplicas)
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}/replicas/time", api.Reader, h.brokerReplicasTime)
}

type brokerReplicasOut struct {
	At    int64  `json:"at"`
	Live  bool   `json:"live"`
	State string `json:"state"`
	Since int64  `json:"since,omitempty"`
	// Disk and Groups are absent when not known; Groups is live only.
	Disk   *diag.ReplicaDisk `json:"disk,omitempty"`
	Groups *int              `json:"groups,omitempty"`
	// Then is the date compared to; ThenMissing says that no capture holds it, and OldestAt is then the oldest capture kept.
	Then        int64 `json:"then"`
	ThenMissing bool  `json:"then_missing,omitempty"`
	OldestAt    int64 `json:"oldest_at,omitempty"`
	// Estimated speaks of the sizes only: deduced from the size of the partitions, not read in the directories.
	Estimated bool `json:"estimated"`
	// Whole, under dir only, is the summary of the whole broker: a stop takes all of it.
	Whole *diag.ReplicaSummary `json:"whole,omitempty"`
	// BeforeMissing: the broker is gone and what it held before is not found; the list is the one of today, without roles.
	BeforeMissing bool `json:"before_missing,omitempty"`
	diag.ReplicaSet
}

func (h *handlers) brokerReplicas(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	id := int32(n)
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	q := r.URL.Query()
	dir := q.Get("dir")
	if dir != "" && !v.Live {
		h.s.Fail(w, r, api.BadRequest("dir is read in the last reading only: the history keeps no directory of a replica"))
		return
	}
	cmpName := cmp.Or(q.Get("cmp"), "day")
	if insideCompare[cmpName] == 0 {
		h.s.Fail(w, r, api.BadRequest("cmp must be hour, day or week"))
		return
	}
	then, exact := v.At-insideCompare[cmpName].Milliseconds(), false
	// A date of its own (then=, ms) replaces the one of cmp: the oldest capture, offered when none holds the date.
	if raw := q.Get("then"); raw != "" {
		ms, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || ms <= 0 || ms >= v.At {
			h.s.Fail(w, r, api.BadRequest("then must be a date in milliseconds before the view"))
			return
		}
		then, exact = ms, true
	}
	unit := q.Get("unit")
	if unit != "" && unit != "bytes" {
		h.s.Fail(w, r, api.BadRequest("unit must be bytes"))
		return
	}
	top, err := api.IntParam(r, "top", 0, 1, replicaTopLimit)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	topBy, known := map[string]string{"": "", "rate": diag.ByProduced, "size": diag.ByDisk}[q.Get("by")]
	if !known {
		h.s.Fail(w, r, api.BadRequest("by must be rate or size"))
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	absent, found := diag.BrokerPresence(in, id)
	if !found {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	var staleSince int64
	if !absent {
		staleSince = in.Stale[id].Since
	}
	fenced := v.Topology.Broker(id) == nil && slices.ContainsFunc(v.Topology.Fenced, func(f source.Fenced) bool { return f.ID == id })
	st, err := c.brokerStateOf(r.Context(), v, id, absent, fenced, staleSince)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	src := diag.ReplicaSources{Family: model.NewFamilies(c.Cfg.Families).Topic, Absent: absent, Top: top, TopBy: topBy}
	// The sizes are those of the directories at the last reading, deduced from the partitions otherwise: at a past date, and for a
	// broker that is gone, as they were when it left.
	sized, sizedAt, estimated := v.Topology, v.At, !v.Live
	if absent {
		estimated = true
		if st.since > 0 {
			if src.Prior, _, err = c.hist.StateAt(r.Context(), st.since-beforeDeparture); err != nil {
				h.s.Fail(w, r, err)
				return
			}
			if src.Prior != nil {
				sized, sizedAt = src.Prior, st.since-beforeDeparture
			}
		}
	}
	switch {
	case estimated:
		if src.Size, err = c.estimatedSizes(r.Context(), sized, id, sizedAt); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	case len(v.Topology.ReplicaSizes) > 0:
		src.Size = exactSizes(v.Topology, id)
		src.Dir = dirsOf(v.Topology, id)
	}
	if v.Live {
		src.Rate = v.Snapshot.Rate
	} else {
		rates, err := h.ratesOf(r.Context(), c, heldKeys(sized, id), v.At)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		src.Rate = func(topic string, p int32) (float64, bool) {
			x, ok := rates[source.PartitionKey(topic, p)]
			return x, ok
		}
	}
	if unit == "bytes" {
		src.Rate = c.inBytes(src.Rate)
		src.RateFloor = func(topic string) float64 {
			mean, _ := c.coll.PerMsg(topic)
			return mean
		}
	}
	if dir != "" {
		var known bool
		if src.Only, known = diag.ReplicasInDir(v.Topology, id, dir); !known {
			h.s.Fail(w, r, api.BadRequest("dir is not a log directory of the broker"))
			return
		}
	}
	// A broker that is gone holds nothing to compare.
	var past comparison
	if !absent {
		if past, err = c.comparisonOf(r.Context(), v.Topology, id, then, v.At, exact); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	if past.before != nil {
		src.Before = past.before
		src.GoneSize = func(topic string, p int32) (int64, bool) {
			n, ok := past.gone[source.PartitionRef{Topic: topic, Partition: p}]
			return n, ok
		}
		src.Growth = func(topic string, p int32) (int64, bool) {
			n, ok := past.growth[source.PartitionRef{Topic: topic, Partition: p}]
			return n, ok
		}
	}
	set, _ := diag.BrokerReplicas(in, id, src)
	var whole *diag.ReplicaSummary
	if dir != "" {
		all := src
		all.Only = nil
		full, _ := diag.BrokerReplicas(in, id, all)
		whole = &full.Summary
	} else {
		for i := range set.Topics {
			if w, ok := past.topics[set.Topics[i].Topic]; ok && !w.unknown {
				set.Topics[i].BytesBefore, set.Topics[i].BytesNow = &w.before, &w.now
			}
		}
	}
	if err := c.dateLate(r.Context(), &set, id, sizedAt); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := brokerReplicasOut{At: v.At, Live: v.Live, State: st.state, Since: st.since, Disk: diag.DisksOf(disksOf(v.Topology, id, dir), id), Whole: whole, ReplicaSet: set,
		Then: then, ThenMissing: !absent && past.before == nil, OldestAt: past.oldest,
		Estimated: estimated, BeforeMissing: absent && src.Prior == nil}
	if v.Live && v.Snapshot.Offsets != nil {
		groups := len(diag.BrokerGroups(v.Topology, v.Snapshot.Offsets, v.Snapshot.Lag)[id])
		out.Groups = &groups
	}
	if q.Get("brief") == "true" {
		out.Brokers, out.Topics = nil, nil
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// outSinceOf is readOutSince, once per broker, date and partitions: the events of 15 days are not read at each refresh.
func (c *Cluster) outSinceOf(ctx context.Context, at int64, broker int32, keys []string) (map[string]int64, error) {
	return c.replicaLate.get(ctx, lateKey{broker, at, strings.Join(keys, "\n")}, c.memoKept(), func(ctx context.Context) (map[string]int64, error) {
		return c.readOutSince(ctx, at, broker, keys)
	})
}

// readOutSince dates the exit of broker from the ISR of the partitions named, which it is out of at the date at: the last
// isr_shrunk that removes it, within lostWindow. A round trip is over, and an exit followed by a return is not the one looked
// for: those partitions are not dated, nor are those of a group with more events than are read.
func (c *Cluster) readOutSince(ctx context.Context, at int64, broker int32, keys []string) (map[string]int64, error) {
	out := map[string]int64{}
	if c.hist == nil {
		return out, nil
	}
	seen := map[string]bool{}
	for chunk := range slices.Chunk(keys, 200) {
		events, err := c.eventsOf(ctx, at-lostWindow, at,
			store.EventFilter{Types: []string{store.EvISRShrunk, store.EvISRExpanded}, Subjects: chunk})
		if errors.Is(err, errTooManyEvents) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range events { // newest first
			var d struct {
				Removed, Added []int32
				Returned       *int64 `json:"returned_after_ms"`
			}
			if seen[e.Subject] || json.Unmarshal(e.Details, &d) != nil || d.Returned != nil {
				continue
			}
			switch {
			case e.Type == store.EvISRShrunk && slices.Contains(d.Removed, broker):
				seen[e.Subject], out[e.Subject] = true, e.TsHi
			case e.Type == store.EvISRExpanded && slices.Contains(d.Added, broker):
				seen[e.Subject] = true
			}
		}
	}
	return out, nil
}

// dateLate writes out_since on the copies out of the ISR, and the oldest of them on the summary.
func (c *Cluster) dateLate(ctx context.Context, set *diag.ReplicaSet, broker int32, at int64) error {
	late := map[string]*diag.ReplicaRow{}
	for i := range set.Topics {
		for j := range set.Topics[i].Replicas {
			if r := &set.Topics[i].Replicas[j]; r.Role == diag.RoleOutOfISR {
				late[source.PartitionKey(set.Topics[i].Topic, r.ID)] = r
			}
		}
	}
	if len(late) == 0 {
		return nil
	}
	since, err := c.outSinceOf(ctx, at, broker, slices.Sorted(maps.Keys(late)))
	if err != nil {
		return err
	}
	set.Summary.LateUndated = len(late) - len(since)
	for key, ms := range since {
		late[key].OutSince = ms
		if s := &set.Summary; s.LateSince == 0 || ms < s.LateSince {
			s.LateSince = ms
		}
	}
	return nil
}

// disksOf keeps of the topology the directory asked for, so that a part of "its disk" is that of this disk.
func disksOf(t *source.Topology, broker int32, dir string) *source.Topology {
	if dir == "" {
		return t
	}
	out := *t
	out.LogDirs = slices.DeleteFunc(slices.Clone(t.LogDirs), func(d source.LogDir) bool { return d.Broker != broker || d.Dir != dir })
	return &out
}

// dirsOf names the log directory of the replicas of a broker in the last reading of its directories.
func dirsOf(t *source.Topology, broker int32) func(string, int32) string {
	dirs := map[string]string{}
	for _, s := range t.ReplicaSizes {
		if s.Broker == broker {
			dirs[source.PartitionKey(s.Topic, s.Partition)] = s.Dir
		}
	}
	return func(topic string, p int32) string { return dirs[source.PartitionKey(topic, p)] }
}

// heldKeys are the keys of the partitions that a broker holds in a topology.
func heldKeys(t *source.Topology, broker int32) []string {
	var keys []string
	for i := range t.Topics {
		for _, p := range t.Topics[i].Partitions {
			if slices.Contains(p.Replicas, broker) {
				keys = append(keys, source.PartitionKey(t.Topics[i].Name, p.ID))
			}
		}
	}
	return keys
}

// inBytes turns messages per second into bytes per second with the mean size of a message of the topic: about, and not measured
// without that mean.
func (c *Cluster) inBytes(rate func(string, int32) (float64, bool)) func(string, int32) (float64, bool) {
	return func(topic string, p int32) (float64, bool) {
		x, ok := rate(topic, p)
		mean, known := c.coll.PerMsg(topic)
		return x * mean, ok && known
	}
}
