package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// The bounds of the table: names per group, addresses per cluster, and the days after which a sight is forgotten.
var (
	clientNamesMax = 500
	clientHostsMax = 20000
)

// ClientGrain is the grain of the writes of the changed rows (decision 8 of the plan of B3c). The measure of step 5 (benchmark
// ClientSeen: 120 000 rows, every one changed, one transaction) gave 1.0 to 1.6 s on this machine for a write and 0.8 to
// 1.0 s for a start, a second or more: the grain is 6 hours, not 1. marks.db does not grow (21 Mo, rows rewritten in place).
// A last_ms on the disk can then lag by nearly 12 hours; "gone" is not said under ClientGoneMin (2 grains), nor in the
// window that follows a start.
const (
	ClientGrain   = 6 * time.Hour
	ClientGoneMin = 2 * ClientGrain
)

const ClientForgetAfter = 90 * 24 * time.Hour

// The kinds of a row of client_seen.
const (
	ClientKindClient = "client" // a client name in a group
	ClientKindHost   = "host"   // an address of the cluster (Grp empty)
	ClientKindSince  = "since"  // the start of the follow of a group (Grp empty: of the addresses of the cluster)
	ClientKindSaved  = "saved"  // the instant of the last write; one row
	ClientKindUrgent = "urgent" // a marker, never stored: the write goes with a capture, it is not the due date of the marks
)

// ClientSeen is one row of client_seen: who was seen in a group (or on a machine), and when. See the plan of B3c.
type ClientSeen struct {
	Kind      string `json:"kind"`
	Grp       string `json:"grp"`
	Name      string `json:"name"`
	FirstMs   int64  `json:"first_ms"`
	LastMs    int64  `json:"last_ms"`   // the true last sight (since: the last reading of the group)
	JudgedMs  int64  `json:"judged_ms"` // the same, moved on by the time not observed (since: the start of the follow, moved on)
	Days      int    `json:"days"`
	GapMaxMs  int64  `json:"gap_max_ms"`
	NewMs     int64  `json:"new_ms"`
	GoneMs    int64  `json:"gone_ms"`
	Grps      string `json:"grps"`
	EvictedMs int64  `json:"evicted_ms"`
}

// ClientSeenKey names a row to forget.
type ClientSeenKey struct{ Kind, Grp, Name string }

const clientSeenCols = `kind, grp, name, first_ms, last_ms, judged_ms, days, gap_max_ms, new_ms, gone_ms, grps, evicted_ms`

// LoadClientSeen reads the rows at the start of Koncierge. The time since the last write (the stop, and what came after
// the last write) was not observed: every row moves its judged_ms forward by it, and the new instant is written in the
// same transaction, so that a second stop does not lose the shift of the first. last_ms stays the true date. Without a
// "saved" row (a base of a former version, a first start) nothing moves. The "saved" row is not returned.
func (h *History) LoadClientSeen(ctx context.Context) ([]ClientSeen, error) {
	done, err := h.writing()
	if err != nil {
		return nil, err
	}
	defer done()
	tx, err := h.marks.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() // no effect after the commit
	now := h.clock.Now().UnixMilli()
	var saved int64
	switch err := tx.QueryRowContext(ctx, `SELECT last_ms FROM client_seen WHERE kind = 'saved'`).Scan(&saved); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, err
	}
	if shift := now - saved; saved > 0 && shift > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE client_seen SET judged_ms = judged_ms + ? WHERE kind <> 'saved' AND judged_ms > 0`, shift); err != nil {
			return nil, err
		}
	}
	if err := enforceClientBounds(ctx, tx, now); err != nil {
		return nil, err
	}
	if err := putSaved(ctx, tx, now); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+clientSeenCols+` FROM client_seen WHERE kind <> 'saved' ORDER BY kind, grp, name`)
	if err != nil {
		return nil, err
	}
	var out []ClientSeen
	for rows.Next() {
		var c ClientSeen
		if err := rows.Scan(&c.Kind, &c.Grp, &c.Name, &c.FirstMs, &c.LastMs, &c.JudgedMs, &c.Days, &c.GapMaxMs, &c.NewMs, &c.GoneMs, &c.Grps, &c.EvictedMs); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func putSaved(ctx context.Context, tx *sql.Tx, now int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO client_seen(kind, grp, name, last_ms) VALUES ('saved', '', '', ?)
		ON CONFLICT (kind, grp, name) DO UPDATE SET last_ms = excluded.last_ms`, now)
	return err
}

// PutClientSeen writes the rows given (the changed ones only), forgets those named in gone, and renews the instant of
// the write, all in one transaction: the instant moves even when no row changed.
func (h *History) PutClientSeen(ctx context.Context, rows []ClientSeen, gone []ClientSeenKey) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	tx, err := h.marks.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	for _, g := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM client_seen WHERE kind = ? AND grp = ? AND name = ?`, g.Kind, g.Grp, g.Name); err != nil {
			return err
		}
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO client_seen(`+clientSeenCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (kind, grp, name) DO UPDATE SET first_ms = excluded.first_ms, last_ms = excluded.last_ms, judged_ms = excluded.judged_ms,
		  days = excluded.days, gap_max_ms = excluded.gap_max_ms, new_ms = excluded.new_ms, gone_ms = excluded.gone_ms, grps = excluded.grps,
		  evicted_ms = excluded.evicted_ms`)
	if err != nil {
		return err
	}
	defer st.Close()
	var savedAt int64
	urgent := false
	for _, c := range rows {
		if c.Kind == ClientKindUrgent {
			urgent = true
			continue
		}
		if c.Kind == ClientKindSaved {
			savedAt = c.LastMs // the instant of the last reading, when the caller knows it: a silence is then not covered by the write
			continue
		}
		if _, err := st.ExecContext(ctx, c.Kind, c.Grp, c.Name, c.FirstMs, c.LastMs, c.JudgedMs, c.Days, c.GapMaxMs, c.NewMs, c.GoneMs, c.Grps, c.EvictedMs); err != nil {
			return err
		}
	}
	now := h.clock.Now().UnixMilli()
	if urgent {
		return tx.Commit() // the instant of the write and the bounds wait for the due date: the judged dates of the other rows are not moved by this write
	}
	if err := enforceClientBounds(ctx, tx, now); err != nil {
		return err
	}
	if savedAt <= 0 || savedAt > now {
		savedAt = now
	}
	if err := putSaved(ctx, tx, savedAt); err != nil {
		return err
	}
	return tx.Commit()
}

// enforceClientBounds forgets and evicts, inside the transaction of a write or of the start:
//   - a group (or the cluster, for its addresses) not read for 90 calendar days goes whole, its "since" with it, and
//     leaves the "grps" of the addresses; an address with no group left goes too: at its return it learns again, saying nothing;
//   - a row goes 90 observed days after its last sight (judged_ms, moved on by the time not observed);
//   - a full group (500 names) or cluster (20 000 addresses) drops the rows of the oldest last_ms, never the newcomer
//     (ties go to the oldest first sight), and the "since" says when it did last (evicted_ms).
func enforceClientBounds(ctx context.Context, tx *sql.Tx, now int64) error {
	cut := now - ClientForgetAfter.Milliseconds()
	// Groups not read for 90 days.
	var lost []string
	rows, err := tx.QueryContext(ctx, `SELECT grp FROM client_seen WHERE kind = 'since' AND grp <> '' AND last_ms < ?`, cut)
	if err != nil {
		return err
	}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			rows.Close()
			return err
		}
		lost = append(lost, g)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, g := range lost {
		if _, err := tx.ExecContext(ctx, `DELETE FROM client_seen WHERE kind IN ('client', 'since') AND grp = ?`, g); err != nil {
			return err
		}
	}
	var clusterLost bool
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) > 0 FROM client_seen WHERE kind = 'since' AND grp = '' AND last_ms < ?`, cut).Scan(&clusterLost); err != nil {
		return err
	}
	if clusterLost {
		if _, err := tx.ExecContext(ctx, `DELETE FROM client_seen WHERE kind IN ('host', 'since') AND grp = ''`); err != nil {
			return err
		}
	}
	if len(lost) > 0 {
		if err := dropGroupsFromHosts(ctx, tx, lost); err != nil {
			return err
		}
	}
	// Rows 90 observed days after their last sight.
	if _, err := tx.ExecContext(ctx, `DELETE FROM client_seen WHERE kind IN ('client', 'host') AND judged_ms > 0 AND judged_ms < ?`, cut); err != nil {
		return err
	}
	// Bounds.
	if err := evictOldest(ctx, tx, now, `SELECT grp FROM client_seen WHERE kind = 'client' GROUP BY grp HAVING COUNT(*) > ?`, clientNamesMax,
		`SELECT name FROM client_seen WHERE kind = 'client' AND grp = ? ORDER BY last_ms, first_ms, name LIMIT ?`, `client`); err != nil {
		return err
	}
	return evictOldest(ctx, tx, now, `SELECT '' FROM client_seen WHERE kind = 'host' GROUP BY 1 HAVING COUNT(*) > ?`, clientHostsMax,
		`SELECT name FROM client_seen WHERE kind = 'host' AND ? = '' ORDER BY last_ms, first_ms, name LIMIT ?`, `host`)
}

func evictOldest(ctx context.Context, tx *sql.Tx, now int64, fullQ string, max int, oldestQ, kind string) error {
	var full []string
	rows, err := tx.QueryContext(ctx, fullQ, max)
	if err != nil {
		return err
	}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			rows.Close()
			return err
		}
		full = append(full, g)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, g := range full {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM client_seen WHERE kind = ? AND grp = ?`, kind, g).Scan(&n); err != nil {
			return err
		}
		var names []string
		rows, err := tx.QueryContext(ctx, oldestQ, g, n-max)
		if err != nil {
			return err
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return err
			}
			names = append(names, name)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, name := range names {
			if _, err := tx.ExecContext(ctx, `DELETE FROM client_seen WHERE kind = ? AND grp = ? AND name = ?`, kind, g, name); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE client_seen SET evicted_ms = ? WHERE kind = 'since' AND grp = ?`, now, g); err != nil {
			return err
		}
	}
	return nil
}

// dropGroupsFromHosts takes the groups out of the "grps" of the addresses, and forgets the address left with none.
func dropGroupsFromHosts(ctx context.Context, tx *sql.Tx, groups []string) error {
	type host struct {
		name string
		grps []string
	}
	var hosts []host
	rows, err := tx.QueryContext(ctx, `SELECT name, grps FROM client_seen WHERE kind = 'host'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var h host
		var raw string
		if err := rows.Scan(&h.name, &raw); err != nil {
			rows.Close()
			return err
		}
		_ = json.Unmarshal([]byte(raw), &h.grps) // a row that does not read has no group: it goes
		hosts = append(hosts, h)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, h := range hosts {
		kept := slices.DeleteFunc(slices.Clone(h.grps), func(g string) bool { return slices.Contains(groups, g) })
		if len(kept) == len(h.grps) && len(kept) > 0 {
			continue
		}
		if len(kept) == 0 {
			_, err = tx.ExecContext(ctx, `DELETE FROM client_seen WHERE kind = 'host' AND grp = '' AND name = ?`, h.name)
		} else {
			raw, _ := json.Marshal(kept)
			_, err = tx.ExecContext(ctx, `UPDATE client_seen SET grps = ? WHERE kind = 'host' AND grp = '' AND name = ?`, string(raw), h.name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
