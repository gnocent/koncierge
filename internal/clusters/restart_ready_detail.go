package clusters

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// What the verdict of restart-ready rests on, named: the brokers stopped elsewhere, those late on a partition of the unit, and
// the tightest of these partitions once the unit is stopped.

// ReadyStopped is a broker of another unit that is down; Since (Unix ms) is absent when no event dates it.
type ReadyStopped struct {
	Broker int32 `json:"broker"`
	Since  int64 `json:"since,omitempty"`
}

// ReadyLate is a running broker outside the unit whose copies of partitions the unit holds are out of the ISR.
type ReadyLate struct {
	Broker     int32 `json:"broker"`
	Partitions int   `json:"partitions"`
	// First is one of them, topic/partition.
	First string `json:"first"`
	// Since is the oldest exit from the ISR (Unix ms), absent when no event dates it.
	Since int64 `json:"since,omitempty"`
	// MissingBytes is what these copies lack, EndMs when the last one should be back (Unix ms): estimates, absent unless every
	// copy tells it.
	MissingBytes *int64 `json:"missing_bytes,omitempty"`
	EndMs        int64  `json:"end_ms,omitempty"`
}

// ReadyMargin is the partition of the unit that stays closest to its minimum once the unit is stopped: the replicas left in
// its ISR, its min.insync.replicas and its replication factor.
type ReadyMargin struct {
	Left   int `json:"left"`
	Min    int `json:"min"`
	Factor int `json:"factor"`
}

// sharedLate walks the partitions the unit holds: the late copies of the brokers outside it and not stopped, by broker, and the
// margin (nil: no such partition, or a minimum not read).
func sharedLate(t *source.Topology, unit, stopped []int32) (map[int32][]string, *ReadyMargin) {
	late := map[int32][]string{}
	var margin *ReadyMargin
	unread := false
	for i := range t.Topics {
		tp := &t.Topics[i]
		for _, p := range tp.Partitions {
			held := slices.ContainsFunc(p.Replicas, func(b int32) bool { return slices.Contains(unit, b) && !slices.Contains(p.Adding, b) })
			if !held {
				continue
			}
			left, factor := 0, 0
			for _, b := range p.Replicas {
				if slices.Contains(p.Adding, b) {
					continue
				}
				factor++
				outside := !slices.Contains(unit, b) && !slices.Contains(stopped, b)
				switch {
				case !outside:
				case slices.Contains(p.ISR, b):
					left++
				default:
					late[b] = append(late[b], source.PartitionKey(tp.Name, p.ID))
				}
			}
			if tp.ConfigUnread || tp.MinISR <= 0 {
				unread = true
				continue
			}
			m := ReadyMargin{Left: left, Min: int(tp.MinISR), Factor: factor}
			if margin == nil || m.Left-m.Min < margin.Left-margin.Min || (m.Left-m.Min == margin.Left-margin.Min && m.Left < margin.Left) {
				margin = &m
			}
		}
	}
	if unread {
		return late, nil
	}
	return late, margin
}

// stoppedSince dates each broker stopped by its latest departure.
func (c *Cluster) stoppedSince(ctx context.Context, at int64, stopped []int32) ([]ReadyStopped, error) {
	out := []ReadyStopped{}
	if len(stopped) == 0 {
		return out, nil
	}
	var subjects []string
	for _, b := range stopped {
		subjects = append(subjects, strconv.Itoa(int(b)))
	}
	events, err := c.eventsOf(ctx, at-lostWindow, at, store.EventFilter{Types: []string{store.EvBrokerLeft}, Subjects: subjects})
	if err != nil {
		return nil, err
	}
	for i, b := range stopped {
		s := ReadyStopped{Broker: b}
		for _, e := range events { // newest first
			if e.Subject == subjects[i] {
				s.Since = e.TsHi
				break
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// lateBrokers names the late brokers, with what their late copies lack.
func (c *Cluster) lateBrokers(ctx context.Context, t *source.Topology, late map[int32][]string) ([]ReadyLate, error) {
	out := []ReadyLate{}
	if len(late) == 0 {
		return out, nil
	}
	snap := c.coll.Latest()
	for _, b := range slices.Sorted(maps.Keys(late)) {
		keys := late[b]
		slices.Sort(keys)
		l := ReadyLate{Broker: b, Partitions: len(keys), First: keys[0]}
		since, err := c.outSinceOf(ctx, t.At, b, keys)
		if err != nil {
			return nil, err
		}
		for _, ms := range since {
			if l.Since == 0 || ms < l.Since {
				l.Since = ms
			}
		}
		var missing, eta int64
		read, catching := 0, true
		for _, g := range diag.ReplicaGaps(t, t.ReplicaSizes, snap.SteadySizesBefore(), t.LogDirsAt, snap.SizesBeforeAt, b) {
			if _, ok := slices.BinarySearch(keys, source.PartitionKey(g.Topic, g.Partition)); !ok || g.State == diag.GapUnknown {
				continue
			}
			read++
			missing += g.Gap
			switch {
			case g.ETASeconds != nil:
				eta = max(eta, *g.ETASeconds)
			default: // even with nothing left to copy, a copy still out has no known end
				catching = false
			}
		}
		if read == len(keys) {
			l.MissingBytes = &missing
			if end := t.LogDirsAt + eta*1000; catching && t.LogDirsAt > 0 && end > c.clk.Now().UnixMilli() {
				l.EndMs = end
			}
		}
		out = append(out, l)
	}
	return out, nil
}

// ReadyWider is the machine or the rack the unit is part of, judged as one stop.
type ReadyWider struct {
	Brokers []int32                 `json:"brokers"`
	State   operations.ReadyVerdict `json:"state"`
	Last    *bool                   `json:"last,omitempty"`
}

// wider judges the unit of that kind that holds every broker of ids; nil when none does (the rack has several machines).
func (c *Cluster) wider(in diag.Input, kind string, ids []int32) *ReadyWider {
	for _, u := range operations.Units(in, kind, known(in)) {
		if slices.ContainsFunc(ids, func(b int32) bool { return !slices.Contains(u.Brokers, b) }) {
			continue
		}
		out := &ReadyWider{Brokers: u.Brokers, State: c.readyOf(in, kind, u.Brokers).Verdict}
		if q := in.Topology.Quorum; q != nil && len(q.Voters) > 0 {
			last := slices.Contains(u.Brokers, q.LeaderID)
			out.Last = &last
		}
		return out
	}
	return nil
}

// readyGroups counts the groups that read a partition the unit leads or that it coordinates, and what they have not read on
// those partitions. Both are absent without offsets; unread also when one lag is not known.
func readyGroups(t *source.Topology, o *source.OffsetsSample, lag func(group, topic string, p int32) (int64, bool), unit []int32) (*int, *int64) {
	if o == nil {
		return nil, nil
	}
	by := diag.BrokerGroups(t, o, lag)
	names := map[string]bool{}
	var unread int64
	known := true
	for _, b := range unit {
		for _, g := range by[b] {
			if g.Partitions == 0 && !g.Coordinator {
				continue
			}
			names[g.Group] = true
			unread += g.Lag
			known = known && g.LagKnown
		}
	}
	n := len(names)
	if !known {
		return &n, nil
	}
	return &n, &unread
}
