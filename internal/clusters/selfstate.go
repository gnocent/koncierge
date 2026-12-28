package clusters

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/security"
	"koncierge/internal/selfwatch"
)

// What the health of Koncierge reads of a cluster: what the collection already says, as plain values, without any
// call to the cluster and without anything that the cluster holds. selfwatch judges it.

// SelfInputs gives what the collection says of every cluster, in the order of the configuration.
func (r *Registry) SelfInputs() []selfwatch.ClusterInput {
	out := make([]selfwatch.ClusterInput, 0, len(r.list))
	for _, c := range r.list {
		out = append(out, c.SelfInput())
	}
	return out
}

// SelfInput gives what the collection says of the cluster.
func (c *Cluster) SelfInput() selfwatch.ClusterInput {
	in := selfwatch.ClusterInput{ID: c.Cfg.ID, Name: c.Cfg.Name, Sim: c.Cfg.Sim != "", Started: c.err == nil && c.coll != nil}
	var hl collector.Health
	var snap collector.Snapshot
	switch {
	case c.health != nil:
		hl = c.health()
	case c.coll != nil:
		hl = c.coll.Health()
	}
	if c.coll != nil {
		snap = c.coll.Latest()
	}
	in.Lost = !in.Started || hl.ClusterChanged != nil
	in.Sources = []selfwatch.SourceInput{
		c.selfMetadata(hl, snap), c.selfOffsets(hl, snap), c.selfMetaLog(hl), c.selfAgents(), c.selfConnect(), c.selfRegistry(),
	}
	// A cluster that replays its past (sim_replay) dates its readings by its own clock, which runs sim_speed times faster than the real one
	// while it catches up: an age taken on it would be multiplied by that. The dates are brought back to real time, and the age is judged
	// on the time that really passed since the last reading that came.
	for i := range in.Sources {
		in.Sources[i].AtMs, in.Sources[i].OKAtMs = c.realMs(in.Sources[i].AtMs), c.realMs(in.Sources[i].OKAtMs)
	}
	return in
}

// realMs brings a date of the clock of the cluster (ms) back to real time; 0 stays 0, a cluster on the real clock is untouched.
func (c *Cluster) realMs(ms int64) int64 {
	if ms <= 0 {
		return ms
	}
	if sc, ok := c.clk.(interface{ RealAt(time.Time) time.Time }); ok {
		return sc.RealAt(time.UnixMilli(ms)).UnixMilli()
	}
	return ms
}

// clusterMs brings a date of the real clock (ms), such as the one of an entry of the audit trail, to the clock of the cluster, the one of its
// events and of its windows: a cluster that replays its past (sim_replay) runs on its own, behind the real one while it catches up. 0 stays 0,
// a cluster on the real clock is untouched.
func (c *Cluster) clusterMs(ms int64) int64 {
	if ms <= 0 {
		return ms
	}
	if sc, ok := c.clk.(interface{ ShownAt(time.Time) time.Time }); ok {
		return sc.ShownAt(time.UnixMilli(ms)).UnixMilli()
	}
	return ms
}

// wallMs is the inverse of clusterMs: a date of the clock of the cluster brought to the real clock, the one of the audit trail.
func (c *Cluster) wallMs(ms int64) int64 {
	if ms <= 0 {
		return ms
	}
	if sc, ok := c.clk.(interface{ RealAt(time.Time) time.Time }); ok {
		return sc.RealAt(time.UnixMilli(ms)).UnixMilli()
	}
	return ms
}

func (c *Cluster) selfMetadata(hl collector.Health, snap collector.Snapshot) selfwatch.SourceInput {
	s := selfwatch.SourceInput{Source: selfwatch.SrcMetadata, Configured: true, Tried: hl.LastTopologyAt != 0,
		AtMs: hl.LastTopologyAt, EveryMs: everyOr(c.Cfg.Collect.TopologyInterval, 30*time.Second), PacedMs: hl.PacedMs, Failures: hl.TopologyFailures}
	if hl.LastTopologyOK {
		s.OKAtMs = hl.LastTopologyAt
	} else {
		s.Err = hl.TopologyError
	}
	var lines []string
	if snap.Topology != nil {
		if !hl.LastTopologyOK {
			s.OKAtMs = snap.Topology.At
		}
		lines = snap.Topology.Errors
	}
	s.Muted = slices.Sorted(maps.Keys(snap.Stale))
	s.Refused = selfwatch.RefusedIn(lines)
	s.Partial = len(lines) - countRefused(lines)
	// A change of the ACLs that cannot be followed because the account may not describe the cluster.
	if c.coll != nil && c.coll.ACLTracking().State == security.StateDenied {
		s.Refused = append(s.Refused, selfwatch.Right{Operation: "Describe", Resource: "Cluster"})
	}
	return s
}

func (c *Cluster) selfOffsets(hl collector.Health, snap collector.Snapshot) selfwatch.SourceInput {
	s := selfwatch.SourceInput{Source: selfwatch.SrcOffsets, Configured: true, Tried: hl.LastOffsetsAt != 0,
		AtMs: hl.LastOffsetsAt, EveryMs: everyOr(c.Cfg.Collect.OffsetsInterval, 15*time.Second), PacedMs: hl.PacedMs, Failures: hl.OffsetsFailures}
	if hl.LastOffsetsOK {
		s.OKAtMs = hl.LastOffsetsAt
	} else {
		s.Err = hl.OffsetsError
		if snap.Offsets != nil {
			s.OKAtMs = snap.Offsets.At
		}
	}
	s.Refused = selfwatch.RefusedIn(hl.OffsetsErrors)
	s.Partial = len(hl.OffsetsErrors) - countRefused(hl.OffsetsErrors)
	// The stream of __consumer_offsets reads in the detail of this cell: refused or failing, the captures are used.
	if st := hl.OffsetStream; st != nil {
		switch st.State {
		case "denied":
			s.Refused = append(s.Refused, selfwatch.Right{Operation: "Read", Resource: "Topic __consumer_offsets"})
		case "failing":
			s.Partial++
		}
	}
	return s
}

func (c *Cluster) selfMetaLog(hl collector.Health) selfwatch.SourceInput {
	s := selfwatch.SourceInput{Source: selfwatch.SrcMetaLog, Configured: c.Cfg.Controller != nil}
	m := hl.MetaLog
	if m == nil {
		return s
	}
	s.Tried = m.State != "" && m.State != "starting"
	s.OKAtMs, s.AtMs = m.CaughtUpAt, max(m.CaughtUpAt, m.ErrorAt)
	switch m.State {
	case "denied":
		s.Denied, s.DeniedRight = true, selfwatch.Right{Operation: rightOfMetaLog(m.Right), Resource: "Cluster"}
	case "failing":
		s.Err, s.AtMs = m.Error, max(m.ErrorAt, m.CaughtUpAt+1)
	}
	// A gap of the log colours the cell for an hour, not for ever: past it the cell is as the reading is.
	if m.Gaps > 0 && (m.LastGapAt == 0 || c.clk == nil || m.LastGapAt > c.clk.Now().Add(-metaGapRecent).UnixMilli()) {
		s.Partial = 1
	}
	return s
}

// metaGapRecent is how long a gap of the log of the metadata colours its cell.
const metaGapRecent = time.Hour

// rightOfMetaLog names the right of the log of the metadata that is missing (ClusterAction or Describe).
func rightOfMetaLog(right string) string {
	if right == "" {
		return "ClusterAction"
	}
	return right
}

func (c *Cluster) selfAgents() selfwatch.SourceInput {
	s := selfwatch.SourceInput{Source: selfwatch.SrcAgents, EveryMs: collector.AgentEvery.Milliseconds()}
	if c.coll == nil {
		s.Configured = c.Cfg.Metrics != nil || c.Cfg.Hosts.ReadsHosts()
		return s
	}
	a := c.coll.Agents()
	s.Configured = a.BrokersOn || a.HostsOn
	var states []collector.AgentState
	for _, b := range a.Brokers {
		states = append(states, b.AgentState)
	}
	for _, h := range a.Hosts {
		states = append(states, h.AgentState)
	}
	for _, st := range states {
		s.Total++
		dot := selfwatch.AgentDot{Name: st.Name, State: selfwatch.AgentNever}
		switch {
		case st.Denied:
			dot.State = selfwatch.AgentDenied
		case st.Tried && st.OK:
			dot.State = selfwatch.AgentOK
		case st.Tried:
			dot.State = selfwatch.AgentSilent
		}
		s.Agents = append(s.Agents, dot)
		s.Tried = s.Tried || st.Tried
		s.AtMs, s.OKAtMs = max(s.AtMs, st.At), max(s.OKAtMs, st.OKAt)
		if st.Tried && !st.OK {
			s.Silent++
			if s.Err == "" {
				s.Err = st.Error
			}
		}
		if st.Denied && !slices.Contains(s.Refused, selfwatch.Right{Operation: "Authenticate", Resource: "Agent"}) {
			s.Refused = append(s.Refused, selfwatch.Right{Operation: "Authenticate", Resource: "Agent"})
		}
	}
	// A silent agent among others that answer is a partial source, not a failing one.
	if s.Silent > 0 && s.Silent < s.Total {
		s.Err = ""
	}
	return s
}

func (c *Cluster) selfConnect() selfwatch.SourceInput {
	s := selfwatch.SourceInput{Source: selfwatch.SrcConnect, Configured: len(c.connects) > 0, EveryMs: connectEvery.Milliseconds()}
	sims := 0
	first := true
	for _, cc := range c.connects {
		if cc.cfg.Sim {
			sims++
		}
		rd := cc.snapshot()
		s.Tried = s.Tried || rd.tried
		s.AtMs = max(s.AtMs, rd.at)
		// The worst of them stands for the source: the oldest reading that came, or the one that never did.
		if first || rd.okAt < s.OKAtMs {
			s.OKAtMs = rd.okAt
			s.Err = ""
			if rd.err != nil {
				s.Err = rd.err.Error()
			}
		}
		first = false
		if !rd.tried && cc.err != nil {
			s.Tried, s.Err = true, cc.err.Error()
		}
	}
	s.Simulated = len(c.connects) > 0 && sims == len(c.connects)
	return s
}

// selfRegistry is the Schema Registry, read by the passes of the collection (schema_state.go): the date and the outcome of the last pass,
// and the date of the last that went through.
func (c *Cluster) selfRegistry() selfwatch.SourceInput {
	s := selfwatch.SourceInput{Source: selfwatch.SrcRegistry, Configured: c.Cfg.SchemaRegistry != nil, EveryMs: probeEvery.Milliseconds()}
	snap := c.schemaSnapshot()
	if !snap.Tried {
		return s
	}
	s.Tried, s.AtMs, s.OKAtMs = true, snap.TriedMs, snap.ReadMs
	if snap.Err != nil {
		s.Err = snap.Err.Error()
	}
	return s
}

func countRefused(lines []string) int {
	n := 0
	for _, l := range lines {
		if _, ok := selfwatch.ParseRefused(l); ok {
			n++
		}
	}
	return n
}

// everyOr is the rhythm of the configuration, or the default one when a test builds a cluster without it.
func everyOr(d, def time.Duration) int64 {
	if d <= 0 {
		d = def
	}
	return d.Milliseconds()
}

// firstCaptureWait bounds the reading of the first capture of a cluster.
const firstCaptureWait = 500 * time.Millisecond

// SelfStorage gives what the history of every cluster says of itself: where it lives, the size of its week files, and whether
// it takes writes. A cluster that did not start has none.
func (r *Registry) SelfStorage() []selfwatch.ClusterStorage {
	var out []selfwatch.ClusterStorage
	for _, c := range r.list {
		if c.hist == nil {
			continue
		}
		st := selfwatch.ClusterStorage{ID: c.Cfg.ID, Dir: c.hist.Dir(), KeepMs: everyOr(c.Cfg.Retention.Topology, 15*24*time.Hour)}
		// Read by the sampling: it must not wait for a week, nor migrate one. 0 says that it is not known.
		ctx, cancel := context.WithTimeout(context.Background(), firstCaptureWait)
		if first, err := c.hist.FirstCaptureQuiet(ctx); err == nil {
			st.FirstMs = first
		}
		cancel()
		for _, w := range c.hist.Weeks() {
			st.Weeks = append(st.Weeks, selfwatch.WeekSize{Key: w.Key, FromMs: w.FromMs, Bytes: w.SizeBytes})
		}
		var hl collector.Health
		switch {
		case c.health != nil:
			hl = c.health()
		case c.coll != nil:
			hl = c.coll.Health()
		}
		st.StoreError, st.DiskFull = hl.StoreError, hl.StoreDiskFull
		out = append(out, st)
	}
	return out
}

// SelfFacts gives what each cluster says of itself for the diagnostic bundle: its size, its version, its quorum, what it declares. Counts and
// codes only: no topic name, no group name, no text that a cluster wrote.
func (r *Registry) SelfFacts() []selfwatch.ClusterFacts {
	out := make([]selfwatch.ClusterFacts, 0, len(r.list))
	for _, c := range r.list {
		f := selfwatch.ClusterFacts{ID: c.Cfg.ID, Name: c.Cfg.Name, Environment: c.Cfg.Environment, Sim: c.Cfg.Sim != "", Started: c.err == nil && c.coll != nil,
			Actions: c.Cfg.Actions.Enabled}
		if c.coll != nil {
			snap := c.coll.Latest()
			if t := snap.Topology; t != nil {
				racks := map[string]bool{}
				for _, b := range t.Brokers {
					if b.Rack != "" {
						racks[b.Rack] = true
					}
				}
				f.Brokers, f.Racks, f.Topics, f.Groups = len(t.Brokers), len(racks), len(t.Topics), len(t.Groups)
				for _, tp := range t.Topics {
					f.Partitions += len(tp.Partitions)
				}
				if t.Quorum != nil {
					f.KRaft, f.Controllers = true, len(t.Quorum.Voters)
				}
				if ft := t.Features; ft != nil {
					f.Kafka = ft.MetadataVersion
					f.Features = strings.Split(ft.Summary(), ", ")
				}
			}
			hl := c.coll.Health()
			if hl.ReadingIncomplete != nil {
				f.Limits = append(f.Limits, "reading_incomplete")
			}
			if hl.ClusterChanged != nil {
				f.Limits = append(f.Limits, "cluster_changed")
			}
			if hl.StoreError != "" {
				f.Limits = append(f.Limits, "store_failing")
			}
		}
		for _, cc := range c.connects {
			if v := cc.snapshot().info.Version; v != "" {
				f.ConnectVersion = append(f.ConnectVersion, v)
			}
		}
		out = append(out, f)
	}
	return out
}
