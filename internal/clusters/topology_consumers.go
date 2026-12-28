package clusters

import (
	"cmp"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The topology of the consumers (GET /api/v1/clusters/{id}/consumers/topology): where the members run (machines, by subnet) or who
// coordinates their groups (brokers), for the groups that the filters of the list keep. Everything is read from the collection.

const (
	sideMachines = "machines"
	sideBrokers  = "brokers"
	// topologyHostsMax bounds the machines the route gives (the subnets and the totals cover all of them).
	topologyHostsMax = 2000
	// topCommitters is how many groups a broker names among those that validate the most through it.
	topCommitters = 5
)

var topologySorts = []string{"lag", "members", "groups", "leaders"}

// committer is a group that validates through a broker, with what it validates and what it reads.
type committer struct {
	Group string  `json:"group"`
	Rate  float64 `json:"rate"`
	Share float64 `json:"share"`
	// ReadRate is what the group reads of its topics, in messages per second.
	ReadRate *float64 `json:"read_rate,omitempty"`
}

// topoBroker is a broker of the brokers side.
type topoBroker struct {
	diag.BrokerRow
	CommitsRate  *float64    `json:"commits_rate,omitempty"`
	CommitsShare *float64    `json:"commits_share,omitempty"`
	TopCommits   []committer `json:"top_committers,omitempty"`
	// ExposedTop are the groups that read the partitions the broker leads, the most behind first: their lag counts those partitions only.
	ExposedTop []exposedOut `json:"exposed_top,omitempty"`
}

// exposedOut is a group that reads partitions that a broker leads: how many of them, of how many it has, and the lag on them.
type exposedOut struct {
	Group string `json:"group"`
	// Partitions are those the broker leads, Of all those the group has a position on (0 when not known).
	Partitions int    `json:"partitions"`
	Of         int    `json:"of,omitempty"`
	Lag        int64  `json:"lag"`
	LagKnown   bool   `json:"lag_known"`
	Class      string `json:"class,omitempty"`
	State      string `json:"state,omitempty"`
}

func (h *handlers) consumersTopology(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	side, err := choiceParam(r, "side", sideMachines, sideBrokers)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if side == "" {
		side = sideMachines
	}
	by, err := groupByParam(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	tsort, err := choiceParam(r, "tsort", topologySorts...)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if tsort == "" {
		tsort = "lag"
	}
	limit, err := api.IntParam(r, "limit", topologyHostsMax, 1, topologyHostsMax)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var key string
	var offAt int64
	if v.Live {
		if v.Snapshot.Offsets != nil {
			offAt = v.Snapshot.Offsets.At
		}
		key = r.URL.Query().Encode()
		if got, ok := c.topoMemo.get(key, v.Topology, offAt); ok {
			api.WriteJSON(w, http.StatusOK, got)
			return
		}
	}
	rows, ok := h.groupRows(w, r, c, v)
	if !ok {
		return
	}
	byName := map[string]*groupOut{}
	groups := make([]*source.Group, 0, len(rows.items))
	for i := range rows.items {
		o := &rows.items[i]
		byName[o.Name] = o
		if g := v.Topology.Group(o.Name); g != nil {
			groups = append(groups, g)
		}
	}
	leaders, err := c.leaders(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var off *source.OffsetsSample
	if v.Live {
		off = v.Snapshot.Offsets
	}
	var delay func(string, string, int32) (int64, bool)                     // at a date, no delay is dated by partition
	read := func(string, string, int32) (float64, bool) { return 0, false } // at a date, no speed is read
	if v.Live {
		read, delay = v.Snapshot.ConsumeRate, c.behindOf(v)
	}
	in := diag.TopoInput{
		Read:     read,
		Topology: v.Topology, Groups: groups, Stale: v.stale(), Offsets: off,
		Lag: v.partitionLag(), Rate: v.partitionRate(),
		Class:   func(g string) string { return byName[g].Class },
		DelayMs: delay,
		Leader: func(g string) string {
			if gr := v.Topology.Group(g); gr != nil {
				if lo, _ := leaders.of(gr); lo != nil {
					return lo.Member
				}
			}
			return ""
		},
	}
	out := struct {
		At   int64  `json:"at"`
		Live bool   `json:"live"`
		Side string `json:"side"`
		// Groups is how many groups the filters kept.
		Groups int `json:"groups"`
		// LeadersCut: at a date, the leaders were read from a cut list of events, so some groups may lack theirs.
		LeadersCut bool `json:"leaders_cut,omitempty"`
		// What the list of the groups says of the reading, with the counts of the groups at these filters: the screen asks the list for
		// nothing more (Now, OffsetsAt, OffsetsPending, Refused: see the list).
		Now            int64       `json:"now,omitempty"`
		OffsetsAt      int64       `json:"offsets_at,omitempty"`
		OffsetsPending bool        `json:"offsets_pending,omitempty"`
		Refused        int         `json:"refused,omitempty"`
		Counts         groupCounts `json:"counts"`
		*topoMachinesOut
		*topoBrokersOut
	}{At: v.At, Live: v.Live, Side: side, Groups: len(groups), LeadersCut: leaders.Truncated,
		Now: nowIfLive(c, v), OffsetsAt: rows.offsetsAt, OffsetsPending: rows.offsetsPending, Refused: rows.refused, Counts: rows.counts}
	if side == sideMachines {
		m := diag.MachineTopologyOf(in, by)
		var follow *hostsFollowOut
		if v.Live {
			follow = c.hostsFollow(m.Hosts, byName, by)
		}
		sortHosts(m.Hosts, tsort)
		if len(m.Hosts) > limit {
			m.Hosts = m.Hosts[:limit]
		}
		out.topoMachinesOut = &topoMachinesOut{m, follow}
	} else {
		b := c.brokersSide(v, in, byName)
		out.topoBrokersOut = b
	}
	if v.Live {
		c.topoMemo.put(key, v.Topology, offAt, out)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

type topoMachinesOut struct {
	diag.MachineTopology
	*hostsFollowOut
}

// hostsFollowOut is what the follow of the addresses says of the machines (live): when it began, when it is ready to tell, when
// "gone" is told again after a start, the addresses told gone (20 at most, the total whole, only those seen in a group that the
// reader sees) and whether the addresses change too fast to be followed one by one.
type hostsFollowOut struct {
	SinceMs        int64         `json:"since_ms"`
	ReadyMs        int64         `json:"ready_ms,omitempty"`
	GoneFromMs     int64         `json:"gone_from_ms,omitempty"`
	Churning       bool          `json:"churning,omitempty"`
	Unread         bool          `json:"unread,omitempty"` // not read at the last reading: no new, no gone, which is not "nothing"
	GoneHosts      []goneHostOut `json:"gone_hosts,omitempty"`
	GoneHostsTotal int           `json:"gone_hosts_total,omitempty"`
	New24h         int           `json:"new_24h,omitempty"`     // the addresses first seen in 24 h; only when churning
	ReadMs         int64         `json:"read_ms,omitempty"`     // the last reading of the addresses; only when unread
	StartedMs      int64         `json:"started_ms,omitempty"`  // the start of Koncierge; only while gone_from_ms is
	GoneMinMs      int64         `json:"gone_min_ms,omitempty"` // the shortest and the longest span of the gone_hosts shown
	GoneMaxMs      int64         `json:"gone_max_ms,omitempty"`
}

type goneHostOut struct {
	Host   string `json:"host"`
	Net    string `json:"net,omitempty"`
	LastMs int64  `json:"last_ms"`
	SpanMs int64  `json:"span_ms"`
}

// hostsFollow marks the machines told new (their Seen) and gives the rest of the follow; nil when no address is followed yet. A
// group not read at the last reading leaves the dates alone and says nothing else. An address gone is shown only when one of its
// last groups is among the groups kept: the reader sees nothing of a group it may not read.
func (c *Cluster) hostsFollow(hosts []diag.HostRow, kept map[string]*groupOut, by int) *hostsFollowOut {
	v, ok := c.coll.ClientHosts()
	if !ok {
		return nil
	}
	out := &hostsFollowOut{SinceMs: v.SinceMs, ReadyMs: v.ReadyMs, GoneFromMs: v.GoneFromMs, Churning: v.Churning, Unread: !v.Read,
		New24h: v.New24h, ReadMs: v.ReadMs, StartedMs: v.StartedMs}
	for i := range hosts {
		if at, ok := v.NewSince[hosts[i].Host]; ok {
			hosts[i].Seen = &diag.HostSeen{NewSince: at}
		}
	}
	for _, g := range v.Gone {
		if !slices.ContainsFunc(g.Groups, func(n string) bool { return kept[n] != nil }) {
			continue
		}
		out.GoneHostsTotal++
		if len(out.GoneHosts) < 20 {
			net, _ := diag.NetOf(g.Host, by)
			out.GoneHosts = append(out.GoneHosts, goneHostOut{Host: g.Host, Net: net, LastMs: g.LastMs, SpanMs: g.SpanMs})
			if len(out.GoneHosts) == 1 || g.SpanMs < out.GoneMinMs {
				out.GoneMinMs = g.SpanMs
			}
			out.GoneMaxMs = max(out.GoneMaxMs, g.SpanMs)
		}
	}
	return out
}

type topoBrokersOut struct {
	Brokers                []topoBroker `json:"brokers"`
	OffsetsPartitionsTotal int          `json:"offsets_partitions_total"`
	NoCoordinator          int          `json:"no_coordinator"`
	// CommitsRateTotal is the validations per second of all the groups kept, when the stream is read; Stream is its state ("off" when
	// none is), so that a missing figure says why.
	CommitsRateTotal *float64 `json:"commits_rate_total,omitempty"`
	Stream           string   `json:"stream"`
}

// groupByParam reads group_by: 24, 16 or 0 (default 24).
func groupByParam(r *http.Request) (int, error) {
	s, err := choiceParam(r, "group_by", "24", "16", "0")
	if err != nil {
		return 0, err
	}
	switch s {
	case "16":
		return diag.NetBy16, nil
	case "0":
		return diag.NetNone, nil
	}
	return diag.NetBy24, nil
}

// sortHosts orders the machines: the most lag, members, groups or leaders first, then by address.
func sortHosts(hosts []diag.HostRow, by string) {
	key := func(h *diag.HostRow) int64 {
		switch by {
		case "members":
			return int64(h.Members)
		case "groups":
			return int64(h.Groups)
		case "leaders":
			return int64(h.Leaders)
		}
		return h.Lag
	}
	slices.SortStableFunc(hosts, func(a, b diag.HostRow) int {
		return cmp.Or(cmp.Compare(key(&b), key(&a)), cmp.Compare(a.Host, b.Host))
	})
}

// brokersSide is the brokers side: the coordination, the exposure and, live and with the stream read, the validations that reach each
// broker (the commits of the groups it coordinates).
func (c *Cluster) brokersSide(v *view, in diag.TopoInput, byName map[string]*groupOut) *topoBrokersOut {
	bt := diag.BrokerTopologyOf(in)
	out := &topoBrokersOut{OffsetsPartitionsTotal: bt.OffsetsPartitionsTotal, NoCoordinator: bt.NoCoordinator, Stream: collectorStreamState(c)}
	var rates map[string]float64
	if v.Live {
		rates = c.coll.CommitRates()
	}
	total := 0.0
	for _, g := range in.Groups {
		total += rates[g.Name]
	}
	if rates != nil {
		out.CommitsRateTotal = &total
	}
	for _, b := range bt.Brokers {
		tb := topoBroker{BrokerRow: b}
		for _, bg := range b.ExposedTop {
			e := exposedOut{Group: bg.Group, Partitions: bg.Partitions, Lag: bg.Lag, LagKnown: bg.LagKnown}
			if o := byName[bg.Group]; o != nil {
				e.Of, e.Class, e.State = o.Partitions, o.Class, o.State
			}
			tb.ExposedTop = append(tb.ExposedTop, e)
		}
		if rates != nil {
			sum := 0.0
			var list []committer
			for _, name := range b.CoordinatedGroups {
				if r := rates[name]; r > 0 {
					sum += r
					list = append(list, committer{Group: name, Rate: r})
				}
			}
			tb.CommitsRate = &sum
			if total > 0 {
				share := sum / total
				tb.CommitsShare = &share
			}
			slices.SortFunc(list, func(a, b committer) int { return cmp.Or(cmp.Compare(b.Rate, a.Rate), cmp.Compare(a.Group, b.Group)) })
			list = list[:min(len(list), topCommitters)]
			for i := range list {
				list[i].Share = list[i].Rate / sum
				if o := byName[list[i].Group]; o != nil && o.Rate > 0 {
					rr := o.Rate
					list[i].ReadRate = &rr
				}
			}
			tb.TopCommits = list
		}
		out.Brokers = append(out.Brokers, tb)
	}
	return out
}

func collectorStreamState(c *Cluster) string {
	if h := c.coll.StreamHealth(); h != nil {
		return h.State
	}
	return "off"
}
