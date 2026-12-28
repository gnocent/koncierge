package diag

import (
	"slices"
	"time"

	"koncierge/internal/moves"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// OutsideProgressOf adds to out how far the reassignments that no job accounts for have got: size and copied bytes of each partition
// listed, what they bring to and take from each broker, and the speed and the end, which are those of a job (moves.Estimate: the
// last 15 minutes, a range, the states measuring and stalled) read on the readings that track keeps. The reading of the topology is
// noted in it, after the one before it (before, read at beforeAt ms; nil when there was none; steady: the brokers read at both)
// when the track is still empty. A nil track measures nothing. Pure but for the track, one pass over the topology and over each reading.
//
// A figure that was not read is left out, never 0: a broker whose directories were not read, or that has a move of unknown size, is
// not among the receivers and givers.
func OutsideProgressOf(out *Outside, t *source.Topology, jobs []OutsideJob, track *moves.OutsideTrack, before []source.ReplicaSize, beforeAt, now int64, steady []int32) {
	if t == nil || t.LogDirsAt == 0 || out.MovePartitions == 0 {
		return
	}
	items, moving, unknown, sizes, copied, read := MovingItems(t, func(ref source.PartitionRef) bool {
		return !jobMoves(jobs, out.MovesAt, source.PartitionKey(ref.Topic, ref.Partition))
	})
	for _, g := range out.Moves {
		for i := range g.Parts {
			ref := source.PartitionRef{Topic: g.Topic, Partition: g.Parts[i].Partition}
			if n, ok := sizes[ref]; ok {
				g.Parts[i].Size = &n
			}
			if n, ok := copied[ref]; ok {
				g.Parts[i].Copied = &n
			}
		}
	}

	in := moves.ReceiversInput{Job: store.MoveJob{State: store.MoveRunning}, Items: items, Topo: t}
	var counted []moves.Receiver
	for _, r := range moves.ReceiversOf(in) {
		if read[r.Broker] && !unknown[r.Broker] {
			r.State, r.Rate, r.EndMs, r.Pace = moves.ETAMeasuring, 0, 0, ""
			counted = append(counted, r)
		}
	}
	if track != nil {
		// What the sizes of a broker that was not read say is not of that date: its moves are not measured.
		sure := slices.DeleteFunc(slices.Clone(items), func(it store.MoveItem) bool {
			return slices.ContainsFunc(it.After, func(b int32) bool { return !slices.Contains(it.Before, b) && (!read[b] || unknown[b]) })
		})
		if track.Empty() && before != nil && beforeAt > 0 && beforeAt < t.LogDirsAt {
			var unsteady []int32
			for _, r := range counted {
				if !slices.Contains(steady, r.Broker) {
					unsteady = append(unsteady, r.Broker)
				}
			}
			track.Note(beforeAt, moving, sure, before, unsteady)
		}
		track.Note(t.LogDirsAt, moving, sure, t.ReplicaSizes, t.LogDirsKept)
		eta := track.Judge(counted, time.Duration(t.LogDirsEvery)*time.Millisecond, time.UnixMilli(now))
		out.ETA = &eta
	}
	out.Receivers = append(out.Receivers, counted...)
	for _, g := range moves.GiversOf(in) {
		if read[g.Broker] && !unknown[g.Broker] {
			out.Givers = append(out.Givers, g)
		}
	}
}

// MovingItems turns the partitions that a reassignment is moving in t (those that keep accepts) into moves, as one reads them
// from the topology: the size of each (the leader's, or else the largest of the replicas that were there) and how much of it each
// receiver has, the brokers whose size is not known, and the brokers whose directories were read. A move of unknown size is left out
// of items, but not of moving, which is every partition that moves (its Bytes 0 when not known): the partition that is not
// read at a reading has not arrived for that.
func MovingItems(t *source.Topology, keep func(source.PartitionRef) bool) (items, moving []store.MoveItem, unknown map[int32]bool, sizes, copied map[source.PartitionRef]int64, read map[int32]bool) {
	read = map[int32]bool{}
	for _, d := range t.LogDirs {
		if d.Err == "" && !d.Offline {
			read[d.Broker] = true
		}
	}
	type replica struct {
		ref    source.PartitionRef
		broker int32
	}
	movers := map[source.PartitionRef]*source.Partition{}
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if ref := (source.PartitionRef{Topic: tp.Name, Partition: p.ID}); len(p.Adding)+len(p.Removing) > 0 && keep(ref) {
				movers[ref] = p
			}
		}
	}
	have := map[replica]int64{}
	for _, s := range t.ReplicaSizes {
		ref := source.PartitionRef{Topic: s.Topic, Partition: s.Partition}
		if movers[ref] != nil {
			have[replica{ref, s.Broker}] = max(0, s.Size)
		}
	}

	unknown = map[int32]bool{}
	sizes, copied = map[source.PartitionRef]int64{}, map[source.PartitionRef]int64{}
	for ref, p := range movers {
		old := slices.DeleteFunc(slices.Clone(p.Replicas), func(b int32) bool { return slices.Contains(p.Adding, b) })
		// The size is the leader's, or else the largest of the replicas that were there.
		size, known := have[replica{ref, p.Leader}]
		if !known || !slices.Contains(old, p.Leader) {
			size, known = 0, false
			for _, b := range old {
				if n, ok := have[replica{ref, b}]; ok {
					size, known = max(size, n), true
				}
			}
		}
		to := slices.DeleteFunc(slices.Clone(p.Replicas), func(b int32) bool { return slices.Contains(p.Removing, b) })
		if !known {
			for _, b := range slices.Concat(p.Adding, p.Removing) {
				unknown[b] = true
			}
			moving = append(moving, store.MoveItem{Topic: ref.Topic, Partition: ref.Partition, Before: old, After: to, State: store.ItemMoving})
			continue
		}
		sizes[ref] = size
		var got int64
		all := true
		for _, b := range p.Adding {
			got += min(have[replica{ref, b}], size)
			all = all && read[b]
		}
		if all {
			copied[ref] = got
		}
		it := store.MoveItem{Topic: ref.Topic, Partition: ref.Partition, Before: old, After: to,
			Bytes: size * int64(len(p.Adding)), State: store.ItemMoving}
		items, moving = append(items, it), append(moving, it)
	}
	return items, moving, unknown, sizes, copied, read
}
