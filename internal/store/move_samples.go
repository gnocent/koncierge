package store

import (
	"context"
	"sort"
)

// MoveSample is one reading of a job of moves, written for each new reading of the sizes of the replicas.
type MoveSample struct {
	At        int64 `json:"at"`              // ms: the date of the reading of the sizes, not of the capture
	Copied    int64 `json:"copied"`          // bytes copied so far: done partitions, and the replicas being copied
	Running   bool  `json:"running"`         // false: the job was paused (Kafka finishes what was sent)
	Receivers int   `json:"receivers"`       // brokers receiving a replica of a partition in progress
	Muted     int   `json:"muted,omitempty"` // of them, set aside by the collection: their sizes are kept from before, not read
	Rate      int64 `json:"rate"`            // throttle of the job then, bytes per second and per broker; 0: copies nothing
}

// AddMoveSample writes a reading of a job. A second reading at the same date (the key is the job and the date) is dropped: the
// sizes are the same.
func (s *Store) AddMoveSample(ctx context.Context, job int64, m MoveSample) error {
	_, err := s.Meta.ExecContext(ctx, `INSERT OR IGNORE INTO move_sample(job, at_ms, copied, running, receivers, muted, rate) VALUES (?,?,?,?,?,?,?)`,
		job, m.At, m.Copied, m.Running, m.Receivers, m.Muted, m.Rate)
	return err
}

// DoneBytes gives the bytes of the partitions of a job that are done.
func (s *Store) DoneBytes(ctx context.Context, job int64) (n int64, err error) {
	err = s.rdb.QueryRowContext(ctx, `SELECT coalesce(sum(bytes), 0) FROM move_item WHERE job = ? AND state = ?`, job, ItemDone).Scan(&n)
	return n, err
}

func (s *Store) moveSamples(ctx context.Context, job int64) ([]MoveSample, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT at_ms, copied, running, receivers, muted, rate FROM move_sample WHERE job = ? ORDER BY at_ms`, job)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MoveSample
	for rows.Next() {
		var m MoveSample
		if err := rows.Scan(&m.At, &m.Copied, &m.Running, &m.Receivers, &m.Muted, &m.Rate); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MoveSamples gives the readings of a job by date, reduced to n at most (every reading when n is 0).
func (s *Store) MoveSamples(ctx context.Context, job int64, n int) ([]MoveSample, error) {
	all, err := s.moveSamples(ctx, job)
	if err != nil {
		return nil, err
	}
	return ReduceSamples(all, n), nil
}

// CompactMoveSamples keeps n readings of a job at most (the end of a job): ReduceSamples picks them.
func (s *Store) CompactMoveSamples(ctx context.Context, job int64, n int) error {
	all, err := s.moveSamples(ctx, job)
	if err != nil || len(all) <= n {
		return err
	}
	keep := ReduceSamples(all, n)
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM move_sample WHERE job = ?`, job); err != nil {
		return err
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO move_sample(job, at_ms, copied, running, receivers, muted, rate) VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, m := range keep {
		if _, err := st.ExecContext(ctx, job, m.At, m.Copied, m.Running, m.Receivers, m.Muted, m.Rate); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReduceSamples keeps n readings at most out of those given by date: the first, the last, both sides of every switch between
// running and paused, then the others evenly spread. Fewer than n are given back whole.
func ReduceSamples(all []MoveSample, n int) []MoveSample {
	if n <= 0 || len(all) <= n {
		return all
	}
	must := map[int]bool{0: true, len(all) - 1: true}
	for i := 1; i < len(all); i++ {
		if all[i].Running != all[i-1].Running {
			must[i-1], must[i] = true, true
		}
	}
	var pinned, free []int
	for i := range all {
		if must[i] {
			pinned = append(pinned, i)
		} else {
			free = append(free, i)
		}
	}
	if len(pinned) > n {
		// A job that switches that often: the ends and a spread of the switches.
		keep := []int{pinned[0]}
		for j := 1; j < n-1; j++ {
			keep = append(keep, pinned[j*(len(pinned)-1)/(n-1)])
		}
		pinned, free = append(keep, pinned[len(pinned)-1]), nil
	}
	chosen := pinned
	if room := n - len(pinned); room > 0 && len(free) > 0 {
		for j := range min(room, len(free)) {
			chosen = append(chosen, free[j*len(free)/min(room, len(free))])
		}
	}
	sort.Ints(chosen)
	out := make([]MoveSample, 0, len(chosen))
	last := -1
	for _, i := range chosen {
		if i != last {
			out = append(out, all[i])
		}
		last = i
	}
	return out
}

// Held share: how much of what the throttles of the brokers that received allowed was copied. See HeldShare.
const (
	heldPairs = 10  // fewer pairs of readings than that say nothing
	heldLow   = 0.2 // bounds of the share
	heldHigh  = 1.0
)

// HeldShare is the part of the throttle that a job held: on the pairs of consecutive readings (i-1, i) that both found it running,
// with receivers and a rate at i-1 and no receiver set aside, the bytes copied between them over what the brokers that received could have taken at the
// throttle in that time. Kept between 0.2 and 1; false with fewer than 10 pairs.
func HeldShare(samples []MoveSample) (float64, bool) {
	var got, could float64
	pairs := 0
	for i := 1; i < len(samples); i++ {
		a, b := samples[i-1], samples[i]
		if !a.Running || !b.Running || a.Receivers <= 0 || a.Rate <= 0 || b.At <= a.At || a.Muted > 0 || b.Muted > 0 {
			continue // a pause, nobody receiving, or a receiver whose sizes were kept (or caught up) say nothing of the speed
		}
		pairs++
		got += float64(max(0, b.Copied-a.Copied))
		could += float64(b.At-a.At) / 1000 * float64(a.Receivers) * float64(a.Rate)
	}
	if pairs < heldPairs || could <= 0 {
		return 0, false
	}
	return min(heldHigh, max(heldLow, got/could)), true
}

// ComparableSizes is how far the mean size of the partitions of a job may be from that of a plan for its held share to say
// something of the plan: a factor, either way. Small partitions are copied at the pace of the lots, large ones at the throttle.
const ComparableSizes = 2.0

// LastHeldShare is the held share of the latest job of a cluster, among its last five that ended done, that is comparable to a plan:
// of the same kind, and whose partitions had a mean size within ComparableSizes of avgBytes (the mean size of the partitions the
// plan copies). A job that says nothing, for want of readings, is passed over. false when none does.
func (s *Store) LastHeldShare(ctx context.Context, cluster, kind string, avgBytes int64) (float64, bool, error) {
	if avgBytes <= 0 {
		return 0, false, nil
	}
	rows, err := s.rdb.QueryContext(ctx, `SELECT id FROM move_job WHERE cluster = ? AND state = ? AND kind = ? ORDER BY id DESC LIMIT 5`, cluster, MoveDone, kind)
	if err != nil {
		return 0, false, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, false, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		var bytes int64
		var n int
		if err := s.rdb.QueryRowContext(ctx, `SELECT coalesce(sum(bytes), 0), count(*) FROM move_item WHERE job = ? AND bytes > 0`, id).Scan(&bytes, &n); err != nil {
			return 0, false, err
		}
		if n == 0 {
			continue
		}
		if ratio := float64(bytes) / float64(n) / float64(avgBytes); ratio > ComparableSizes || ratio < 1/ComparableSizes {
			continue
		}
		samples, err := s.moveSamples(ctx, id)
		if err != nil {
			return 0, false, err
		}
		if share, ok := HeldShare(samples); ok {
			return share, true, nil
		}
	}
	return 0, false, nil
}
