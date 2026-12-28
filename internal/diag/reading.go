package diag

import (
	"slices"

	"koncierge/internal/source"
)

// Reading is what the advice of every broker, rack and machine shares: the layout and what each broker holds, gathered
// in one pass over the partitions, so that judging them all does not read the partitions once for each.
type Reading struct {
	l    *layout
	held map[int32]*holding
}

// holding is what one broker holds.
type holding struct {
	// replicas counts the partitions it holds a copy of, late those it is out of the ISR of, away those it should lead
	// and does not.
	replicas, late, away int
	// from is the one leader of the late copies, -1 when a partition has none, and severalFrom that they differ.
	from        int32
	severalFrom bool
	// led are the partitions it leads, in the order of the reading.
	led []ledRef
}

type ledRef struct {
	tp *source.Topic
	p  *source.Partition
}

var holdingNothing = &holding{}

func (r *Reading) of(id int32) *holding {
	if h := r.held[id]; h != nil {
		return h
	}
	return holdingNothing
}

// NewReading reads the partitions of in once; nil without a topology.
func NewReading(in Input) *Reading {
	if in.Topology == nil {
		return nil
	}
	r := &Reading{l: newLayout(in), held: map[int32]*holding{}}
	at := func(id int32) *holding {
		h := r.held[id]
		if h == nil {
			h = &holding{}
			r.held[id] = h
		}
		return h
	}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if p.Leader >= 0 {
				h := at(p.Leader)
				h.led = append(h.led, ledRef{tp, p})
			}
			for k, id := range p.Replicas {
				if slices.Contains(p.Replicas[:k], id) {
					continue
				}
				h := at(id)
				h.replicas++
				if roleOn(p, id) == RoleOutOfISR {
					if h.late == 0 {
						h.from = p.Leader
					} else if h.from != p.Leader {
						h.severalFrom = true
					}
					h.late++
				}
				if k == 0 && len(p.Replicas) >= 2 && p.Leader >= 0 && p.Leader != id && len(p.Adding) == 0 &&
					len(p.Removing) == 0 && slices.Contains(p.ISR, id) {
					h.away++
				}
			}
		}
	}
	return r
}
