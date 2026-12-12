package clusters

import (
	"context"
	"slices"
	"sort"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

// streamsRestoreWindowMs is how long after a start the positions are read: a restoration longer than that stays open.
const streamsRestoreWindowMs = int64(6 * 3600_000)

// streamsStart is an instance that was given partitions it did not hold in the interval before: a receiver.
type streamsStart struct {
	Receiver string
	// At is the first reading where the receiver is assigned (the wait for its session is not in it).
	At int64
	// Parts are the partitions that it received, by topic read.
	Parts map[string][]int32
	// Instances is the larger of the counts before and now, what the instances that changed are halved of; HeldBefore of them held partitions before; Left and Came went or came within the 10 minutes.
	Instances, HeldBefore, Left, Came int
	// Gap: a reading is missing or not described between the two intervals compared.
	Gap bool
	// Lost is, by "topic/partition" (source.PartitionKey), when the receiver stopped being assigned a partition it
	// received, within the window of the reading; absent when it kept it.
	Lost map[string]int64
}

// streamsStartsFrom finds the receivers in the intervals of a group, oldest first. Two intervals are compared when
// both are described and Stable (members read, assignments given); an interval between them that is not described,
// or a hole, makes the starts Gap.
func streamsStartsFrom(spans []store.GroupSpan) []streamsStart {
	return streamsStartsFromWith(spans, streamsIdentities)
}

// streamsStartsFromWith is streamsStartsFrom with the reading of the identities of an interval given: each interval
// is read once whatever the number of starts around it.
func streamsStartsFromWith(spans []store.GroupSpan, read func(store.GroupSpan) map[string]bool) []streamsStart {
	memo := map[int64]map[string]bool{}
	identities := func(s store.GroupSpan) map[string]bool {
		if ids, ok := memo[s.From]; ok {
			return ids
		}
		ids := read(s)
		memo[s.From] = ids
		return ids
	}
	amemo := map[int64]map[string]map[string][]int32{}
	assigned := func(s store.GroupSpan) map[string]map[string][]int32 {
		if a, ok := amemo[s.From]; ok {
			return a
		}
		a := map[string]map[string][]int32{}
		for _, in := range streams.Instances(streamsMembersOf(s.Members)) {
			a[in.ID+"@"+in.Host] = in.Assigned()
		}
		amemo[s.From] = a
		return a
	}
	var out []streamsStart
	prev := -1
	for j, s := range spans {
		if s.ProtocolType == "" || s.State != "Stable" || len(s.Members) == 0 {
			continue
		}
		if prev >= 0 {
			left, came := streamsChangedAroundWith(spans, j, identities)
			from := len(out)
			out = append(out, streamsStartsBetween(spans[prev], s, streamsGapIn(spans[prev:j+1]), streamsEmptyIn(spans[prev+1:j]), left, came)...)
			for i := from; i < len(out); i++ {
				out[i].Lost = streamsLostAfter(spans, j, out[i], assigned)
			}
		}
		prev = j
	}
	return out
}

// streamsLostAfter says, for each partition a receiver was given at spans[j], when it stopped being assigned it within
// the window of the reading: the first interval after where the group is empty or the receiver no longer has it.
func streamsLostAfter(spans []store.GroupSpan, j int, st streamsStart, assigned func(store.GroupSpan) map[string]map[string][]int32) map[string]int64 {
	lost := map[string]int64{}
	for k := j + 1; k < len(spans) && spans[k].From <= st.At+streamsRestoreWindowMs; k++ {
		s := spans[k]
		if s.ProtocolType == "" || (len(s.Members) > 0 && s.State != "Stable") {
			continue
		}
		have := assigned(s)[st.Receiver]
		for t, ps := range st.Parts {
			for _, p := range ps {
				key := source.PartitionKey(t, p)
				if _, done := lost[key]; !done && !slices.Contains(have[t], p) {
					lost[key] = s.From
				}
			}
		}
	}
	return lost
}

// streamsGapIn says that the intervals, oldest first, are not a whole reading: one is not described, or two do not meet.
func streamsGapIn(spans []store.GroupSpan) bool {
	for i, s := range spans {
		if s.ProtocolType == "" || (i > 0 && s.From-spans[i-1].To > streamsHoleMs) {
			return true
		}
	}
	return false
}

// streamsEmptyIn says that the group was described and empty in one of the intervals: every instance stopped, so
// nobody held the partitions before the next start.
func streamsEmptyIn(spans []store.GroupSpan) bool {
	for _, s := range spans {
		if s.ProtocolType != "" && len(s.Members) == 0 {
			return true
		}
	}
	return false
}

// streamsIdentities are the instances of an interval, by identity.
func streamsIdentities(s store.GroupSpan) map[string]bool {
	out := map[string]bool{}
	for _, in := range streams.Instances(streamsMembersOf(s.Members)) {
		out[in.ID+"@"+in.Host] = true
	}
	return out
}

// streamsChangedAroundWith counts the instances that went and those that came between two described intervals within
// 10 minutes of the start of spans[j], each identity once; intervals not described are skipped. Only the intervals that
// touch the window, and the last one before it, are read.
func streamsChangedAroundWith(spans []store.GroupSpan, j int, identities func(store.GroupSpan) map[string]bool) (int, int) {
	at := spans[j].From
	cameSet, leftSet := map[string]bool{}, map[string]bool{}
	// only the window, and the last described interval before it: looked for backwards from j, not from the start
	lo := 0
	for i := j; i >= 0; i-- {
		if spans[i].ProtocolType != "" && spans[i].To < at-streams.RedeployWindowMs {
			lo = i
			break
		}
	}
	var prev map[string]bool
	have := false
	for i := lo; i < len(spans); i++ {
		s := spans[i]
		if s.ProtocolType == "" {
			continue
		}
		if s.To < at-streams.RedeployWindowMs {
			prev, have = identities(s), true
			continue
		}
		if s.From > at+streams.RedeployWindowMs {
			break
		}
		cur := identities(s)
		if have {
			for k := range cur {
				if !prev[k] {
					cameSet[k] = true
				}
			}
			for k := range prev {
				if !cur[k] {
					leftSet[k] = true
				}
			}
		}
		prev, have = cur, true
	}
	return len(leftSet), len(cameSet)
}

func streamsStartsBetween(a, b store.GroupSpan, gap, emptied bool, left, came int) []streamsStart {
	before := map[string]map[string][]int32{}
	if !emptied {
		for _, in := range streams.Instances(streamsMembersOf(a.Members)) {
			before[in.ID+"@"+in.Host] = in.Assigned()
		}
	}
	now := streams.Instances(streamsMembersOf(b.Members))
	held := 0
	for _, as := range before {
		if len(as) > 0 {
			held++
		}
	}
	var out []streamsStart
	for _, in := range now {
		old := before[in.ID+"@"+in.Host]
		got := map[string][]int32{}
		for t, ps := range in.Assigned() {
			for _, p := range ps {
				if !slices.Contains(old[t], p) {
					got[t] = append(got[t], p)
				}
			}
		}
		if len(got) > 0 {
			out = append(out, streamsStart{Receiver: in.ID + "@" + in.Host, At: b.From, Parts: got, Instances: max(len(now), len(before)), HeldBefore: held, Left: left, Came: came, Gap: gap})
		}
	}
	return out
}

// streamsReads maps a store to the topics its sub-topology reads: its repartition, or the sources for the first.
func streamsReads(app *streams.Application, s streams.Store) []string {
	if s.Subtopology >= len(app.Subtopologies) {
		return nil
	}
	if r := app.Subtopologies[s.Subtopology].Reads; r != "" {
		return []string{r}
	}
	if s.Subtopology != 0 {
		return nil
	}
	var out []string
	for _, src := range app.Sources {
		out = append(out, src.Topic)
	}
	return out
}

// streamsCaseOf builds what the recognition of a restoration reads: the partitions of the sure stores that the
// receiver was given, their bytes (the size of the leader of the changelog partition of the same number), and the
// positions of the group on what it reads. A size that is not known makes the case Gap: no byte count is invented.
// pos holds, by "topic/partition", the positions at each reading.
func streamsCaseOf(app *streams.Application, st streamsStart, sizes map[string][]int64, pos map[string][]streams.Sample, changes []int64) streams.RestoreCase {
	rc := streams.RestoreCase{Receiver: st.Receiver, Start: st.At, Changes: changes, Instances: st.Instances, HeldBefore: st.HeldBefore, Left: st.Left, Came: st.Came, Gap: st.Gap}
	// The task is a partition number of a sub-topology: it reads every topic of the sub-topology at that number, and
	// the bytes of a changelog partition count once, carried by the first line of the task.
	type line struct {
		sub  int
		name string
		p    int32
	}
	counted := map[line]bool{}
	at := map[line]int{}
	partitions := map[string]int{}
	for _, src := range app.Sources {
		partitions[src.Topic] = src.Partitions
	}
	for _, s := range app.Stores {
		if s.Approx {
			continue
		}
		reads := streamsReads(app, s)
		var parts []int32
		for _, t := range reads {
			for _, p := range st.Parts[t] {
				if !slices.Contains(parts, p) {
					parts = append(parts, p)
				}
			}
		}
		for _, p := range parts {
			sz := sizes[s.Changelog]
			if int(p) >= len(sz) || sz[p] < 0 {
				rc.Gap = true
				continue
			}
			first := -1
			for _, t := range reads {
				if n := partitions[t]; n > 0 && int(p) >= n {
					continue
				}
				k := line{s.Subtopology, t, p}
				i, ok := at[k]
				if !ok {
					i = len(rc.Received)
					at[k] = i
					rc.Received = append(rc.Received, streams.Received{Topic: t, Partition: p, Sub: s.Subtopology, LostAt: st.Lost[source.PartitionKey(t, p)], Samples: pos[source.PartitionKey(t, p)]})
				}
				if first < 0 {
					first = i
				}
			}
			ck := line{s.Subtopology, s.Changelog, p}
			if first >= 0 && !counted[ck] {
				rc.Received[first].Bytes += sz[p]
			}
			counted[ck] = true
		}
	}
	sort.Slice(rc.Received, func(i, j int) bool {
		if rc.Received[i].Topic != rc.Received[j].Topic {
			return rc.Received[i].Topic < rc.Received[j].Topic
		}
		return rc.Received[i].Partition < rc.Received[j].Partition
	})
	return rc
}

// streamsSamplesFrom puts the positions and the ends of a partition side by side, at the readings that have both,
// from the start on, oldest first.
func streamsSamplesFrom(commit, end map[int64]int64, from int64) []streams.Sample {
	var out []streams.Sample
	for t, c := range commit {
		if e, ok := end[t]; ok && t*1000 >= from {
			out = append(out, streams.Sample{At: t * 1000, Commit: c, End: e})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// streamsWindowOf keeps, of the positions read, those of [from, to] (ms): the window of one start.
func streamsWindowOf(pos map[string][]streams.Sample, from, to int64) map[string][]streams.Sample {
	out := make(map[string][]streams.Sample, len(pos))
	for k, ss := range pos {
		var w []streams.Sample
		for _, s := range ss {
			if s.At >= from && s.At <= to {
				w = append(w, s)
			}
		}
		out[k] = w
	}
	return out
}

// streamsPositions reads, from the series of the collection, the positions of a group and the ends of the topics on
// [from, to] (ms), by "topic/partition": one reading of the positions of the group, one of the ends of each topic,
// whatever the number of restorations. Nothing is asked of the cluster.
func (c *Cluster) streamsPositions(ctx context.Context, group string, topics []string, from, to int64) map[string][]streams.Sample {
	out := map[string][]streams.Sample{}
	if c.coll == nil || len(topics) == 0 {
		return out
	}
	take := func(m map[string]map[int64]int64, key string, b series.Block) {
		if m[key] == nil {
			m[key] = map[int64]int64{}
		}
		for i, v := range b.Vals {
			if v != series.Missing {
				m[key][b.Start+int64(i)*int64(b.Step)] = v
			}
		}
	}
	wanted := map[string]bool{}
	for _, t := range topics {
		wanted[t] = true
	}
	commit, end := map[string]map[int64]int64{}, map[string]map[int64]int64{}
	_ = c.coll.EachBlockUnder(ctx, collector.KindCommit, group+"|", collector.StepCoarse, from/1000, to/1000, func(k string, b series.Block) {
		key := k[len(group)+1:]
		if i := strings.LastIndexByte(key, '/'); i > 0 && wanted[key[:i]] {
			take(commit, key, b)
		}
	})
	for t := range wanted {
		_ = c.coll.EachBlockUnder(ctx, collector.KindEnd, t+"/", collector.StepCoarse, from/1000, to/1000, func(k string, b series.Block) {
			take(end, k, b)
		})
	}
	for k, cm := range commit {
		out[k] = streamsSamplesFrom(cm, end[k], from)
	}
	return out
}
