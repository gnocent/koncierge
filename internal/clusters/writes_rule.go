package clusters

import (
	"maps"
	"slices"
	"strconv"
	"sync"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/diag"
	"koncierge/internal/rules"
	"koncierge/internal/source"
)

// The value of the threshold slow_writes, broker.slow_write_ms: the verdict of diag.Writes on the values in memory only (the agents,
// the topology and the last pass of the habits), no series and no reading of the cluster. The last minute stands for the mean of 5
// minutes and the last lag for the lag of 5 minutes: it is the rules engine that keeps the 5 minutes.
//
// The object followed is the broker that makes the others wait, not the brokers that wait: one alert for one cause.

// namedFor is how long a name holds, in ms: a broker that was seen slow and waiting for a follower 5 minutes ago or more is no longer
// said to wait for it (a rule cut then put back would show an old name).
const namedFor = 5 * 60 * 1000

// namedEntry is the follower a broker waited for, and when it was seen slow and waiting for it (ms).
type namedEntry struct {
	follower int32
	at       int64
}

// namedMemo is what a pass of the rules remembers for the next: by limit, for each broker that waits, the follower it waited for. In
// memory only; only judgeWrites writes it, the route reads it.
type namedMemo struct {
	mu sync.Mutex
	by map[float64]map[int32]namedEntry
}

// entries are all the entries of a limit, the old ones too.
func (m *namedMemo) entries(limit float64) map[int32]namedEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.by[limit])
}

// get is the name of each broker that waits, from the entries of less than namedFor at now (ms).
func (m *namedMemo) get(limit float64, now int64) map[int32]int32 {
	out := map[int32]int32{}
	for id, e := range m.entries(limit) {
		if now-e.at < namedFor {
			out[id] = e.follower
		}
	}
	return out
}

func (m *namedMemo) set(limit float64, entries map[int32]namedEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.by == nil {
		m.by = map[float64]map[int32]namedEntry{}
	}
	m.by[limit] = entries
}

// writesVerdict is what a pass of the rules knows of the writes: the value of each broker, and the verdict that gave the causes (nil
// when no broker is over the limit, nothing being judged then).
type writesVerdict struct {
	values map[int32]float64
	// dates are the dates (ms) of the values that come from other brokers: of a follower, the latest reading of the brokers that wait
	// for it. Its own agent may be mute, and it is those brokers that say it is still waited for (or no longer).
	dates map[int32]int64
	res   *diag.WriteResult
}

// slowWriteValues is the reading of a rule on broker.slow_write_ms, whose limit is its value.
func (s *ruleSources) slowWriteValues(limit float64) map[int32]float64 {
	return s.writesVerdict(limit).values
}

// writesVerdict judges the writes once for a limit.
func (s *ruleSources) writesVerdict(limit float64) writesVerdict {
	if v, ok := s.writes[limit]; ok {
		return v
	}
	v := s.judgeWrites(limit)
	if s.writes == nil {
		s.writes = map[float64]writesVerdict{}
	}
	s.writes[limit] = v
	return v
}

func (s *ruleSources) judgeWrites(limit float64) writesVerdict {
	out := writesVerdict{values: map[int32]float64{}, dates: map[int32]int64{}}
	topo := s.v.Topology
	if topo == nil {
		return out
	}
	prev := s.c.named.entries(limit)
	reads := writeAgentReads(*s.agentsNow(), s.now)
	readAt := map[int32]int64{}
	for _, a := range s.agentsNow().Brokers {
		if id, ok := brokerID(a.Name); ok {
			readAt[id] = a.ValuesAt
		}
	}
	dated := func(follower, waiting int32) { out.dates[follower] = max(out.dates[follower], readAt[waiting]) }
	// read are the brokers that give a reading this pass: a mean, or few writes. Of the others, nothing is known.
	read := map[int32]bool{}
	inCluster := func(id int32) bool {
		return slices.ContainsFunc(topo.Brokers, func(b source.Broker) bool { return b.ID == id })
	}
	// finish keeps the names for the next pass and closes the follower that was named and that nobody waits for any more: 0 when a
	// broker that waited for it is read (its alert may close), no value when none is (an agent that is mute is not a problem solved).
	finish := func() writesVerdict {
		waited := map[int32]bool{}
		next := map[int32]namedEntry{}
		if out.res != nil {
			for _, b := range out.res.Brokers {
				if b.State == diag.WriteSlow && b.WaitsFor != nil {
					next[b.ID], waited[*b.WaitsFor] = namedEntry{*b.WaitsFor, s.now}, true
				}
			}
		}
		for id, e := range prev {
			if _, fresh := next[id]; !fresh && !read[id] && reads[id] != nil && inCluster(id) {
				next[id] = e // not read: its name is kept as it was
			}
		}
		for f := range followersOf(prev) {
			if waited[f] || !inCluster(f) {
				continue
			}
			anyRead := false
			for id, e := range prev {
				if e.follower == f && read[id] {
					anyRead = true
					dated(f, id)
				}
			}
			if v, has := out.values[f]; anyRead && !has {
				out.values[f] = 0
			} else if !anyRead && has && v == 0 {
				delete(out.values, f)
			}
		}
		s.c.named.set(limit, next)
		return out
	}
	var usual map[int32]*float64
	if p := s.c.usualPassNow(); p != nil {
		usual = map[int32]*float64{}
		for id, w := range p.writeMeans() {
			if w.Usual != nil {
				usual[id] = w.Usual.Value
			}
		}
	}
	over := false
	for id, r := range reads {
		m, ok := r.vals[brokermetrics.ProduceMean]
		if r.seen && !ok {
			var b diag.WriteBroker
			fillWrite(&b, r, nil)
			if diag.WriteStateOf(b, limit) == diag.WriteQuiet {
				read[id] = true
				out.values[id] = 0 // it answers, and next to nothing is written to it: a broker named for its copies leaves the problem as well
			}
		}
		if !r.seen || !ok {
			continue // mute, or not measured: no value
		}
		r.mean5 = ptrOf(m)
		read[id] = true
		switch {
		case m <= limit:
			out.values[id] = 0
		case usual[id] != nil && *usual[id] > 0:
			out.values[id] = 0 // over the limit, with a habit: a cause below says otherwise
			over = true
		default:
			over = true // over the limit with no habit to judge it by: no value
		}
	}
	if !over {
		return finish() // the partitions are walked only when a broker is over the limit
	}
	in := writeInputOf(topo, reads, usual, true, s.c.Cfg.Hosts)
	in.LimitMs = limit
	in.Named = s.c.named.get(limit, s.now)
	res := diag.Writes(in)
	out.res = &res
	type cause struct {
		sum, weight, plain float64
		n                  int
	}
	causes := map[int32]*cause{}
	for _, b := range res.Brokers {
		if b.State != diag.WriteSlow || b.MeanMs == nil {
			continue
		}
		id := b.ID
		if b.WaitsFor != nil {
			id = *b.WaitsFor
			dated(id, b.ID)
		}
		c := causes[id]
		if c == nil {
			c = &cause{}
			causes[id] = c
		}
		w := 0.0
		if b.Lots != nil {
			w = *b.Lots
		}
		c.sum, c.weight, c.plain, c.n = c.sum+*b.MeanMs*w, c.weight+w, c.plain+*b.MeanMs, c.n+1
	}
	for id, c := range causes {
		if c.weight > 0 {
			out.values[id] = c.sum / c.weight
		} else {
			out.values[id] = c.plain / float64(c.n)
		}
	}
	return finish()
}

// followersOf are the followers named by the entries.
func followersOf(entries map[int32]namedEntry) map[int32]bool {
	out := map[int32]bool{}
	for _, e := range entries {
		out[e.follower] = true
	}
	return out
}

// writesInfo is what the problem of slow_writes says of its object. For several brokers: the cause of the cluster. For one broker, in
// this order: slow brokers wait for it (it, the copies, those brokers); it is the cause of the cluster (as it says); it is slow and waits
// for no one (it and its step); else nil, which the alert says without a cause: the time it gives may be another broker's, held by the
// 5 minutes of the return to calm.
func (s *ruleSources) writesInfo(limit float64, hits []rules.Hit) *diag.WritesInfo {
	res := s.writesVerdict(limit).res
	if res == nil {
		return nil
	}
	if len(hits) == 1 {
		id64, err := strconv.ParseInt(hits[0].Object, 10, 32)
		if err != nil {
			return nil
		}
		id := int32(id64)
		info := func(step string, waiting []int32) *diag.WritesInfo {
			return &diag.WritesInfo{Broker: &id, Step: step, Waiting: waiting, MeanMs: res.MeanMs, UsualMs: res.UsualMs}
		}
		var waiting []int32
		for _, b := range res.Brokers {
			if b.State == diag.WriteSlow && b.WaitsFor != nil && *b.WaitsFor == id {
				waiting = append(waiting, b.ID)
			}
		}
		if len(waiting) > 0 {
			if c := res.Cause; c != nil && c.Broker != nil && *c.Broker == id && c.Step == diag.StepCopies {
				waiting = c.Waiting
			}
			return info(diag.StepCopies, slices.Clone(waiting))
		}
		if c := res.Cause; c != nil && c.Broker != nil && *c.Broker == id {
			return info(c.Step, slices.Clone(c.Waiting))
		}
		if i := slices.IndexFunc(res.Brokers, func(b diag.WriteBrokerOut) bool { return b.ID == id }); i >= 0 {
			if b := res.Brokers[i]; b.State == diag.WriteSlow && b.WaitsFor == nil && b.Step != "" {
				return info(b.Step, []int32{})
			}
		}
		return nil
	}
	if res.Cause == nil {
		return nil
	}
	return &diag.WritesInfo{Broker: res.Cause.Broker, Step: res.Cause.Step, Waiting: slices.Clone(res.Cause.Waiting), MeanMs: res.MeanMs, UsualMs: res.UsualMs}
}
