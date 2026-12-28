package clusters

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func registerVersions(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/versions", api.Reader, h.versions)
}

// VersionSpan is a version that a broker ran from a date to the next one (To 0: it still holds).
type VersionSpan struct {
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Line   string `json:"line"`
	Patch  string `json:"patch,omitempty"`
	Source string `json:"source"`
}

// VersionStop is a stretch of the period when the broker was away (broker_left to its return; To 0: not back). A stop begun before the
// period starts at its start.
type VersionStop struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
	// Early: the departure is not read (the broker is gone from the map and no broker_left is in the recall): From is the start of the
	// period or the last trace of the broker alive (a version read, a return) if later, not a date of the stop: the screen says "at the
	// earliest", never "since".
	Early bool `json:"early,omitempty"`
}

// BrokerVersions is what the period tells of one broker; Host is its machine (as everywhere in the product, not the advertised address). Spans is empty when no version was ever read (the screen says unknown).
type BrokerVersions struct {
	Broker int32         `json:"broker"`
	Host   string        `json:"host"`
	Rack   string        `json:"rack,omitempty"`
	Spans  []VersionSpan `json:"spans"`
	Stops  []VersionStop `json:"stops"`
	// Lost: the last map read does not list the broker. Its stops are then never left empty: it is away, whatever the journal says.
	Lost bool `json:"lost,omitempty"`
}

// VersionGroup is a machine and the brokers it holds; Mixed says that they do not all run the same version now.
type VersionGroup struct {
	Host    string  `json:"host"`
	Rack    string  `json:"rack,omitempty"`
	Brokers []int32 `json:"brokers"`
	Mixed   bool    `json:"mixed"`
}

// VersionsOut is the answer of GET /versions.
type VersionsOut struct {
	From    int64            `json:"from"`
	To      int64            `json:"to"`
	Brokers []BrokerVersions `json:"brokers"`
	Groups  []VersionGroup   `json:"groups"`
	// Partial: the recall is bounded (versionsRecall before From) and some broker has no version read at From: what it ran before the period,
	// and a stop begun earlier, are not known. Left out when every broker is known at From: the note would teach nothing.
	Partial bool `json:"partial,omitempty"`
	// Upgrade: a version_upgrade operation was declared and in progress at the end of the period, the mix of versions is expected (the
	// alert is not raised).
	Upgrade bool `json:"upgrade,omitempty"`
	// ReadAt is the date of the capture that the brokers and the machines come from (not the date of the question); Stale says that it
	// is older than staleAfter at the end of the period (or now): what is shown may have changed.
	ReadAt int64 `json:"read_at,omitempty"`
	Stale  bool  `json:"stale,omitempty"`
	// MixedSince is the start of the mixture of versions at the end of the period (0: none), by diag.MixedSince, the rule of the alert and
	// over versionsRecall at least before the period, whatever the period asked; MixedAtLeast: no moment without it is known.
	MixedSince   int64 `json:"mixed_since,omitempty"`
	MixedAtLeast bool  `json:"mixed_at_least,omitempty"`
	// Climb is where the move from a version to another stands (versions_climb.go); Finalized, Opens, Back, Nexts and
	// NextsWhy are what Kafka says of the finalised line and of those that can be reached (versions_lines.go).
	Climb *Climb `json:"climb,omitempty"`
	KafkaLines
}

// versionsRecall is how far before the period the events of the stops are read: the journal is no longer read from 0.
const versionsRecall = 30 * 24 * time.Hour

// versions answers from the base and the journal, reading nothing from the cluster: the versions of the brokers over a period, by
// broker, the machines that hold them, and the stops (events broker_left and the return that follows).
func (h *handlers) versions(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, err := periodOf(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	v, ok := h.versionView(w, r, c, to)
	if !ok {
		return
	}
	ctx := r.Context()
	rels, err := h.s.Store().Releases(ctx, c.Cfg.ID, from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	end := to
	if end == 0 {
		end = v.At
	}
	// The mixture is judged over versionsRecall before the end whatever the period asked (a short period must not date it by its start).
	lo := max(0, min(from, end-versionsRecall.Milliseconds()))
	mixRels := rels
	if lo < from {
		if mixRels, err = h.s.Store().Releases(ctx, c.Cfg.ID, lo, to); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	// The events are read from versionsRecall before the start: a stop begun before that is not seen, and the answer says so (partial).
	since := max(0, from-versionsRecall.Milliseconds())
	evs, err := c.eventsOf(ctx, max(0, lo-versionsRecall.Milliseconds()), end, store.EventFilter{Types: []string{store.EvBrokerLeft, store.EvBrokerJoined, store.EvBrokerRestarted}})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The period itself tells only the events of the recall before its start (older ones are not seen, and the answer says so); the
	// mixture is judged over more of them.
	shown := slices.DeleteFunc(slices.Clone(evs), func(e store.Event) bool { return e.TsHi < since })
	out := VersionsOut{From: from, To: to, Brokers: []BrokerVersions{}, Groups: []VersionGroup{}}
	past := to != 0 || r.URL.Query().Get("at") != ""
	opAt := to
	if past && to == 0 {
		opAt = v.At
	}
	upgrade, err := h.upgradeAt(ctx, c, opAt)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out.Upgrade = upgrade != nil
	if v.Topology != nil {
		out.ReadAt = v.Topology.At
		ref := end
		if to == 0 {
			ref = c.nowMs()
		}
		out.Stale = ref-v.Topology.At > staleAfter.Milliseconds()
		var timelines []diag.BrokerTimeline
		var recall []BrokerVersions // over versionsRecall at least, whatever the period asked
		// The machines and their brokers are those of the rest of the product (the map of the cluster, the units of an operation).
		m := diag.BuildMap(diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts})
		for _, rk := range m.Racks {
			for _, mc := range rk.Machines {
				for _, mb := range mc.Brokers {
					bv := brokerVersionsOf(mb.ID, mc.Name, rk.Name, mb.Lost, rels, shown, from)
					mixed := bv
					if lo < from {
						mixed = brokerVersionsOf(mb.ID, mc.Name, rk.Name, mb.Lost, mixRels, evs, lo)
					}
					timelines = append(timelines, timelineOf(mixed))
					recall = append(recall, mixed)
					out.Brokers = append(out.Brokers, bv)
				}
			}
		}
		slices.SortFunc(out.Brokers, func(a, b BrokerVersions) int { return int(a.Broker) - int(b.Broker) })
		out.Groups = groupsOf(out.Brokers)
		mixEnd := end
		if to == 0 {
			mixEnd = max(end, c.nowMs()) // a version read since the capture is a date too
		}
		mix := diag.MixedSince(timelines, mixEnd)
		out.MixedSince, out.MixedAtLeast = mix.Since, mix.AtLeast && mix.Mixed
		slices.SortFunc(recall, func(a, b BrokerVersions) int { return int(a.Broker) - int(b.Broker) })
		c.tellClimb(ctx, &out, recall, v.Topology, upgrade, past)
		if since > 0 {
			for _, b := range out.Brokers {
				if len(b.Spans) == 0 || b.Spans[0].From > from {
					out.Partial = true
					break
				}
			}
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// versionView is the topology the answer rests on: the live one, or (a period that ends) the one of the end, so that the machines, the
// brokers lost and the stops are those of the period and not those of today.
func (h *handlers) versionView(w http.ResponseWriter, r *http.Request, c *Cluster, to int64) (*view, bool) {
	if to == 0 || r.URL.Query().Get("at") != "" {
		return h.resolve(w, r, c)
	}
	topo, _, err := c.hist.StateAt(r.Context(), to)
	if err != nil {
		h.s.Fail(w, r, err)
		return nil, false
	}
	return &view{At: to, Topology: topo}, true
}

// upgradeAt is the version_upgrade in progress at the end of the period (to 0: now), nil without one.
func (h *handlers) upgradeAt(ctx context.Context, c *Cluster, to int64) (*store.Operation, error) {
	if to == 0 {
		if c.ops != nil {
			if st, ok := c.ops.Current(); ok && st.Op.Active() && st.Op.Kind == store.OperationVersionUpgrade {
				return &st.Op, nil
			}
		}
		return nil, nil
	}
	ops, err := h.s.Store().Operations(ctx, c.Cfg.ID, to, to+1)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ops, func(o store.Operation) bool {
		return o.Kind == store.OperationVersionUpgrade && o.Started > 0 && o.Started <= to && (o.Ended == 0 || o.Ended > to)
	})
	if i < 0 {
		return nil, nil
	}
	return &ops[i], nil
}

func (c *Cluster) nowMs() int64 {
	if c.clk != nil {
		return c.clk.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

// brokerVersionsOf is one broker as the period (starting at from) tells it: its spans, its stops, and, when it is lost, the stop
// that its absence from the map implies.
func brokerVersionsOf(id int32, host, rack string, lost bool, rels []store.BrokerRelease, evs []store.Event, from int64) BrokerVersions {
	bv := BrokerVersions{Broker: id, Host: host, Rack: rack, Spans: []VersionSpan{}, Stops: stopsOf(evs, versionSubject(id), from)}
	for _, rel := range rels {
		if rel.Broker != id {
			continue
		}
		if n := len(bv.Spans); n > 0 {
			bv.Spans[n-1].To = rel.From
		}
		bv.Spans = append(bv.Spans, VersionSpan{From: rel.From, Line: rel.Line, Patch: rel.Patch, Source: rel.Source})
	}
	if lost {
		bv.Lost = true
		if n := len(bv.Stops); n == 0 || bv.Stops[n-1].To != 0 {
			// Gone from the map and no departure in the recall: away since the start of the period at least, and never before the last
			// sign of life (a version read, a return): it ran then.
			var alive int64
			if n := len(bv.Spans); n > 0 {
				alive = bv.Spans[n-1].From
			}
			for _, e := range evs {
				if e.Subject == versionSubject(id) && e.Type != store.EvBrokerLeft {
					alive = max(alive, restartAt(e))
				}
			}
			bv.Stops = append(bv.Stops, VersionStop{From: max(from, alive), Early: true})
		}
	}
	return bv
}

func timelineOf(b BrokerVersions) diag.BrokerTimeline {
	var t diag.BrokerTimeline
	for _, s := range b.Spans {
		t.Spans = append(t.Spans, diag.SpanAt{From: s.From, To: s.To, Line: s.Line, Patch: s.Patch})
	}
	for _, s := range b.Stops {
		t.Stops = append(t.Stops, diag.Stretch{From: s.From, To: s.To})
	}
	return t
}

// stopsOf gives the stops of one broker from its events, in any order: a broker_left opens a stop, the next return closes it at the
// date it gives. A stop begun before from and still going at from is kept and starts at from; one over before from is dropped; a stop
// not over (no return yet) has To 0. A return with no departure before it (a restart seen alone) is no stop.
func stopsOf(evs []store.Event, subject string, from int64) []VersionStop {
	mine := make([]store.Event, 0, len(evs))
	for _, e := range evs {
		if e.Subject == subject {
			mine = append(mine, e)
		}
	}
	slices.SortStableFunc(mine, func(a, b store.Event) int { return int(a.TsHi - b.TsHi) })
	all := []VersionStop{}
	for _, e := range mine {
		n := len(all)
		switch {
		case e.Type == store.EvBrokerLeft && (n == 0 || all[n-1].To != 0):
			all = append(all, VersionStop{From: e.TsHi})
		case e.Type != store.EvBrokerLeft && n > 0 && all[n-1].To == 0:
			all[n-1].To = max(restartAt(e), all[n-1].From)
		}
	}
	out := []VersionStop{}
	for _, st := range all {
		if st.To != 0 && st.To <= from {
			continue
		}
		out = append(out, VersionStop{From: max(st.From, from), To: st.To})
	}
	return out
}

// groupsOf gathers the brokers by machine (the Host of each is the machine) in the order of the names; Mixed says that the brokers of a
// machine do not all run the same known version at the end of the period.
func groupsOf(all []BrokerVersions) []VersionGroup {
	byHost := map[string]*VersionGroup{}
	for _, b := range all {
		g := byHost[b.Host]
		if g == nil {
			g = &VersionGroup{Host: b.Host, Rack: b.Rack, Brokers: []int32{}}
			byHost[b.Host] = g
		}
		g.Brokers = append(g.Brokers, b.Broker)
	}
	out := []VersionGroup{}
	for _, name := range slices.Sorted(mapKeys(byHost)) {
		g := byHost[name]
		g.Mixed = mixedOn(g.Brokers, all)
		out = append(out, *g)
	}
	return out
}

func versionSubject(id int32) string { return strconv.Itoa(int(id)) }

// mixedOn says that the brokers of a machine did not all run the same known version at some moment of the period (the last one of
// each at the end, and every date a broker changed): so a machine climbed one broker after the other stays unfolded in the history. The
// rule is the one of the alert: two lines, or two known fixes ("3.9" and "3.9.2" are one line, not two versions).
func mixedOn(ids []int32, all []BrokerVersions) bool {
	var mine []BrokerVersions
	dates := []int64{}
	for _, b := range all {
		if slices.Contains(ids, b.Broker) && len(b.Spans) > 0 {
			mine = append(mine, b)
			for _, s := range b.Spans {
				dates = append(dates, s.From)
			}
		}
	}
	for _, at := range dates {
		lines, patches := map[string]bool{}, map[string]bool{}
		for _, b := range mine {
			for _, s := range b.Spans {
				if s.From <= at && (s.To == 0 || at < s.To) && s.Line != "" {
					lines[s.Line] = true
					if s.Patch != "" {
						patches[s.Patch] = true
					}
				}
			}
		}
		if len(lines) > 1 || len(patches) > 1 {
			return true
		}
	}
	return false
}
