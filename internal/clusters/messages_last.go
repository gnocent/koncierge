package clusters

import (
	"container/heap"
	"context"
	"net/http"
	"slices"
	"sync"

	"koncierge/internal/api"
)

// maxLastPartitions bounds the partitions that a reading of the last offsets of every partition touches: it
// lists the offsets once for all and reads a short window of each.
const maxLastPartitions = 1000

// lastInfo says what a reading of the last offsets of a topic went over: the offsets it asked for, the
// ones of the window it resolved (fewer than asked when the logs hold fewer, and each one not a message
// when the topic is compacted or transactional: a gap, a marker), the partitions it touched and the ones that
// its time left unread.
type lastInfo struct {
	// Asked is N of last=N.
	Asked int `json:"asked"`
	// Offsets is the offsets that the window holds, from where each partition starts to the end that was listed.
	Offsets int64 `json:"offsets"`
	// Partitions is the partitions that the window reaches (the ones that hold something).
	Partitions int `json:"partitions"`
	// Unread is the partitions that the budget of time left unread.
	Unread int `json:"unread,omitempty"`
	// OnePerPartition says that there are more partitions than N: the window is the last offset of each, and
	// the N most recent messages of those are kept.
	OnePerPartition bool `json:"one_per_partition,omitempty"`
}

// lastParam gives the N of last=N, when the request has it: the last N offsets of a log, from 1 to the
// greatest page.
func lastParam(r *http.Request) (n int, has bool, err error) {
	if !r.URL.Query().Has("last") {
		return 0, false, nil
	}
	n, err = api.IntParam(r, "last", 0, 1, maxMessages)
	return n, true, err
}

// lastWindow is the window of last on one partition: from N offsets before the end of the log that it lists now
// (or from its start, when it holds less) to that end, excluded, so that what is written while it reads is not
// read. It goes with no other start or end.
func (h *handlers) lastWindow(ctx context.Context, r *http.Request, c *Cluster, topic string, partition int32) (from int64, until *untilBound, err error) {
	q := r.URL.Query()
	for _, name := range []string{"offset", "from", "until", "until_offset"} {
		if q.Get(name) != "" {
			return 0, nil, api.BadRequest("last is a start and an end: it goes with no " + name)
		}
	}
	for _, name := range []string{"around", "before", "after"} {
		if q.Has(name) {
			return 0, nil, api.BadRequest("last is a start and an end: it goes with no " + name)
		}
	}
	n, _, err := lastParam(r)
	if err != nil {
		return 0, nil, err
	}
	sample, err := c.src.Offsets(ctx, []string{topic}, []string{})
	if err != nil {
		return 0, nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
	}
	if sample == nil {
		return 0, nil, api.Error(http.StatusBadGateway, "cluster_unreachable", errNoOffset.Error())
	}
	end, ok := sample.End[topic][partition]
	if !ok {
		return 0, nil, api.Error(http.StatusBadGateway, "cluster_unreachable", errNoOffset.Error())
	}
	from = max(sample.Start[topic][partition], end-int64(n))
	return from, &untilBound{byOffset: true, resolved: end, offset: end}, nil
}

// lastOf is the account of a reading of last on one partition, nil when the request has no last.
func lastOf(r *http.Request, from int64, until *untilBound) *lastInfo {
	n, has, _ := lastParam(r)
	if !has || until == nil {
		return nil
	}
	offsets := max(0, until.resolved-from)
	parts := 1
	if offsets == 0 {
		parts = 0
	}
	return &lastInfo{Asked: n, Offsets: offsets, Partitions: parts}
}

// lastShares shares the N offsets of a reading of every partition among the partitions, by what each holds
// (sizes: the offsets between its start and its end): each one that holds something gets one, the rest goes
// in proportion to what it holds beyond it, the largest remainders first, and no partition gets more than it
// holds. When the partitions hold N or fewer, all of it is read; when more partitions hold something than N, each
// gets its last offset (onePer) and the N most recent messages of those are kept by the caller.
func lastShares(n int, ids []int32, sizes map[int32]int64) (share map[int32]int64, onePer bool) {
	share = map[int32]int64{}
	var held int64
	var nonEmpty []int32
	for _, id := range ids {
		if sizes[id] > 0 {
			held += sizes[id]
			nonEmpty = append(nonEmpty, id)
		}
	}
	switch {
	case held <= int64(n):
		for _, id := range nonEmpty {
			share[id] = sizes[id]
		}
		return share, false
	case len(nonEmpty) > n:
		for _, id := range nonEmpty {
			share[id] = 1
		}
		return share, true
	}
	var spare int64 // what the partitions hold beyond their first offset
	for _, id := range nonEmpty {
		share[id] = 1
		spare += sizes[id] - 1
	}
	rest := int64(n - len(nonEmpty))
	type frac struct {
		id  int32
		rem int64
	}
	var fracs []frac
	given := int64(0)
	for _, id := range nonEmpty {
		extra := rest * (sizes[id] - 1) / spare
		share[id] += extra
		given += extra
		fracs = append(fracs, frac{id, rest * (sizes[id] - 1) % spare})
	}
	slices.SortStableFunc(fracs, func(a, b frac) int { return int(b.rem - a.rem) })
	for left := rest - given; left > 0; {
		moved := false
		for _, f := range fracs {
			if left > 0 && share[f.id] < sizes[f.id] {
				share[f.id]++
				left--
				moved = true
			}
		}
		if !moved {
			break
		}
	}
	return share, false
}

// lastAllWindow lists the offsets of the topic once and gives the window of each partition: the last of its
// share of N offsets (see lastShares), to the end that was listed. A partition that the listing does not give is
// left out of the window and is told lost by startReads.
func lastAllWindow(ctx context.Context, c *Cluster, topic string, ids []int32, n int) (window, *lastInfo, error) {
	sample, err := c.src.Offsets(ctx, []string{topic}, []string{})
	if err != nil {
		return window{}, nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
	}
	if sample == nil {
		return window{}, nil, api.Error(http.StatusBadGateway, "cluster_unreachable", errNoOffset.Error())
	}
	ends, starts := sample.End[topic], sample.Start[topic]
	sizes := map[int32]int64{}
	for _, id := range ids {
		if e, ok := ends[id]; ok {
			sizes[id] = max(0, e-starts[id])
		}
	}
	share, onePer := lastShares(n, ids, sizes)
	win := window{from: map[int32]int64{}, until: map[int32]int64{}, end: map[int32]int64{}, lost: map[int32]error{}}
	if b, ok := c.src.(bulkSource); ok {
		win.open = b.OpenReader
	}
	info := &lastInfo{Asked: n, OnePerPartition: onePer}
	for _, id := range ids {
		e, ok := ends[id]
		if !ok {
			continue
		}
		win.from[id], win.until[id], win.end[id] = e-share[id], e, e
		info.Offsets += share[id]
		if share[id] > 0 {
			info.Partitions++
		}
	}
	return win, info, nil
}

// newestKeeper holds the messages that a reading of last keeps under the 8 MiB ceiling: the NEWEST ones
// (that is what "last" promises), where a page that stops at its ceiling keeps the oldest. Each message read
// is added; when what is held goes over the ceiling, the oldest of all the partitions goes (at least the
// newest one stays, as a page always gives its first). What it drops is told by dropped, and the reading
// ends as a page that was cut (stopped: bytes). It holds the ceiling and one message at most, whatever
// the window: the readers of the partitions that run at the same time add to it.
type newestKeeper struct {
	mu      sync.Mutex
	h       messageHeap
	ceiling int
	held    int
	dropped int
}

// newNewestKeeper makes a keeper that orders by less (the offset for one partition, the date for all).
func newNewestKeeper(ceiling int, less func(a, b messageOut) bool) *newestKeeper {
	return &newestKeeper{h: messageHeap{less: less}, ceiling: ceiling}
}

func (k *newestKeeper) add(m messageOut) {
	k.mu.Lock()
	defer k.mu.Unlock()
	heap.Push(&k.h, m)
	k.held += m.read
	for k.held > k.ceiling && len(k.h.items) > 1 {
		old := heap.Pop(&k.h).(messageOut)
		k.held -= old.read
		k.dropped++
	}
}

// found gives what is held, the oldest first, and how many were dropped.
func (k *newestKeeper) found() ([]messageOut, int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := append(make([]messageOut, 0, len(k.h.items)), k.h.items...)
	slices.SortFunc(out, func(a, b messageOut) int {
		switch {
		case k.h.less(a, b):
			return -1
		case k.h.less(b, a):
			return 1
		}
		return 0
	})
	return out, k.dropped
}

// messageHeap is a heap of messages with the oldest at its root.
type messageHeap struct {
	items []messageOut
	less  func(a, b messageOut) bool
}

func (h *messageHeap) Len() int           { return len(h.items) }
func (h *messageHeap) Less(i, j int) bool { return h.less(h.items[i], h.items[j]) }
func (h *messageHeap) Swap(i, j int)      { h.items[i], h.items[j] = h.items[j], h.items[i] }
func (h *messageHeap) Push(x any)         { h.items = append(h.items, x.(messageOut)) }
func (h *messageHeap) Pop() any {
	n := len(h.items) - 1
	it := h.items[n]
	h.items[n] = messageOut{}
	h.items = h.items[:n]
	return it
}

// cutByCeiling tells a reading of last that the ceiling cut: it ends as a page cut on its bytes.
func cutByCeiling(stopped string, dropped int) string {
	if dropped > 0 && (stopped == "end" || stopped == "until") {
		return "bytes"
	}
	return stopped
}
