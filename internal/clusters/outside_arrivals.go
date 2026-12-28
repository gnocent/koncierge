package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const (
	outsideArrivalsShown = 200
	// outsideEventsRead bounds the events read to find where the moves began: past it, the history is not said to go back far enough.
	outsideEventsRead = 20_000
	outsideEventPage  = 1000
)

// outsideArrivals adds to out since when the moves still on the way have been seen, and the partitions that arrived since, from the
// events of the history. What the jobs of Koncierge moved is left out. Nothing is added when the history does not have the start of
// each move, those on the way and those that arrived.
func (c *Cluster) outsideArrivals(ctx context.Context, out *diag.Outside, topo *source.Topology, jobs []diag.OutsideJob) error {
	hist := c.History()
	if hist == nil || out.MovePartitions == 0 {
		return nil
	}
	onWay := map[string]bool{} // those whose start is still to find
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			key := source.PartitionKey(tp.Name, p.ID)
			if len(p.Adding)+len(p.Removing) > 0 && !slices.ContainsFunc(jobs, func(j diag.OutsideJob) bool {
				return (j.Active || j.Ended > out.MovesAt) && j.Parts[key]
			}) {
				onWay[key] = true
			}
		}
	}
	type arrival struct {
		key      string
		at       int64
		from, to []int32
		replicas []int32 // once finished
		done     bool
	}
	var found []*arrival
	waiting := map[string]*arrival{} // finished, the start not met yet
	var since int64
	var before *store.EventCursor
	types := []string{store.EvReassignStarted, store.EvReassignFinished}
	for read := 0; len(onWay) > 0 || len(waiting) > 0; {
		events, next, err := hist.Events(ctx, 0, c.clk.Now().UnixMilli(), types, outsideEventPage, before)
		if err != nil {
			return err
		}
		for _, e := range events {
			if e.Type == store.EvReassignFinished {
				// Newest first: once every move on the way has its start, what is older arrived before them.
				if len(onWay) > 0 || e.TsHi >= since {
					var d struct{ Replicas []int32 }
					if err := json.Unmarshal(e.Details, &d); err != nil {
						return err
					}
					a := &arrival{key: e.Subject, at: e.TsHi, replicas: d.Replicas}
					found, waiting[e.Subject] = append(found, a), a
				}
				continue
			}
			var d struct {
				Adding, Removing []int32
			}
			if err := json.Unmarshal(e.Details, &d); err != nil {
				return err
			}
			if a := waiting[e.Subject]; a != nil {
				has := func(b int32) bool { return slices.Contains(a.replicas, b) }
				// A cancelled move ends too: it lacks a broker it was to reach, or keeps one it was to leave.
				a.from, a.to = d.Removing, d.Adding
				a.done = !slices.ContainsFunc(d.Adding, func(b int32) bool { return !has(b) }) && !slices.ContainsFunc(d.Removing, has)
				delete(waiting, e.Subject)
			} else if onWay[e.Subject] {
				delete(onWay, e.Subject)
				if since == 0 || e.TsHi < since {
					since = e.TsHi
				}
			}
		}
		// A move that arrived before the oldest start on the way does not count, its start found or not.
		if len(onWay) == 0 {
			for key, a := range waiting {
				if a.at < since {
					delete(waiting, key)
				}
			}
		}
		read += len(events)
		if next == nil || read >= outsideEventsRead {
			break
		}
		before = next
	}
	if len(onWay) > 0 || len(waiting) > 0 {
		return nil
	}

	ours, err := c.sentByJobs(ctx, since)
	if err != nil {
		return err
	}
	sizes := map[string]int64{}
	leaders := map[string]int32{}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			leaders[source.PartitionKey(tp.Name, p.ID)] = p.Leader
		}
	}
	for _, s := range topo.ReplicaSizes {
		if key := source.PartitionKey(s.Topic, s.Partition); leaders[key] == s.Broker {
			sizes[key] = max(0, s.Size)
		}
	}
	n := 0
	for _, a := range found {
		if a.at < since || !a.done || ours(a.key, a.at) {
			continue
		}
		n++
		if len(out.Arrivals) < outsideArrivalsShown {
			// A topic name holds no "/".
			topic, number, _ := strings.Cut(a.key, "/")
			p, err := strconv.ParseInt(number, 10, 32)
			if err != nil {
				return err
			}
			e := diag.OutsideArrival{Topic: topic, Partition: int32(p), From: orNoBroker(a.from), To: orNoBroker(a.to)}
			if size, ok := sizes[a.key]; ok {
				e.Size = &size
			}
			out.Arrivals = append(out.Arrivals, e)
		}
	}
	out.SinceMs, out.Arrived = since, &n
	return nil
}

func orNoBroker(ids []int32) []int32 {
	if ids == nil {
		return []int32{}
	}
	return ids
}

// sentByJobs says whether a partition that arrived at a date was moved by a job of Koncierge that ran then.
func (c *Cluster) sentByJobs(ctx context.Context, since int64) (func(key string, at int64) bool, error) {
	type run struct {
		from, to int64
		parts    map[string]bool
	}
	var runs []run
	if c.moves != nil {
		list, err := c.moves.Store().MoveJobs(ctx, c.Cfg.ID, outsideFinished)
		if err != nil {
			return nil, err
		}
		for _, j := range list {
			if !j.Active() && j.Ended < since {
				continue
			}
			items, err := c.moves.Store().MoveItems(ctx, j.ID, "", 1<<30, 0)
			if err != nil {
				return nil, err
			}
			r := run{from: j.Created, parts: map[string]bool{}}
			if !j.Active() {
				// The capture that saw the last arrival may come just after the job ended.
				r.to = j.Ended + c.Cfg.Collect.TopologyInterval.Milliseconds()
			}
			for _, it := range items {
				if it.Reached >= store.ReachSent {
					r.parts[source.PartitionKey(it.Topic, it.Partition)] = true
				}
			}
			runs = append(runs, r)
		}
	}
	return func(key string, at int64) bool {
		return slices.ContainsFunc(runs, func(r run) bool { return at >= r.from && (r.to == 0 || at <= r.to) && r.parts[key] })
	}, nil
}
