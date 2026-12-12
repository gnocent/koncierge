package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"time"

	"koncierge/internal/source"
)

// How far back the holder of a partition is looked for.
const holdersWindow = 7 * 24 * time.Hour

// How many intervals, and how many rebalances, of the group are read at most (variables for the tests).
var (
	holdersIntervals = 200
	holdersEvents    = 50000
)

// Holder is who holds a partition of a group at a date and since when. Since is the date of the handover when the stream of the
// group told it (Exact), the date of the reading that saw it otherwise ("towards" that date); AtLeast says that the reading cannot
// go further back (window, 200 intervals, a gap between two intervals, an interval that does not describe the group,
// the stop of the collection before it): the holder may have held it longer, and Since is then a lower bound.
type Holder struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Member    string `json:"member"`
	Instance  string `json:"instance,omitempty"`
	Since     int64  `json:"since"`
	Exact     bool   `json:"exact,omitempty"`
	AtLeast   bool   `json:"at_least,omitempty"`
}

// GroupHolders is the holders of the partitions of a group at a date: From is the start of the window that was read, LastRebalance the
// date of the last rebalance of the group the stream told in it (0: none).
type GroupHolders struct {
	Holders       []Holder `json:"holders"`
	From          int64    `json:"from"`
	LastRebalance int64    `json:"last_rebalance,omitempty"`
	// Unread: the group was not described (a right is missing, its coordinator is not reached): the empty list is not "nobody", it is "not read".
	Unread bool `json:"unread,omitempty"`
}

type holderRow struct {
	from, to   int64 // to: 0 while open
	described  bool
	assignedTo map[partKey]source.Member
}

type partKey struct {
	topic     string
	partition int32
}

// identity is what a holder is: its static instance, else its member id (a member id changes with each join).
func identity(m source.Member) string {
	if m.InstanceID != "" {
		return "i:" + m.InstanceID
	}
	return "m:" + m.ID
}

// GroupHolders reads the intervals of the group (7 days before at, 200 at most) and the rebalances the stream told, and says for each
// partition assigned at `at` who holds it and since when. What the history does not say is never said: no description of the group at
// that date gives no holder, and a reading that goes no further says AtLeast.
func (h *History) GroupHolders(ctx context.Context, group string, at int64) (*GroupHolders, error) {
	from := at - holdersWindow.Milliseconds()
	rows, err := h.groupIntervals(ctx, group, from, at)
	if err != nil {
		return nil, err
	}
	out := &GroupHolders{Holders: []Holder{}, From: from}
	if len(rows) == 0 || !rows[len(rows)-1].described {
		out.Unread = true // the group was not described at that date: not "nobody", "not read"
		return out, nil
	}
	// Only the rebalances of this group are read: those of the other groups do not use up the limit.
	evs, _, err := h.SearchEvents(ctx, from, at, EventFilter{Types: []string{EvGroupRebalanced}, Subject: group}, holdersEvents, nil)
	if err != nil {
		return nil, err
	}
	var told []int64 // the dates of the rebalances of this group, ascending
	for _, e := range evs {
		if e.Subject == group {
			told = append(told, e.TsHi)
		}
	}
	sort.Slice(told, func(i, j int) bool { return told[i] < told[j] })
	if len(told) > 0 {
		out.LastRebalance = told[len(told)-1]
	}
	last := len(rows) - 1
	type walk struct {
		Holder
		open bool
	}
	cur := map[partKey]*walk{}
	for k, m := range rows[last].assignedTo {
		cur[k] = &walk{Holder: Holder{Topic: k.topic, Partition: k.partition, Member: m.ID, Instance: m.InstanceID, Since: rows[last].from}, open: true}
	}
	close := func(w *walk, since int64, exact bool) {
		w.open, w.Since, w.Exact = false, max(since, from), exact
	}
	for j := last - 1; j >= 0 && len(cur) > 0; j-- {
		next := rows[j+1]
		prev := rows[j]
		contiguous := prev.to == 0 || prev.to >= next.from
		// The handover happened after the last reading that still saw the previous holder: prev can last for days.
		lo := prev.from
		gapped := false
		if contiguous && prev.described {
			read, err := h.lastReadBefore(ctx, max(prev.from, from), next.from)
			if err != nil {
				return nil, err
			}
			lo = max(lo, read)
			// A stop of the collection (the journal's collection_gap, as the timeline reads it) between the two readings: the
			// handover may have happened in it, or the holder have changed and come back.
			if gapped, err = h.gapBetween(ctx, lo, next.from); err != nil {
				return nil, err
			}
		}
		for k, w := range cur {
			if !w.open {
				continue
			}
			if !contiguous || !prev.described {
				close(w, next.from, false)
				w.AtLeast = true
				continue
			}
			// A partition that was not assigned in a described interval just before is a handover too (from nobody): the reading
			// that saw it unassigned bounds the date from below, it is not "at least".
			m, held := prev.assignedTo[k]
			switch {
			case held && identity(m) == identity(source.Member{ID: w.Member, InstanceID: w.Instance}):
				w.Since = prev.from
			case gapped:
				close(w, next.from, false)
				w.AtLeast = true
			default:
				at, exact := next.from, false
				for i := len(told) - 1; i >= 0; i-- {
					if told[i] <= next.from && told[i] > lo {
						at, exact = told[i], true
						break
					}
				}
				close(w, at, exact)
			}
		}
	}
	for _, w := range cur {
		if w.open { // the oldest interval read: nothing is known before it
			w.AtLeast = true
			w.Since = max(w.Since, from)
		}
		out.Holders = append(out.Holders, w.Holder)
	}
	slices.SortFunc(out.Holders, func(a, b Holder) int {
		if a.Topic != b.Topic {
			return compareStrings(a.Topic, b.Topic)
		}
		return int(a.Partition - b.Partition)
	})
	return out, nil
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// groupIntervals reads, in every week that overlaps [from, at], the intervals of the group valid at some time of it (200 newest at most),
// oldest first. A week's file keeps its own copy of an interval that goes on (keyframe): an open interval ends where the next begins.
func (h *History) groupIntervals(ctx context.Context, group string, from, at int64) ([]holderRow, error) {
	weeks, err := h.weeksBetween(ctx, from, at)
	if err != nil {
		return nil, err
	}
	type raw struct {
		from, to      int64
		protocol      string
		members       string
		hasTo         bool
		describedType bool
	}
	var all []raw
	// The newest week first: a week cut at the bound does not touch the ones before it, which would look contiguous.
	for i := len(weeks) - 1; i >= 0; i-- {
		n := 0
		err := queryRows(ctx, weeks[i].r, `SELECT valid_from, valid_to, COALESCE(protocol_type, ''), COALESCE(members_json, '') FROM group_iv
			WHERE name = ? AND valid_from <= ? AND (valid_to IS NULL OR valid_to > ?) ORDER BY valid_from DESC LIMIT ?`,
			[]any{group, at, from, holdersIntervals}, func(r *sql.Rows) error {
				var x raw
				var to sql.NullInt64
				if err := r.Scan(&x.from, &to, &x.protocol, &x.members); err != nil {
					return err
				}
				x.to, x.hasTo, x.describedType = to.Int64, to.Valid, x.protocol != ""
				all = append(all, x)
				n++
				return nil
			})
		if err != nil {
			return nil, fmt.Errorf("intervals of %s: %w", group, err)
		}
		if n == holdersIntervals {
			break
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].from < all[j].from })
	// The copies of a keyframe: the same state again from the start of a week; the first one of two that follow with the same content stays.
	var rows []holderRow
	var lastRaw *raw
	for i := range all {
		x := &all[i]
		if lastRaw != nil && lastRaw.members == x.members && lastRaw.protocol == x.protocol && (!lastRaw.hasTo || lastRaw.to >= x.from) {
			if x.hasTo {
				rows[len(rows)-1].to = x.to
			} else {
				rows[len(rows)-1].to = 0
			}
			lastRaw = x
			continue
		}
		row := holderRow{from: x.from, described: x.describedType, assignedTo: map[partKey]source.Member{}}
		if x.hasTo {
			row.to = x.to
		}
		for _, m := range parseMembers(x.members) {
			for topic, parts := range m.Assigned {
				for _, p := range parts {
					row.assignedTo[partKey{topic, p}] = m
				}
			}
		}
		rows = append(rows, row)
		lastRaw = x
	}
	if len(rows) > holdersIntervals {
		rows = rows[len(rows)-holdersIntervals:]
	}
	return rows, nil
}

// lastReadBefore is the date of the last capture that read something (not a failed one) in [from, before[, 0 when there is none.
func (h *History) lastReadBefore(ctx context.Context, from, before int64) (int64, error) {
	weeks, err := h.weeksBetween(ctx, from, before)
	if err != nil {
		return 0, err
	}
	for i := len(weeks) - 1; i >= 0; i-- {
		var ts sql.NullInt64
		rows := weeks[i].r.QueryRowContext(ctx, `SELECT max(ts) FROM capture WHERE ts >= ? AND ts < ? AND status <> 'failed'`, from, before)
		if err := rows.Scan(&ts); err != nil {
			return 0, err
		}
		if ts.Valid {
			return ts.Int64, nil
		}
	}
	return 0, nil
}

// gapBetween tells whether the journal holds a stop of the collection that ended in ]lo, hi].
func (h *History) gapBetween(ctx context.Context, lo, hi int64) (bool, error) {
	weeks, err := h.weeksBetween(ctx, lo, hi)
	if err != nil {
		return false, err
	}
	for _, d := range weeks {
		var n int
		if err := d.r.QueryRowContext(ctx, `SELECT count(*) FROM event WHERE type = ? AND ts_hi > ? AND ts_hi <= ?`, EvCollectionGap, lo, hi).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}
