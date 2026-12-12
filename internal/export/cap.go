package export

import "slices"

// Cap bounds the series of a cluster in one period. The levels are taken in
// the order of the Level constants, from the cluster down to the groups on a
// partition. The first level that does not fit keeps its most important
// objects, as many as fit, and drops the others; the levels after it are
// dropped whole. What was dropped is counted, never silently.
//
// A series is one object of a level, except a partition: it has one per replica,
// the target keeping a document for each.
type Cap struct {
	max, used, dropped int
	cut                Level
}

// NewCap bounds a cluster to max series.
func NewCap(max int) *Cap { return &Cap{max: max} }

// Room is how many series the next level may still take: nothing once a level
// has been cut.
func (c *Cap) Room() int {
	if c.cut != "" {
		return 0
	}
	return max(c.max-c.used, 0)
}

// Account records that a level kept series out of wanted. The first level to
// keep fewer than it wanted is the one that is cut.
func (c *Cap) Account(level Level, kept, wanted int) {
	c.used += kept
	if kept < wanted {
		c.dropped += wanted - kept
		if c.cut == "" {
			c.cut = level
		}
	}
}

// Used, Dropped and Cut say what the cap took, what it cut and where.
func (c *Cap) Used() int    { return c.used }
func (c *Cap) Dropped() int { return c.dropped }
func (c *Cap) Cut() Level   { return c.cut }

// choose keeps the objects of a level that fit, the most important first: order
// ranks them (negative when a comes before b), cost gives their series. Objects
// that all fit are kept as they are, in their order. It reorders rows.
func choose[T any](c *Cap, level Level, rows []T, cost func(*T) int, order func(a, b *T) int) []T {
	wanted := 0
	for i := range rows {
		wanted += cost(&rows[i])
	}
	room := c.Room()
	switch {
	case wanted <= room:
		c.Account(level, wanted, wanted)
		return rows
	case room == 0:
		c.Account(level, 0, wanted)
		return nil
	}
	slices.SortStableFunc(rows, func(a, b T) int { return order(&a, &b) })
	// The first that does not fit ends the list: a lesser one is not kept in its place.
	series, n := 0, 0
	for n < len(rows) && series+cost(&rows[n]) <= room {
		series += cost(&rows[n])
		n++
	}
	c.Account(level, series, wanted)
	return rows[:n]
}

// one is the cost of an object with a single series.
func one[T any](*T) int { return 1 }

// topK keeps the k greatest values pushed to it, whatever their number: a
// binary heap whose root is the least of those kept.
type topK[T any] struct {
	k    int
	less func(a, b *T) bool // a is less important than b
	heap []T
}

func newTopK[T any](k int, less func(a, b *T) bool) *topK[T] {
	return &topK[T]{k: k, less: less, heap: make([]T, 0, min(k, 1<<16))}
}

func (t *topK[T]) push(v T) {
	switch {
	case t.k <= 0:
	case len(t.heap) < t.k:
		t.heap = append(t.heap, v)
		for i := len(t.heap) - 1; i > 0; {
			p := (i - 1) / 2
			if !t.less(&t.heap[i], &t.heap[p]) {
				break
			}
			t.heap[i], t.heap[p] = t.heap[p], t.heap[i]
			i = p
		}
	case t.less(&t.heap[0], &v):
		t.heap[0] = v
		t.down(0)
	}
}

func (t *topK[T]) down(i int) {
	for {
		l, r, least := 2*i+1, 2*i+2, i
		if l < len(t.heap) && t.less(&t.heap[l], &t.heap[least]) {
			least = l
		}
		if r < len(t.heap) && t.less(&t.heap[r], &t.heap[least]) {
			least = r
		}
		if least == i {
			return
		}
		t.heap[i], t.heap[least] = t.heap[least], t.heap[i]
		i = least
	}
}
