package placement

import (
	"cmp"
	"slices"
)

// Reasons of a refusal of Demote.
const (
	ReasonReassigning = "reassigning"
	ReasonNotInSync   = "no_replica_in_sync"
	// ReasonLedAlready is an election with nothing to do: the first replica leads already when the plan runs.
	ReasonLedAlready = "already_led"
	ReasonNoOther    = "no_other_replica"
)

// Ref names a partition.
type Ref struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
}

// Demotion is what takes the leaders away from brokers: Moves put another replica first (the same brokers, in another
// order, nothing is copied), Elect are the partitions whose first replica is already elsewhere and that an election alone
// delivers, Left are those that cannot be taken.
type Demotion struct {
	Moves []Move
	Elect []Ref
	Left  []Refusal
}

// Demote takes the leaders away from the brokers `away`, for the partitions that have one of them first or as leader.
// The new first replica is in sync, outside `away` and outside `held` (the brokers of the demotions still open), and is
// the first replica of the fewest partitions: each choice counts for the next, so that the leaders spread instead of
// piling on the neighbour. The others keep their order, the old first goes last. The order of the partitions is that of
// their names: the same cluster, the same plan.
func Demote(c Cluster, away, held []int32) Demotion {
	w := newWorld(c)
	out := Demotion{Moves: []Move{}, Elect: []Ref{}, Left: []Refusal{}}
	slices.SortStableFunc(w.parts, func(a, b *part) int {
		return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.ID, b.ID))
	})
	for _, p := range w.parts {
		if len(p.now) == 0 || !slices.Contains(away, p.now[0]) && !slices.Contains(away, p.Leader) {
			continue
		}
		if p.Moving {
			out.Left = append(out.Left, Refusal{p.Topic, p.ID, ReasonReassigning})
			continue
		}
		// An election alone delivers it when the first replica can lead: in sync, alive, outside the brokers held.
		if f := p.now[0]; !slices.Contains(away, f) && !slices.Contains(held, f) && !w.node(f).Lost && (p.ISR == nil || slices.Contains(p.ISR, f)) {
			out.Elect = append(out.Elect, Ref{p.Topic, p.ID})
			continue
		}
		var pick *node
		others, synced := 0, 0
		for _, id := range p.now[1:] {
			if slices.Contains(away, id) || slices.Contains(held, id) || w.node(id).Lost {
				continue
			}
			others++
			if p.ISR != nil && !slices.Contains(p.ISR, id) {
				continue
			}
			synced++
			if n := w.node(id); pick == nil || n.leads < pick.leads || n.leads == pick.leads && n.ID < pick.ID {
				pick = n
			}
		}
		switch {
		case pick == nil && others == 0:
			out.Left = append(out.Left, Refusal{p.Topic, p.ID, ReasonNoOther})
			continue
		case pick == nil:
			out.Left = append(out.Left, Refusal{p.Topic, p.ID, ReasonNotInSync})
			continue
		}
		old := p.now[0]
		after := []int32{pick.ID}
		for _, id := range p.now[1:] {
			if id != pick.ID {
				after = append(after, id)
			}
		}
		after = append(after, old)
		w.node(old).leads--
		pick.leads++
		p.now = after
	}
	out.Moves = w.moves()
	return out
}
