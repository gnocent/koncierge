package clusters

import (
	"context"
	"encoding/json"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The leader of a group: the member that computes the assignment (classic protocol only), told by the metadata of the group in the stream of
// __consumer_offsets, or, at a date, by the last event group_rebalanced before it. When it is not known a reason says why; it is never guessed.

// leaderWindowMs is how far back from a date the last rebalance of a group is looked for.
const leaderWindowMs = 7 * 24 * 3600 * 1000

// The reasons why a leader is not known: those of the collector (no_stream, not_held, no_member), and no_event (at a date, no rebalance
// of the group in the journal) and consumer (the protocol of KIP-848: the broker computes the assignment, so there is none).
const (
	leaderNoEvent  = "no_event"
	leaderConsumer = "consumer"
	leaderNone     = "none" // a share, a streams group or a manual one: no leader to name
	leaderNoMember = "no_member"
)

// leaderOut is the leader of a classic group. From says where it was read: the stream (live) or the event of the rebalance (at a date).
type leaderOut struct {
	Member   string `json:"member"`
	ClientID string `json:"client_id,omitempty"`
	Host     string `json:"host,omitempty"`
	// AssignMs is the time the leader took to compute the assignment of the generation, when it was dated.
	AssignMs *int64 `json:"assign_ms,omitempty"`
	// At is when the coordinator stored the generation (ms).
	At int64 `json:"at,omitempty"`
	// AssignSlow: the assignment took more than diag.AssignSlowMs.
	AssignSlow bool   `json:"assign_slow,omitempty"`
	From       string `json:"from"`
}

// leaderLive is the leader of a group from the stream, or the reason it is not known.
func leaderLive(read func(string) (collector.LeaderInfo, string), name string) (*leaderOut, string) {
	li, why := read(name)
	if why != "" {
		return nil, why
	}
	out := &leaderOut{Member: li.Member, ClientID: li.ClientID, Host: li.Host, At: li.At, From: "stream"}
	if li.AssignKnown {
		out.AssignMs = &li.AssignMs
	}
	return out, ""
}

// leaderOfEvent reads the leader that an event of rebalance told, nil when it told none.
func leaderOfEvent(e store.Event) (lo *leaderOut, ok bool) {
	var d struct {
		Leader       string `json:"leader"`
		LeaderMember string `json:"leader_member"`
		LeaderHost   string `json:"leader_host"`
		AssignMs     int64  `json:"assign_ms"`
	}
	if json.Unmarshal(e.Details, &d) != nil {
		return nil, false
	}
	if d.LeaderMember == "" {
		return nil, true // an event without a leader (written before the stream told it): none, and it is the last
	}
	lo = &leaderOut{Member: d.LeaderMember, ClientID: d.Leader, Host: d.LeaderHost, At: e.TsHi, From: "event"}
	if d.AssignMs > 0 {
		ms := d.AssignMs
		lo.AssignMs = &ms
	}
	return lo, true
}

// leaderEventOne reads the leader of one group as its last rebalance before a date told it: one event read.
func (c *Cluster) leaderEventOne(ctx context.Context, at int64, name string) (*leaderOut, error) {
	evs, _, err := c.hist.SearchEvents(ctx, at-leaderWindowMs, at, store.EventFilter{Types: []string{store.EvGroupRebalanced}, Subject: name}, 1, nil)
	if err != nil {
		return nil, err
	}
	for _, e := range evs {
		if e.Subject == name {
			lo, _ := leaderOfEvent(e)
			return lo, nil
		}
	}
	return nil, nil
}

// leaderEventsMax bounds the events read for the leaders of all the groups at a date.
const leaderEventsMax = 20000

// leaderEvents reads the leaders as the last rebalance of each group before a date told them (one query for all the groups). The second
// result says the reading was cut at leaderEventsMax events: the groups that rebalanced least recently may be missing.
func (c *Cluster) leaderEvents(ctx context.Context, at int64) (map[string]*leaderOut, bool, error) {
	evs, next, err := c.hist.Events(ctx, at-leaderWindowMs, at, []string{store.EvGroupRebalanced}, leaderEventsMax, nil)
	if err != nil {
		return nil, false, err
	}
	out := map[string]*leaderOut{}
	for _, e := range evs { // the newest first
		if _, seen := out[e.Subject]; seen {
			continue
		}
		if lo, ok := leaderOfEvent(e); ok {
			out[e.Subject] = lo
		}
	}
	return out, next != nil, nil
}

// leaderOf is the leader of a classic group of the view, or why not; protocol says the group is not a classic one.
type leaderResolver struct {
	live   bool
	events map[string]*leaderOut
	c      *Cluster
	read   func(string) (collector.LeaderInfo, string) // live: the stream, its state asked once
	// Truncated: at a date, the reading of the events was cut, so a group without a leader may only be one that rebalanced long ago.
	Truncated bool
}

func (c *Cluster) leaders(ctx context.Context, v *view) (*leaderResolver, error) {
	lr := &leaderResolver{live: v.Live, c: c}
	if v.Live {
		lr.read = c.coll.LeaderReader()
	} else {
		ev, cut, err := c.leaderEvents(ctx, v.At)
		if err != nil {
			return nil, err
		}
		lr.events, lr.Truncated = ev, cut
	}
	return lr, nil
}

// of gives the leader of a group, or the reason it has none.
func (lr *leaderResolver) of(g *source.Group) (*leaderOut, string) {
	if why := noLeaderBy(g, lr.live); why != "" {
		return nil, why
	}
	if lr.live {
		return leaderLive(lr.read, g.Name)
	}
	if lo, ok := lr.events[g.Name]; ok && lo != nil {
		return lo, ""
	}
	return nil, leaderNoEvent
}

// noLeaderBy says why a group has no leader by its nature alone: the broker computes the assignment of a consumer group, a share or a
// streams group has none, nor has a manual one; and at a date a group without a member has no leader any more (the last rebalance
// names one that left).
func noLeaderBy(g *source.Group, live bool) string {
	switch g.Type {
	case "consumer":
		return leaderConsumer
	case "share", "streams":
		return leaderNone
	}
	if diag.CoordinationOf(*g) == diag.CoordManual {
		return leaderNone
	}
	if !live && len(g.Members) == 0 {
		return leaderNoMember
	}
	return ""
}

// coordinatorOut is the broker that answers for a group, as the page of the group says it.
type coordinatorOut struct {
	ID   int32  `json:"id"`
	Rack string `json:"rack,omitempty"`
	Host string `json:"host,omitempty"`
	// Unreachable: it is no broker of the reading, or the collection set it aside.
	Unreachable bool `json:"unreachable,omitempty"`
	// Coordinated is how many groups it coordinates (every group of the reading, whatever the filters).
	Coordinated int `json:"coordinated"`
}

// rolesOut are the two roles that the page of a group tells apart: the coordinator (a broker) and the leader (a member, classic protocol).
type rolesOut struct {
	Coordinator coordinatorOut `json:"coordinator"`
	Leader      *leaderOut     `json:"leader,omitempty"`
	// LeaderReason says why there is no leader: no_stream, not_held, no_member, no_event, consumer (the broker computes the assignment)
	// or none (a share or a streams group).
	LeaderReason string `json:"leader_reason,omitempty"`
}

// memberTimeouts are the delays a member declared, and whether they are long (diag.JudgeTimeouts).
type memberTimeouts struct {
	SessionMs     int32 `json:"session_ms,omitempty"`
	RebalanceMs   int32 `json:"rebalance_ms,omitempty"`
	SessionHigh   bool  `json:"session_high,omitempty"`
	RebalanceHigh bool  `json:"rebalance_high,omitempty"`
}

// rolesOf says who coordinates a group and who leads it.
func (c *Cluster) rolesOf(ctx context.Context, v *view, g *source.Group) (rolesOut, error) {
	co := coordinatorOut{ID: g.Coordinator, Unreachable: diag.CoordinatorUnreachable(v.Topology, v.stale(), g.Coordinator)}
	if b := v.Topology.Broker(g.Coordinator); b != nil {
		co.Rack, co.Host = b.Rack, b.Host
	}
	for i := range v.Topology.Groups {
		if v.Topology.Groups[i].Coordinator == g.Coordinator {
			co.Coordinated++
		}
	}
	out := rolesOut{Coordinator: co}
	switch {
	case v.Live:
		out.Leader, out.LeaderReason = (&leaderResolver{live: true, c: c, read: c.coll.LeaderReader()}).of(g)
	default:
		if out.LeaderReason = noLeaderBy(g, false); out.LeaderReason == "" {
			lo, err := c.leaderEventOne(ctx, v.At, g.Name)
			if err != nil {
				return out, err
			}
			if out.Leader = lo; lo == nil {
				out.LeaderReason = leaderNoEvent
			}
		}
	}
	if out.Leader != nil && out.Leader.AssignMs != nil {
		out.Leader.AssignSlow = diag.AssignSlow(*out.Leader.AssignMs)
	}
	return out, nil
}

// timeoutsOf gives the delays of the members of a classic group, live (the stream tells them); nil otherwise.
func (c *Cluster) timeoutsOf(v *view, name string) map[string]memberTimeouts {
	if !v.Live {
		return nil
	}
	got := c.coll.Timeouts(name)
	if got == nil {
		return nil
	}
	out := make(map[string]memberTimeouts, len(got))
	for id, t := range got {
		j := diag.JudgeTimeouts(t.Session, t.Rebalance)
		out[id] = memberTimeouts{SessionMs: t.Session, RebalanceMs: t.Rebalance, SessionHigh: j.SessionHigh, RebalanceHigh: j.RebalanceHigh}
	}
	return out
}
