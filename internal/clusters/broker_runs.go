package clusters

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The life of a broker (lot A2b of v32): how it left and came back over 90 days, how many times in 24 hours, since when it runs.
// Read from the history only: the departures (broker_left) and the returns (broker_restarted) that the captures and the log of the
// metadata wrote. Nothing is asked of the cluster.
const (
	// runsWindow is how far back the departures and returns are listed: the journal outlives the weeks of the topology.
	runsWindow = 90 * 24 * time.Hour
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
	// SyncedAt is when its copies were all back in the ISR, LedAt when it led again all it is the preferred leader of; 0 when not
	// measured.
	SyncedAt int64 `json:"synced_at,omitempty"`
	LedAt    int64 `json:"led_at,omitempty"`
	// Release is the change of version that came with this return.
	Release *runRelease `json:"release,omitempty"`
	// week and id name the event of the return; later: its copies were back after the date seen; forgotten: they never were
	// measured and nothing follows the return any more.
	week             string
	id               int64
	later, forgotten bool
}

type runRelease struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// runUsual is the median of the clean stops: of this broker (self), or of the others when it has none.
type runUsual struct {
	DownMs int64  `json:"down_ms,omitempty"`
	SyncMs int64  `json:"sync_ms,omitempty"`
	LeadMs int64  `json:"lead_ms,omitempty"`
	Runs   int    `json:"runs"`
	Of     string `json:"of"`
}

// runNow is where the broker stands when it is not in place: away, or back with copies still out of the ISR.
type runNow struct {
	Phase      string `json:"phase"`
	LeftAt     int64  `json:"left_at,omitempty"`
	BackAt     int64  `json:"back_at,omitempty"`
	InSync     int    `json:"in_sync"`
	Partitions int    `json:"partitions"`
	// MissingBytes is what the copies out of the ISR lack; absent unless every one of their sizes was read.
	MissingBytes *int64 `json:"missing_bytes,omitempty"`
}

// releaseSlack is how long after a return the new version may be read for the first time.
const releaseSlack = time.Hour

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
	// From is where what is known starts (ms): the 90 days, or less when the journal or the history is shorter; absent when unknown.
	From int64 `json:"from,omitempty"`
	// StartedAt is the date of the last return known in the 90 days (ms), 0 when none.
	StartedAt int64     `json:"started_at,omitempty"`
	Items     []runLine `json:"items"`
	// Usual is absent when no clean stop is known, Now when the broker is in place.
	Usual *runUsual `json:"usual,omitempty"`
	Now   *runNow   `json:"now,omitempty"`
}

type runDetails struct {
	DownMs   int64  `json:"down_ms"`
	How      string `json:"how"`
	HowBy    string `json:"how_by"`
	SyncedAt int64  `json:"synced_at"`
	LedAt    int64  `json:"led_at"`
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
	events, err := c.eventsOf(r.Context(), v.At-runsWindow.Milliseconds(), v.At, store.EventFilter{Types: []string{store.EvBrokerLeft, store.EvBrokerRestarted}, Subject: subject})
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
	out := runsOut{At: v.At, Live: v.Live, State: state, Items: seenAt(runLines(mine), v.At)}
	for _, e := range mine {
		if e.Type == store.EvBrokerRestarted {
			out.StartedAt = restartAt(e)
			break
		}
	}
	oldest, err := c.hist.JournalSince(r.Context())
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if oldest > 0 { // the journal is purged at retention.events, whatever its oldest line still says
		out.From = max(v.At-runsWindow.Milliseconds(), c.clk.Now().UnixMilli()-c.Cfg.Retention.EventsKept().Milliseconds(), oldest)
	}
	releases, err := c.eventsOf(r.Context(), v.At-runsWindow.Milliseconds(), v.At, store.EventFilter{Types: []string{store.EvBrokerReleaseChanged}, Subject: subject})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	tellReleases(out.Items, releases, subject, v.At)
	if out.Usual = runUsualOf(out.Items, "self"); out.Usual == nil || out.Usual.DownMs == 0 {
		all, err := c.eventsOf(r.Context(), v.At-runsWindow.Milliseconds(), v.At, store.EventFilter{Types: []string{store.EvBrokerLeft, store.EvBrokerRestarted}})
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		// The others stand in only with an absence measured: else the broker's own return times stay.
		if u := runUsualOf(linesOfOthers(all, subject, v.At), "others"); out.Usual == nil || u != nil && u.DownMs > 0 {
			out.Usual = u
		}
	}
	var sizes, before []source.ReplicaSize
	var sizesAt, beforeAt int64
	if v.Live {
		sizes, before = v.Topology.ReplicaSizes, v.Snapshot.SteadySizesBefore()
		sizesAt, beforeAt = v.Topology.LogDirsAt, v.Snapshot.SizesBeforeAt
	}
	if len(out.Items) > 0 {
		l := &out.Items[0]
		// Without the log read, no return is ever written: an old departure says nothing of a copy out today.
		l.forgotten = l.BackAt == 0 && state != runsLive
		if l.BackAt > 0 && l.SyncedAt == 0 && !l.later {
			week, id, err := c.hist.FollowedRestart(r.Context(), int32(n))
			if err != nil {
				h.s.Fail(w, r, err)
				return
			}
			l.forgotten = week != l.week || id != l.id
		}
	}
	out.Now = nowOf(v.Topology, sizes, before, sizesAt, beforeAt, int32(n), out.Items)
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
		at := restartAt(b)
		line := runLine{BackAt: at, DownMs: d.DownMs, How: d.How, HowBy: d.HowBy, SyncedAt: d.SyncedAt, LedAt: d.LedAt, week: store.WeekOf(b.TsHi).Key, id: b.ID}
		for i, l := range lefts { // the newest departure that the window holds
			if used[i] || l.TsHi > at+runsPairSlack || l.TsHi < at-d.DownMs-runsPairSlack {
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

// seenAt forgets what was measured after the date seen: the event was completed since.
func seenAt(lines []runLine, at int64) []runLine {
	for i := range lines {
		l := &lines[i]
		if l.SyncedAt > at {
			l.SyncedAt, l.later = 0, true
		}
		if l.LedAt > at {
			l.LedAt = 0
		}
	}
	return lines
}

// tellReleases gives each change of version to the newest return that it can follow.
func tellReleases(lines []runLine, events []store.Event, subject string, at int64) {
	for _, e := range events {
		var d struct {
			LineBefore  string `json:"line_before"`
			Line        string `json:"line"`
			PatchBefore string `json:"patch_before"`
			Patch       string `json:"patch"`
			At          int64  `json:"at"`
		}
		if e.Subject != subject || json.Unmarshal(e.Details, &d) != nil || d.At > at {
			continue
		}
		for i := range lines {
			l := &lines[i]
			if l.BackAt == 0 || d.At < l.BackAt-l.DownMs-runsPairSlack {
				continue
			}
			if d.At <= l.BackAt+releaseSlack.Milliseconds() && l.Release == nil {
				l.Release = &runRelease{From: cmp.Or(d.PatchBefore, d.LineBefore), To: cmp.Or(d.Patch, d.Line)}
			}
			break
		}
	}
}

// linesOfOthers pairs the events of every other broker, each on its own.
func linesOfOthers(events []store.Event, subject string, at int64) []runLine {
	by := map[string][]store.Event{}
	for _, e := range events {
		if e.Subject != subject && e.TsHi <= at {
			by[e.Subject] = append(by[e.Subject], e)
		}
	}
	var out []runLine
	for _, mine := range by {
		out = append(out, seenAt(runLines(mine), at)...)
	}
	return out
}

// usualStopMax is the longest stop that is a usual one: a broker kept away for a day says nothing of a restart.
const usualStopMax = 2 * time.Hour

// runUsualOf takes the medians of the clean stops that came back; a duration never measured has none. Runs counts the absences measured, the stops when none is.
func runUsualOf(lines []runLine, of string) *runUsual {
	var down, synced, led []int64
	n := 0
	for _, l := range lines {
		if l.How != store.HowClean || l.BackAt == 0 || l.DownMs > usualStopMax.Milliseconds() {
			continue
		}
		n++
		if l.DownMs > 0 {
			down = append(down, l.DownMs)
		}
		if l.SyncedAt > 0 {
			synced = append(synced, l.SyncedAt-l.BackAt)
		}
		if l.LedAt > 0 {
			led = append(led, l.LedAt-l.BackAt)
		}
	}
	if n == 0 {
		return nil
	}
	median := func(v []int64) int64 {
		if len(v) == 0 {
			return 0
		}
		slices.Sort(v)
		return (v[(len(v)-1)/2] + v[len(v)/2]) / 2
	}
	return &runUsual{DownMs: median(down), SyncMs: median(synced), LeadMs: median(led), Runs: cmp.Or(len(down), n), Of: of}
}

// nowOf says where the broker stands: away (not listed), or catching (copies out of the ISR, and its latest return still
// followed and not yet measured back in sync, or its departure of the last day without any return); nil when it is in place.
func nowOf(t *source.Topology, sizes, before []source.ReplicaSize, sizesAt, beforeAt int64, id int32, lines []runLine) *runNow {
	if t == nil {
		return nil
	}
	out := &runNow{Phase: "away"}
	for i := range t.Topics {
		for _, p := range t.Topics[i].Partitions {
			if slices.Contains(p.Replicas, id) && !slices.Contains(p.Adding, id) {
				out.Partitions++
				if slices.Contains(p.ISR, id) {
					out.InSync++
				}
			}
		}
	}
	var last runLine
	if len(lines) > 0 {
		last = lines[0]
	}
	if !slices.ContainsFunc(t.Brokers, func(b source.Broker) bool { return b.ID == id }) {
		if last.BackAt == 0 {
			out.LeftAt = last.LeftAt
		}
		return out
	}
	// Without a dated return the departure is only believed for a day: the return may have been lost in a hole of the log.
	lost := last.BackAt == 0 && (last.LeftAt == 0 || t.At-last.LeftAt >= (24*time.Hour).Milliseconds())
	if lost || last.SyncedAt > 0 || last.forgotten || out.InSync == out.Partitions {
		return nil
	}
	out.Phase, out.LeftAt, out.BackAt = "catching", last.LeftAt, last.BackAt
	gaps := diag.ReplicaGaps(t, sizes, before, sizesAt, beforeAt, id)
	var missing int64
	for _, g := range gaps {
		if g.State == diag.GapUnknown {
			return out
		}
		missing += g.Gap
	}
	// A copy of a partition without leader has no gap to tell: the sum would lack it.
	if len(gaps) > 0 && len(gaps) == out.Partitions-out.InSync {
		out.MissingBytes = &missing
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
