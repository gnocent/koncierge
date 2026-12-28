package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"

	"koncierge/internal/source"
)

// How a broker left, as the history tells it. The verdict is the store's (the collector only gives the facts): it
// is the only place that holds the facts, the state kept from the captures before, whether the broker is still
// absent and the quorum read with the same capture.
const (
	HowClean   = "clean"
	HowAbrupt  = "abrupt"
	HowUnknown = "unknown"
	// ByShutdown: a controlled shutdown was asked, the log says so. ByFetch: deduced from the gap between the last
	// fetch of the broker (the quorum) and its isolement; nothing the log says.
	ByShutdown = "shutdown"
	ByFetch    = "fetch"
)

// The gaps between the last fetch of a broker and its isolement that tell a departure (bench of 29/11, 3.9.2 and
// 4.4.0: a stop asked of the process leaves by 0.3 to 0.7 s after the isolement, a killed process 7.4 to 9.3 s
// before it, the session lasting 9 s).
const (
	cleanGapMs  = 2_000 // below it, without a shutdown asked: clean (deduced)
	abruptGapMs = 5_000 // from it on, without a shutdown asked: abrupt (deduced); between the two: unknown
	// shutdownGapMs: with a shutdown asked, an isolement this long after the last fetch or more is told unknown
	// (no verdict of an interrupted stop).
	shutdownGapMs = 5_000
	// fetchAfterFenceMs: the last fetch of a broker that stopped comes shortly after its isolement (bench); a fetch
	// later than that is the one of the next incarnation, which fetches before it is registered.
	fetchAfterFenceMs = 2_000
)

// brokerRun is what is kept of the last run of a broker (the meta key broker_runs): its incarnation and the epoch
// of its session, its directories, the controlled shutdown asked, the epoch already told isolated and the verdict
// of that departure. Without it a restart of Koncierge, or a week that a failed capture opens, would tell the same
// restart twice or none.
type brokerRun struct {
	Incarnation string   `json:"incarnation,omitempty"`
	Epoch       int64    `json:"epoch,omitempty"`
	Dirs        []string `json:"dirs,omitempty"`
	ShutdownAt  int64    `json:"shutdown_at,omitempty"`
	LeftEpoch   int64    `json:"left_epoch,omitempty"`
	LeftAt      int64    `json:"left_at,omitempty"`
	How         string   `json:"how,omitempty"`
	HowBy       string   `json:"how_by,omitempty"`
	// Pending: the isolement was read while Metadata still listed the broker (a delay of metadata, ordinary), so
	// the verdict waits for the capture that no longer lists it, which reads the last fetch then.
	Pending bool `json:"pending,omitempty"`
	// Fetch and Owed: a clean departure deduced from the fetch waits for the next capture, which must find the broker
	// still absent, not registered again and its last fetch unchanged (a killed process started again at once
	// fetches before it is listed). Fetch is the last fetch read at the first look; Owed is the broker_left that
	// waits for the verdict (its details, and the date the broker was last seen).
	Fetch    int64          `json:"fetch,omitempty"`
	Owed     map[string]any `json:"owed,omitempty"`
	OwedSeen int64          `json:"owed_seen,omitempty"`
	// OwedID: the broker_left already written (how unknown, dated by the log of metadata or the bounds of the
	// capture) whose verdict waits; flushOwed completes it in place, the journal being read by cursor.
	OwedID int64 `json:"owed_id,omitempty"`
	// RestartID: the broker_restarted still to be completed with synced_at and led_at (0: none), in the file of
	// the week RestartWeek; RestartAt is the date of the return, Synced that synced_at is written.
	RestartID   int64  `json:"restart_id,omitempty"`
	RestartWeek string `json:"restart_week,omitempty"`
	RestartAt   int64  `json:"restart_at,omitempty"`
	Synced      bool   `json:"synced,omitempty"`
}

func parseRuns(s string) map[int32]*brokerRun {
	out := map[int32]*brokerRun{}
	var raw map[string]*brokerRun
	if json.Unmarshal([]byte(s), &raw) != nil {
		return out
	}
	for k, v := range raw {
		if id, err := strconv.ParseInt(k, 10, 32); err == nil && v != nil {
			out[int32(id)] = v
		}
	}
	return out
}

func encodeRuns(m map[int32]*brokerRun) string {
	raw := make(map[string]*brokerRun, len(m))
	for id, v := range m {
		raw[strconv.Itoa(int(id))] = v
	}
	b, _ := json.Marshal(raw)
	return string(b)
}

// departure says how a broker left: the first isolement of an epoch, read by this capture. present: the broker is
// still listed by this capture; covered: the window of the log was read whole; returned: the log registers it again after the isolement (the last fetch may then be
// the one of the new incarnation).
//
// second: the broker was seen absent by a capture before this one already (a verdict that waited). wait: the
// verdict is "clean, deduced" and it is the first time the broker is seen gone: it waits for the next capture.
func (w *writer) departure(id int32, st *brokerRun, f BrokerFacts, present, returned, covered, second bool) (how, by string, wait bool) {
	asked := st.ShutdownAt > 0
	if !asked && !covered {
		return HowUnknown, "", false
	}
	fetch := w.quorumFetch(id)
	usable := fetch > 0 && !present && !returned && fetch <= f.FencedAt+fetchAfterFenceMs
	if second && st.Fetch > 0 && fetch != st.Fetch {
		usable = false // it fetched again: the new incarnation
	}
	gap := f.FencedAt - fetch
	switch {
	case asked && (!usable || gap < shutdownGapMs):
		return HowClean, ByShutdown, false
	case asked, !usable:
		return HowUnknown, "", false
	case gap < cleanGapMs:
		return HowClean, ByFetch, !second && !present
	case gap >= abruptGapMs:
		return HowAbrupt, ByFetch, false
	}
	return HowUnknown, "", false
}

func (w *writer) quorumFetch(id int32) int64 {
	if w.topo == nil {
		return 0
	}
	return w.topo.Quorum.LastFetchOf(id)
}

// brokerRuns reads the facts of the runs of the brokers the capture brings (Exact.Brokers) against what was kept of
// each broker: a registration of an incarnation not seen before is a restart (one event, at the return), a
// registration of the same one is not; the first isolement of an epoch is the departure and a second of the same
// epoch, in this capture or a later one, says nothing more unless the broker was unfenced between the two (which
// takes the first back). A broker the history never saw is only noted, unless
// the history holds its departure too. It runs before the brokers are compared: brokerLeft reads the verdict.
func (w *writer) brokerRuns(topo *source.Topology) error {
	w.topo = topo
	present := map[int32]bool{}
	for _, b := range topo.Brokers {
		present[b.ID] = true
	}
	// The verdicts that waited for the broker to leave the listing: decided now that it is gone.
	for id, st := range w.cs.runs {
		if st.Pending && !present[id] {
			st.Pending = false
			st.How, st.HowBy, _ = w.departure(id, st, BrokerFacts{FencedAt: st.LeftAt}, false, false, true, true) // pending only when covered, or asked
			if err := w.flushOwed(id, st); err != nil {
				return err
			}
			st.Fetch = 0
		}
	}
	if w.exact == nil || len(w.exact.Brokers) == 0 {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(w.exact.Brokers)) {
		f := w.exact.Brokers[id]
		st := w.cs.runs[id]
		if st == nil {
			st = &brokerRun{}
			w.cs.runs[id] = st
		}
		for i, r := range f.Runs {
			// A fact of an earlier epoch than the one the history holds was told already (a restart of Koncierge
			// reads the facts of the last capture again): it would make a broker that came back leave again.
			if r.Epoch > 0 && st.Epoch > 0 && r.Epoch < st.Epoch {
				continue
			}
			switch r.Kind {
			case source.BrokerRunShutdown:
				if st.ShutdownAt == 0 {
					st.ShutdownAt = r.At
				}
			case source.BrokerRunUnfenced:
				// The isolement was no departure (a pause of the GC, a cut of the network): it is not a fact any more.
				st.LeftEpoch, st.LeftAt, st.How, st.HowBy, st.Pending = 0, 0, "", "", false
				// Nor is the verdict it awaited: a later departure must not complete that line.
				st.Fetch, st.Owed, st.OwedID = 0, nil, 0
			case source.BrokerRunFenced:
				if (r.Epoch > 0 && r.Epoch == st.LeftEpoch) || (r.Epoch == 0 && st.LeftAt > 0) {
					continue // the second isolement of an epoch, here or told by a capture before
				}
				returned := slices.ContainsFunc(f.Runs[i+1:], func(x source.BrokerRun) bool { return x.Kind == source.BrokerRunRegistered })
				one := BrokerFacts{FencedAt: r.At, FencedEpoch: r.Epoch}
				st.LeftEpoch, st.LeftAt = r.Epoch, r.At
				st.RestartID = 0 // gone before it caught up: that restart is not measured
				if present[id] && !returned && (st.ShutdownAt > 0 || w.exact.BrokersCovered) {
					st.How, st.HowBy, st.Pending = "", "", true // not gone from the listing yet: wait, do not conclude
					continue
				}
				var wait bool
				st.How, st.HowBy, wait = w.departure(id, st, one, present[id], returned, w.exact.BrokersCovered, false)
				if wait {
					st.How, st.HowBy, st.Pending, st.Fetch = "", "", true, w.quorumFetch(id)
				}
			case source.BrokerRunRegistered:
				if r.Incarnation == "" { // the rest of the record was not read: nothing to compare
					continue
				}
				if err := w.registered(id, st, r); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// registered tells a registration: a new incarnation is a restart when the history knew the one before it or the
// window holds the departure.
func (w *writer) registered(id int32, st *brokerRun, r source.BrokerRun) error {
	if err := w.flushOwed(id, st); err != nil { // the verdict never came: the departure is told as it is
		return err
	}
	old := *st
	restart := old.Incarnation != "" && old.Incarnation != r.Incarnation
	if old.Incarnation == "" && old.LeftAt > 0 {
		restart = true
	}
	st.Incarnation, st.Epoch = r.Incarnation, r.Epoch
	if len(r.Dirs) > 0 {
		st.Dirs = slices.Clone(r.Dirs)
	}
	// This incarnation starts clean: its shutdown, its departure and the verdict of the one before are told below.
	st.ShutdownAt, st.LeftAt, st.How, st.HowBy, st.Pending, st.Fetch = 0, 0, "", "", false, 0
	st.RestartID = 0
	if !restart || w.first {
		return nil
	}
	subject := strconv.Itoa(int(id))
	details := map[string]any{"how": HowUnknown}
	if old.LeftAt > 0 {
		details["down_ms"] = max(r.At-old.LeftAt, 0)
		details["how"] = cmpHow(old.How)
		if old.HowBy != "" {
			details["how_by"] = old.HowBy
		}
	}
	if !w.exactWindow(r.At, r.At) {
		details["at"] = r.At // the event is written at the bounds of the capture: the true date of the return is kept here
	}
	write := func(typ, sev string, d any) error {
		if w.exactWindow(r.At, r.At) {
			return w.eventBetween(r.At, r.At, typ, sev, subject, d)
		}
		return w.bounded(typ, sev, subject, w.cs.lastSeenTs, d)
	}
	if err := write(EvBrokerRestarted, SevInfo, details); err != nil {
		return err
	}
	st.RestartID, st.RestartWeek, st.RestartAt, st.Synced = w.events[len(w.events)-1].ID, w.cs.week.Key, r.At, false
	before, now := old.Dirs, r.Dirs
	if len(before) == 0 || len(now) == 0 {
		return nil // a list that is empty is not known: nothing is told
	}
	added, removed := diffSets(before, now)
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}
	return write(EvBrokerLogDirsChanged, SevWarn, map[string]any{
		"before": len(before), "now": len(now), "added": added, "removed": removed,
	})
}

// catchUp completes the restarts still open with what this capture shows: synced_at when the broker is out of no
// ISR, led_at when it leads again all it is the preferred leader of. A week that changed meanwhile leaves them
// unmeasured (the event is in the file before).
func (w *writer) catchUp(topo *source.Topology) error {
	var open []int32
	for id, st := range w.cs.runs {
		if st.RestartID > 0 && st.RestartWeek != w.cs.week.Key {
			st.RestartID = 0
		}
		if st.RestartID > 0 && slices.ContainsFunc(topo.Brokers, func(b source.Broker) bool { return b.ID == id }) {
			open = append(open, id)
		}
	}
	// A topic not read keeps its partitions of before: nothing is concluded from them.
	if len(open) == 0 || slices.ContainsFunc(topo.Topics, func(t source.Topic) bool { return t.Err != "" }) {
		return nil
	}
	slices.Sort(open)
	behind, away := map[int32]bool{}, map[int32]bool{}
	for _, tv := range w.cs.topics {
		for _, p := range tv.parts {
			for i, id := range p.replicas {
				if slices.Contains(p.adding, id) {
					continue // a copy on its way is neither late nor away
				}
				if !slices.Contains(p.isr, id) {
					behind[id] = true
				}
				if i == 0 && p.leader != id {
					away[id] = true
				}
			}
		}
	}
	for _, id := range open {
		st := w.cs.runs[id]
		if behind[id] {
			continue
		}
		if !st.Synced {
			if at := w.caughtAt(id, EvISRExpanded, st.RestartAt); at > 0 {
				if err := w.noteRestart(id, st, "$.synced_at", at); err != nil {
					return err
				}
			}
			st.Synced = true
		}
		if !away[id] {
			if at := w.caughtAt(id, EvLeaderChanged, st.RestartAt); at > 0 {
				if err := w.noteRestart(id, st, "$.led_at", at); err != nil {
					return err
				}
			}
			st.RestartID = 0
		}
	}
	return nil
}

// caughtAt dates what the capture sees done for a broker: the latest of the events of this type that give it its place back, and of
// the exits and returns that only the log of the metadata sees; the capture itself when none dates it. 0, not measured: nothing
// dates it and a hole of the collection or of the log lies before this capture.
func (w *writer) caughtAt(id int32, typ string, since int64) int64 {
	var at int64
	var undated, hole bool
	for _, e := range w.events {
		if e.Type == EvCollectionGap {
			hole = true
		}
		if e.Type != typ {
			continue
		}
		var d struct {
			Added []int32 `json:"added"`
			To    *int32  `json:"to"`
		}
		if json.Unmarshal(e.Details, &d) == nil && (slices.Contains(d.Added, id) || d.To != nil && *d.To == id) {
			at = max(at, e.TsHi)
			undated = undated || e.TsLo != e.TsHi
		}
	}
	if w.exact != nil {
		hole = hole || len(w.exact.MetaGaps) > 0
		back := func(from, to int64) {
			if to >= since && w.exactWindow(from, to) {
				at = max(at, to)
			}
		}
		if typ == EvISRExpanded {
			for _, f := range w.exact.ISRFlaps {
				if f.Broker == id {
					back(f.OutMs, f.BackMs)
				}
			}
		} else {
			for _, r := range w.exact.LeaderRoundTrips {
				if r.Before == id {
					back(r.LeftMs, r.BackMs)
				}
			}
		}
	}
	if hole && (undated || at == 0) {
		return 0
	}
	return cmp.Or(at, w.ts)
}

// noteRestart writes a date in the broker_restarted of the broker, never before its return.
func (w *writer) noteRestart(id int32, st *brokerRun, path string, at int64) error {
	_, err := w.exec(`UPDATE event SET details_json = json_set(details_json, ?, ?) WHERE id = ? AND type = ? AND subject = ?`,
		path, max(at, st.RestartAt), st.RestartID, EvBrokerRestarted, strconv.Itoa(int(id)))
	return err
}

// holdLeft keeps the broker_left of a broker whose verdict waits for the next capture (see brokerRun.Fetch): the
// capture that sees it gone does not write it, the one that decides does (flushOwed).
func (w *writer) holdLeft(id int32) bool {
	st := w.cs.runs[id]
	return !w.first && st != nil && st.Pending && st.Fetch != 0
}

// noteOwed keeps the ID of the broker_left that brokerLeft has just written for a verdict that waits.
func (w *writer) noteOwed(id int32) {
	st := w.cs.runs[id]
	subject := strconv.Itoa(int(id))
	for i := len(w.events) - 1; i >= 0; i-- {
		if e := w.events[i]; e.Type == EvBrokerLeft && e.Subject == subject {
			st.OwedID = e.ID
			return
		}
	}
}

func (w *writer) flushOwed(id int32, st *brokerRun) error {
	if st.OwedID > 0 {
		oid := st.OwedID
		st.OwedID = 0
		q, args := `UPDATE event SET details_json = json_set(details_json, '$.how', ?`, []any{cmpHow(st.How)}
		if st.HowBy != "" {
			q, args = q+`, '$.how_by', ?`, append(args, st.HowBy)
		}
		if st.Fetch > 0 {
			q, args = q+`, '$.last_fetch', ?`, append(args, st.Fetch)
		}
		// the row may be gone (week rotated): then nothing changes, the verdict stays unknown
		_, err := w.exec(q+`) WHERE id = ? AND type = ? AND subject = ?`, append(args, oid, EvBrokerLeft, strconv.Itoa(int(id)))...)
		return err
	}
	if st.Owed == nil {
		return nil
	}
	d := st.Owed
	st.Owed = nil
	d["how"] = cmpHow(st.How)
	if st.HowBy != "" {
		d["how_by"] = st.HowBy
	}
	if st.Fetch > 0 {
		d["last_fetch"] = st.Fetch
	}
	return w.eventAt(st.LeftAt, st.OwedSeen, EvBrokerLeft, SevWarn, strconv.Itoa(int(id)), d)
}

func cmpHow(h string) string {
	if h == "" {
		return HowUnknown
	}
	return h
}

// diffSets compares two lists of directories as sets (the order of the log is not the one of the configuration).
func diffSets(before, now []string) (added, removed []string) {
	added, removed = []string{}, []string{}
	for _, d := range now {
		if !slices.Contains(before, d) {
			added = append(added, d)
		}
	}
	for _, d := range before {
		if !slices.Contains(now, d) {
			removed = append(removed, d)
		}
	}
	slices.Sort(added)
	slices.Sort(removed)
	return added, removed
}

// FollowedRestart names the return of the broker whose copies are still waited for: the week file that holds its event and the ID
// there; 0 when none.
func (h *History) FollowedRestart(ctx context.Context, broker int32) (week string, id int64, err error) {
	h.mu.Lock()
	var last Week
	if len(h.keys) > 0 {
		last = h.keys[len(h.keys)-1]
	}
	h.mu.Unlock()
	if last.Key == "" {
		return "", 0, nil
	}
	d, err := h.week(ctx, last, false)
	if err != nil || d == nil {
		return "", 0, err
	}
	var runs string
	err = d.r.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'broker_runs'`).Scan(&runs)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	st := parseRuns(runs)[broker]
	if err != nil || st == nil || st.Synced || st.RestartID == 0 || st.RestartWeek != last.Key {
		return "", 0, err
	}
	return st.RestartWeek, st.RestartID, nil
}
