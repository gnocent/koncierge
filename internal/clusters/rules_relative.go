package clusters

import (
	"context"
	"maps"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/rules"
	"koncierge/internal/series"
)

// The relative rules (vs: 1h or 1d) compare two measures of the same nature: the value is that
// of the last slice of 5 minutes that is over, the reference that of the slice an hour or a day
// before, both read in the series kept at 5 minutes (not in the memory of the last cycle, which
// is a sample of a few seconds and would be compared with a mean). A slice that has no measure
// (a gap in the collection, a series that does not exist yet, Koncierge stopped) gives none: no
// value is a reading that is not there, no reference is no crossing, and the last value known is
// never taken in its place.

// A slice of 5 minutes keeps the last sample taken in it, and the speed of a topic is the rise of its
// total between two such samples, over the time that really went between them. That time is a slice
// (300 s, give or take a half) when the collection ran through both slices; when it stopped inside
// one (Koncierge stopped, the cluster out of reach), the last sample of that slice is early, and the speed
// that would be read from it is a fall (or, for the slice that follows it, a peak) that is not one. Two
// slices whose last samples are not a slice apart give no speed, as a value and as a reference.

// relGrace is how long after the end of a slice a value that is not there may still come: the sample of
// a cycle that was slow is written after the slice it belongs to is over, and the block of a slice that
// has just closed is stored by a flush that has not run yet. A value that is absent is not kept for the
// slice until then.
const relGrace = time.Minute

// relReadTimeout bounds the reading of the series of one family of a cycle of the rules.
const relReadTimeout = 30 * time.Second

// relSeries says where the measures of a metric are kept.
type relSeries struct {
	kind  string
	scale float64 // the divisor of the integer kept: MetricScale for the agents, 1 else
	rate  bool    // the metric is the rate of a counter: the difference of two slices over their length
}

// relMetrics are the metrics of the group, topic and host scopes that have a series; host.net_*
// have none (a rule refuses vs with them), and the brokers are all read in broker_metric.
var relMetrics = map[string]relSeries{
	rules.GroupLagMessages: {kind: collector.KindGroupTotal, scale: 1},
	rules.GroupLagSeconds:  {kind: collector.KindGroupBehind, scale: 1},
	rules.TopicBytes:       {kind: collector.KindTopicBytes, scale: 1},
	rules.TopicProduced:    {kind: collector.KindTopicEnd, scale: 1, rate: true},
	rules.HostCPUBusy:      {kind: collector.KindHostMetric, scale: collector.MetricScale},
	rules.HostMemoryUsed:   {kind: collector.KindHostMetric, scale: collector.MetricScale},
	rules.HostFSUsed:       {kind: collector.KindHostMetric, scale: collector.MetricScale},
	rules.HostDiskRead:     {kind: collector.KindHostMetric, scale: collector.MetricScale},
	rules.HostDiskWritten:  {kind: collector.KindHostMetric, scale: collector.MetricScale},
}

var relBroker = relSeries{kind: collector.KindBrokerMetric, scale: collector.MetricScale}

// relTimes says when the last sample of each slice of a row was taken (Unix seconds, series.Missing for a
// slice that has none), in the order of the slots the row was read for. A row without them (the series
// of before the dates were kept) holds slices that are taken as whole.
type relTimes struct {
	at []int64
}

// between is the time from the last sample of the slice j to that of the slice i, and whether it is a measure:
// a slice give or take a half (150 to 450 s), the divisor being that time and not 300 s. Shorter or longer, the
// collection stopped inside one of the two slices (or both): the speed would be that of a stretch that is not
// the slice. With no dates, it is 300 s.
func (t *relTimes) between(i, j int) (float64, bool) {
	if t == nil || t.at == nil || t.at[i] == series.Missing || t.at[j] == series.Missing {
		return float64(collector.StepAgg), true
	}
	d := t.at[i] - t.at[j]
	return float64(d), d >= int64(collector.StepAgg)/2 && d <= int64(collector.StepAgg)*3/2
}

// readTimes reads the dates of the last capture of the slots, for the rates; nil when the collection
// never wrote them.
func (c *Cluster) readTimes(ctx context.Context, slots []int64) (*relTimes, error) {
	got, err := c.coll.SlotValues(ctx, collector.KindCaptureAt, []string{collector.CaptureKey}, slots)
	if err != nil {
		return nil, err
	}
	row := got[collector.CaptureKey]
	if row == nil {
		return nil, nil
	}
	return &relTimes{at: row}, nil
}

// relPair is what a slice of 5 minutes gave for an object: its value and its reference, either
// of them possibly absent.
type relPair struct {
	value, ref       float64
	hasValue, hasRef bool
}

// relFamily is what a cycle of the rules read for the rules that share a metric and a reference:
// by the key of the series, whatever the objects the rules keep.
type relFamily struct {
	slot int64
	read map[string]relPair
}

// relCache keeps what the relative rules read, for the slice of 5 minutes it was read in: the
// value and the reference of an object do not change before the next slice, and the rules are
// followed every 30 s and at every display of the home. A key that is read and has nothing is
// kept as such, and not read again.
type relCache struct {
	mu       sync.Mutex
	families map[string]*relFamily
	// reads counts the readings of the series, to prove that a cycle in the same slice does none.
	reads atomic.Int64
}

// relObject is an object a rule is about and the key of its series.
type relObject struct{ object, key string }

// relativeReadings gives the value and the reference of each object a relative rule is about,
// for those that have a value in the last slice that is over; a reference that is missing is nil.
func (s *ruleSources) relativeReadings(r *rules.Rule) []rules.Reading {
	spec, ok := relMetrics[r.Def.Name]
	if r.Def.Scope == rules.ScopeBroker {
		spec, ok = relBroker, true
	}
	if !ok {
		return nil
	}
	objects := s.relObjects(r)
	if len(objects) == 0 {
		return nil
	}
	pairs := s.relPairs(r, spec, objects)
	var out []rules.Reading
	for _, o := range objects {
		p, ok := pairs[o.key]
		if !ok || !p.hasValue {
			continue
		}
		rd := rules.Reading{Object: o.object, Value: p.value}
		if p.hasRef {
			ref := p.ref
			rd.Ref = &ref
		}
		out = append(out, rd)
	}
	return out
}

// relObjects lists the objects of a rule as the last readings know them (the same that an
// absolute rule looks at), without asking whether their last value is recent: the series say
// whether the slice has a measure.
func (s *ruleSources) relObjects(r *rules.Rule) []relObject {
	var out []relObject
	switch r.Def.Scope {
	case rules.ScopeBroker:
		metric := strings.TrimPrefix(r.Def.Name, "broker.")
		for _, b := range s.agentsNow().Brokers {
			id, err := strconv.Atoi(b.Name)
			if err == nil && r.WantsBroker(int32(id)) {
				out = append(out, relObject{b.Name, b.Name + "|" + metric})
			}
		}
	case rules.ScopeHost:
		for _, h := range s.agentsNow().Hosts {
			if !r.WantsAny(h.Brokers) {
				continue
			}
			add := func(object, metric, item string) {
				if r.Wants(object) {
					out = append(out, relObject{object, h.Name + "|" + metric + "|" + item})
				}
			}
			switch r.Def.Name {
			case rules.HostCPUBusy:
				add(h.Name, string(hostmetrics.CPUBusy), "")
			case rules.HostMemoryUsed:
				add(h.Name, string(collector.HostMemoryUsed), "")
			case rules.HostFSUsed:
				s.perItem(h, collector.HostFSUsed, func(item string, _ float64) { add(h.Name+":"+item, string(collector.HostFSUsed), item) })
			case rules.HostDiskRead:
				s.perItem(h, hostmetrics.DiskRead, func(item string, _ float64) { add(h.Name+":"+item, string(hostmetrics.DiskRead), item) })
			case rules.HostDiskWritten:
				s.perItem(h, hostmetrics.DiskWritten, func(item string, _ float64) { add(h.Name+":"+item, string(hostmetrics.DiskWritten), item) })
			}
		}
	case rules.ScopeGroup:
		seen := map[string]bool{}
		for _, l := range s.in.Lags {
			if !seen[l.Group] && r.Wants(l.Group) {
				seen[l.Group] = true
				out = append(out, relObject{l.Group, l.Group})
			}
		}
	case rules.ScopeTopic:
		if s.v.Topology != nil {
			for i := range s.v.Topology.Topics {
				if name := s.v.Topology.Topics[i].Name; r.Wants(name) {
					out = append(out, relObject{name, name})
				}
			}
		}
	}
	return out
}

// relPairs gives the pair of each key of the objects, from the cache of the slice or, for the
// keys it does not hold, from one reading of the series.
func (s *ruleSources) relPairs(r *rules.Rule, spec relSeries, objects []relObject) map[string]relPair {
	set := s.c.rules.Load()
	if set == nil {
		return nil
	}
	cache := &set.rel
	step := int64(collector.StepAgg)
	// The last slice that is over: the one before the slice of now.
	value := (s.now/1000/step)*step - step
	back := int64(3600)
	if r.Vs == "1d" {
		back = 86400
	}
	famKey := r.Def.Name + " vs " + r.Vs

	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.families == nil {
		cache.families = map[string]*relFamily{}
	}
	fam := cache.families[famKey]
	if fam == nil || fam.slot != value {
		fam = &relFamily{slot: value, read: map[string]relPair{}}
		cache.families[famKey] = fam
	}
	var missing []string
	var transient map[string]relPair // what was read and is not kept
	for _, o := range objects {
		if _, ok := fam.read[o.key]; !ok {
			missing = append(missing, o.key)
		}
	}
	if len(missing) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), relReadTimeout)
		defer cancel()
		slots := []int64{value, value - back}
		if spec.rate { // a slice of the speed is the rise of the total over it: two slices, for each of the two
			slots = []int64{value, value - step, value - back, value - back - step}
		}
		cache.reads.Add(1)
		got, err := s.c.coll.SlotValues(ctx, spec.kind, missing, slots)
		var times *relTimes
		if err == nil && spec.rate {
			times, err = s.c.readTimes(ctx, slots)
		}
		if err != nil {
			if ctx.Err() == nil {
				s.c.log.Warn("rules: the series of a relative rule could not be read", "cluster", s.c.Cfg.ID, "rule", r.Name, "err", err)
			}
			return fam.read // nothing is kept of a reading that failed: the next cycle asks again
		}
		// A value that is not there is kept as such only once it can no longer come.
		maySettle := s.now < (value+step)*1000+relGrace.Milliseconds()
		for _, key := range missing {
			p := pairOf(spec, got[key], times)
			if !p.hasValue && maySettle {
				if transient == nil {
					transient = map[string]relPair{}
				}
				transient[key] = p
				continue
			}
			fam.read[key] = p
		}
	}
	if len(transient) > 0 {
		out := maps.Clone(fam.read)
		maps.Copy(out, transient)
		return out
	}
	return fam.read
}

// pairOf turns the measures of a key (value slot first, then reference slot; for a rate, the slot
// before each) into the value and the reference, times saying when the slices were last sampled
// (nil when it is not known). A measure that is missing, slices that are not a slice apart, or a total that
// went back (a topic made again), is no measure.
func pairOf(spec relSeries, row []int64, times *relTimes) relPair {
	var p relPair
	if row == nil {
		return p
	}
	at := func(i int) (float64, bool) {
		if row[i] == series.Missing {
			return 0, false
		}
		return float64(row[i]) / spec.scale, true
	}
	if !spec.rate {
		p.value, p.hasValue = at(0)
		p.ref, p.hasRef = at(1)
		return p
	}
	rate := func(i, j int) (float64, bool) { // the slice i, over the slice j before it
		end, ok1 := at(i)
		start, ok2 := at(j)
		if !ok1 || !ok2 || end < start {
			return 0, false
		}
		dt, whole := times.between(i, j)
		if !whole {
			return 0, false
		}
		return (end - start) / dt, true
	}
	p.value, p.hasValue = rate(0, 1)
	p.ref, p.hasRef = rate(2, 3)
	return p
}
