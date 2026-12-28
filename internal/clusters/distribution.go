package clusters

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strconv"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/placement"
	"koncierge/internal/source"
)

const (
	// offPreferredShown bounds the partitions listed as led away from their preferred leader: the count says the rest.
	offPreferredShown = 200
	// Under these, a partition is not named for standing out: 100 MB kept, one message a second.
	outlierSizeFloor = 100e6
	outlierRateFloor = 1.0
)

// distValue is one bar of an axis: a partition, a broker or a rack, and what it carries.
type distValue struct {
	ID    string  `json:"id"`
	Value float64 `json:"value"`
}

// distAxis is one way of looking at how the partitions of a topic share the load.
type distAxis struct {
	// Key is size, produced, produced_bytes, read, lag, leaders_by_broker, replicas_by_broker or replicas_by_rack.
	Key    string      `json:"key"`
	Values []distValue `json:"values"`
	// Reference is the median of the partitions (reference_kind "median") or the fair share of a broker or a rack
	// ("fair_share"), what the skew is measured against.
	Reference     float64  `json:"reference"`
	ReferenceKind string   `json:"reference_kind"`
	Skew          *float64 `json:"skew,omitempty"`
	// Top is the id of the heaviest value.
	Top string `json:"top,omitempty"`
	// Outliers are the ids that stand out of the reference (diag.Uneven), the heaviest first.
	Outliers []string `json:"outliers,omitempty"`
	// Level is "ok", "orange", or "none" when no ratio can be given; Note then says why: "unmeasured" (fewer than two
	// partitions measured), "one_carries_all" (the median is zero, one partition carries it), "nothing_to_spread".
	Level string `json:"level"`
	Note  string `json:"note,omitempty"`
}

// distPreferred is the share of the partitions led by their preferred replica.
type distPreferred struct {
	Led int `json:"led"`
	Of  int `json:"of"`
	// Away lists the partitions led elsewhere (offPreferredShown at most), AwayCount is how many there are, Waiting how many of
	// them have a preferred replica that is not in the ISR (no election helps them yet). A partition being reassigned is in none.
	Away      []distAway `json:"away,omitempty"`
	AwayCount int        `json:"away_count"`
	Waiting   int        `json:"waiting,omitempty"`
}

type distAway struct {
	Partition int32 `json:"partition"`
	Preferred int32 `json:"preferred"`
	Leader    int32 `json:"leader"`
}

// distBroken is a partition that breaks the rule of the racks, and why ("rack", "host", "lost").
type distBroken struct {
	Partition int32  `json:"partition"`
	Why       string `json:"why"`
}

// distribution is how the partitions of a topic share the load, along every axis.
type distribution struct {
	Topic      string         `json:"topic"`
	Partitions int            `json:"partitions"`
	Axes       []distAxis     `json:"axes"`
	Preferred  *distPreferred `json:"preferred,omitempty"`
	RuleBroken []distBroken   `json:"rule_broken,omitempty"`
	// Concentrated says that the topic of at least as many partitions as the cluster has brokers is held by half of the
	// brokers or less, or led from one rack alone.
	Concentrated bool `json:"concentrated"`
	// Partitioning is the verdict on the number of partitions (partitioning.go), absent when not computed.
	Partitioning *partitioning `json:"partitioning,omitempty"`
	// Late lists the partitions read late, live only (distribution_late.go): empty when none is, absent at a date.
	Late []distLate `json:"late,omitzero"`
}

// distInput is what the calculation takes: the topic, the brokers, the load of each partition, what breaks the rule.
type distInput struct {
	Topic   *source.Topic
	Brokers []source.Broker
	Loads   []diag.PartitionLoad
	Broken  []placement.Broken
}

func skewLevel(ratio float64) string {
	// An uneven share breaks nothing by itself: to watch, never to treat.
	if ratio >= diag.UnevenFrom {
		return "orange"
	}
	return "ok"
}

// partitionAxis builds an axis of the partitions: the skew is the heaviest over the median, partitions not measured
// (-1) left out.
func partitionAxis(key string, loads []diag.PartitionLoad, of func(diag.PartitionLoad) float64) distAxis {
	a := distAxis{Key: key, ReferenceKind: "median", Level: "none"}
	var vals []float64
	for _, l := range loads {
		v := of(l)
		if v < 0 {
			continue
		}
		a.Values = append(a.Values, distValue{ID: strconv.Itoa(int(l.Partition)), Value: v})
		vals = append(vals, v)
	}
	if len(vals) < 2 {
		a.Note = "unmeasured"
		return a
	}
	a.Reference = diag.Median(vals)
	ratio, top, ok := diag.Skew(vals)
	if !ok {
		a.Note = "nothing_to_spread"
		if slices.Max(vals) > 0 {
			a.Note = "one_carries_all"
			a.Top = a.Values[slices.Index(vals, slices.Max(vals))].ID
			// The median is zero: the heaviest alone is named.
			if diag.Uneven(slices.Max(vals), 0, outlierFloor(key)) {
				a.Outliers = []string{a.Top}
			}
		}
		return a
	}
	a.Skew, a.Top, a.Level = &ratio, a.Values[top].ID, skewLevel(ratio)
	// More than a third of the partitions do not stand out of their lot.
	if out := outliers(a, outlierFloor(key)); len(out)*3 <= len(vals) {
		a.Outliers = out
	}
	return a
}

// outlierFloor is the value under which a partition is not named on an axis.
func outlierFloor(key string) float64 {
	switch key {
	case "size":
		return outlierSizeFloor
	case "produced", "read":
		return outlierRateFloor
	case "lag": // never named
		return math.Inf(1)
	}
	return 0
}

// outliers gives the ids of the values of an axis that stand out of its reference, the heaviest first.
func outliers(a distAxis, floor float64) []string {
	heavy := slices.DeleteFunc(slices.Clone(a.Values), func(v distValue) bool { return !diag.Uneven(v.Value, a.Reference, floor) })
	slices.SortStableFunc(heavy, func(x, y distValue) int { return cmp.Compare(y.Value, x.Value) })
	var out []string
	for _, v := range heavy {
		out = append(out, v.ID)
	}
	return out
}

// sharedAxis builds an axis of brokers or racks: the heaviest holder over the fair share ⌈n ÷ holders⌉, so that a small
// topic is not at fault because a broker holds one more.
func sharedAxis(key string, held map[string]int, holders []string, total int) distAxis {
	a := distAxis{Key: key, ReferenceKind: "fair_share", Level: "none"}
	for _, h := range holders {
		a.Values = append(a.Values, distValue{ID: h, Value: float64(held[h])})
	}
	if total == 0 || len(holders) == 0 {
		a.Note = "nothing_to_spread"
		return a
	}
	fair := float64(diag.FairShare(total, len(holders)))
	a.Reference = fair
	top := 0
	for i, v := range a.Values {
		if v.Value > a.Values[top].Value {
			top = i
		}
	}
	ratio := a.Values[top].Value / fair
	a.Skew, a.Top, a.Level = &ratio, a.Values[top].ID, skewLevel(ratio)
	if a.Values[top].Value <= fair+1 {
		// One more than its share: twice as much when the share is one, and nothing to act on.
		a.Level = "ok"
		return a
	}
	if key != "replicas_by_rack" {
		for _, id := range outliers(a, 0) {
			if held[id] > int(fair)+1 {
				a.Outliers = append(a.Outliers, id)
			}
		}
	}
	return a
}

// distributionOf is the pure calculation of the répartition of one topic.
func distributionOf(in distInput) *distribution {
	tp := in.Topic
	d := &distribution{Topic: tp.Name, Partitions: len(tp.Partitions)}
	loads := slices.Clone(in.Loads)
	sort.Slice(loads, func(i, j int) bool { return loads[i].Partition < loads[j].Partition })
	d.Axes = []distAxis{
		partitionAxis("size", loads, func(l diag.PartitionLoad) float64 { return float64(l.Size) }),
		partitionAxis("produced", loads, func(l diag.PartitionLoad) float64 { return l.MsgIn }),
		partitionAxis("produced_bytes", loads, func(l diag.PartitionLoad) float64 { return l.BytesIn }),
		partitionAxis("read", loads, func(l diag.PartitionLoad) float64 { return l.MsgOut }),
		partitionAxis("lag", loads, func(l diag.PartitionLoad) float64 { return float64(l.Lag) }),
	}

	// Brokers and racks: counted over all the brokers of the cluster, those that hold nothing included.
	brokerIDs := make([]string, 0, len(in.Brokers))
	rackOf := map[int32]string{}
	var racks []string
	for _, b := range in.Brokers {
		brokerIDs = append(brokerIDs, strconv.Itoa(int(b.ID)))
		rackOf[b.ID] = b.Rack
		if b.Rack != "" && !slices.Contains(racks, b.Rack) {
			racks = append(racks, b.Rack)
		}
	}
	leaders, replicas, perRack := map[string]int{}, map[string]int{}, map[string]int{}
	nLeaders, nReplicas := 0, 0
	ledRacks := map[string]bool{}
	holding := map[int32]bool{}
	pref := &distPreferred{}
	for _, p := range tp.Partitions {
		if p.Leader >= 0 {
			leaders[strconv.Itoa(int(p.Leader))]++
			nLeaders++
			if r := rackOf[p.Leader]; r != "" {
				ledRacks[r] = true
			}
		}
		for _, r := range p.Replicas {
			replicas[strconv.Itoa(int(r))]++
			nReplicas++
			holding[r] = true
			if rk := rackOf[r]; rk != "" {
				perRack[rk]++
			}
		}
		if p.Leader >= 0 && len(p.Replicas) > 0 && len(p.Adding) == 0 && len(p.Removing) == 0 {
			pref.Of++
			if p.Leader == p.Replicas[0] {
				pref.Led++
			} else {
				pref.AwayCount++
				if p.Away() == source.AwayWaiting {
					pref.Waiting++
				}
				if len(pref.Away) < offPreferredShown {
					pref.Away = append(pref.Away, distAway{Partition: p.ID, Preferred: p.Replicas[0], Leader: p.Leader})
				}
			}
		}
	}
	d.Axes = append(d.Axes,
		sharedAxis("leaders_by_broker", leaders, brokerIDs, nLeaders),
		sharedAxis("replicas_by_broker", replicas, brokerIDs, nReplicas))
	if len(racks) >= 2 {
		d.Axes = append(d.Axes, sharedAxis("replicas_by_rack", perRack, racks, nReplicas))
	}
	if pref.Of > 0 {
		d.Preferred = pref
	}
	for _, b := range in.Broken {
		d.RuleBroken = append(d.RuleBroken, distBroken{Partition: b.ID, Why: b.Why})
	}
	d.Concentrated = len(in.Brokers) > 1 && len(tp.Partitions) >= len(in.Brokers) &&
		(len(holding)*2 <= len(in.Brokers) || (len(racks) >= 2 && len(ledRacks) == 1 && nLeaders == len(tp.Partitions)))
	return d
}

// loadInputsOf gives what PartitionLoads takes, over the collection: written messages from the mean over the day,
// read messages and lag as sums over the groups that read the topic, share groups left out (they have no commit that
// means a position), the mean size of a message of each topic.
func loadInputsOf(topo *source.Topology, snap *collector.Snapshot, written map[string]float64) diag.LoadInputs {
	in := diag.LoadInputs{Sizes: replicaSizes(topo, nil)}
	in.In = func(topic string, p int32) (float64, bool) {
		v, ok := written[source.PartitionKey(topic, p)]
		return v, ok
	}
	share := map[string]bool{}
	for _, g := range topo.Groups {
		if g.Type == "share" {
			share[g.Name] = true
		}
	}
	if snap != nil && snap.Offsets != nil {
		// One pass over the commits, not one search of every group for every partition.
		type sums struct {
			rate    float64
			lag     int64
			hasRate bool
			hasLag  bool
		}
		by := map[source.PartitionRef]*sums{}
		for group, topics := range snap.Offsets.Commits {
			if share[group] {
				continue
			}
			for topic, parts := range topics {
				for p := range parts {
					ref := source.PartitionRef{Topic: topic, Partition: p}
					s := by[ref]
					if s == nil {
						s = &sums{}
						by[ref] = s
					}
					if v, ok := snap.ConsumeRate(group, topic, p); ok {
						s.rate, s.hasRate = s.rate+v, true
					}
					if v, ok := snap.Lag(group, topic, p); ok {
						s.lag, s.hasLag = s.lag+v, true
					}
				}
			}
		}
		in.Out = func(topic string, p int32) (float64, bool) {
			s := by[source.PartitionRef{Topic: topic, Partition: p}]
			if s == nil || !s.hasRate {
				return 0, false
			}
			return s.rate, true
		}
		in.Lag = func(topic string, p int32) (int64, bool) {
			s := by[source.PartitionRef{Topic: topic, Partition: p}]
			if s == nil || !s.hasLag {
				return 0, false
			}
			return s.lag, true
		}
		means := meanSizes(topo, snap.Offsets)
		in.Mean = func(topic string) (int64, bool) { m, ok := means[topic]; return m, ok }
	}
	return in
}
