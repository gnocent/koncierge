package clusters

import (
	"cmp"
	"errors"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// NewCopy is the source of a pair whose replica comes from no broker of the partition: the factor was raised, the replica is a new copy.
// It is not 0, which is a broker like another.
const NewCopy int32 = -1

// MovePair is what a job moves from one broker to another: the replicas that leave From and arrive on To.
type MovePair struct {
	From int32 `json:"from"`
	To   int32 `json:"to"`
	// Partitions is how many partitions of the job carry the pair; Counts splits them by state.
	Partitions int            `json:"partitions"`
	Counts     map[string]int `json:"counts"`
	// Bytes is what the pair asks to copy in all; Copied what is copied of it (a partition done is all copied); Left what remains
	// to copy: the partitions failed or cancelled are out of it.
	Bytes  int64 `json:"bytes"`
	Copied int64 `json:"copied"`
	Left   int64 `json:"left"`
	// Done says that every partition of the pair is done.
	Done bool `json:"done"`
}

// movePairs works out the pairs of a job from its partitions. In each partition the replicas that leave (Before without After)
// and those that arrive (After without Before) are matched by rank; an arrival without a departure (the factor raised) comes from
// NewCopy, and a departure without an arrival gives no pair: it is counted in dropped (the replicas given up). A change of order
// alone moves nothing. The copy of a partition is shared evenly by its arrivals (the rule of moves.BrokerLoads); copied gives what
// the partitions in progress have copied. The pairs are sorted by source, then by target. Pure.
func movePairs(items []store.MoveItem, copied map[source.PartitionRef]int64) (pairs []MovePair, dropped int) {
	type key struct{ from, to int32 }
	by := map[key]*MovePair{}
	for _, it := range items {
		var leave, arrive []int32
		for _, id := range it.Before {
			if !slices.Contains(it.After, id) {
				leave = append(leave, id)
			}
		}
		for _, id := range it.After {
			if !slices.Contains(it.Before, id) {
				arrive = append(arrive, id)
			}
		}
		if len(arrive) == 0 {
			dropped += len(leave)
			continue
		}
		dropped += max(0, len(leave)-len(arrive))
		n := int64(len(arrive))
		var done, left int64
		switch it.State {
		case store.ItemDone:
			done = it.Bytes
		case store.ItemMoving:
			done = min(it.Bytes, max(0, copied[source.PartitionRef{Topic: it.Topic, Partition: it.Partition}]))
		}
		if it.State == store.ItemPending || it.State == store.ItemMoving {
			left = it.Bytes - done
		}
		for i, to := range arrive {
			from := NewCopy
			if i < len(leave) {
				from = leave[i]
			}
			p := by[key{from, to}]
			if p == nil {
				p = &MovePair{From: from, To: to, Counts: map[string]int{}}
				by[key{from, to}] = p
			}
			p.Partitions++
			p.Counts[it.State]++
			p.Bytes += it.Bytes / n
			p.Copied += done / n
			p.Left += left / n
		}
	}
	pairs = make([]MovePair, 0, len(by))
	for _, p := range by {
		p.Done = p.Counts[store.ItemDone] == p.Partitions
		pairs = append(pairs, *p)
	}
	slices.SortFunc(pairs, func(a, b MovePair) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return pairs, dropped
}

func registerMovePairs(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/moves/{job}/pairs", api.Reader, h.movePairs)
}

// movePairs answers from the store and the last capture: nothing is asked of the cluster.
func (h *handlers) movePairs(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, ok := h.jobID(w, r)
	if !ok {
		return
	}
	job, err := h.s.Store().MoveJobByID(r.Context(), c.Cfg.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, api.NotFound("unknown job"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	items, err := h.s.Store().MoveItemsFailing(r.Context(), id, "", "", 1<<30, 0)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var copied map[source.PartitionRef]int64
	if c.moves != nil {
		if _, copied, _, err = c.moves.Progress(r.Context(), job); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	pairs, dropped := movePairs(items, copied)
	api.WriteJSON(w, http.StatusOK, struct {
		Pairs   []MovePair `json:"pairs"`
		Dropped int        `json:"dropped"`
	}{pairs, dropped})
}
