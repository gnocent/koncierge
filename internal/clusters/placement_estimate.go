package clusters

import (
	"slices"
	"time"

	"koncierge/internal/moves"
	"koncierge/internal/placement"
)

// planEstimate is how long a plan should take once it runs, said before it is launched. The low bound is a floor: the time that
// the busiest broker needs at the throttle, taking what it receives or what it sends as a leader (the throttle limits each
// direction of a broker), or the time of the lots when it is longer (a broker takes five moves at once in each direction, a lot
// every 5 s). The high bound divides it by the part of the throttle that the last comparable job of the cluster held (same kind,
// partitions of a close mean size); without one there is none, and the floor stands alone. It is not applied to the time of the
// lots either: the throttle is not what holds a plan back then.
type planEstimate struct {
	LowS  int64 `json:"low_s"`
	HighS int64 `json:"high_s,omitempty"`
	// Broker and Direction (in: it receives, out: it sends as a leader, lots: the lots are the longer) say what fixes the low bound.
	Broker    int32  `json:"broker"`
	Direction string `json:"direction"`
	// LotsS is the time of the lots, whatever fixes the bound.
	LotsS int64 `json:"lots_s"`
	// Share is the part of the throttle that the last comparable job held, 0 when none says.
	Share float64 `json:"share,omitempty"`
	// NoHigh says why there is no high bound: no_job (no comparable job to take a share from) or lots (the lots fix the low bound,
	// and a share of the throttle says nothing of them).
	NoHigh string `json:"no_high,omitempty"`
}

// meanBytes is the mean size of the partitions that a plan copies (bytes to copy for each), what a past job is compared by; 0 for
// a plan that copies nothing.
func meanBytes(list []placement.Move) int64 {
	var total int64
	var n int
	for _, m := range list {
		if m.Bytes > 0 {
			total += m.Bytes
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return total / int64(n)
}

// estimateOf works out the estimate of a plan; share is the held share of the last comparable job, 0 for none. nil for a plan that copies
// nothing or has no throttle.
func estimateOf(pc placement.Cluster, list []placement.Move, rate int64, share float64) *planEstimate {
	if rate <= 0 {
		return nil
	}
	type ref struct {
		topic string
		id    int32
	}
	parts := make(map[ref]placement.Partition, len(list))
	want := make(map[ref]bool, len(list))
	for _, m := range list {
		want[ref{m.Topic, m.Partition}] = true
	}
	for _, p := range pc.Partitions {
		if want[ref{p.Topic, p.ID}] {
			parts[ref{p.Topic, p.ID}] = p
		}
	}
	in, out := map[int32]int64{}, map[int32]int64{}  // bytes received, bytes sent by a leader
	takes, loses := map[int32]int{}, map[int32]int{} // moves that a broker receives, that it gives up
	copied := false
	for _, m := range list {
		var arriving []int32
		for _, id := range m.To {
			if !slices.Contains(m.From, id) {
				arriving = append(arriving, id)
			}
		}
		if len(arriving) == 0 || m.Bytes <= 0 {
			continue
		}
		copied = true
		p := parts[ref{m.Topic, m.Partition}]
		size := p.Size
		if size <= 0 {
			size = m.Bytes / int64(len(arriving))
		}
		leader := p.Leader
		if leader < 0 || !slices.Contains(m.From, leader) {
			leader = m.From[0]
		}
		for _, id := range arriving {
			in[id] += size
			takes[id]++
		}
		out[leader] += size * int64(len(arriving))
		for _, id := range m.From {
			if !slices.Contains(m.To, id) {
				loses[id]++
			}
		}
	}
	if !copied {
		return nil
	}
	e := &planEstimate{Direction: "in"}
	var most int64
	pick := func(bytes map[int32]int64, direction string) {
		for id, n := range bytes {
			if s := (n + rate - 1) / rate; s > most || (s == most && id < e.Broker) {
				most, e.Broker, e.Direction = s, id, direction
			}
		}
	}
	pick(in, "in")
	pick(out, "out")
	var busiest int
	for _, counts := range []map[int32]int{takes, loses} {
		for _, n := range counts {
			busiest = max(busiest, n)
		}
	}
	e.LotsS = int64((busiest+moves.PerBroker-1)/moves.PerBroker) * int64(moves.Every/time.Second)
	if e.LotsS > most {
		most, e.Direction = e.LotsS, "lots"
		e.Broker = 0
	}
	e.LowS = most
	switch {
	case e.Direction == "lots":
		e.NoHigh = "lots"
	case share > 0:
		e.Share = share
		e.HighS = int64(float64(most)/share + 0.5)
	default:
		e.NoHigh = "no_job"
	}
	return e
}

// low and high are the bounds written into the job at its launch, 0 for a plan with no estimate.
func (e *planEstimate) low() int64 {
	if e == nil {
		return 0
	}
	return e.LowS
}

func (e *planEstimate) high() int64 {
	if e == nil {
		return 0
	}
	return e.HighS
}
