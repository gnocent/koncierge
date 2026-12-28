package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/source"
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
// (ms), oldest first, the latest ones when there are too many.
func (h *History) PartitionHistory(ctx context.Context, topic string, partition int32, from, to int64) ([]PartitionState, error) {
	parts, err := h.partitionStates(ctx, from, to, `topic = ? AND partition = ?`, topic, int64(partition))
	if err != nil {
		return nil, err
	}
	out := parts[partition]
	if out == nil {
		out = []PartitionState{}
	}
	if len(out) > maxPartitionStates {
		out = out[len(out)-maxPartitionStates:]
	}
	return out, nil
}

// PartitionStates is the chronology of one partition of a topic.
type PartitionStates struct {
	Partition int32            `json:"partition"`
	States    []PartitionState `json:"states"`
}

// TopicPartitionHistory lists, by partition, the states overlapping [from, to]
// (ms) of the partitions of a topic that changed, or that were leaderless or
// short of an in-sync replica. When there are too many states, the latest ones
// are kept and the second result is true.
func (h *History) TopicPartitionHistory(ctx context.Context, topic string, from, to int64) ([]PartitionStates, bool, error) {
	parts, err := h.partitionStates(ctx, from, to, `topic = ?`, topic)
	if err != nil {
		return nil, false, err
	}
	type state struct {
		partition int32
		PartitionState
	}
	var all []state
	for id, states := range parts {
		degraded := slices.ContainsFunc(states, func(s PartitionState) bool {
			return s.Leader < 0 || (source.Partition{Replicas: s.Replicas, ISR: s.ISR, Adding: s.Adding}).UnderReplicated()
		})
		if len(states) < 2 && !degraded {
			continue
		}
		for _, s := range states {
			all = append(all, state{id, s})
		}
	}
	slices.SortFunc(all, func(a, b state) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.partition, b.partition))
	})
	truncated := len(all) > maxPartitionStates
	if truncated {
		all = all[len(all)-maxPartitionStates:]
	}
	slices.SortStableFunc(all, func(a, b state) int { return cmp.Compare(a.partition, b.partition) })
	out := []PartitionStates{}
	for _, s := range all {
		if n := len(out); n == 0 || out[n-1].Partition != s.partition {
			out = append(out, PartitionStates{Partition: s.partition})
		}
		out[len(out)-1].States = append(out[len(out)-1].States, s.PartitionState)
	}
	return out, truncated, nil
}

// partitionStates reads the states overlapping [from, to] of the partitions
// that cond selects, oldest first. A keyframe copies each open interval into
// the next week with its date: a state read in two files is one state, and its
// end is in the later file, if any.
func (h *History) partitionStates(ctx context.Context, from, to int64, cond string, args ...any) (map[int32][]PartitionState, error) {
	weeks, err := h.weeksBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := map[int32][]PartitionState{}
	type key struct {
		partition int32
		from      int64
	}
	seen := map[key]int{}
	for _, d := range weeks {
		err := queryRows(ctx, d.r, `SELECT partition, valid_from, coalesce(valid_to, 0), leader, replicas, isr,
			coalesce(adding, ''), coalesce(removing, '') FROM partition_iv
			WHERE `+cond+` AND valid_from <= ? AND (valid_to IS NULL OR valid_to >= ?) ORDER BY partition, valid_from`,
			append(slices.Clip(args), to, from), func(r *sql.Rows) error {
				var id int32
				var s PartitionState
				var replicas, isr, adding, removing string
				if err := r.Scan(&id, &s.From, &s.To, &s.Leader, &replicas, &isr, &adding, &removing); err != nil {
					return err
				}
				if i, ok := seen[key{id, s.From}]; ok {
					out[id][i].To = max(out[id][i].To, s.To)
					return nil
				}
				s.Replicas, s.ISR = orEmpty(splitInt32(replicas)), orEmpty(splitInt32(isr))
				s.Adding, s.Removing = splitInt32(adding), splitInt32(removing)
				seen[key{id, s.From}] = len(out[id])
				out[id] = append(out[id], s)
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	for _, states := range out {
		slices.SortFunc(states, func(a, b PartitionState) int { return cmp.Compare(a.From, b.From) })
		// Still open in its last file: it ended where the next one begins.
		for i := 0; i+1 < len(states); i++ {
			if states[i].To == 0 {
				states[i].To = states[i+1].From
			}
		}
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
	// Moved, when set, makes Severities a filter on a level that a caller worked out: the events that left one of them are
	// out and those that came in are in. Severities empty then keeps only the latter.
	Moved *MovedEvents
}

// EventRef names an event: an id is only unique in the file of its week.
type EventRef struct {
	Week string
	ID   int64
}

// MovedEvents are the events whose level is not their severity, for a filter on levels.
type MovedEvents struct{ In, Out []EventRef }

// whereIn is where in one source of events, week: with Moved, the severities give way to the levels.
func (f EventFilter) whereIn(week string) (string, []any) {
	if f.Moved == nil {
		return f.where()
	}
	// The archive holds several weeks: its rows are named by their week and id.
	key := "id"
	if week == ArchiveWeek {
		key = "week || ':' || id"
	}
	ids := func(refs []EventRef) string {
		in := []any{}
		for _, r := range refs {
			switch {
			case week == ArchiveWeek:
				in = append(in, r.Week+":"+strconv.FormatInt(r.ID, 10))
			case r.Week == week:
				in = append(in, r.ID)
			}
		}
		raw, _ := json.Marshal(in)
		return string(raw)
	}
	rest := f
	rest.Severities = nil
	cond, args := rest.where()
	level := key + ` IN (SELECT value FROM json_each(?))`
	var levelArgs []any
	if len(f.Severities) > 0 {
		level = `(severity IN (?` + strings.Repeat(",?", len(f.Severities)-1) + `) AND ` + key + ` NOT IN (SELECT value FROM json_each(?))) OR ` + level
		for _, s := range f.Severities {
			levelArgs = append(levelArgs, s)
		}
		levelArgs = append(levelArgs, ids(f.Moved.Out))
	}
	return cond + ` AND (` + level + `)`, append(append(args, levelArgs...), ids(f.Moved.In))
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
	// Searched as readDetails shows it: what is masked at reading must not be guessed piece by piece.
	return ` AND instr(lower(subject || ' ' || coalesce(CASE WHEN type IN (?, ?) THEN ` + rereadSQL + `(details_json) ELSE details_json END, '')), lower(?)) > 0`,
		[]any{EvConnectorFailed, EvConnectorConfigChange, f.Text}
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
	Subject  string `json:"subject"`      // the first one, the only one when Count is 1
	Objects  int    `json:"objects"`      // the distinct subjects
	By       string `json:"by,omitempty"` // the author that the details of all of them name; empty: unknown or several

	// key is what the groups are ordered and paged by: the date of a capture, or the second of an event that
	// carries its own.
	key int64

	// Week is the file read, which the id of an event is unique in; Severe and Warn count the events of each severity.
	Week         string `json:"-"`
	Severe, Warn int    `json:"-"`
	// ArchivedWeek is, for a group of the archive, the week its events come from.
	ArchivedWeek string `json:"-"`
}

// RefWeek is the week that names the events of the group in an EventRef.
func (g EventGroup) RefWeek() string {
	if g.ArchivedWeek != "" {
		return g.ArchivedWeek
	}
	return g.Week
}

// weekColumn is the week of a row of a source: only the archive has one.
func (s eventSource) weekColumn() string {
	if s.week == ArchiveWeek {
		return "week"
	}
	return "''"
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
	out := []EventGroup{}
	dates := 0
	var last int64
	for _, src := range sources {
		cond, condArgs := f.whereIn(src.week)
		// An event of the last second of the window is in the group of its second, which a cursor falls on
		// whole: the inner query reads up to the end of that second, the outer one keeps the groups of the window.
		// The author is the person named, else what made the change; a doubtful or unknown one is none.
		q := `SELECT coalesce(MIN(ts_lo), 0), MIN(ts_hi), type, severity, COUNT(*), MIN(subject), COUNT(DISTINCT subject),
			CASE WHEN COUNT(who) = COUNT(*) AND MIN(who) = MAX(who) THEN MIN(who) ELSE '' END,
			SUM(severity = 'severe'), SUM(severity = 'warn'), MIN(wk), gk
			FROM (SELECT ` + src.weekColumn() + ` AS wk, ts_lo, ts_hi, type, severity, subject, coalesce(ts_lo = ts_hi, 0) AS own,
				CASE WHEN json_valid(details_json) AND coalesce(json_extract(details_json, '$.by'), '') <> 'koncierge_unsure'
					THEN coalesce(json_extract(details_json, '$.actor'), nullif(json_extract(details_json, '$.by'), 'unknown')) END AS who,
				CASE WHEN ts_lo = ts_hi THEN ts_hi - ts_hi % 1000 ELSE ts_hi END AS gk
				FROM ` + src.table + ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + `)
			WHERE gk <= ? GROUP BY gk, own, type ORDER BY gk DESC, type DESC, own`
		args := append([]any{from, to + 999}, src.args...)
		args = append(args, condArgs...)
		args = append(args, to)
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			g := EventGroup{Week: src.week}
			if err := r.Scan(&g.TsLo, &g.TsHi, &g.Type, &g.Severity, &g.Count, &g.Subject, &g.Objects, &g.By, &g.Severe, &g.Warn, &g.ArchivedWeek, &g.key); err != nil {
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
