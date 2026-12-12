package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
)

// maxPartitionStates bounds a chronology: a capture every 30 s for 15 days
// gives more than a screen can show.
const maxPartitionStates = 5000

// PartitionState is what a partition looked like from From to To (ms), as
// the captures saw it. To is 0 while it lasts at the last capture.
type PartitionState struct {
	From     int64   `json:"from"`
	To       int64   `json:"to,omitempty"`
	Leader   int32   `json:"leader"` // -1: offline
	Replicas []int32 `json:"replicas"`
	ISR      []int32 `json:"isr"`
	Adding   []int32 `json:"adding,omitempty"`
	Removing []int32 `json:"removing,omitempty"`
}

// PartitionHistory lists the states of a partition overlapping [from, to]
// (ms), oldest first, the latest ones when there are too many. A keyframe
// copies each open interval into the next week with its date: a state read in
// two files is one state, and its end is in the later file, if any.
func (h *History) PartitionHistory(ctx context.Context, topic string, partition int32, from, to int64) ([]PartitionState, error) {
	weeks, err := h.weeksBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := []PartitionState{}
	seen := map[int64]int{}
	for _, d := range weeks {
		err := queryRows(ctx, d.r, `SELECT valid_from, coalesce(valid_to, 0), leader, replicas, isr,
			coalesce(adding, ''), coalesce(removing, '') FROM partition_iv
			WHERE topic = ? AND partition = ? AND valid_from <= ? AND (valid_to IS NULL OR valid_to >= ?) ORDER BY valid_from`,
			[]any{topic, int64(partition), to, from}, func(r *sql.Rows) error {
				var s PartitionState
				var replicas, isr, adding, removing string
				if err := r.Scan(&s.From, &s.To, &s.Leader, &replicas, &isr, &adding, &removing); err != nil {
					return err
				}
				if i, ok := seen[s.From]; ok {
					out[i].To = max(out[i].To, s.To)
					return nil
				}
				s.Replicas, s.ISR = orEmpty(splitInt32(replicas)), orEmpty(splitInt32(isr))
				s.Adding, s.Removing = splitInt32(adding), splitInt32(removing)
				seen[s.From] = len(out)
				out = append(out, s)
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out, func(a, b PartitionState) int { return cmp.Compare(a.From, b.From) })
	// Still open in its last file: it ended where the next one begins.
	for i := 0; i+1 < len(out); i++ {
		if out[i].To == 0 {
			out[i].To = out[i+1].From
		}
	}
	if len(out) > maxPartitionStates {
		out = out[len(out)-maxPartitionStates:]
	}
	return out, nil
}

// EventFilter narrows the journal.
type EventFilter struct {
	Types      []string
	Severities []string
	Subject    string // an object, with its partitions when it is a topic
	// Subjects are objects named exactly (no partition of a topic), 200 at most per call: the caller cuts a longer list.
	// With Subject, both must hold.
	Subjects []string
	// Without are objects that are left out: the subject named exactly and, for a topic, its partitions. 200 at most per call.
	Without []string
	Search  string // a part of the subject
	// Text is a part of the subject or of the details (a key of a configuration, a principal), whatever the case. It reads
	// the details of every event that the other conditions keep, so a search that uses it should set a Budget.
	Text string
	// Budget, with Text, bounds the events read by one call (the newest first, the other conditions applied): when the text
	// is not found in as many, the search stops and says where it stopped (see SearchEventsBudget). 0: no bound.
	Budget int
}

// where gives the conditions of the filter, each following an AND.
func (f EventFilter) where() (string, []any) {
	var q strings.Builder
	var args []any
	in := func(col string, vals []string) {
		if len(vals) == 0 {
			return
		}
		q.WriteString(` AND ` + col + ` IN (?` + strings.Repeat(",?", len(vals)-1) + `)`)
		for _, v := range vals {
			args = append(args, v)
		}
	}
	if len(f.Subjects) > 0 { // by subject: the unary plus keeps the planner off the index of the type, which reads a type of the whole cluster
		in("+type", f.Types)
	} else {
		in("type", f.Types)
	}
	in("severity", f.Severities)
	in("subject", f.Subjects)
	if f.Subject != "" {
		// The partitions of a topic: '0' follows '/', and a range uses the index.
		q.WriteString(` AND (subject = ? OR (subject >= ? AND subject < ?))`)
		args = append(args, f.Subject, f.Subject+"/", f.Subject+"0")
	}
	for _, w := range f.Without {
		q.WriteString(` AND subject <> ? AND NOT (subject >= ? AND subject < ?)`)
		args = append(args, w, w+"/", w+"0")
	}
	if f.Search != "" {
		q.WriteString(` AND instr(lower(subject), lower(?)) > 0`)
		args = append(args, f.Search)
	}
	return q.String(), args
}

// textWhere is the condition of Text, which a search with a budget applies on the rows that the budget kept.
func (f EventFilter) textWhere() (string, []any) {
	if f.Text == "" {
		return "", nil
	}
	return ` AND instr(lower(subject || ' ' || coalesce(details_json, '')), lower(?)) > 0`, []any{f.Text}
}

// EventGroup is what one capture saw of one type: losing a machine writes tens
// of thousands of events at the same date. The events that carry their own date
// (the log of metadata gave it: ts_lo = ts_hi) are one group a second and a type,
// whatever the captures: a rack lost is written by the controller over several
// seconds, each partition at its millisecond, and the page must not show a line
// for each of them. Such a group, and any group of more than one, is told by its
// first event: TsLo = TsHi is its date.
type EventGroup struct {
	TsLo     int64  `json:"ts_lo"`
	TsHi     int64  `json:"ts_hi"`
	Type     string `json:"type"`
	Severity string `json:"severity"`
	Count    int    `json:"count"`
	Subject  string `json:"subject"` // the first one, the only one when Count is 1

	// key is what the groups are ordered and paged by: the date of a capture, or the second of an event that
	// carries its own.
	key int64
}

// errPageFull ends the reading of a page of event groups.
var errPageFull = errors.New("page full")

// EventGroups sums up the journal of [from, to] (ts_hi) by capture and type,
// newest first, for limit captures (a second counts for one: see EventGroup).
// The second result is the date to read on from, 0 at the end of the list.
func (h *History) EventGroups(ctx context.Context, from, to int64, f EventFilter, limit int) ([]EventGroup, int64, error) {
	sources, err := h.eventSources(ctx, from, to)
	if err != nil {
		return nil, 0, err
	}
	cond, condArgs := f.where()
	out := []EventGroup{}
	dates := 0
	var last int64
	for _, src := range sources {
		// An event of the last second of the window is in the group of its second, which a cursor falls on
		// whole: the inner query reads up to the end of that second, the outer one keeps the groups of the window.
		q := `SELECT coalesce(MIN(ts_lo), 0), MIN(ts_hi), type, severity, COUNT(*), MIN(subject), gk
			FROM (SELECT ts_lo, ts_hi, type, severity, subject, coalesce(ts_lo = ts_hi, 0) AS own,
				CASE WHEN ts_lo = ts_hi THEN ts_hi - ts_hi % 1000 ELSE ts_hi END AS gk
				FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + `)
			WHERE gk <= ? GROUP BY gk, own, type ORDER BY gk DESC, type DESC, own`
		args := append([]any{from, to + 999}, src.args...)
		args = append(args, condArgs...)
		args = append(args, to)
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var g EventGroup
			if err := r.Scan(&g.TsLo, &g.TsHi, &g.Type, &g.Severity, &g.Count, &g.Subject, &g.key); err != nil {
				return err
			}
			if g.key != last {
				if dates == limit {
					return errPageFull
				}
				dates++
				last = g.key
			}
			out = append(out, g)
			return nil
		})
		if errors.Is(err, errPageFull) {
			return out, last - 1, nil
		}
		if err != nil {
			return nil, 0, err
		}
	}
	return out, 0, nil
}
