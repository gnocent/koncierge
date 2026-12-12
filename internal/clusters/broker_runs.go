package clusters

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The life of a broker (lot A2b of v32): how it left and came back over 15 days, how many times in 24 hours, since when it runs.
// Read from the history only: the departures (broker_left) and the returns (broker_restarted) that the captures and the log of the
// metadata wrote. Nothing is asked of the cluster.
const (
	// runsCountWindow is the span of the count of restarts (the seuil `broker_restarts` reads the same).
	runsCountWindow = 24 * time.Hour
	// runsPairSlack is how far from the window of a restart [ts - down_ms, ts] a departure still belongs to it (ms): the two
	// clocks of the capture and of the log are not the same.
	runsPairSlack = 60_000
)

// The states of the reading of the log of the metadata, as the route tells them.
const (
	runsNotDeclared = "not_declared" // the cluster declares no controllers: its restarts are not read
	runsDenied      = "denied"       // the controller refuses the account
	runsFailing     = "failing"      // the log cannot be read for another reason
	runsLive        = "live"
)

func registerBrokerRuns(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}/runs", api.Reader, h.brokerRuns)
}

// runLine is a departure and, when it came back, its return. A departure without return has no BackAt and is not counted.
type runLine struct {
	// LeftAt is the departure (ms), 0 when the window of the capture did not hold it; BackAt the return, 0 while it is away.
	LeftAt int64 `json:"left_at,omitempty"`
	BackAt int64 `json:"back_at,omitempty"`
	// DownMs is how long it was away, when known.
	DownMs int64 `json:"down_ms,omitempty"`
	// How and HowBy: clean, abrupt or unknown, and by what (shutdown, fetch); empty when nothing was told.
	How   string `json:"how,omitempty"`
	HowBy string `json:"how_by,omitempty"`
}

// runsOut is the answer of the route.
type runsOut struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	// State: not_declared, denied, failing or live (the reading of the log of the metadata, now).
	State string `json:"state"`
	// Restarts24h is the count of the returns of the 24 hours before At; absent when the log is not read (never 0 then).
	// AtLeast: a gap of the log or of the collection, or a capture that failed, lies in the span: the count is a floor.
	Restarts24h *int `json:"restarts_24h,omitempty"`
	AtLeast     bool `json:"at_least,omitempty"`
	// GapFrom and GapTo (ms): the latest stretch of the log of the metadata that was not read in the span, when its bounds are known.
	GapFrom int64 `json:"gap_from,omitempty"`
	GapTo   int64 `json:"gap_to,omitempty"`
	// StartedAt is the date of the last return known in the 15 days (ms), 0 when none.
	StartedAt int64     `json:"started_at,omitempty"`
	Items     []runLine `json:"items"`
}

type runDetails struct {
	DownMs int64  `json:"down_ms"`
	How    string `json:"how"`
	HowBy  string `json:"how_by"`
}

func (h *handlers) brokerRuns(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	subject := strconv.Itoa(int(n))
	events, err := c.eventsOf(r.Context(), v.At-lostWindow, v.At, store.EventFilter{Types: []string{store.EvBrokerLeft, store.EvBrokerRestarted}, Subject: subject})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var mine []store.Event
	for _, e := range events { // newest first; an event that may be after the date asked is not read
		if e.Subject == subject && e.TsHi <= v.At {
			mine = append(mine, e)
		}
	}
	state := c.runsState()
	if len(mine) == 0 && !hasBroker(v, int32(n)) {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	out := runsOut{At: v.At, Live: v.Live, State: state, Items: runLines(mine)}
	for _, e := range mine {
		if e.Type == store.EvBrokerRestarted {
			out.StartedAt = restartAt(e)
			break
		}
	}
	since, known := c.runsSince()
	if state == runsLive && known && since < v.At { // a count says something only for a span that was read
		from := v.At - runsCountWindow.Milliseconds()
		count := restartCounts(mine, from)[subject]
		out.Restarts24h = &count
		gaps, _, err := c.hist.Events(r.Context(), from, v.At, []string{store.EvMetadataLogGap, store.EvCollectionGap, store.EvCaptureFailed}, 20, nil)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		out.GapFrom, out.GapTo = latestMetaGap(gaps)
		out.AtLeast = len(gaps) > 0 || since > from // the reading began inside the span: what came before is not known
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// hasBroker says whether the reading knows the broker (listed in its topology).
func hasBroker(v *view, id int32) bool {
	if v == nil || v.Topology == nil {
		return false
	}
	for _, b := range v.Topology.Brokers {
		if b.ID == id {
			return true
		}
	}
	return false
}

// runsSince is the date (ms) from which the restarts of the cluster were observed: 0 for a source that tells its runs itself,
// the start of the reading of the log otherwise; unknown while the reader is being built.
func (c *Cluster) runsSince() (int64, bool) {
	if _, ok := source.RunnerOf(c.src); ok {
		return 0, true
	}
	if m := c.coll.Health().MetaLog; m != nil {
		return m.StartedAt, true
	}
	return 0, false
}

// runsState says whether the restarts of the cluster are read: a source that tells its runs itself (the simulator) or the log of the
// metadata of a cluster that declares its controllers.
func (c *Cluster) runsState() string {
	if _, ok := source.RunnerOf(c.src); ok {
		return runsLive
	}
	if c.Cfg.Controller == nil {
		return runsNotDeclared
	}
	m := c.coll.Health().MetaLog
	switch {
	case m == nil:
		return runsLive // the reader is being built: nothing is refused
	case m.State == "denied":
		return runsDenied
	case m.Unreadable():
		return runsFailing
	}
	return runsLive
}

// runLines pairs the events (newest first): a departure and the return whose window [ts - down_ms, ts] holds it (60 s near) make one
// line; a return alone (the capture did not hold the departure) and a departure alone (not back) have their own.
func runLines(events []store.Event) []runLine {
	var lefts, backs []store.Event
	for _, e := range events {
		if e.Type == store.EvBrokerLeft {
			lefts = append(lefts, e)
		} else {
			backs = append(backs, e)
		}
	}
	used := make([]bool, len(lefts))
	var out []runLine
	for _, b := range backs {
		var d runDetails
		_ = json.Unmarshal(b.Details, &d)
		line := runLine{BackAt: b.TsHi, DownMs: d.DownMs, How: d.How, HowBy: d.HowBy}
		for i, l := range lefts { // the newest departure that the window holds
			if used[i] || l.TsHi > b.TsHi+runsPairSlack || l.TsHi < b.TsHi-d.DownMs-runsPairSlack {
				continue
			}
			used[i] = true
			line.LeftAt = l.TsHi
			var ld runDetails
			_ = json.Unmarshal(l.Details, &ld)
			if line.How == "" || line.How == store.HowUnknown {
				line.How, line.HowBy = ld.How, ld.HowBy
			}
			break
		}
		out = append(out, line)
	}
	for i, l := range lefts {
		if used[i] {
			continue
		}
		var d runDetails
		_ = json.Unmarshal(l.Details, &d)
		out = append(out, runLine{LeftAt: l.TsHi, How: d.How, HowBy: d.HowBy})
	}
	slices.SortStableFunc(out, func(a, b runLine) int {
		return int(max(b.BackAt, b.LeftAt) - max(a.BackAt, a.LeftAt))
	})
	if out == nil {
		out = []runLine{}
	}
	return out
}

// latestMetaGap gives the bounds of the latest stretch of the log of the metadata among the events (newest first) whose bounds are known, 0 and 0 when none.
func latestMetaGap(evs []store.Event) (from, to int64) {
	for _, g := range evs {
		if g.Type == store.EvMetadataLogGap && g.TsLo > 0 && g.TsLo < g.TsHi {
			return g.TsLo, g.TsHi
		}
	}
	return 0, 0
}
