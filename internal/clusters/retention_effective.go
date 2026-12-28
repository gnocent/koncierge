package clusters

import (
	"context"
	"slices"
	"sort"
	"strconv"

	"koncierge/internal/collector"
	"koncierge/internal/source"
)

// The effective retention of a topic: of the two limits Kafka applies (time and size), which one decides now, and
// how long a message really stays. A pure calculation on what the collection holds; the marks of the ends only
// control it (the age of the oldest message), they never give the verdict.
//
// Verdicts, by partition:
//   - size: its size has reached retention.bytes, so the oldest segments go by size;
//   - time: the start of its log moved over the last 24 h and its size is under the limit (or there is none);
//   - size_soon: under the limit, but at its write rate the limit is reached before the time that is set;
//   - not_yet: the start did not move over 24 h and nothing says the size will decide first;
//   - unlimited, compacted: by the configuration;
//   - unknown, with a reason: no_config (the configuration of the topic was not read: nothing is said of its limits,
//     0 is a value, not "not read"), no_size (no size of its log), no_history (fewer than two points of its start over
//     24 h), no_rate (size reached but no write rate measured: the fill says the limit is reached, the duration is not
//     known).
const (
	RetSize      = "size"
	RetTime      = "time"
	RetSizeSoon  = "size_soon"
	RetNotYet    = "not_yet"
	RetUnlimited = "unlimited"
	RetCompacted = "compacted"
	RetUnknown   = "unknown"

	ReasonNoConfig  = "no_config"
	ReasonNoSize    = "no_size"
	ReasonNoHistory = "no_history"
	ReasonNoRate    = "no_rate"
)

// retentionInput is what the calculation reads for one topic.
type retentionInput struct {
	// Topic.RetentionMs is the retention.ms in force as it was read: 0 is a value (nothing is kept), -1 none; a topic whose
	// configuration was not read (ConfigUnread) has no verdict.
	Topic *source.Topic
	Now   int64 // ms
	// Sizes: the biggest replica of each partition (bytes); Start and End: the offsets of the last reading.
	Sizes      map[int32]int64
	Start, End map[int32]int64
	// PurgeRate and WriteRate: messages per second over 24 h, absent for a partition without two points.
	PurgeRate, WriteRate map[int32]float64
	// Dates: the date bracket of the oldest message, from the marks (a control).
	Dates map[int32]collector.Bracket
}

// RetentionPartition is the verdict on one partition.
type RetentionPartition struct {
	Partition int32  `json:"partition"`
	Verdict   string `json:"verdict"`
	Reason    string `json:"reason,omitempty"`
	Size      int64  `json:"size"`
	// Fill is the size over retention.bytes (1 is the limit; above 1 up to a segment is normal); absent without a
	// limit, with tiered storage, or without a size.
	Fill *float64 `json:"fill,omitempty"`
	// KeptMs is how long a message stays: the time set for time, not_yet; the limit over the write rate for size and
	// size_soon. Absent when it is not known.
	KeptMs *int64 `json:"kept_ms,omitempty"`
	// ReachedInMs is, for size_soon, when the limit will be reached at the write rate.
	ReachedInMs *int64 `json:"reached_in_ms,omitempty"`
	// WriteBytes is the write rate in bytes per second, absent when unknown.
	WriteBytes *float64 `json:"write_bytes,omitempty"`
	// AgeMinMs and AgeMaxMs bound the age of the oldest message, from the marks; only when they close it.
	AgeMinMs *int64 `json:"age_min_ms,omitempty"`
	AgeMaxMs *int64 `json:"age_max_ms,omitempty"`
}

// RetentionProposal is the retention.bytes that would keep the time that is set on the busiest partition.
type RetentionProposal struct {
	RetentionBytes int64 `json:"retention_bytes"`
	// ExtraBytes is the disk it adds over every replica of the topic, against the limit now.
	ExtraBytes int64 `json:"extra_bytes"`
}

// EffectiveRetention is the verdict on a topic.
type EffectiveRetention struct {
	Verdict string `json:"verdict"`
	// SetMs and SetBytes are the two limits as set (-1: none).
	SetMs    int64 `json:"set_ms"`
	SetBytes int64 `json:"set_bytes"`
	// Counts is the number of partitions by verdict; Unknown by reason.
	Counts  map[string]int `json:"counts"`
	Unknown map[string]int `json:"unknown,omitempty"`
	// Shortest, Median and Longest are the real durations of the partitions that have one (ms).
	ShortestMs *int64 `json:"shortest_ms,omitempty"`
	MedianMs   *int64 `json:"median_ms,omitempty"`
	LongestMs  *int64 `json:"longest_ms,omitempty"`
	// FillMax is the highest fill of its partitions.
	FillMax *float64 `json:"fill_max,omitempty"`
	// Early counts the partitions that the size erases before the time set.
	Early int `json:"early,omitempty"`
	// RemoteStorage says the fill is not calculated (tiered storage).
	RemoteStorage bool                 `json:"remote_storage,omitempty"`
	Proposal      *RetentionProposal   `json:"proposal,omitempty"`
	Partitions    []RetentionPartition `json:"partitions"`
}

// verdictOrder breaks the ties of the majority: the one that tells most comes first.
var verdictOrder = []string{RetSize, RetSizeSoon, RetTime, RetNotYet, RetUnlimited, RetCompacted}

// effectiveRetention computes the verdict of a topic.
func effectiveRetention(in retentionInput) *EffectiveRetention {
	tp := in.Topic
	out := &EffectiveRetention{SetMs: tp.RetentionMs, SetBytes: tp.RetentionBytes, Counts: map[string]int{}, Unknown: map[string]int{}, RemoteStorage: tp.RemoteStorage}
	if out.SetBytes == 0 {
		out.SetBytes = -1 // not read
	}
	if tp.ConfigUnread {
		// The configuration did not come: its zeros are not values, nothing is said of the limits, and none of the topic is guessed.
		out.SetMs, out.SetBytes = -1, -1
		for _, p := range tp.Partitions {
			part := RetentionPartition{Partition: p.ID, Verdict: RetUnknown, Reason: ReasonNoConfig}
			if size, ok := in.Sizes[p.ID]; ok && size >= 0 {
				part.Size = size
			}
			out.Partitions = append(out.Partitions, part)
		}
		out.summarise(0, 0, 0)
		return out
	}
	limit := int64(0)
	if tp.RetentionBytes > 0 {
		limit = tp.RetentionBytes
	}
	timed := tp.RetentionMs >= 0 // retention.ms=0 is a limit (nothing is kept), -1 is none
	compacted := isCompacted(tp)
	var busiest float64
	var replicas int
	for _, p := range tp.Partitions {
		replicas += len(p.Replicas)
		part := RetentionPartition{Partition: p.ID}
		size, haveSize := in.Sizes[p.ID]
		part.Size = size
		switch {
		case compacted:
			part.Verdict = RetCompacted
		case !timed && limit == 0:
			part.Verdict = RetUnlimited
		case !haveSize || size < 0:
			part.Verdict, part.Reason = RetUnknown, ReasonNoSize
		default:
			in.judge(&part, p.ID, size, limit, timed)
		}
		if f, ok := partitionFill(tp, compacted, limit, size, haveSize); ok {
			part.Fill = &f
			if out.FillMax == nil || f > *out.FillMax {
				out.FillMax = &f
			}
		}
		if part.WriteBytes != nil && *part.WriteBytes > busiest {
			busiest = *part.WriteBytes
		}
		if b, ok := in.Dates[p.ID]; ok && !b.Open && part.Verdict != RetUnknown {
			lo, hi := max(in.Now-b.Until, 0), max(in.Now-b.Since, 0)
			part.AgeMinMs, part.AgeMaxMs = &lo, &hi
		}
		out.Partitions = append(out.Partitions, part)
	}
	out.summarise(busiest, replicas, limit)
	return out
}

// partitionFill is the size of a partition (its biggest replica) over retention.bytes: none without a limit, without a
// size, with tiered storage, or for a compacted topic. The retention of a topic and the rule topic.fill_ratio share it.
func partitionFill(tp *source.Topic, compacted bool, limit, size int64, haveSize bool) (float64, bool) {
	if limit <= 0 || !haveSize || tp.RemoteStorage || compacted {
		return 0, false
	}
	return float64(size) / float64(limit), true
}

// topicFillMax is the highest fill of the partitions of a topic, the value of FillMax, from the sizes of its biggest
// replicas; none when the configuration was not read or no partition has a fill.
func topicFillMax(tp *source.Topic, sizes map[int32]int64) (float64, bool) {
	if tp.ConfigUnread || tp.RetentionBytes <= 0 {
		return 0, false
	}
	compacted := isCompacted(tp)
	best, found := 0.0, false
	for _, p := range tp.Partitions {
		size, have := sizes[p.ID]
		if f, ok := partitionFill(tp, compacted, tp.RetentionBytes, size, have); ok && (!found || f > best) {
			best, found = f, true
		}
	}
	return best, found
}

// judge gives the verdict of a partition that has a size, under a time limit, a size limit or both.
func (in retentionInput) judge(part *RetentionPartition, id int32, size, limit int64, timed bool) {
	tp := in.Topic
	// The write rate in bytes: messages per second times the mean size of a message of the log as it is.
	var rate float64
	if w, ok := in.WriteRate[id]; ok && !tp.RemoteStorage { // tiered: the start counts the remote segments the local size lacks
		if held := in.End[id] - in.Start[id]; held > 0 && size > 0 {
			rate = w * float64(size) / float64(held)
		}
	}
	if rate > 0 {
		part.WriteBytes = &rate
	}
	setMs := tp.RetentionMs
	if limit > 0 && size >= limit {
		if rate <= 0 {
			// The limit is reached (the fill says so) but nothing is written that could tell how long a message stays.
			part.Verdict, part.Reason = RetUnknown, ReasonNoRate
			return
		}
		part.Verdict = RetSize
		kept := int64(float64(limit) / rate * 1000)
		part.KeptMs = &kept
		return
	}
	purged := false
	if pr, ok := in.PurgeRate[id]; ok {
		purged = pr > 0
	} else {
		part.Verdict, part.Reason = RetUnknown, ReasonNoHistory
		return
	}
	switch {
	case purged && timed:
		part.Verdict = RetTime
		part.KeptMs = &setMs
	case limit > 0 && rate > 0 && timed && float64(limit)/rate*1000 < float64(setMs):
		part.Verdict = RetSizeSoon
		kept := int64(float64(limit) / rate * 1000)
		reach := int64(float64(limit-size) / rate * 1000)
		part.KeptMs, part.ReachedInMs = &kept, &reach
	default:
		part.Verdict = RetNotYet
		if timed {
			part.KeptMs = &setMs
		}
	}
}

// early says that the size erases from a partition before the time set (setMs, -1 for none).
func early(p RetentionPartition, setMs int64) bool {
	return p.Verdict == RetSize && p.KeptMs != nil && *p.KeptMs < setMs
}

// summarise fills the verdict of the topic, the durations and the proposal.
func (out *EffectiveRetention) summarise(busiest float64, replicas int, limit int64) {
	var kept []int64
	for _, p := range out.Partitions {
		if p.Verdict == RetUnknown {
			out.Unknown[p.Reason]++
			continue
		}
		out.Counts[p.Verdict]++
		if early(p, out.SetMs) {
			out.Early++
		}
		if p.KeptMs != nil {
			kept = append(kept, *p.KeptMs)
		}
	}
	if len(kept) > 0 {
		slices.Sort(kept)
		lo, med, hi := kept[0], kept[len(kept)/2], kept[len(kept)-1]
		out.ShortestMs, out.MedianMs, out.LongestMs = &lo, &med, &hi
	}
	out.Verdict = RetUnknown
	best := 0
	for _, v := range verdictOrder {
		if n := out.Counts[v]; n > best {
			best, out.Verdict = n, v
		}
	}
	if best == 0 && len(out.Unknown) == 0 {
		out.Verdict = RetUnknown // a topic without partitions
	}
	// The retention.bytes that would hold the time that is set on the busiest partition.
	if (out.Verdict == RetSize || out.Verdict == RetSizeSoon) && out.SetMs > 0 && busiest > 0 && limit > 0 {
		want := int64(busiest * float64(out.SetMs) / 1000)
		if want > limit {
			out.Proposal = &RetentionProposal{RetentionBytes: want, ExtraBytes: (want - limit) * int64(replicas)}
		}
	}
	// Unknown is kept only when it holds something.
	if len(out.Unknown) == 0 {
		out.Unknown = nil
	}
	sort.SliceStable(out.Partitions, func(i, j int) bool { return out.Partitions[i].Partition < out.Partitions[j].Partition })
}

// retentionData is what the effective retention reads of the collection, gathered once for a list: the sizes of
// the biggest replicas by topic (nil: taken for the one topic asked), the purge rates and the write rates of the
// partitions.
type retentionData struct {
	sizes        map[string]map[int32]int64
	purge, write map[string]float64
}

// replicaSizesByTopic is replicaSizes indexed by topic, built once for a list so that each topic finds its own
// partitions without reading those of the others.
func replicaSizesByTopic(topo *source.Topology) map[string]map[int32]int64 {
	out := map[string]map[int32]int64{}
	for ref, size := range replicaSizes(topo, nil) {
		byPartition := out[ref.Topic]
		if byPartition == nil {
			byPartition = map[int32]int64{}
			out[ref.Topic] = byPartition
		}
		byPartition[ref.Partition] = size
	}
	return out
}

// retentionDataOf reads the series of the day (memoized); nil when they cannot be read, so that nothing is guessed.
func (c *Cluster) retentionDataOf(ctx context.Context, topo *source.Topology, snap *collector.Snapshot) *retentionData {
	to := snap.Offsets.At / 1000
	purge, err := c.purgeRates(ctx, topo, to)
	if err != nil {
		return nil
	}
	write, err := c.writeRates(ctx, to)
	if err != nil {
		return nil
	}
	return &retentionData{purge: purge, write: write}
}

// effectiveRetentionOf gathers what the collection holds of a topic and gives its effective retention; nil when
// the series of the day cannot be read (the block is then left out of the answer, nothing is guessed).
func (c *Cluster) effectiveRetentionOf(ctx context.Context, topo *source.Topology, tp *source.Topic, snap *collector.Snapshot) *EffectiveRetention {
	d := c.retentionDataOf(ctx, topo, snap)
	if d == nil {
		return nil
	}
	return c.effectiveRetentionWith(d, topo, tp, snap)
}

// unresolvedRetentionMs stands for the retention of a topic whose source does not resolve it (the simulator): the key set on the
// topic, else Kafka's default.
func unresolvedRetentionMs(tp *source.Topic) int64 {
	if n, err := strconv.ParseInt(tp.Config["retention.ms"], 10, 64); err == nil {
		return n
	}
	return 7 * 24 * 3600 * 1000
}

// effectiveRetentionWith is effectiveRetentionOf over the data already read.
func (c *Cluster) effectiveRetentionWith(d *retentionData, topo *source.Topology, tp *source.Topic, snap *collector.Snapshot) *EffectiveRetention {
	off := snap.Offsets
	purge, write := d.purge, d.write
	if tp.RetentionMs == 0 && !tp.RetentionRead {
		cp := *tp
		cp.RetentionMs = unresolvedRetentionMs(tp)
		tp = &cp
	}
	in := retentionInput{Topic: tp, Now: off.At, Sizes: map[int32]int64{}, Start: map[int32]int64{}, End: map[int32]int64{},
		PurgeRate: map[int32]float64{}, WriteRate: map[int32]float64{}, Dates: c.coll.StartDates(tp.Name)}
	if d.sizes != nil {
		in.Sizes = d.sizes[tp.Name]
	} else {
		for ref, size := range replicaSizes(topo, map[string]bool{tp.Name: true}) {
			in.Sizes[ref.Partition] = size
		}
	}
	if in.Sizes == nil {
		in.Sizes = map[int32]int64{}
	}
	for _, p := range tp.Partitions {
		key := source.PartitionKey(tp.Name, p.ID)
		if v, ok := off.Start[tp.Name][p.ID]; ok {
			in.Start[p.ID] = v
		}
		if v, ok := off.End[tp.Name][p.ID]; ok {
			in.End[p.ID] = v
		}
		if v, ok := purge[key]; ok {
			in.PurgeRate[p.ID] = v
		}
		if v, ok := write[key]; ok {
			in.WriteRate[p.ID] = v
		}
	}
	return effectiveRetention(in)
}
