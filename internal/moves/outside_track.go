package moves

import (
	"slices"
	"sync"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// outsideKeep is how long the readings of a reassignment that Koncierge did not start are kept: the hour that the range of an
// estimate reads, and the window of its speed before it.
const outsideKeep = etaHistory + etaWindow

// OutsideTrack keeps in memory the readings of the reassignments that no job of Koncierge accounts for, as the store keeps those of a
// job, so that their speed and their end are those of Estimate: the last 15 minutes, a range, the states measuring and stalled. The
// zero value is ready. Nothing is written: a restart starts the measure again.
type OutsideTrack struct {
	mu   sync.Mutex
	rows []outsideRow
	// last is what was moving at the last reading; a partition that is no longer there has arrived, and what it brought each
	// broker stays in done, since the copied bytes of a job count the partitions that are done too.
	last map[source.PartitionRef]store.MoveItem
	done map[int32]int64
}

// outsideRow is one reading of the sizes: what each receiving broker had copied since the track began, in all, and which of them
// the collection had set aside.
type outsideRow struct {
	at    int64
	by    map[int32]int64
	total int64
	kept  []int32
}

// Empty says that no reading is kept.
func (t *OutsideTrack) Empty() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.rows) == 0
}

// Reset forgets every reading: nothing is moving any more, or what moves is not what was measured.
func (t *OutsideTrack) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rows, t.last, t.done = nil, nil, nil
}

// Note keeps the reading of the sizes dated at (ms). moving are all the partitions that still move, items those of them whose sizes
// are sure at that reading: a receiver that was not read leaves the second list, and its partitions have not arrived for that. Only
// a partition that is no longer in moving counts as copied. A date already kept, or older, is left: one reading for each date of the
// sizes. kept are the brokers that the collection has set aside at that reading.
func (t *OutsideTrack) Note(at int64, moving, items []store.MoveItem, sizes []source.ReplicaSize, kept []int32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n := len(t.rows); n > 0 && at <= t.rows[n-1].at {
		return
	}
	if t.done == nil {
		t.done = map[int32]int64{}
	}
	now := make(map[source.PartitionRef]store.MoveItem, len(moving))
	for _, it := range moving {
		// A size that this reading does not give (none of its former replicas was read) is the last one known.
		if it.Bytes == 0 {
			it.Bytes = t.last[refOf(it)].Bytes
		}
		now[refOf(it)] = it
	}
	for ref, it := range t.last {
		if _, still := now[ref]; !still {
			ids := arriving(it)
			for _, id := range ids {
				t.done[id] += it.Bytes / int64(len(ids))
			}
		}
	}
	t.last = now
	by := CopiedByReceiver(nil, items, sizes)
	row := outsideRow{at: at, by: make(map[int32]int64, len(by)), kept: slices.Clone(kept)}
	for id, n := range by {
		row.by[id] = n + t.done[id]
		row.total += n
	}
	for _, n := range t.done {
		row.total += n
	}
	// What a receiver that was not read had copied is missing from this reading, not lost: the total never goes back.
	if n := len(t.rows); n > 0 {
		row.total = max(row.total, t.rows[n-1].total)
	}
	t.rows = append(t.rows, row)
	from := at - outsideKeep.Milliseconds()
	t.rows = slices.DeleteFunc(t.rows, func(r outsideRow) bool { return r.at < from })
}

// Judge gives each receiver its state, its speed and its end, from its own readings, and returns the estimate of all of them
// together, whose end is that of the last receiver (the same rule as for a job). Without a reading, every receiver is measuring.
// every is how often the sizes are read, 0 when not known.
func (t *OutsideTrack) Judge(receivers []Receiver, every time.Duration, now time.Time) ETA {
	t.mu.Lock()
	defer t.mu.Unlock()
	var muted []int32
	var left int64
	for i := range receivers {
		r := &receivers[i]
		var samples []store.MoveSample
		for _, row := range t.rows {
			if n, ok := row.by[r.Broker]; ok {
				m := store.MoveSample{At: row.at, Copied: n, Running: true, Receivers: 1}
				if slices.Contains(row.kept, r.Broker) {
					m.Muted = 1
				}
				samples = append(samples, m)
			}
		}
		var quiet []int32
		if n := len(t.rows); n > 0 && slices.Contains(t.rows[n-1].kept, r.Broker) {
			quiet = []int32{r.Broker}
			muted = append(muted, r.Broker)
		}
		toGo := max(0, r.TotalBytes-r.CopiedBytes)
		left += toGo
		eta := Estimate(ETAInput{Samples: samples, LeftBytes: toGo, BytesKnown: true, SizesEvery: every, Muted: quiet, Now: now})
		r.State, r.Rate, r.EndMs, r.Pace = eta.State, 0, 0, ""
		if eta.State == ETARunning {
			r.Rate = eta.Rate
			if toGo > 0 { // past what was planned, what is left is not known
				r.EndMs = eta.EndMs
			}
		}
	}
	var samples []store.MoveSample
	for _, row := range t.rows {
		m := store.MoveSample{At: row.at, Copied: row.total, Running: true, Receivers: len(row.by)}
		for _, id := range row.kept {
			if _, ok := row.by[id]; ok {
				m.Muted++
			}
		}
		samples = append(samples, m)
	}
	// No lots: Kafka starts the moves it was given all at once, nothing here paces them.
	eta := Estimate(ETAInput{Samples: samples, LeftBytes: left, BytesKnown: true, SizesEvery: every, Muted: muted, Now: now})
	if eta.State == ETARunning && left > 0 {
		eta.upTo(receivers)
	} else {
		eta.EndMs, eta.EndLowMs, eta.EndHighMs = 0, 0, 0
	}
	return eta
}
