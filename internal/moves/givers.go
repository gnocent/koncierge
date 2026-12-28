package moves

import (
	"slices"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Disk is the space of the log directories of a broker, in bytes: what is used now, their size, and what would be used once the
// job is over (what it has still to receive added, the replicas that leave it and are still there taken off).
type Disk struct {
	Used  int64 `json:"used"`
	Total int64 `json:"total"`
	After int64 `json:"after"`
}

// Giver is what a job takes away from one broker.
type Giver struct {
	Broker int32  `json:"broker"`
	Host   string `json:"host"`
	Rack   string `json:"rack"`
	// Partitions counts those whose replica leaves the broker, Done those that have left; Bytes is the size of these replicas,
	// the partitions that failed or were cancelled left out.
	Partitions int   `json:"partitions"`
	Done       int   `json:"done"`
	Bytes      int64 `json:"bytes"`
	// ServeBytes is what the broker has still to send as the leader of partitions being moved: who serves the copy, not who
	// gives a replica.
	ServeBytes int64 `json:"serve_bytes"`
	Disk       *Disk `json:"disk,omitempty"`
}

// leaving lists the brokers that a partition loses: those of Before that After has not.
func leaving(it store.MoveItem) []int32 {
	var out []int32
	for _, id := range it.Before {
		if !slices.Contains(it.After, id) {
			out = append(out, id)
		}
	}
	return out
}

type replicaOn struct {
	ref    source.PartitionRef
	broker int32
}

// GiversOf works out, broker by broker and sorted, what a job takes away. Pure.
func GiversOf(in ReceiversInput) []Giver {
	topo := in.Topo
	if topo == nil {
		topo = &source.Topology{}
	}
	size := map[replicaOn]int64{}
	for _, s := range topo.ReplicaSizes {
		size[replicaOn{source.PartitionRef{Topic: s.Topic, Partition: s.Partition}, s.Broker}] = s.Size
	}
	by := map[int32]*Giver{}
	var todo, moving []store.MoveItem
	for _, it := range in.Items {
		for _, id := range leaving(it) {
			g := by[id]
			if g == nil {
				g = &Giver{Broker: id}
				by[id] = g
			}
			g.Partitions++
			if it.State == store.ItemFailed || it.State == store.ItemCancelled {
				continue
			}
			if it.State == store.ItemDone {
				g.Done++
			}
			// A factor that only goes down brings nothing: the size of the replica is then the one that was read.
			if n := len(arriving(it)); n > 0 {
				g.Bytes += it.Bytes / int64(n)
			} else {
				g.Bytes += size[replicaOn{refOf(it), id}]
			}
		}
		if it.State == store.ItemPending || it.State == store.ItemMoving {
			todo = append(todo, it)
		}
		if it.State == store.ItemMoving {
			moving = append(moving, it)
		}
	}
	_, byPartition, _ := Copied(0, moving, topo.ReplicaSizes)
	loads, _ := BrokerLoads(todo, byPartition, topo)
	for _, l := range loads {
		if g := by[l.Broker]; g != nil {
			g.ServeBytes = l.SendBytes
		}
	}
	for _, b := range topo.Brokers {
		if g := by[b.ID]; g != nil {
			g.Host, g.Rack = b.Host, b.Rack
		}
	}
	disks := disksOf(in.Items, topo)
	out := make([]Giver, 0, len(by))
	for id, g := range by {
		g.Disk = disks[id]
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b Giver) int { return int(a.Broker) - int(b.Broker) })
	return out
}

// disksOf gives the disk of each broker of the capture whose directories were all read; one that is unreadable or offline
// leaves its broker out.
func disksOf(items []store.MoveItem, topo *source.Topology) map[int32]*Disk {
	out := map[int32]*Disk{}
	seen := map[int32]bool{}
	for _, d := range topo.LogDirs {
		if !seen[d.Broker] {
			seen[d.Broker] = true
			if used, total, whole := topo.DiskBytes(d.Broker); whole {
				out[d.Broker] = &Disk{Used: used, Total: total}
			}
		}
	}
	for _, b := range topo.Brokers {
		if d := out[b.ID]; d != nil {
			d.After = d.Used
		}
	}
	var moving []store.MoveItem
	gone := map[replicaOn]bool{}
	for _, it := range items {
		if it.State == store.ItemFailed || it.State == store.ItemCancelled {
			continue
		}
		for _, id := range leaving(it) {
			gone[replicaOn{refOf(it), id}] = true
		}
		if it.State == store.ItemDone {
			continue
		}
		ids := arriving(it)
		for _, id := range ids {
			if d := out[id]; d != nil {
				d.After += it.Bytes / int64(len(ids))
			}
		}
		if it.State == store.ItemMoving {
			moving = append(moving, it)
		}
	}
	for id, n := range CopiedByReceiver(nil, moving, topo.ReplicaSizes) {
		if d := out[id]; d != nil {
			d.After -= n
		}
	}
	for _, s := range topo.ReplicaSizes {
		if d := out[s.Broker]; d != nil && gone[replicaOn{source.PartitionRef{Topic: s.Topic, Partition: s.Partition}, s.Broker}] {
			d.After -= s.Size
		}
	}
	for _, d := range out {
		d.After = max(0, d.After)
	}
	return out
}

// SlowHost is a machine that holds a job back: all the receivers that are slow are on it, while one elsewhere reaches the
// throttle. Rate is the mean speed of its slow brokers, bytes per second.
type SlowHost struct {
	Host    string  `json:"host"`
	Brokers []int32 `json:"brokers"`
	Rate    float64 `json:"rate"`
}

// SlowHostOf says the machine that holds a job back, from the paces of its receivers; nil when there is none.
func SlowHostOf(receivers []Receiver) *SlowHost {
	var out SlowHost
	var sum float64
	for _, r := range receivers {
		if r.Pace != PaceSlow {
			continue
		}
		if r.Host == "" || out.Host != "" && r.Host != out.Host {
			return nil
		}
		out.Host = r.Host
		out.Brokers = append(out.Brokers, r.Broker)
		sum += r.Rate
	}
	if out.Host == "" || !slices.ContainsFunc(receivers, func(r Receiver) bool { return r.Pace == PaceCapped && r.Host != out.Host }) {
		return nil
	}
	out.Rate = sum / float64(len(out.Brokers))
	return &out
}

// Faster is what the next notch of the throttle would gain: Rate is that notch in bytes per second, EndMs the soonest end of
// the job under it, Broker the one that would then finish last.
type Faster struct {
	Rate   int64 `json:"rate"`
	Broker int32 `json:"broker"`
	EndMs  int64 `json:"end_ms"`
}

// FasterOf says what a higher throttle would gain, only when the receiver that finishes last is held by the throttle: those
// that reach it, or whose speed is not measured, are taken at the new one, the others at their own. nil when there is nothing to
// gain or the guardrail (MiB/s) is reached.
func FasterOf(receivers []Receiver, job store.MoveJob, maxMiB float64, now time.Time) *Faster {
	var last *Receiver
	for i, r := range receivers {
		if r.EndMs > 0 && (last == nil || r.EndMs > last.EndMs) {
			last = &receivers[i]
		}
	}
	next := nextNotch(job.Rate, maxMiB)
	if job.State != store.MoveRunning || next == 0 || last == nil || last.Pace != PaceCapped {
		return nil
	}
	out := Faster{Rate: next}
	for _, r := range receivers {
		left := r.TotalBytes - r.CopiedBytes
		if left <= 0 || r.Moving+r.Pending == 0 {
			continue
		}
		rate := float64(next)
		if r.Rate > 0 && r.Pace != PaceCapped {
			rate = r.Rate
		}
		if end := now.UnixMilli() + int64(float64(left)/rate*1000); end > out.EndMs {
			out.EndMs, out.Broker = end, r.Broker
		}
	}
	if out.EndMs == 0 || out.EndMs >= last.EndMs {
		return nil
	}
	return &out
}

// DisksOf gives the disk of each broker of the capture whose directories were all read, with what it holds once the moves
// (as the topology tells them, or as a job lists them) are over: the one reading of the level a copy leads to.
func DisksOf(items []store.MoveItem, topo *source.Topology) map[int32]*Disk {
	return disksOf(items, topo)
}
