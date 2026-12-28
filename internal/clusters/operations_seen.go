package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// seenListed is how many restarts the list shows at most; the rest is counted (seen_more).
const seenListed = 200

// seenJournalState marks a restart that only the journal of the metadata says: no check was made of it.
const seenJournalState = "journal"

// seenRestartOut is a restart that no operation declared, as the list shows it.
type seenRestartOut struct {
	Broker  int32           `json:"broker"`
	Down    int64           `json:"down"`
	Back    int64           `json:"back,omitempty"` // 0: not back yet
	Synced  int64           `json:"synced,omitempty"`
	State   string          `json:"state"` // down, catching_up, checked, worse, no_before, unsettled, journal (no check)
	Deduced bool            `json:"deduced,omitempty"`
	Checks  json.RawMessage `json:"checks,omitempty"`
	How     string          `json:"how,omitempty"`    // how it left, when the journal says
	HowBy   string          `json:"how_by,omitempty"` // by what
}

// seenGroupOut is a group of restarts (a machine, a rolling restart nobody declared).
type seenGroupOut struct {
	From     int64            `json:"from"` // first departure: the key of around?seen=
	To       int64            `json:"to,omitempty"`
	Restarts []seenRestartOut `json:"restarts"`
}

// seenEvery is the rhythm of the captures in force, ms.
func (c *Cluster) seenEvery() int64 {
	return max(everyOr(c.Cfg.Collect.TopologyInterval, 30*time.Second), c.coll.Health().PacedMs)
}

// seenGroups gives the restarts seen that meet [from, to), grouped. The journal takes the lead over the table for the date, the
// duration and the way of leaving; the table gives the check. missing says that the journal could not be read (the table stays).
func (h *handlers) seenGroups(ctx context.Context, c *Cluster, ops []store.Operation, from, to int64) (groups []seenGroupOut, more int, missing bool, err error) {
	groups = []seenGroupOut{} // served as [], never null
	rows, err := h.s.Store().SeenRestarts(ctx, c.Cfg.ID, from, to)
	if err != nil {
		return nil, 0, false, err
	}
	now := c.clk.Now().UnixMilli()
	outs := map[[2]int64]seenRestartOut{}
	key := func(r store.SeenRestart) [2]int64 { return [2]int64{int64(r.Broker), r.Down} }
	rows = slices.DeleteFunc(rows, func(r store.SeenRestart) bool { return r.Back == 0 && r.State == operations.SeenUnsettled }) // given up, never back
	for _, r := range rows {
		outs[key(r)] = seenRestartOut{Broker: r.Broker, Down: r.Down, Back: r.Back, Synced: r.Synced, State: r.State, Deduced: r.Deduced, Checks: r.Checks}
	}
	if st := c.runsState(); c.hist != nil && st != runsNotDeclared {
		if st != runsLive {
			missing = true // the journal is read all the same (the past may be readable), but it is said to be incomplete
		}
		tol := max(60_000, c.seenEvery())
		jctx, cancel := context.WithTimeout(ctx, seenJournalBudget)
		hi := to
		if hi <= 0 {
			hi = now + 1
		}
		evs, jerr := c.eventsOf(jctx, max(from, now-365*24*3600_000), hi, store.EventFilter{Types: []string{store.EvBrokerRestarted}})
		cancel()
		if jerr != nil {
			missing = true
		}
		type journaled struct {
			broker     int32
			down, back int64
			how, howBy string
			taken      bool
		}
		var js []*journaled
		for _, e := range evs {
			b, err := strconv.Atoi(e.Subject)
			if err != nil {
				continue
			}
			var d struct {
				DownMs int64  `json:"down_ms"`
				How    string `json:"how"`
				HowBy  string `json:"how_by"`
			}
			_ = json.Unmarshal(e.Details, &d)
			back := restartAt(e)
			down := back - max(d.DownMs, 0)
			if !operations.HeldByOperation(ops, int32(b), down, back) {
				js = append(js, &journaled{broker: int32(b), down: down, back: back, how: d.How, howBy: d.HowBy})
			}
		}
		// Each restart that the journal says leads for the date, the duration and the way of leaving, and the row nearest to it gives the
		// check. The other rows of the same absence (a row written when the broker was taken for back before it was) are the same
		// restart: they are read as one.
		end := func(r store.SeenRestart) int64 {
			if r.Back == 0 {
				return now
			}
			return r.Back
		}
		for _, j := range js {
			var best *store.SeenRestart
			for i := range rows {
				r := &rows[i]
				if j.broker != r.Broker || r.Down > j.back+tol || j.down > end(*r)+tol || outs[key(*r)].Broker == 0 && outs[key(*r)].Down == 0 {
					continue
				}
				if best == nil || abs64(j.down-r.Down) < abs64(j.down-best.Down) {
					best = r
				}
			}
			if best == nil {
				continue
			}
			j.taken = true
			for i := range rows {
				if r := rows[i]; r.Broker == j.broker && (&rows[i] != best) && r.Down >= j.down-tol && end(r) <= j.back+tol {
					delete(outs, key(r))
				}
			}
			o := outs[key(*best)]
			delete(outs, key(*best))
			o.Down, o.Back, o.How, o.HowBy = j.down, j.back, j.how, j.howBy
			outs[[2]int64{int64(j.broker), j.down}] = o
		}
		for _, j := range js {
			if !j.taken {
				outs[[2]int64{int64(j.broker), j.down}] = seenRestartOut{Broker: j.broker, Down: j.down, Back: j.back, State: seenJournalState, Deduced: true, How: j.how, HowBy: j.howBy}
			}
		}
	}
	all := make([]seenRestartOut, 0, len(outs))
	for _, o := range outs {
		all = append(all, o)
	}
	slices.SortFunc(all, func(a, b seenRestartOut) int { return int(b.Down - a.Down) })
	if len(all) > seenListed {
		more, all = len(all)-seenListed, all[:seenListed]
	}
	asRows := make([]store.SeenRestart, len(all))
	for i, o := range all {
		asRows[i] = store.SeenRestart{Broker: o.Broker, Down: o.Down, Back: o.Back}
	}
	byKey := map[[2]int64]seenRestartOut{}
	for _, o := range all {
		byKey[[2]int64{int64(o.Broker), o.Down}] = o
	}
	for _, g := range operations.GroupSeen(asRows) {
		out := seenGroupOut{From: g[0].Down, Restarts: []seenRestartOut{}}
		for _, r := range g {
			out.Restarts = append(out.Restarts, byKey[[2]int64{int64(r.Broker), r.Down}])
			if r.Back == 0 || out.To == -1 {
				out.To = -1 // one of them is still away: the group is open
			} else {
				out.To = max(out.To, r.Back)
			}
		}
		if out.To == -1 {
			out.To = 0
		}
		groups = append(groups, out)
	}
	return groups, more, missing, nil
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
