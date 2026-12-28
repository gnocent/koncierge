package store

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
)

// The intervals of the problems (issue_iv): one row per stretch during which a problem (key, a stable identity)
// stood at a level. A change of level closes the row and opens another. The rows live in the file of the week
// of their opening; an interval still open when a week ends is closed at the boundary in the old file and
// reopened at the boundary in the new one (carryIssues), so that the open rows are always those of the latest
// file, and a reading of a period reads at most the files it overlaps.

// Levels of an issue interval, from the worst to the lightest.
const (
	IssueUnreachable = "unreachable"
	IssueHigh        = "high"
	IssueMedium      = "medium"
	IssueLow         = "low"
)

func issueRank(level string) int {
	switch level {
	case IssueUnreachable:
		return 4
	case IssueHigh:
		return 3
	case IssueMedium:
		return 2
	case IssueLow:
		return 1
	}
	return 0
}

// IssueInterval is one stretch of a problem; ClosedMs is 0 while it is open.
type IssueInterval struct {
	Key      string
	Kind     string
	Level    string
	OpenedMs int64
	ClosedMs int64
}

// carryIssues makes the file of a week ready to take intervals: once per file, the intervals left open in the
// most recent earlier file that has some are closed at the end of that file and, when that end is the start of
// this week, reopened in this file. A file that does not follow (the process was down for weeks) gets nothing.
// It also gives the file the mark of the start of the tracking, so that it survives the retention of the oldest
// files. The call is cheap once done: it is made at every pass, not only when an interval changes.
func (h *History) carryIssues(ctx context.Context, d *weekDB) error {
	if h.carried == d.Key {
		return nil
	}
	var done string
	err := d.w.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'issues_carried'`).Scan(&done)
	if err == nil {
		h.carried = d.Key
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	var src *weekDB
	for _, wk := range h.weekList() {
		if wk.FromMs >= d.FromMs {
			break
		}
		p, err := h.week(ctx, wk, false)
		if err != nil {
			return err
		}
		if p == nil {
			continue
		}
		var n int
		if err := p.w.QueryRowContext(ctx, `SELECT count(*) FROM issue_iv WHERE closed_ms IS NULL`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			src = p
		}
	}
	if src != nil {
		rows, err := readIssues(ctx, src.w, `closed_ms IS NULL`)
		if err != nil {
			return err
		}
		if _, err := src.w.ExecContext(ctx, `UPDATE issue_iv SET closed_ms = ? WHERE closed_ms IS NULL`, src.ToMs); err != nil {
			return err
		}
		if src.ToMs == d.FromMs {
			for _, r := range rows {
				if _, err := d.w.ExecContext(ctx, `INSERT INTO issue_iv (key, kind, level, opened_ms) VALUES (?, ?, ?, ?)`, r.Key, r.Kind, r.Level, d.FromMs); err != nil {
					return err
				}
			}
		}
	}
	if since, _, err := h.issueMarks(ctx); err != nil {
		return err
	} else if since > 0 {
		if _, err := d.w.ExecContext(ctx, `INSERT OR IGNORE INTO meta (key, value) VALUES ('issues_since', ?)`, strconv.FormatInt(since, 10)); err != nil {
			return err
		}
	}
	if _, err := d.w.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('issues_carried', '1')`); err != nil {
		return err
	}
	h.carried = d.Key
	return nil
}

// CarryIssues brings the open intervals to the file of the week of at: a pass calls it so that a problem that
// lasts across a week boundary is closed there and reopened in the new file even when nothing else changes.
func (h *History) CarryIssues(ctx context.Context, at int64) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	h.issueMu.Lock()
	defer h.issueMu.Unlock()
	_, err = h.issueWeek(ctx, at)
	return err
}

// issueGap is a stretch (ms) during which the tracking of the problems did not run (the process was stopped).
type issueGap struct{ from, to int64 }

// issueMarks reads, in every file, the start of the tracking of the problems (the oldest mark; 0 when there is
// none) and the stretches when it did not run.
func (h *History) issueMarks(ctx context.Context) (since int64, gaps []issueGap, err error) {
	for _, wk := range h.weekList() {
		d, err := h.week(ctx, wk, false)
		if err != nil {
			return 0, nil, err
		}
		if d == nil {
			continue
		}
		err = queryRows(ctx, d.r, `SELECT key, value FROM meta WHERE key = 'issues_since' OR key LIKE 'issues_gap:%'`, nil, func(r *sql.Rows) error {
			var k, v string
			if err := r.Scan(&k, &v); err != nil {
				return err
			}
			n, perr := strconv.ParseInt(v, 10, 64)
			if perr != nil {
				return nil
			}
			if k == "issues_since" {
				if since == 0 || n < since {
					since = n
				}
			} else if f, perr := strconv.ParseInt(strings.TrimPrefix(k, "issues_gap:"), 10, 64); perr == nil {
				gaps = append(gaps, issueGap{f, n})
			}
			return nil
		})
		if err != nil {
			return 0, nil, err
		}
	}
	return since, gaps, nil
}

// RunStartedIn tells whether a run of the server, after a stop, began after from and by to (ms): what is counted
// since the start of a run has started again from zero in between.
func (h *History) RunStartedIn(ctx context.Context, from, to int64) (bool, error) {
	_, gaps, err := h.issueMarks(ctx)
	return slices.ContainsFunc(gaps, func(g issueGap) bool { return g.to > from && g.to <= to }), err
}

// MarkIssueRun notes that the tracking of the problems runs from now (ms): the first call ever marks the start of
// the tracking, later ones note the stretch from lastKnown (the last pass known before this run, 0 if none) to
// now as a gap, which the display shows as without history rather than quiet. The marks live in the file of the
// week of now.
func (h *History) MarkIssueRun(ctx context.Context, lastKnown, now int64) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	h.issueMu.Lock()
	defer h.issueMu.Unlock()
	d, err := h.issueWeek(ctx, now)
	if err != nil {
		return err
	}
	since, _, err := h.issueMarks(ctx)
	if err != nil {
		return err
	}
	switch {
	case since == 0:
		_, err = d.w.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('issues_since', ?)`, strconv.FormatInt(now, 10))
	case lastKnown > 0 && lastKnown < now:
		_, err = d.w.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, "issues_gap:"+strconv.FormatInt(lastKnown, 10), strconv.FormatInt(now, 10))
	}
	return err
}

func readIssues(ctx context.Context, db *sql.DB, where string, args ...any) ([]IssueInterval, error) {
	var out []IssueInterval
	err := queryRows(ctx, db, `SELECT key, kind, level, opened_ms, coalesce(closed_ms, 0) FROM issue_iv WHERE `+where+` ORDER BY opened_ms, key`, args, func(r *sql.Rows) error {
		var iv IssueInterval
		if err := r.Scan(&iv.Key, &iv.Kind, &iv.Level, &iv.OpenedMs, &iv.ClosedMs); err != nil {
			return err
		}
		out = append(out, iv)
		return nil
	})
	return out, err
}

// issueWeek returns the file of the week of at, created if need be, with the carry done.
func (h *History) issueWeek(ctx context.Context, at int64) (*weekDB, error) {
	d, err := h.week(ctx, WeekOf(at), true)
	if err != nil {
		return nil, err
	}
	return d, h.carryIssues(ctx, d)
}

// OpenIssue opens the interval of problem key at the level, at date at (ms). If the key is already open at this
// level nothing changes; at another level, the open interval is closed at at and a new one opens.
func (h *History) OpenIssue(ctx context.Context, key, kind, level string, at int64) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	h.issueMu.Lock()
	defer h.issueMu.Unlock()
	d, err := h.issueWeek(ctx, at)
	if err != nil {
		return err
	}
	if err := h.ensureSince(ctx, d, at); err != nil {
		return err
	}
	cur, err := h.openRow(ctx, key)
	if err != nil {
		return err
	}
	if cur != nil {
		if cur.Level == level {
			return nil
		}
		if err := h.closeIn(ctx, key, at); err != nil {
			return err
		}
	}
	_, err = d.w.ExecContext(ctx, `INSERT INTO issue_iv (key, kind, level, opened_ms) VALUES (?, ?, ?, ?)`, key, kind, level, at)
	return err
}

// ensureSince keeps the mark of the start of the tracking consistent with the intervals written: an interval is
// proof that the tracking ran at its opening, so when no file has a mark, or the mark is later than at, at becomes
// the start. A pass always marks its run first (MarkIssueRun), so in the running product this never changes a thing.
func (h *History) ensureSince(ctx context.Context, d *weekDB, at int64) error {
	since, _, err := h.issueMarks(ctx)
	if err != nil || (since > 0 && since <= at) {
		return err
	}
	_, err = d.w.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('issues_since', ?)`, strconv.FormatInt(at, 10))
	return err
}

// CloseIssue closes the open interval of key at date at (ms); an unknown or closed key is no error.
func (h *History) CloseIssue(ctx context.Context, key string, at int64) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	h.issueMu.Lock()
	defer h.issueMu.Unlock()
	if _, err := h.issueWeek(ctx, at); err != nil {
		return err
	}
	return h.closeIn(ctx, key, at)
}

// openRow finds the open interval of key: the open rows are in the latest file.
func (h *History) openRow(ctx context.Context, key string) (*IssueInterval, error) {
	d, err := h.latestIssueWeek(ctx)
	if err != nil || d == nil {
		return nil, err
	}
	rows, err := readIssues(ctx, d.w, `closed_ms IS NULL AND key = ?`, key)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (h *History) latestIssueWeek(ctx context.Context) (*weekDB, error) {
	weeks := h.weekList()
	if len(weeks) == 0 {
		return nil, nil
	}
	return h.week(ctx, weeks[len(weeks)-1], false)
}

// closeIn closes the open rows of key (those of the latest file) at at, never before they opened nor after the
// end of their file.
func (h *History) closeIn(ctx context.Context, key string, at int64) error {
	d, err := h.latestIssueWeek(ctx)
	if err != nil || d == nil {
		return err
	}
	_, err = d.w.ExecContext(ctx, `UPDATE issue_iv SET closed_ms = min(max(?, opened_ms), ?) WHERE closed_ms IS NULL AND key = ?`, at, d.ToMs, key)
	return err
}

// CloseAllOpen closes every open interval, in whichever file it stands, at date at (ms): a restart passes the
// date of the last pass known. An interval is never closed before it opened nor after the end of its file.
func (h *History) CloseAllOpen(ctx context.Context, at int64) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	h.issueMu.Lock()
	defer h.issueMu.Unlock()
	for _, wk := range h.weekList() {
		d, err := h.week(ctx, wk, false)
		if err != nil {
			return err
		}
		if d == nil {
			continue
		}
		if _, err := d.w.ExecContext(ctx, `UPDATE issue_iv SET closed_ms = min(max(?, opened_ms), ?) WHERE closed_ms IS NULL`, at, d.ToMs); err != nil {
			return err
		}
	}
	return nil
}

// OpenIssues lists the intervals open now (ClosedMs 0), oldest first: those of the most recent file that has
// some (right after a week boundary and before the next pass, they are still in the file of the week before).
func (h *History) OpenIssues(ctx context.Context) ([]IssueInterval, error) {
	weeks := h.weekList()
	for i := len(weeks) - 1; i >= 0; i-- {
		d, err := h.week(ctx, weeks[i], false)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		rows, err := readIssues(ctx, d.r, `closed_ms IS NULL`)
		if err != nil || len(rows) > 0 {
			return rows, err
		}
	}
	return nil, nil
}

// IssueSlot is the answer for one slot of IssueLevels.
type IssueSlot struct {
	Level     string // the worst level open during the slot; "" when none
	NoHistory bool   // the tracking of the problems did not run during this slot
}

// IssueLevels cuts [from, to) (ms) into slots equal slots and gives, for each, the worst level of the intervals
// that overlap it (unreachable > high > medium > low > none). A slot is NoHistory when the tracking of the
// problems did not run for all of it: it ends at or before the start of the tracking (the mark written at the
// first pass, MarkIssueRun, or the start of the oldest file when retention removed the older ones), or it lies
// in a stretch when the process was stopped. That is different from a quiet slot, where the tracking ran and
// found no problem. An interval open at the end of the latest file lasts up to to. With kinds, only the
// intervals of those kinds count for the level (NoHistory is not affected); without, all of them do.
func (h *History) IssueLevels(ctx context.Context, from, to int64, slots int, kinds ...string) ([]IssueSlot, error) {
	out := make([]IssueSlot, max(slots, 0))
	if slots <= 0 || to <= from {
		return out, nil
	}
	weeks := h.weekList()
	since, gaps, err := h.issueMarks(ctx)
	if err != nil {
		return nil, err
	}
	if since > 0 && len(weeks) > 0 {
		since = max(since, weeks[0].FromMs)
	}
	var ivs []IssueInterval
	for _, wk := range weeks {
		if wk.ToMs <= from || wk.FromMs >= to {
			continue
		}
		d, err := h.week(ctx, wk, false)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		rows, err := readIssues(ctx, d.r, `opened_ms < ? AND (closed_ms IS NULL OR closed_ms > ?)`, to, from)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			if rows[i].ClosedMs == 0 {
				rows[i].ClosedMs = to
			}
		}
		ivs = append(ivs, rows...)
	}
	for i := range out {
		s := from + int64(i)*(to-from)/int64(slots)
		e := from + int64(i+1)*(to-from)/int64(slots)
		if since == 0 || e <= since {
			out[i].NoHistory = true
		}
		for _, g := range gaps {
			if g.from <= s && e <= g.to {
				out[i].NoHistory = true
			}
		}
		rank := 0
		for _, iv := range ivs {
			if iv.OpenedMs < e && iv.ClosedMs > s && (len(kinds) == 0 || slices.Contains(kinds, iv.Kind)) {
				rank = max(rank, issueRank(iv.Level))
			}
		}
		out[i].Level = [...]string{"", IssueLow, IssueMedium, IssueHigh, IssueUnreachable}[rank]
	}
	return out, nil
}
