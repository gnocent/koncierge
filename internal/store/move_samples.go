package store

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"sort"
	"time"
)

// A job that lasts is thinned on the way: over thinAbove readings, those more than an hour older than the last one are
// reduced to thinOlder.
const (
	thinAbove = 600
	thinOlder = 300
)

// MoveSample is one reading of a job of moves, written for each new reading of the sizes of the replicas.
type MoveSample struct {
	At        int64 `json:"at"`              // ms: the date of the reading of the sizes, not of the capture
	Copied    int64 `json:"copied"`          // bytes copied so far: done partitions, and the replicas being copied
	Running   bool  `json:"running"`         // false: the job was paused (Kafka finishes what was sent)
	Receivers int   `json:"receivers"`       // brokers receiving a replica of a partition in progress
	Muted     int   `json:"muted,omitempty"` // of them, set aside by the collection: their sizes are kept from before, not read
	Rate      int64 `json:"rate"`            // throttle of the job then, bytes per second and per broker; 0: copies nothing
	// Idle says that the stretch ending here says nothing of the speed: set on the readings of one broker, never stored.
	Idle bool `json:"-"`
}

// MoveBrokerSample is what one broker that receives had copied at a reading of its job.
type MoveBrokerSample struct {
	At     int64 `json:"at"` // ms: the At of the reading of the job
	Broker int32 `json:"broker"`
	Copied int64 `json:"copied"`          // bytes copied to this broker so far
	Muted  bool  `json:"muted,omitempty"` // set aside by the collection: its sizes are kept from before, not read
	Idle   bool  `json:"idle,omitempty"`  // no partition in progress: waiting for its turn, or done
}

// AddMoveSample writes a reading of a job and, in the same transaction and at the same date, the brokers whose bytes or
// silence changed since their last row (their At is not read). A second reading at the same date (the key is the job and
// the date) is dropped whole: the sizes are the same.
func (s *Store) AddMoveSample(ctx context.Context, job int64, m MoveSample, brokers ...MoveBrokerSample) error {
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO move_sample(job, at_ms, copied, running, receivers, muted, rate) VALUES (?,?,?,?,?,?,?)`,
		job, m.At, m.Copied, m.Running, m.Receivers, m.Muted, m.Rate)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if len(brokers) > 0 {
		// With max(), SQLite takes the other columns from the row that holds it.
		last, err := queryBrokerSamples(ctx, tx, `SELECT max(at_ms), broker, copied, muted FROM move_sample_broker WHERE job = ? GROUP BY broker`, job)
		if err != nil {
			return err
		}
		was := map[int32]MoveBrokerSample{}
		for _, b := range last {
			was[b.Broker] = b
		}
		for _, b := range brokers {
			if w, ok := was[b.Broker]; ok && w.Copied == b.Copied && w.Muted == b.Muted && w.Idle == b.Idle {
				continue
			}
			b.At = m.At
			if err := addBrokerSample(ctx, tx, job, b); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.thinMoveSamples(ctx, job, m.At)
}

func (s *Store) thinMoveSamples(ctx context.Context, job, now int64) error {
	var n int
	if err := s.rdb.QueryRowContext(ctx, `SELECT count(*) FROM move_sample WHERE job = ?`, job).Scan(&n); err != nil || n <= thinAbove {
		return err
	}
	all, err := s.moveSamples(ctx, job)
	if err != nil {
		return err
	}
	old := sort.Search(len(all), func(i int) bool { return all[i].At >= now-time.Hour.Milliseconds() })
	if old <= thinOlder {
		return nil
	}
	return s.rewriteMoveSamples(ctx, job, slices.Concat(ReduceSamples(all[:old], thinOlder), all[old:]))
}

// MoveSamplesSince gives the readings of a job from span before its last running one (all of them when none found it
// running), with the rows of its brokers. A broker that did not change in that time has its last earlier value at the
// first date given.
func (s *Store) MoveSamplesSince(ctx context.Context, job int64, span time.Duration) ([]MoveSample, []MoveBrokerSample, error) {
	all, err := s.querySamples(ctx, `SELECT at_ms, copied, running, receivers, muted, rate FROM move_sample WHERE job = ?1
		AND at_ms >= coalesce((SELECT max(at_ms) FROM move_sample WHERE job = ?1 AND running = 1), 0) - ?2 ORDER BY at_ms`,
		job, span.Milliseconds())
	if err != nil || len(all) == 0 {
		return all, nil, err
	}
	first := all[0].At
	carried, err := queryBrokerSamples(ctx, s.rdb, `SELECT max(at_ms), broker, copied, muted FROM move_sample_broker
		WHERE job = ? AND at_ms < ? GROUP BY broker ORDER BY broker`, job, first)
	if err != nil {
		return nil, nil, err
	}
	rows, err := queryBrokerSamples(ctx, s.rdb, `SELECT at_ms, broker, copied, muted FROM move_sample_broker
		WHERE job = ? AND at_ms >= ? ORDER BY at_ms, broker`, job, first)
	if err != nil {
		return nil, nil, err
	}
	atFirst := map[int32]bool{}
	for _, b := range rows {
		if b.At == first {
			atFirst[b.Broker] = true
		}
	}
	for _, b := range carried {
		if !atFirst[b.Broker] {
			b.At = first
			rows = append(rows, b)
		}
	}
	slices.SortFunc(rows, func(a, b MoveBrokerSample) int {
		return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Broker, b.Broker))
	})
	return all, rows, nil
}

func addBrokerSample(ctx context.Context, tx *sql.Tx, job int64, b MoveBrokerSample) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO move_sample_broker(job, at_ms, broker, copied, muted) VALUES (?,?,?,?,?)`,
		job, b.At, b.Broker, b.Copied, marksOf(b))
	return err
}

// The column muted of a row holds its marks, one bit each.
const (
	markMuted = 1 << iota
	markIdle
)

func marksOf(b MoveBrokerSample) (marks int) {
	if b.Muted {
		marks |= markMuted
	}
	if b.Idle {
		marks |= markIdle
	}
	return marks
}

// queryBrokerSamples reads rows of (at_ms, broker, copied, muted), in the transaction or out of it.
func queryBrokerSamples(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, query string, args ...any) ([]MoveBrokerSample, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MoveBrokerSample
	for rows.Next() {
		var b MoveBrokerSample
		var marks int
		if err := rows.Scan(&b.At, &b.Broker, &b.Copied, &marks); err != nil {
			return nil, err
		}
		b.Muted, b.Idle = marks&markMuted != 0, marks&markIdle != 0
		out = append(out, b)
	}
	return out, rows.Err()
}

// MoveBrokerSamples gives the rows of the brokers of a job, by date then broker.
func (s *Store) MoveBrokerSamples(ctx context.Context, job int64) ([]MoveBrokerSample, error) {
	return queryBrokerSamples(ctx, s.rdb, `SELECT at_ms, broker, copied, muted FROM move_sample_broker WHERE job = ? ORDER BY at_ms, broker`, job)
}

// DoneBytes gives the bytes of the partitions of a job that are done.
func (s *Store) DoneBytes(ctx context.Context, job int64) (n int64, err error) {
	err = s.rdb.QueryRowContext(ctx, `SELECT coalesce(sum(bytes), 0) FROM move_item WHERE job = ? AND state = ?`, job, ItemDone).Scan(&n)
	return n, err
}

func (s *Store) moveSamples(ctx context.Context, job int64) ([]MoveSample, error) {
	return s.querySamples(ctx, `SELECT at_ms, copied, running, receivers, muted, rate FROM move_sample WHERE job = ? ORDER BY at_ms`, job)
}

func (s *Store) querySamples(ctx context.Context, query string, args ...any) ([]MoveSample, error) {
	rows, err := s.rdb.QueryContext(ctx, query, args...)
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
	return s.rewriteMoveSamples(ctx, job, ReduceSamples(all, n))
}

// rewriteMoveSamples leaves keep, dates of the job in order, as its only readings. Each date kept takes the value the
// brokers had then, so that the rows of the dates that go lose nothing of where each broker was.
func (s *Store) rewriteMoveSamples(ctx context.Context, job int64, keep []MoveSample) error {
	rows, err := s.MoveBrokerSamples(ctx, job)
	if err != nil {
		return err
	}
	tx, err := s.Meta.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM move_sample WHERE job = ?`, `DELETE FROM move_sample_broker WHERE job = ?`} {
		if _, err := tx.ExecContext(ctx, q, job); err != nil {
			return err
		}
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO move_sample(job, at_ms, copied, running, receivers, muted, rate) VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	now, written := map[int32]MoveBrokerSample{}, map[int32]MoveBrokerSample{}
	for _, m := range keep {
		if _, err := st.ExecContext(ctx, job, m.At, m.Copied, m.Running, m.Receivers, m.Muted, m.Rate); err != nil {
			return err
		}
		for ; len(rows) > 0 && rows[0].At <= m.At; rows = rows[1:] {
			now[rows[0].Broker] = rows[0]
		}
		for id, b := range now {
			if w, ok := written[id]; ok && w.Copied == b.Copied && w.Muted == b.Muted && w.Idle == b.Idle {
				continue
			}
			written[id] = b
			b.At = m.At
			if err := addBrokerSample(ctx, tx, job, b); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// ReduceSamples keeps n readings at most out of those given by date: the first, the last, both sides of every switch between
// running and paused and of every silence of a receiver (or the catch-up after it would pass for speed), then the others evenly
// spread. Fewer than n are given back whole.
func ReduceSamples(all []MoveSample, n int) []MoveSample {
	if n <= 0 || len(all) <= n {
		return all
	}
	must := map[int]bool{0: true, len(all) - 1: true}
	for i := 1; i < len(all); i++ {
		if all[i].Running != all[i-1].Running || all[i].Muted != all[i-1].Muted {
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
