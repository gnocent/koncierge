package moves

import (
	"cmp"
	"slices"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// ETAWaiting is the state of a receiver that has something left and no partition in progress: it waits for its turn.
const ETAWaiting = "waiting"

// The pace of a receiver against the throttle of its job.
const (
	PaceCapped = "capped" // 0.9 of the throttle or more
	PaceSlow   = "slow"   // under 0.6 of the throttle
	PaceFree   = "free"
)

const (
	paceCapped = 0.9
	paceSlow   = 0.6
)

// Receiver is how far one broker that a job brings replicas to has got.
type Receiver struct {
	Broker int32  `json:"broker"`
	Host   string `json:"host"`
	Rack   string `json:"rack"`
	// The partitions of the job that arrive on the broker, in all and by state (the cancelled ones only count in Partitions).
	Partitions int `json:"partitions"`
	Moving     int `json:"moving"`
	Pending    int `json:"pending"`
	Done       int `json:"done"`
	Failed     int `json:"failed"`
	// TotalBytes leaves out the partitions that failed or were cancelled.
	TotalBytes  int64 `json:"total_bytes"`
	CopiedBytes int64 `json:"copied_bytes"`
	// CopiedAtLeast says that the sizes of the broker are not read while partitions arrive on it: CopiedBytes is a minimum.
	CopiedAtLeast bool `json:"copied_at_least,omitempty"`
	// Fresh says that the broker carries no replica but those the job brings it; Lost that the last capture does not have it.
	Fresh bool `json:"fresh"`
	Lost  bool `json:"lost"`
	// State is one of the states of an estimate, or waiting; empty when the broker has nothing left or the job has ended.
	// Rate (bytes per second), EndMs and Pace are left out when they are not measured: never 0 for unknown.
	Rate  float64 `json:"rate,omitempty"`
	State string  `json:"state,omitempty"`
	EndMs int64   `json:"end_ms,omitempty"`
	// EndedMs is the date of the reading that found nothing more to receive.
	EndedMs int64  `json:"ended_ms,omitempty"`
	Pace    string `json:"pace,omitempty"`
	// Disk is left out when a directory of the broker was not read.
	Disk *Disk `json:"disk,omitempty"`
}

// ReceiversInput is what the receivers of a job are worked out from.
type ReceiversInput struct {
	Job   store.MoveJob
	Items []store.MoveItem // all those of the job
	Topo  *source.Topology // the last capture, nil when there is none
	// Samples are the readings of the job by date, Rows those of its brokers by date (see store.MoveSamplesSince). EndedMs is only right from all the rows
	// (store.MoveBrokerSamples): the others carry old values over to their first date.
	Samples []store.MoveSample
	Rows    []store.MoveBrokerSample
	Now     time.Time
}

// ReceiversOf works out, broker by broker and sorted, what a job brings and how it goes: the estimate is that of the job,
// made of the readings of the broker alone. Pure: nothing is asked of the cluster.
func ReceiversOf(in ReceiversInput) []Receiver {
	topo := in.Topo
	if topo == nil {
		topo = &source.Topology{}
	}
	by := map[int32]*Receiver{}
	brought := map[int32]map[source.PartitionRef]bool{}
	var done, moving []store.MoveItem
	for _, it := range in.Items {
		ids := arriving(it)
		for _, id := range ids {
			r := by[id]
			if r == nil {
				r = &Receiver{Broker: id, Lost: in.Topo != nil, Fresh: in.Topo != nil}
				by[id], brought[id] = r, map[source.PartitionRef]bool{}
			}
			brought[id][refOf(it)] = true
			r.Partitions++
			switch it.State {
			case store.ItemMoving:
				r.Moving++
			case store.ItemPending:
				r.Pending++
			case store.ItemDone:
				r.Done++
			case store.ItemFailed:
				r.Failed++
				continue
			default: // cancelled
				continue
			}
			r.TotalBytes += it.Bytes / int64(len(ids))
		}
		switch it.State {
		case store.ItemDone:
			done = append(done, it)
		case store.ItemMoving:
			moving = append(moving, it)
		}
	}
	for _, b := range topo.Brokers {
		if r := by[b.ID]; r != nil {
			r.Host, r.Rack, r.Lost = b.Host, b.Rack, false
		}
	}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			for _, id := range p.Replicas {
				if r := by[id]; r != nil && !brought[id][source.PartitionRef{Topic: tp.Name, Partition: p.ID}] {
					r.Fresh = false
				}
			}
		}
	}
	rows := map[int32][]store.MoveBrokerSample{}
	for _, b := range in.Rows {
		rows[b.Broker] = append(rows[b.Broker], b)
	}
	copied := CopiedByReceiver(done, moving, topo.ReplicaSizes)
	unread := Unread(moving, topo.ReplicaSizes)
	disks := disksOf(in.Items, topo)
	bound := boundReceivers(moving, topo.ReplicaSizes)
	out := make([]Receiver, 0, len(by))
	for id, r := range by {
		r.Disk = disks[id]
		r.CopiedBytes, r.CopiedAtLeast = copied[id], unread[id]
		r.Fresh = r.Fresh && !r.Lost
		switch {
		case r.Moving+r.Pending == 0:
			r.EndedMs = endedAt(r, rows[id], in.Job.Ended)
		case in.Job.Active():
			in.estimate(r, rows[id], topo, bound[id])
		}
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b Receiver) int { return int(a.Broker) - int(b.Broker) })
	return out
}

// endedAt is the date of the first row that has all the broker had to receive. A job that ended before the sizes were read
// again gives its own end; a job of before the rows says nothing.
func endedAt(r *Receiver, rows []store.MoveBrokerSample, ended int64) int64 {
	if r.Done == 0 || len(rows) == 0 {
		return 0
	}
	var at int64
	for _, b := range rows {
		switch {
		// Empty partitions are all there from the start: only the broker no longer receiving says it has ended.
		case b.Copied < r.TotalBytes || r.TotalBytes == 0 && !b.Idle:
			at = 0
		case at == 0:
			at = b.At
		}
	}
	return cmp.Or(at, ended)
}

// estimate gives a receiver with something left its state, speed and end, from the readings since its first row. bound says
// that a replica it is receiving has reached its planned size: its count no longer moves, whatever it copies.
func (in ReceiversInput) estimate(r *Receiver, rows []store.MoveBrokerSample, topo *source.Topology, bound bool) {
	paused := in.Job.State == store.MovePaused
	muted := silent(topo, r.Broker)
	switch {
	case r.Lost:
		r.State = ETAPartial
		return
	case !paused && !muted && r.Moving == 0:
		// Judged before the estimate, which would call a broker that copies nothing stalled.
		r.State = ETAWaiting
		return
	}
	var samples []store.MoveSample
	var now, was store.MoveBrokerSample
	started := false
	for _, m := range in.Samples {
		for ; len(rows) > 0 && rows[0].At <= m.At; rows = rows[1:] {
			now, started = rows[0], true
		}
		if !started {
			continue
		}
		// Nothing copied while the broker waited for its turn, at one end or the other, is no speed of its own.
		m.Idle = len(samples) > 0 && now.Copied == was.Copied && (now.Idle || was.Idle)
		m.Copied, m.Receivers, m.Muted = now.Copied, 1, 0
		if now.Muted {
			m.Muted = 1
		}
		was = now
		samples = append(samples, m)
	}
	var quiet []int32
	if muted {
		quiet = []int32{r.Broker}
	}
	input := ETAInput{Samples: samples, LeftBytes: max(0, r.TotalBytes-r.CopiedBytes), LeftParts: r.Moving + r.Pending,
		Paused: paused, BytesKnown: len(topo.ReplicaSizes) > 0, SizesEvery: time.Duration(topo.LogDirsEvery) * time.Millisecond,
		Muted: quiet, PerBroker: in.Job.PerBroker, Now: in.Now}
	eta := Estimate(input)
	if bound && eta.State == ETAStalled {
		eta.State = ETAMeasuring
	}
	r.State, r.EndMs = eta.State, eta.EndMs
	if bound && input.LeftBytes == 0 {
		r.EndMs = 0 // still copying, past what was planned: what is left is not known
	}
	if eta.State != ETARunning && eta.State != ETABytesUnknown || eta.Rate <= 0 {
		return
	}
	r.Rate = eta.Rate
	if eta.State != ETARunning || bound {
		return
	}
	// The pace is that against the throttle in force: the readings taken under another say nothing of it.
	since := len(samples)
	for since > 0 && samples[since-1].Rate == in.Job.Rate {
		since--
	}
	input.Samples = samples[since:]
	held := Estimate(input)
	limit := float64(in.Job.Rate)
	if held.State != ETARunning || limit <= 0 {
		return
	}
	// Under the pace of the lots (see Estimate), small partitions cannot reach the throttle: that is no slowness.
	reach := limit
	if n := r.Moving + r.Pending + r.Done; n > 0 {
		per := cmp.Or(max(0, in.Job.PerBroker), PerBroker)
		reach = min(limit, float64(per)*float64(r.TotalBytes)/float64(n)/Every.Seconds())
	}
	switch {
	case held.Rate >= paceCapped*limit:
		r.Pace = PaceCapped
	case held.Rate < paceSlow*reach:
		r.Pace = PaceSlow
	default:
		r.Pace = PaceFree
	}
}
