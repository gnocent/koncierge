package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"

	"koncierge/internal/connect"
	"koncierge/internal/source"
)

const captureCols = `id, ts, kind, status, duration_ms, brokers, topics, partitions, replicas, offline,
	under_replicated, under_min_isr, groups, coalesce(error, '')`

func scanCapture(scan func(...any) error) (*Capture, error) {
	c := &Capture{}
	if err := scan(&c.ID, &c.TS, &c.Kind, &c.Status, &c.DurationMs, &c.Brokers, &c.Topics, &c.Partitions, &c.Replicas, &c.Offline,
		&c.UnderReplicated, &c.UnderMinISR, &c.Groups, &c.Error); err != nil {
		return nil, err
	}
	return c, nil
}

// lastCapture finds, walking the weeks back from at, the last capture
// matching cond (" AND <condition>" on the capture table, or ""); it returns
// nil when there is none.
func (h *History) lastCapture(ctx context.Context, at int64, cond string) (*Capture, *weekDB, error) {
	weeks := h.weekList()
	for i := len(weeks) - 1; i >= 0; i-- {
		if weeks[i].FromMs > at {
			continue
		}
		d, err := h.week(ctx, weeks[i], false)
		if err != nil {
			return nil, nil, err
		}
		if d == nil {
			continue
		}
		c, err := scanCapture(d.r.QueryRowContext(ctx, `SELECT `+captureCols+` FROM capture WHERE ts <= ?`+cond+` ORDER BY ts DESC, id DESC LIMIT 1`, at).Scan)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		return c, d, nil
	}
	return nil, nil, nil
}

// CaptureAt is the capture that StateAt would rebuild for t (the last one ≤ t that read the cluster, not a failed one),
// without rebuilding the state; nil when there is none.
func (h *History) CaptureAt(ctx context.Context, t int64) (*Capture, error) {
	c, _, err := h.lastCapture(ctx, t, ` AND status != 'failed'`)
	return c, err
}

// LastCapture returns the last capture of any status, nil when there is none.
func (h *History) LastCapture(ctx context.Context) (*Capture, error) {
	c, _, err := h.lastCapture(ctx, 1<<62, "")
	return c, err
}

// Captures lists the captures of [from, to], oldest first, at most limit
// when limit is positive.
func (h *History) Captures(ctx context.Context, from, to int64, limit int) ([]Capture, error) {
	weeks, err := h.weeksBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := []Capture{}
	for _, d := range weeks {
		q := `SELECT ` + captureCols + ` FROM capture WHERE ts >= ? AND ts <= ? ORDER BY ts, id`
		args := []any{from, to}
		if limit > 0 {
			q += ` LIMIT ?`
			args = append(args, limit-len(out))
		}
		err := queryRows(ctx, d.r, q, args, func(r *sql.Rows) error {
			c, err := scanCapture(r.Scan)
			if err != nil {
				return err
			}
			out = append(out, *c)
			return nil
		})
		if err != nil {
			return nil, err
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// StateAt rebuilds the cluster as seen by the last capture ≤ t that read it
// (not a failed one), with that capture; nil, nil, nil when there is none.
// After the last capture the result is therefore the last known state. Log
// dirs are the last measure of each dir of a broker of that state. Replica
// sizes are a current state, not a history: they come only with the latest
// capture. The topology is sorted, cached and shared: do not modify it.
func (h *History) StateAt(ctx context.Context, t int64) (*source.Topology, *Capture, error) {
	c, d, err := h.lastCapture(ctx, t, ` AND status != 'failed'`)
	if err != nil || c == nil {
		return nil, nil, err
	}
	latest := c.TS >= h.lastSeen.Load()
	topo := h.states.get(c.TS)
	if topo == nil {
		// A screen asks a new date several times at once: one reads, the
		// others find it in the cache.
		h.stateMu.Lock()
		defer h.stateMu.Unlock()
		if topo = h.states.get(c.TS); topo == nil {
			if topo, err = readState(ctx, d.r, c, latest); err != nil {
				return nil, nil, err
			}
			h.states.put(c.TS, topo)
		}
	}
	if !latest && len(topo.ReplicaSizes) > 0 { // cached when it was the latest
		old := *topo
		old.ReplicaSizes = []source.ReplicaSize{}
		topo = &old
	}
	return topo, c, nil
}

// LastGroups gives the coordinator of each group of the last capture that read the state (name to broker); nil when
// there is none. It reads the open rows of group_iv, not the whole state.
func (h *History) LastGroups(ctx context.Context) (map[string]int32, error) {
	c, d, err := h.lastCapture(ctx, math.MaxInt64, ` AND status != 'failed'`)
	if err != nil || c == nil {
		return nil, err
	}
	out := map[string]int32{}
	err = queryRows(ctx, d.r, `SELECT name, coordinator FROM group_iv WHERE valid_to IS NULL`, nil, func(r *sql.Rows) error {
		var name string
		var b int32
		if err := r.Scan(&name, &b); err != nil {
			return err
		}
		out[name] = b
		return nil
	})
	return out, err
}

// readState reads the intervals valid at a capture. They cannot change under
// the reader: a later capture only closes them after that date.
func readState(ctx context.Context, db *sql.DB, c *Capture, sizes bool) (*source.Topology, error) {
	const valid = ` WHERE valid_from <= ? AND (valid_to IS NULL OR valid_to > ?)`
	at := []any{c.TS, c.TS}
	t := &source.Topology{At: c.TS, Brokers: make([]source.Broker, 0, c.Brokers), Topics: make([]source.Topic, 0, c.Topics),
		Groups: make([]source.Group, 0, c.Groups), LogDirs: []source.LogDir{}, ReplicaSizes: []source.ReplicaSize{}}
	if c.Error != "" {
		t.Errors = strings.Split(c.Error, "\n")
	}
	m, err := readMeta(ctx, db)
	if err != nil {
		return nil, err
	}
	t.ClusterID = m["cluster_id"]

	err = queryRows(ctx, db, `SELECT id, host, port, rack, config_json FROM broker_iv`+valid+` ORDER BY id`, at, func(r *sql.Rows) error {
		var b source.Broker
		var config string
		if err := r.Scan(&b.ID, &b.Host, &b.Port, &b.Rack, &config); err != nil {
			return err
		}
		b.Config = parseMap(config)
		t.Brokers = append(t.Brokers, b)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, db, `SELECT broker, since, values_at FROM broker_stale_iv`+valid+` ORDER BY broker`, at, func(r *sql.Rows) error {
		var id int32
		var s source.Stale
		if err := r.Scan(&id, &s.Since, &s.ValuesAt); err != nil {
			return err
		}
		if t.Stale == nil {
			t.Stale = map[int32]source.Stale{}
		}
		t.Stale[id] = s
		return nil
	})
	if err != nil {
		return nil, err
	}
	var q source.Quorum
	var voters, observers string
	err = db.QueryRowContext(ctx, `SELECT leader, leader_epoch, voters, observers FROM quorum_iv`+valid, at...).Scan(&q.LeaderID, &q.LeaderEpoch, &voters, &observers)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		q.Voters, q.Observers = orEmpty(splitInt32(voters)), orEmpty(splitInt32(observers))
		t.Quorum = &q
	}
	sizesOf := map[string]int32{}
	err = queryRows(ctx, db, `SELECT name, topic_id, internal, partitions, min_isr, COALESCE(config_json, '') FROM topic_iv`+valid+` ORDER BY name`, at, func(r *sql.Rows) error {
		var tp source.Topic
		var config string
		var n int32
		if err := r.Scan(&tp.Name, &tp.ID, &tp.Internal, &n, &tp.MinISR, &config); err != nil {
			return err
		}
		tp.Config = parseMap(config)
		sizesOf[tp.Name] = n
		t.Topics = append(t.Topics, tp)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Few distinct lists exist among 100,000 partitions: they are shared,
	// which divides by ten the memory of a reconstructed state.
	lists := map[string][]int32{}
	list := func(s string) []int32 {
		v, ok := lists[s]
		if !ok {
			v = orEmpty(splitInt32(s))
			lists[s] = v
		}
		return v
	}
	var cur *source.Topic
	err = queryRows(ctx, db, `SELECT topic, partition, leader, leader_epoch, replicas, isr, offline, COALESCE(adding, ''), COALESCE(removing, '') FROM partition_iv`+valid+` ORDER BY topic, partition`, at, func(r *sql.Rows) error {
		var topic, replicas, isr, offline, adding, removing string
		var p source.Partition
		if err := r.Scan(&topic, &p.ID, &p.Leader, &p.LeaderEpoch, &replicas, &isr, &offline, &adding, &removing); err != nil {
			return err
		}
		if cur == nil || cur.Name != topic {
			if cur = t.Topic(topic); cur == nil {
				return nil
			}
			cur.Partitions = make([]source.Partition, 0, sizesOf[topic])
		}
		p.Replicas, p.ISR = list(replicas), list(isr)
		if offline != "" {
			p.Offline = list(offline)
		}
		if adding != "" {
			p.Adding = list(adding)
		}
		if removing != "" {
			p.Removing = list(removing)
		}
		cur.Partitions = append(cur.Partitions, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, db, `SELECT name, state, type, protocol_type, protocol, coordinator, members_json FROM group_iv`+valid+` ORDER BY name`, at, func(r *sql.Rows) error {
		var g source.Group
		var members string
		if err := r.Scan(&g.Name, &g.State, &g.Type, &g.ProtocolType, &g.Protocol, &g.Coordinator, &members); err != nil {
			return err
		}
		g.Members = parseMembers(members)
		t.Groups = append(t.Groups, g)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = queryRows(ctx, db, `SELECT broker, dir, total, usable, max(ts) FROM logdir_metric WHERE ts <= ? GROUP BY broker, dir ORDER BY broker, dir`,
		[]any{c.TS}, func(r *sql.Rows) error {
			var d source.LogDir
			var total, usable sql.NullInt64
			var ts int64
			if err := r.Scan(&d.Broker, &d.Dir, &total, &usable, &ts); err != nil {
				return err
			}
			if t.Broker(d.Broker) == nil {
				return nil
			}
			d.Total, d.Usable = orNeg(total), orNeg(usable)
			t.LogDirs = append(t.LogDirs, d)
			return nil
		})
	if err != nil {
		return nil, err
	}
	if !sizes {
		return t, nil
	}
	err = queryRows(ctx, db, `SELECT topic, partition, broker, size FROM replica_size ORDER BY topic, partition, broker`, nil, func(r *sql.Rows) error {
		var s source.ReplicaSize
		if err := r.Scan(&s.Topic, &s.Partition, &s.Broker, &s.Size); err != nil {
			return err
		}
		t.ReplicaSizes = append(t.ReplicaSizes, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// Bucket is one slot of the time band: the worst health seen, how many
// events, how many of them severe. Unknown says that nothing was read there:
// no capture in the slot and the last one too old, Status is then empty.
type Bucket struct {
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	Status  string `json:"status"` // green, yellow, red
	Unknown bool   `json:"unknown"`
	// NoHistory marks a slice before the first capture or in the future:
	// nothing was expected there, unlike a slice where probes went missing.
	NoHistory bool `json:"no_history,omitempty"`
	Events    int  `json:"events"`
	Severe    int  `json:"severe"`
}

// Bucket colours.
const (
	statusGreen  = "green"
	statusYellow = "yellow"
	statusRed    = "red"
)

// bandStale is how long a capture answers for the slots without one (ten
// captures at the default period): beyond, the slot is unknown.
const bandStale = 5 * time.Minute

// bandSlot sums the captures of one slot.
type bandSlot struct {
	captures, failed, partial, offline, under int
	last                                      int64
}

func (s *bandSlot) status() string {
	switch {
	case s.offline > 0 || s.failed > 0:
		return statusRed
	case s.under > 0 || s.partial > 0:
		return statusYellow
	}
	return statusGreen
}

func (s *bandSlot) add(o bandSlot) {
	s.captures += o.captures
	s.failed += o.failed
	s.partial += o.partial
	s.offline = max(s.offline, o.offline)
	s.under = max(s.under, o.under)
	s.last = max(s.last, o.last)
}

func captureSlot(c *Capture) bandSlot {
	s := bandSlot{captures: 1, offline: c.Offline, under: c.UnderReplicated + c.UnderMinISR, last: c.TS}
	switch c.Status {
	case CaptureFailed:
		s.failed = 1
	case CapturePartial:
		s.partial = 1
	}
	return s
}

// Timeline returns n buckets covering [from, to). A slot with no capture
// keeps the status of the last capture while that one is recent enough.
func (h *History) Timeline(ctx context.Context, from, to int64, n int) ([]Bucket, error) {
	from, to = min(max(from, 0), 1<<62), min(max(to, 0), 1<<62)
	if n <= 0 || to <= from {
		return nil, nil
	}
	width := (to - from) / int64(n)
	if (to-from)%int64(n) != 0 {
		width++
	}
	out := make([]Bucket, n)
	slots := make([]bandSlot, n)
	for i := range out {
		out[i].From = min(from+int64(i)*width, to)
		out[i].To = min(out[i].From+width, to)
	}
	weeks, err := h.weeksBetween(ctx, from, to-1)
	if err != nil {
		return nil, err
	}
	window := []any{from, width, from, to}
	// The stops of the collection told by the journal: [lo, hi] where nothing was read.
	var gaps [][2]int64
	for _, d := range weeks {
		err := queryRows(ctx, d.r, `SELECT coalesce(ts_lo, ts_hi), ts_hi FROM event WHERE type = ? AND ts_hi > ? AND coalesce(ts_lo, ts_hi) < ?`,
			[]any{EvCollectionGap, from, to}, func(r *sql.Rows) error {
				var g [2]int64
				if err := r.Scan(&g[0], &g[1]); err != nil {
					return err
				}
				gaps = append(gaps, g)
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	for _, d := range weeks {
		err := queryRows(ctx, d.r, `SELECT (ts - ?) / ?, count(*), sum(status = 'failed'), sum(status = 'partial'), max(offline),
			max(under_replicated + under_min_isr), max(ts) FROM capture WHERE ts >= ? AND ts < ? GROUP BY 1`, window, func(r *sql.Rows) error {
			var i int
			var s bandSlot
			if err := r.Scan(&i, &s.captures, &s.failed, &s.partial, &s.offline, &s.under, &s.last); err != nil {
				return err
			}
			if i >= 0 && i < n {
				slots[i].add(s)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		err = queryRows(ctx, d.r, bandEventsQuery, window, func(r *sql.Rows) error {
			var i, events, severe int
			if err := r.Scan(&i, &events, &severe); err != nil {
				return err
			}
			if i >= 0 && i < n {
				out[i].Events += events
				out[i].Severe += severe
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	var last bandSlot
	before, _, err := h.lastCapture(ctx, from-1, "")
	if err != nil {
		return nil, err
	}
	if before != nil {
		last = captureSlot(before)
	}
	stale := bandStale.Milliseconds()
	seen := before != nil
	now := h.clock.Now().UnixMilli()
	for i := range out {
		seen = seen || slots[i].captures > 0
		out[i].NoHistory = !seen || out[i].From > now
		switch {
		case slots[i].captures > 0:
			last = slots[i]
			out[i].Status = last.status()
		case inGaps(gaps, out[i].From, out[i].To):
			out[i].Unknown = true // Koncierge was stopped: the last capture does not answer for it
		case last.captures > 0 && out[i].To-last.last <= stale:
			out[i].Status = last.status()
		default:
			out[i].Unknown = true
		}
	}
	return out, nil
}

// inGaps says whether a slot [from, to) shares time with one of the stops of the collection.
func inGaps(gaps [][2]int64, from, to int64) bool {
	for _, g := range gaps {
		if to > g[0] && from < g[1] {
			return true
		}
	}
	return false
}

// defaultEventPage is the size of a page of events when none is asked.
const defaultEventPage = 200

// rereadSQL is readDetails of an event of a connector that is masked again, as SQL calls it.
const rereadSQL = "kc_reread_failure"

func init() {
	sqlite.MustRegisterDeterministicScalarFunction(rereadSQL, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		var details string
		switch v := args[0].(type) {
		case string:
			details = v
		case []byte:
			details = string(v)
		default:
			return nil, nil
		}
		return string(readDetails(EvConnectorFailed, details)), nil
	})
}

// readDetails is the details of an event as the journal hands them out: the traces of a failed connector, and the values
// of the settings that changed, are masked again, whatever was written then. Nothing is written back.
func readDetails(typ, details string) []byte {
	if typ == EvConnectorFailed || typ == EvConnectorConfigChange {
		return connect.RereadFailure([]byte(details))
	}
	return []byte(details)
}

// Events lists the journal of [from, to] (ts_hi), newest first (ts_hi, then
// id), restricted to some types when given. The second result is the
// cursor of the next page, nil at the end of the list.
func (h *History) Events(ctx context.Context, from, to int64, types []string, limit int, before *EventCursor) ([]Event, *EventCursor, error) {
	return h.SearchEvents(ctx, from, to, EventFilter{Types: types}, limit, before)
}

// SearchEvents is Events under a filter.
func (h *History) SearchEvents(ctx context.Context, from, to int64, f EventFilter, limit int, before *EventCursor) ([]Event, *EventCursor, error) {
	out, next, _, err := h.SearchEventsBudget(ctx, from, to, f, limit, before)
	return out, next, err
}

// SearchEventsBudget is SearchEvents that also tells when a text search stopped on its budget (f.Budget events read, the newest
// first) before it found a whole page: the cursor is then the oldest event read, where to go on, and the events found so far
// are returned.
func (h *History) SearchEventsBudget(ctx context.Context, from, to int64, f EventFilter, limit int, before *EventCursor) ([]Event, *EventCursor, bool, error) {
	out, next, stopped, err := h.searchEvents(ctx, from, to, f, limit, before)
	if err == nil {
		markCounted(out)
	}
	return out, next, stopped, err
}

func (h *History) searchEvents(ctx context.Context, from, to int64, f EventFilter, limit int, before *EventCursor) ([]Event, *EventCursor, bool, error) {
	if limit <= 0 {
		limit = defaultEventPage
	}
	if before != nil {
		to = min(to, before.TS)
	}
	sources, err := h.eventSources(ctx, from, to)
	if err != nil {
		return nil, nil, false, err
	}
	textCond, textArgs := f.textWhere()
	budgeted := f.Text != "" && f.Budget > 0
	left := f.Budget
	out := []Event{}
	for _, src := range sources {
		if len(out) > limit {
			break
		}
		if budgeted && left <= 0 {
			break
		}
		cond, condArgs := f.whereIn(src.week)
		cols := `SELECT id, coalesce(ts_lo, 0), ts_hi, type, severity, subject, details_json, ` + src.weekColumn() + ` AS wk FROM `
		where := ` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond
		args := append([]any{from, to}, src.args...)
		if before != nil {
			where += ` AND (ts_hi < ? OR (ts_hi = ? AND id < ?))`
			args = append(args, before.TS, before.TS, before.ID)
		}
		where += cond
		args = append(args, condArgs...)
		order := ` ORDER BY ts_hi DESC, id DESC`
		var q string
		var examined int
		var oldest EventCursor
		if budgeted {
			// The budget reads the newest events that the other conditions keep, the text then picks among them.
			inner := cols + src.table + where + order + ` LIMIT ?`
			innerArgs := append(append([]any{}, args...), left)
			if err := src.db.QueryRowContext(ctx, `SELECT count(*) FROM (`+inner+`)`, innerArgs...).Scan(&examined); err != nil {
				return nil, nil, false, err
			}
			if examined > 0 {
				if err := src.db.QueryRowContext(ctx, `SELECT ts_hi, id FROM (`+inner+`) ORDER BY ts_hi ASC, id ASC LIMIT 1`, innerArgs...).Scan(&oldest.TS, &oldest.ID); err != nil {
					return nil, nil, false, err
				}
			}
			q = `SELECT id, ts_lo, ts_hi, type, severity, subject, details_json, wk FROM (` + strings.Replace(inner, `coalesce(ts_lo, 0)`, `coalesce(ts_lo, 0) AS ts_lo`, 1) + `) WHERE 1=1` + textCond + order + ` LIMIT ?`
			args = append(innerArgs, textArgs...)
			args = append(args, limit+1-len(out))
			left -= examined
		} else {
			args = append(args, textArgs...)
			q = cols + src.table + where + textCond + order + ` LIMIT ?`
			args = append(args, limit+1-len(out))
		}
		err := queryRows(ctx, src.db, q, args, func(r *sql.Rows) error {
			var e Event
			var details sql.NullString
			if err := r.Scan(&e.ID, &e.TsLo, &e.TsHi, &e.Type, &e.Severity, &e.Subject, &details, &e.ArchivedWeek); err != nil {
				return err
			}
			e.Details, e.Week = readDetails(e.Type, details.String), src.week
			out = append(out, e)
			return nil
		})
		if err != nil {
			return nil, nil, false, err
		}
		if budgeted && left <= 0 && examined > 0 && len(out) <= limit {
			// The budget ran out in this source with the page not full: go on from the oldest event read.
			return out, &oldest, true, nil
		}
	}
	if len(out) <= limit {
		return out, nil, false, nil
	}
	out = out[:limit]
	last := out[limit-1]
	return out, &EventCursor{TS: last.TsHi, ID: last.ID}, false, nil
}

// Retention deletes the weeks wholly older than the retention of the
// topology, at date now (ms). The latest week is never deleted, nor the one
// of the last capture: they carry the state on to the next keyframe.
func (h *History) Retention(ctx context.Context, now int64) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	if h.ret.Topology <= 0 {
		return nil
	}
	h.imu.Lock()
	defer h.imu.Unlock()
	cs, err := h.state(ctx)
	if err != nil {
		return err
	}
	weeks := h.weekList()
	limit := now - h.ret.Topology.Milliseconds()
	deleted := false
	for i, wk := range weeks {
		if i == len(weeks)-1 || wk.ToMs > limit {
			break
		}
		if cs.week != nil && cs.week.Key == wk.Key {
			continue
		}
		// The journal goes on past the week (history_archive.go): copied, flushed, and only then deleted.
		if h.keepsEvents() {
			if err := h.archiveWeek(ctx, wk); err != nil {
				return err
			}
		}
		if err := h.deleteWeek(wk); err != nil {
			return err
		}
		deleted = true
	}
	if deleted {
		h.states.clear()
	}
	return h.purgeArchive(ctx, now)
}

// compactDelay is how long after its detail is due to go a closed week is
// rewritten: the pruning runs once an hour.
const compactDelay = 2 * time.Hour

// Compact rewrites each closed week once, at date now (ms), when its detail
// has been pruned: a DELETE frees pages inside a file without giving them
// back to the disk. Readers keep their snapshot meanwhile.
func (h *History) Compact(ctx context.Context, now int64) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	limit := now - (max(h.ret.Fine, h.ret.Coarse) + compactDelay).Milliseconds()
	for _, wk := range h.weekList() {
		if wk.ToMs > limit {
			break
		}
		d, err := h.week(ctx, wk, false)
		if err != nil {
			return err
		}
		if d == nil {
			continue
		}
		var done int
		if err := d.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM meta WHERE key = 'compacted'`).Scan(&done); err != nil {
			return err
		}
		if done > 0 {
			continue
		}
		if err := vacuum(ctx, d.w); err != nil {
			return fmt.Errorf("compact %s: %w", wk.Key, err)
		}
		// After it: a rewrite cut short is done again, and costs little twice.
		if _, err := d.w.ExecContext(ctx, `INSERT OR REPLACE INTO meta(key, value) VALUES ('compacted', ?)`, strconv.FormatInt(now, 10)); err != nil {
			return err
		}
		if _, err := d.w.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
			return fmt.Errorf("compact %s: %w", wk.Key, err)
		}
	}
	return nil
}

// bandEventsQuery counts the events of each slot of the band, and the severe
// ones: event_group holds every column it reads.
const bandEventsQuery = `SELECT (ts_hi - ?) / ?, count(*), sum(severity = 'severe') FROM event WHERE ts_hi >= ? AND ts_hi < ? GROUP BY 1`

// vacuum rewrites the database on one connection of its writing pool. The
// connections keep their temporary tables in memory (temp_store): a VACUUM
// copies the whole file into such a table, so for its duration this one puts
// them on disk, or the rewrite of a week costs as much memory as the file.
func vacuum(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA temp_store = FILE`); err != nil {
		return err
	}
	// Whatever the rewrite did, even cut short: the connection goes back to
	// the pool as it came.
	defer conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA temp_store = MEMORY`)
	_, err = conn.ExecContext(ctx, `VACUUM`)
	return err
}

// FirstCapture returns the date of the oldest capture kept, in ms, and 0 when there is none. It reads
// the oldest week that holds one, on the index of the date: one row, never a scan.
func (h *History) FirstCapture(ctx context.Context) (int64, error) {
	return h.firstCapture(ctx, "")
}

// FirstCaptureRead is FirstCapture for the first capture that did not fail: a failed one read nothing, so it proves
// no topic was there.
func (h *History) FirstCaptureRead(ctx context.Context) (int64, error) {
	return h.firstCapture(ctx, " WHERE status <> 'failed'")
}

// FirstCaptureQuiet is FirstCapture for a caller that must neither wait nor change anything: a week that is not
// held is read through a read-only connection of its own, never migrated.
func (h *History) FirstCaptureQuiet(ctx context.Context) (int64, error) {
	for _, wk := range h.weekList() {
		ts, err := h.firstOfWeek(ctx, wk)
		if err != nil || ts > 0 {
			return ts, err
		}
	}
	return 0, nil
}

func (h *History) firstOfWeek(ctx context.Context, wk Week) (int64, error) {
	h.mu.Lock()
	d := h.weeks[wk.Key]
	h.mu.Unlock()
	var db *sql.DB
	if d != nil {
		db = d.r
	} else {
		path := (&url.URL{Path: filepath.Join(h.dir, wk.Key+".db")}).EscapedPath()
		ro, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(200)")
		if err != nil {
			return 0, err
		}
		defer ro.Close()
		db = ro
	}
	var ts sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT MIN(ts) FROM capture`).Scan(&ts)
	return ts.Int64, err
}

func (h *History) firstCapture(ctx context.Context, where string) (int64, error) {
	for _, wk := range h.weekList() {
		d, err := h.week(ctx, wk, false)
		if err != nil {
			return 0, err
		}
		if d == nil {
			continue
		}
		var ts sql.NullInt64
		if err := d.r.QueryRowContext(ctx, `SELECT MIN(ts) FROM capture`+where).Scan(&ts); err != nil {
			return 0, err
		}
		if ts.Valid {
			return ts.Int64, nil
		}
	}
	return 0, nil
}
