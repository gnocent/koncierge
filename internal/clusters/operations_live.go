package clusters

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// staleCaptures is the number of intervals without a capture after which what is read is old.
const staleCaptures = 3

// liveNextMost bounds the programmed operations shown.
const liveNextMost = 12

// The restarts seen are looked for in the last day, the finished operations counted in the last fifteen.
const (
	liveSeenWindow  = 24 * time.Hour
	liveEndedWindow = 15 * 24 * time.Hour
)

// operationsLive answers from the collection and the base: nothing is read from the cluster.
func (h *handlers) operationsLive(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	out, err := h.liveNow(r.Context(), c)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// liveNow reads what liveOf needs, and adds the course.
func (h *handlers) liveNow(ctx context.Context, c *Cluster) (operationsLive, error) {
	var none operationsLive
	st, now := h.s.Store(), c.clk.Now().UnixMilli()
	in := liveInput{Now: now, EveryMs: c.seenEvery(), Untold: h.untold}
	if di, ok := c.operationInput(ctx); ok {
		in.In = di
	}
	live, err := st.LiveOperations(ctx, c.Cfg.ID)
	if err != nil {
		return none, err
	}
	var shown *store.Operation
	for i, o := range live {
		if o.Programmed() && len(in.Next) < liveNextMost {
			next := operationOut{Operation: o, State: operationStateOf(o), Units: map[string]int{}}
			next.Before, next.Expected, next.Report = nil, nil, nil
			in.Next = append(in.Next, next)
		}
		if shown == nil || (o.Active() && !shown.Active()) {
			shown = &live[i]
		}
	}
	if shown != nil {
		d, err := h.detailOf(ctx, c, *shown)
		if err != nil {
			return none, err
		}
		// held says what was expected and lasted; the state before is read here, not by the screen.
		d.Before, d.Expected = nil, nil
		in.Operation = &d
		if c.ops != nil && shown.Active() {
			if s, ok := c.ops.Current(); ok && s.Op.ID == shown.ID {
				in.State = &s
				if in.LedAt, err = c.ledSince(ctx, s.Op.Started); err != nil {
					return none, err
				}
			}
		}
	}
	ops, err := st.Operations(ctx, c.Cfg.ID, now-liveEndedWindow.Milliseconds(), 0)
	if err != nil {
		return none, err
	}
	for _, o := range ops {
		if o.Ended >= now-liveEndedWindow.Milliseconds() && o.Started > 0 {
			in.Ended++
		}
	}
	if in.Seen, _, _, err = h.seenGroups(ctx, c, ops, now-liveSeenWindow.Milliseconds(), now+1); err != nil {
		return none, err
	}
	if in.State != nil {
		in.Issues = c.lastIssues()
		if in.Silences, err = st.Silences(ctx, c.Cfg.ID, now); err != nil {
			return none, err
		}
	}
	if len(in.Seen) > 0 || in.State != nil {
		from := now
		for _, g := range in.Seen {
			from = min(from, g.From)
		}
		if in.State != nil {
			from = min(from, in.State.Op.Started)
		}
		if in.Episodes, err = st.EpisodesBetween(ctx, []string{c.Cfg.ID}, from, now+1); err != nil {
			return none, err
		}
		if in.Episodes, err = sentOnly(ctx, st, in.Episodes); err != nil {
			return none, err
		}
	}
	if shown != nil || len(in.Seen) > 0 {
		if in.UsualOf, err = c.usualStops(ctx); err != nil {
			return none, err
		}
	}
	if in.Work, err = c.workOf(ctx, in.In.Topology); err != nil {
		return none, err
	}
	out, ask := liveOf(in)
	if ask != nil && c.hist != nil {
		if out.Course, err = c.courseOf(ctx, *ask, true); err != nil {
			return none, err
		}
	}
	return out, nil
}

// operationsLive is everything the screen of the work in progress reads, in one answer.
type operationsLive struct {
	At      int64 `json:"at,omitempty"` // the latest capture
	EveryMs int64 `json:"every_ms"`
	Stale   bool  `json:"stale,omitempty"`
	// Operation is the one in progress, else the next programmed one.
	Operation *operationDetail             `json:"operation,omitempty"`
	Forecast  *operations.ForecastResult   `json:"forecast,omitempty"`
	Impact    map[string]operations.Impact `json:"impact,omitempty"` // by unit
	Ahead     [][2]int64                   `json:"ahead,omitempty"`
	Now       *liveMeasure                 `json:"now,omitempty"`
	Course    *operations.Course           `json:"course,omitempty"`
	Held      []operations.ExpectedAlert   `json:"held,omitzero"` // [] when none; absent when not read
	SeenOpen  []liveSeen                   `json:"seen_open,omitempty"`
	Work      []operationWork              `json:"work,omitempty"`
	Next      []operationOut               `json:"next,omitempty"`
	Ended     int                          `json:"ended"`
}

type liveMeasure struct {
	UnderReplicated int  `json:"under_replicated"`
	UnderMinISR     int  `json:"under_min_isr"`
	Offline         int  `json:"offline"`
	LeadersAway     *int `json:"leaders_away,omitempty"`
	// Copies is given only when every partition under replicated has the same factor and the same ISR.
	Copies *liveCopies `json:"copies,omitempty"`
}

type liveCopies struct {
	Left int `json:"left"`
	Of   int `json:"of"`
}

// liveSeen is a group of restarts that nobody declared, one of them still away or catching up.
type liveSeen struct {
	seenGroupOut
	Alerts  liveAlerts `json:"alerts"`
	UsualMs int64      `json:"usual_ms,omitempty"`
}

// liveAlerts counts the alerts of the brokers of a group; Episode is the worst of them.
type liveAlerts struct {
	Sent    int   `json:"sent"`
	Open    int   `json:"open"`
	Episode int64 `json:"episode,omitempty"`
}

// liveInput is what liveOf reads, already taken from the collection and the base.
type liveInput struct {
	Now, EveryMs int64
	In           diag.Input // Topology nil: no capture
	Operation    *operationDetail
	State        *operations.State // that of the operation in progress, nil otherwise
	Usual        *operations.Usual // nil: not known
	// LedAt says when a broker stopped at a date led again, 0 when not seen; nil: the journal is not read.
	LedAt func(broker int32, down int64) int64
	// UsualOf gives it for some brokers, from the journal; it takes the place of Usual when set.
	UsualOf  func([]int32) *operations.Usual
	Seen     []seenGroupOut
	Episodes []store.Episode // those of the window of the seen restarts and of the operation in progress
	Issues   []diag.Issue    // the problems now, what the operation in progress expects or not
	Work     []operationWork
	Next     []operationOut
	Ended    int
	Silences []store.Silence // those running now
	// Untold says whether no channel would hear the alert of a problem; nil: it would be told.
	Untold func(*diag.Issue) bool
}

// usualFor is what is usual for a stop of these brokers.
func (in liveInput) usualFor(brokers []int32) *operations.Usual {
	if in.UsualOf != nil {
		return in.UsualOf(brokers)
	}
	return in.Usual
}

// liveOf makes the answer (pure). The course is not in it: it gives what to ask for it, nil when nothing is stopped.
func liveOf(in liveInput) (operationsLive, *operations.CourseInput) {
	out := operationsLive{EveryMs: in.EveryMs, Operation: in.Operation, Work: in.Work, Next: in.Next, Ended: in.Ended}
	st := in.State
	var cur operations.Snapshot
	if in.In.Topology != nil {
		out.At = in.In.Topology.At
		out.Stale = in.Now-out.At > staleCaptures*in.EveryMs
		if st != nil && st.At == out.At {
			cur = st.Cur
		} else {
			cur = operations.TakeSnapshot(in.In, nil)
		}
		out.Now = &liveMeasure{UnderReplicated: cur.Cluster.UnderReplicated, UnderMinISR: cur.Cluster.UnderMinISR, Offline: cur.Cluster.Offline, Copies: copiesOf(in.In)}
	}
	if st != nil && st.Advice.Kind == operations.AdviceStale {
		out.Stale = true
	}
	troubled := troubledOf(in, cur)
	for _, g := range in.Seen {
		if !slices.ContainsFunc(g.Restarts, troubled) {
			continue
		}
		s := liveSeen{seenGroupOut: g, Alerts: alertsOfGroup(in.In, g, in.Episodes)}
		var brokers []int32
		for _, r := range g.Restarts {
			brokers = append(brokers, r.Broker)
		}
		if u := in.usualFor(brokers); u != nil {
			s.UsualMs = u.DownMs
		}
		out.SeenOpen = append(out.SeenOpen, s)
	}
	var course *operations.CourseInput
	if st != nil {
		out.Held = st.Held
		course = &operations.CourseInput{From: st.Op.Started, To: in.Now}
		if out.Now != nil && st.Before.At > 0 {
			away := 0
			for _, d := range st.Defs {
				for _, b := range d.Brokers {
					away += max(0, st.Before.Leaders[b]-cur.Leaders[b])
				}
			}
			out.Now.LeadersAway, course.Away = &away, &away
		}
		course.Stops = leaderStops(st.Defs, st.Units, st.Before, in.LedAt)
	} else if len(out.SeenOpen) > 0 {
		from := out.SeenOpen[0].From
		for _, s := range out.SeenOpen {
			from = min(from, s.From)
		}
		course = &operations.CourseInput{From: from, To: in.Now, Gone: true}
	}
	liveForecast(&out, in)
	return out, course
}

// troubledOf says which restarts are still to show beside the operation, whose own brokers are its units: not concluded, or the
// latest of a broker that is away or has copies out of the ISR at the latest capture, whatever became of its row (cur is that capture).
func troubledOf(in liveInput, cur operations.Snapshot) func(seenRestartOut) bool {
	latest, covered, gone := map[int32]int64{}, map[int32]bool{}, map[int32]bool{}
	for _, g := range in.Seen {
		for _, r := range g.Restarts {
			latest[r.Broker] = max(latest[r.Broker], r.Down)
		}
	}
	if in.State != nil {
		for _, b := range unitBrokers(in.State.Defs) {
			covered[b] = true
		}
	}
	if in.In.Topology != nil {
		gone = operations.Away(in.In)
	}
	return func(r seenRestartOut) bool {
		switch {
		case covered[r.Broker]:
			return false
		case r.State == operations.SeenDown || r.State == operations.SeenCatching:
			return true
		case r.Down != latest[r.Broker]:
			return false
		case r.Back == 0:
			return gone[r.Broker]
		}
		return cur.OutOfISR[r.Broker] > 0
	}
}

// leaderStops are the stops that took leaders away, from the units that went down.
func leaderStops(defs []operations.UnitDef, units []store.OperationUnit, before operations.Snapshot, led func(int32, int64) int64) []operations.LeaderStop {
	var out []operations.LeaderStop
	for _, u := range units {
		i := slices.IndexFunc(defs, func(d operations.UnitDef) bool { return d.ID == u.Unit })
		if i < 0 || u.Down == 0 {
			continue
		}
		s := operations.LeaderStop{Down: u.Down}
		all := led != nil
		for _, b := range defs[i].Brokers {
			s.Leaders += before.Leaders[b]
			if all && before.Leaders[b] > 0 {
				at := led(b, u.Down)
				s.LedAt, all = max(s.LedAt, at), at > 0
			}
		}
		if !all {
			s.LedAt = 0
		}
		out = append(out, s)
	}
	return out
}

// allLed gives the stops when each one that took leaders says when they were led again, nil otherwise.
func allLed(stops []operations.LeaderStop) []operations.LeaderStop {
	if slices.ContainsFunc(stops, func(s operations.LeaderStop) bool { return s.Leaders > 0 && s.LedAt == 0 }) {
		return nil
	}
	return stops
}

// liveForecast adds what is to come of the operation shown, in progress or programmed.
func liveForecast(out *operationsLive, in liveInput) {
	if in.Operation == nil || in.In.Topology == nil {
		return
	}
	op, st := in.Operation.Operation, in.State
	var defs []operations.UnitDef
	var units []store.OperationUnit
	var before operations.Snapshot
	f := operations.ForecastInput{Now: in.Now, Parallel: op.Parallel, Frozen: out.Stale}
	switch {
	case st != nil:
		if st.At == 0 {
			return
		}
		defs, units, before, f.ISRBack = st.Defs, st.Units, st.Before, st.Advice.ETA
	case op.Started == 0:
		defs, f.Start = in.Operation.Defs, op.Start
	default:
		return
	}
	f.ByUnit = map[string]*operations.Usual{}
	for _, d := range defs {
		f.ByUnit[d.ID] = in.usualFor(d.Brokers)
	}
	state := map[string]store.OperationUnit{}
	for _, u := range units {
		state[u.Unit] = u
	}
	var done, left []operations.UnitDef
	var coming []string
	for _, d := range defs {
		switch u := state[d.ID]; u.State {
		case "", store.UnitPending:
			left, coming = append(left, d), append(coming, d.ID)
		case store.UnitDown, store.UnitCatchingUp:
		default:
			done = append(done, d)
		}
	}
	slices.SortStableFunc(done, func(a, b operations.UnitDef) int { return int(state[a.ID].Down - state[b.ID].Down) })
	// A unit restarted again waits from its latest departure: only those dates are kept.
	for _, u := range units {
		s := operations.Stop{Unit: u.Unit, Down: u.Down, Back: u.Back, Synced: u.Synced, Checked: operations.CheckedAt(u), Deduced: u.Deduced}
		switch u.State {
		case store.UnitDown, store.UnitCatchingUp:
			f.Running = append(f.Running, s)
		case store.UnitPending:
		default:
			f.Done = append(f.Done, s)
		}
	}
	for _, d := range operations.Order(left, done, in.In.Topology.Quorum) {
		f.Left = append(f.Left, d.ID)
	}
	res := operations.Forecast(f)
	if res.Late != nil && st != nil {
		in.lateAlert(res.Late)
	}
	if len(res.Units) > 0 || res.EndMs > 0 || res.Late != nil {
		out.Forecast = &res
	}
	out.Impact = operations.ImpactOf(in.In, defs, before, coming)
	measured := out.Now.UnderReplicated
	base := measured
	if before.At > 0 {
		base = before.Cluster.UnderReplicated
	}
	out.Ahead = operations.Ahead(res.Units, out.Impact, base, measured, in.Now)
}

// lossKinds are the alerts that say a broker is gone.
var lossKinds = []string{diag.KindBrokerLost, diag.KindBrokerFenced, diag.KindMachineLost, diag.KindRackLost}

// lateAlert says what became of the alert of the late unit: sent, still to go out, or no longer held back with no sending known.
func (in liveInput) lateAlert(l *operations.LateUnit) {
	var brokers []int32
	for _, d := range in.State.Defs {
		if d.ID == l.Unit {
			brokers = d.Brokers
		}
	}
	for _, e := range lossEpisodes(in.In, brokers, l.Since, in.Episodes) {
		// A loss still open was told once, whenever that was: the operation may have been declared after it.
		told := e.Notified > 0 && (e.Notified >= l.Since || e.Closed == 0)
		if told && (l.NotifiedAt == 0 || e.Notified < l.NotifiedAt) {
			l.AlertEpisode, l.NotifiedAt = e.ID, e.Notified
		} else if l.AlertEpisode == 0 && e.Closed == 0 {
			l.AlertEpisode = e.ID
		}
	}
	if l.NotifiedAt != 0 {
		return
	}
	// The rule of what is expected, read as before the delay ran out: it is the delay that is dated here.
	st := *in.State
	st.Overdue = nil
	expected := false
	for i := range in.Issues {
		iss := &in.Issues[i]
		if !slices.Contains(lossKinds, iss.Kind) || !slices.ContainsFunc(iss.Focus.Brokers, func(b int32) bool { return slices.Contains(brokers, b) }) {
			continue
		}
		if _, ok := operations.Expects(st, iss); !ok {
			return
		}
		if in.Untold != nil && in.Untold(iss) {
			continue
		}
		// Under a silence nothing goes out: no date is told.
		names := make([]string, len(iss.Items))
		for j := range iss.Items {
			names[j] = iss.Items[j].Name
		}
		expected = expected || !alerts.Silenced(in.Silences, iss.Kind, iss.Subject, names, iss.Total)
	}
	if !expected {
		return
	}
	if at := l.Since + operations.AlertAfter(l.UsualMs); in.Now <= at {
		l.AlertAt = at
	} else {
		l.ReleasedAt = at
	}
}

// copiesOf gives the copies left of the partitions under replicated when they are alike, nil otherwise.
func copiesOf(in diag.Input) *liveCopies {
	var out *liveCopies
	for i := range in.Topology.Topics {
		for _, p := range in.Topology.Topics[i].Partitions {
			left, of := p.Copies()
			if left >= of {
				continue
			}
			c := liveCopies{Left: left, Of: of}
			if out == nil {
				out = &c
			} else if *out != c {
				return nil
			}
		}
	}
	return out
}

// episodesOf gives the episodes that speak of the brokers and were not closed before `from`.
func episodesOf(in diag.Input, brokers []int32, from int64, episodes []store.Episode) []store.Episode {
	ids, places := map[string]bool{}, map[string]bool{}
	for _, b := range brokers {
		ids[strconv.Itoa(int(b))] = true
	}
	if in.Topology != nil {
		for _, d := range operations.Units(in, diag.ScopeBroker, brokers) {
			places[diag.KindMachineLost+":"+d.Machine], places[diag.KindRackLost+":"+d.Rack] = true, true
		}
	}
	var out []store.Episode
	for _, e := range episodes {
		if e.Closed > 0 && e.Closed < from {
			continue
		}
		var of bool
		switch e.Kind {
		case diag.KindBrokerLost, diag.KindBrokerFenced:
			of = ids[e.Subject]
		case diag.KindMachineLost, diag.KindRackLost:
			of = places[e.Kind+":"+e.Subject]
		case diag.KindOutOfISR, diag.KindBrokerMute, diag.KindAgentSilent:
			of = slices.ContainsFunc(e.Items, func(name string) bool { return ids[name] })
		}
		if of {
			out = append(out, e)
		}
	}
	return out
}

// lossEpisodes are those of episodesOf that say the brokers are gone.
func lossEpisodes(in diag.Input, brokers []int32, from int64, episodes []store.Episode) []store.Episode {
	return slices.DeleteFunc(episodesOf(in, brokers, from, episodes), func(e store.Episode) bool { return !slices.Contains(lossKinds, e.Kind) })
}

// alertsOfGroup counts the episodes that speak of the brokers of a group while it lasted.
func alertsOfGroup(in diag.Input, g seenGroupOut, episodes []store.Episode) liveAlerts {
	var out liveAlerts
	var brokers []int32
	for _, r := range g.Restarts {
		brokers = append(brokers, r.Broker)
	}
	worst := ""
	for _, e := range episodesOf(in, brokers, g.From, episodes) {
		if e.Notified > 0 {
			out.Sent++
		}
		if e.Closed == 0 {
			out.Open++
		}
		if sev := e.Severity; out.Episode == 0 || diag.Worse(sev, worst) {
			out.Episode, worst = e.ID, sev
		}
	}
	return out
}

// sentOnly clears the date of the episodes that no channel received nor has in its queue: with no channel, or all
// of them filtering the alert out, the engine dates it all the same.
func sentOnly(ctx context.Context, st *store.Store, eps []store.Episode) ([]store.Episode, error) {
	for i := range eps {
		if eps[i].Notified == 0 {
			continue
		}
		sent, err := st.StartStands(ctx, eps[i].ID, "")
		if err != nil {
			return nil, err
		}
		if !sent {
			eps[i].Notified = 0
		}
	}
	return eps, nil
}

// lastIssues are the problems of the last pass of the alerts; none when the cluster was not read or the pass
// fails: a screen never makes a diagnosis of its own, it leaves the alert unsaid.
func (c *Cluster) lastIssues() []diag.Issue {
	m := c.fleetNow()
	if m == nil || m.State != StateOK || c.failingSince.Load() != 0 {
		return nil
	}
	out := make([]diag.Issue, len(m.Issues))
	for i := range m.Issues {
		out[i] = m.Issues[i].Issue
	}
	return out
}

// untold says whether no channel would hear the start of the alert of a problem: with no alerts at all, or with
// every channel filtering it out, no date is promised.
func (h *handlers) untold(iss *diag.Issue) bool {
	if h.reg.alerts == nil {
		return true
	}
	names := make([]string, len(iss.Items))
	for i := range iss.Items {
		names[i] = iss.Items[i].Name
	}
	return len(h.reg.alerts.Tells(iss.Kind, iss.Severity, names, iss.Teams)) == 0
}
