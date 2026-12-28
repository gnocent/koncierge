package clusters

import (
	"context"
	"slices"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The memo of the fleet. The home screen shows every cluster at once and reads none: it serves what the loop of the
// alerts last found (liveIssues, every 30 s), kept here, and a cluster that has no memo yet is being read. Nothing in
// this file asks a source, a collector or a store for a new reading, but the last capture of the history.

// What a cluster of the fleet is, as the home screen tells it.
const (
	// StateOK: the cluster was read; only it carries risk counts. Partial says that a part of the reading is missing.
	StateOK = "ok"
	// StateUnreachable: the last reading of the topology failed (or the address answers for another cluster), and the
	// history holds data, of this process or of an earlier one.
	StateUnreachable = "unreachable"
	// StateNever: the same, and the history holds nothing: the cluster was never joined.
	StateNever = "never"
	// StateReading: no memo yet, or no reading finished: nothing is known, and nothing is said of the cluster.
	StateReading = "reading"
	// StateFailed: the cluster did not start (a source, a history that does not open).
	StateFailed = "failed"
)

// What a line of the home screen counts as.
const (
	// ClassProblem is counted by its severity.
	ClassProblem = "problem"
	// ClassRisk is a problem with a deadline that is not past: shown, not counted with the problems.
	ClassRisk = "risk"
	// ClassResorbing is a lag that the group catches up (fleet_summary.go): neither counted nor in the next actions.
	ClassResorbing = "resorbing"
	// ClassOperation is work in progress (a reassignment): neither counted nor in the next actions.
	ClassOperation = "operation"
)

// FleetIssue is a problem of the memo with its class.
type FleetIssue struct {
	diag.Issue
	Class string `json:"class"`
}

// FleetCounts are the problems of a cluster by level (severe, warn, info: high, medium, low on the screen), and the
// risks to come. Only the class problem is in the three levels.
type FleetCounts struct {
	Severe   int `json:"severe"`
	Warn     int `json:"warn"`
	Info     int `json:"info"`
	Upcoming int `json:"upcoming"`
}

// Attention is the number of points that ask for attention: the high and medium problems and the risks to come, without the
// low ones. The park, the dashboards and the export read it, so that one cluster has one number.
func (n FleetCounts) Attention() int { return n.Severe + n.Warn + n.Upcoming }

// fleetMemo is what the last pass of the alerts found of a cluster. It is never changed once stored: readers keep it.
type fleetMemo struct {
	At      int64
	State   string
	Partial bool
	// Issues are the lines of an ok cluster, in the order of the diagnosis; none otherwise.
	Issues []FleetIssue
	Counts FleetCounts
	// Judged is what the pass could judge each shipped problem on (rules_judged.go); nil for a cluster that was not read.
	Judged map[string]judgement
	// Worst is, for the disks that are full, the fullest one of the pass, full or not (rules_worst.go).
	Worst map[string]*ruleObjectOut
	// Totals are the counters of the last reading, or of the last capture when the cluster is not read now (the
	// last figures known, said so); zero when there is none.
	Totals source.Counts
	// Operations are the work in progress of an ok cluster (fleet_ops.go); never nil.
	Operations []FleetOperation
	// LagContexts is what coincides with the rise of the lag of each group that a problem of the lag names (lag_context.go), by
	// group name; the list of the alerts reads it here, it does not make the diagnosis again.
	LagContexts map[string]*diag.LagContextOut
	// Summary is the line of the block, for an ok cluster; an unreachable one keeps that of its last reading, without the
	// lags in resorption nor the leaders away. SummaryAt is the date of that reading (Unix ms), 0 when there is none
	// (never read since Koncierge started), and Logical what it held without the internal topics, kept the same way.
	Summary   FleetSummary
	SummaryAt int64
	Logical   *FleetLogical
	// Levels is the level of every object of the cluster, computed once per cycle with the problems (diag.LevelsOf); nil
	// before the first reading of the topology. Not serialized: the views read it (levelsOf).
	Levels *diag.Levels `json:"-"`
	// Level is the level of the cluster itself (clusterLevel), computed once per cycle with Levels.
	Level diag.Level `json:"-"`
	// LastContact is the date of the last capture that read the cluster, Unix ms; 0 when there is none.
	LastContact int64
	// AttemptAt and Error are the last reading of the topology and why it failed, when it did.
	AttemptAt int64
	Error     string
}

// fleetNow is the memo of the cluster; nil before the first pass.
func (c *Cluster) fleetNow() *fleetMemo { return c.fleet.Load() }

// FleetState is the state the home screen gives the cluster now: a cluster that did not start is failed, one without
// memo is being read.
func (c *Cluster) FleetState() string {
	if c.err != nil {
		return StateFailed
	}
	if m := c.fleetNow(); m != nil {
		return m.State
	}
	return StateReading
}

// healthNow is what the collection could not do, or what a test says it could not.
func (c *Cluster) healthNow() collector.Health {
	if c.health != nil {
		return c.health()
	}
	return c.coll.Health()
}

// fleetStateOf says what a reading is: hasData tells whether the history holds a capture. A reading that has never
// ended (no attempt of the topology) is being read; a topology that failed is unreachable when there is data to
// show of it, never joined when there is none; the rest is ok, partial when the offsets or a part of the topology did
// not come.
func fleetStateOf(hl collector.Health, topo *source.Topology, hasData bool) (state string, partial bool) {
	switch {
	case hl.ClusterChanged != nil, !hl.LastTopologyOK && hl.LastTopologyAt != 0:
		if hasData {
			return StateUnreachable, false
		}
		return StateNever, false
	case hl.LastTopologyAt == 0, topo == nil:
		return StateReading, false
	}
	partial = hl.PartialErrors > 0 || len(hl.OffsetsErrors) > 0 || len(topo.Errors) > 0 || hl.ReadingIncomplete != nil ||
		(!hl.LastOffsetsOK && hl.LastOffsetsAt != 0)
	return StateOK, partial
}

// classOf says what a problem counts as at the instant now (Unix ms). Only a deadline that is still to come takes a
// problem out of the counts, and only when every object of the problem has one: a certificate that has ended, a group
// that the retention has already caught, a disk that is full now stay problems, counted. A reassignment is an operation.
func classOf(is diag.Issue, now int64) string {
	if is.Kind == diag.KindReassignment {
		return ClassOperation
	}
	var future func(diag.Item) bool
	switch is.Kind {
	case diag.KindCertExpiring:
		future = func(i diag.Item) bool { return !i.Expired && i.NotAfter > now }
	case diag.KindRetentionRisk:
		future = func(i diag.Item) bool { return i.Overrun == 0 && i.Next != nil && i.Next.At > now }
	case diag.KindDiskSaturation, diag.KindHostDiskSaturation:
		future = func(i diag.Item) bool { return i.Value > 0 }
	default:
		return ClassProblem
	}
	if len(is.Items) > 0 && !slices.ContainsFunc(is.Items, func(i diag.Item) bool { return !future(i) }) {
		return ClassRisk
	}
	return ClassProblem
}

// classify gives the problems their class and counts them.
func classify(items []diag.Issue, now int64) ([]FleetIssue, FleetCounts) {
	out := make([]FleetIssue, 0, len(items))
	var n FleetCounts
	for _, is := range items {
		fi := FleetIssue{Issue: is, Class: classOf(is, now)}
		out = append(out, fi)
		switch fi.Class {
		case ClassRisk:
			n.Upcoming++
		case ClassProblem:
			switch is.Severity {
			case diag.Severe:
				n.Severe++
			case diag.Warn:
				n.Warn++
			default:
				n.Info++
			}
		}
	}
	return out, n
}

// remember keeps what the pass of the alerts found, for the home screen: the problems, their classes, counts and
// summary when the cluster was read, the state in any case. The only reading it makes is the last capture of the
// history. in is the input of the diagnosis, nil before the first reading of the topology.
func (c *Cluster) remember(ctx context.Context, items []diag.Issue, in *diag.Input) {
	hl := c.healthNow()
	topo := c.coll.Latest().Topology
	m := &fleetMemo{At: c.clk.Now().UnixMilli(), AttemptAt: hl.LastTopologyAt, Error: hl.TopologyError}
	if c.hist != nil {
		if last, err := c.hist.LastReadCapture(ctx); err == nil && last != nil {
			m.LastContact = last.TS
			m.Totals = source.Counts{Brokers: last.Brokers, Topics: last.Topics, Partitions: last.Partitions, Replicas: last.Replicas,
				Offline: last.Offline, UnderReplicated: last.UnderReplicated, UnderMinISR: last.UnderMinISR, Groups: last.Groups}
		}
	}
	m.State, m.Partial = fleetStateOf(hl, topo, m.LastContact != 0 || topo != nil)
	if m.State == StateOK {
		m.Issues, m.Counts = classify(items, m.At)
		m.Totals = topo.Counts()
		m.Summary = c.summarize(topo, in)
		m.SummaryAt, m.Logical = m.At, logicalOf(topo, c.declaredTopics())
		if in != nil {
			// Copies: the items of the pass are also those that the alerts read.
			for i := range m.Issues {
				m.Issues[i].Items = diag.Measured(m.Issues[i].Issue, *in, m.At)
			}
			m.LagContexts = c.lagContextsOf(items, *in)
			lv := diag.LevelsOf(*in, items, diag.GroupStates(*in))
			m.Levels = &lv
			m.Judged = c.judged(ctx, *in)
			m.Worst = worstDisks(in.Topology, c.coll.Agents())
		}
		m.Summary.LeadersOff = leadersOffOf(m.Issues, m.Totals.Partitions)
		m.Operations = c.operationsOf(ctx, topo)
		if in != nil {
			c.remedies.Store(&remedySet{At: m.At, Items: buildRemediesWith(m.Issues, *in, m.At, c.principal(), c.rates24(ctx, *in, m.At), c.declaredTopics())})
		}
	}
	if prev := c.fleetNow(); m.State == StateUnreachable && prev != nil && prev.SummaryAt != 0 {
		m.Summary, m.SummaryAt, m.Logical = prev.Summary, prev.SummaryAt, prev.Logical
		m.Summary.Resorbing, m.Summary.LeadersOff = nil, 0
	}
	if m.State != StateOK { // the declared operation is the engine's alone: a cluster out of reach still has it
		m.Operations = c.withDeclared(m.Operations)
	}
	m.Level = clusterLevel(m.State, m.Issues)
	c.fleet.Store(m)
	c.syncIntervals(ctx, m.State, m.Issues, m.At)
}

// FleetLogical are the topics of a cluster that are not internal, and their partitions.
type FleetLogical struct {
	Topics int `json:"topics"`
	// Technical counts, among Topics, those of Kafka Streams, Connect and the like (diag.Technical).
	Technical  int `json:"technical"`
	Partitions int `json:"partitions"`
}

func logicalOf(t *source.Topology, declared map[string]string) *FleetLogical {
	l := &FleetLogical{}
	for _, tp := range t.Topics {
		if !tp.Internal {
			l.Topics++
			if diag.Technical(&tp, declared) {
				l.Technical++
			}
			l.Partitions += len(tp.Partitions)
		}
	}
	return l
}

// NamedMeasure is the figure of one object of a problem.
type NamedMeasure struct {
	Name string `json:"name"`
	diag.Measure
}

// measuresOf gives the figures of the objects of the problem behind an alert, worst first, as the last pass of the
// alerts measured them; none when the problem is not there any more or has no figure.
func (c *Cluster) measuresOf(alertID string) []NamedMeasure {
	m := c.fleetNow()
	if m == nil {
		return nil
	}
	var out []NamedMeasure
	for _, is := range m.Issues {
		if is.ID != alertID {
			continue
		}
		for _, it := range is.Items {
			if it.Measure != nil {
				out = append(out, NamedMeasure{Name: it.Name, Measure: *it.Measure})
			}
		}
	}
	// The objects come in the order of the problem, which is not always that of the figure: sorted before any cut.
	slices.SortStableFunc(out, func(a, b NamedMeasure) int { return diag.CompareMeasures(a.Measure, b.Measure) })
	return out
}

// FillFleet makes the pass of the alerts on every cluster now, which fills the memo of the home screen: what the loop does
// every 30 s, for whoever cannot wait for it (a test, a first look).
func (r *Registry) FillFleet(ctx context.Context) {
	for _, c := range r.list {
		if c.coll != nil {
			_, _, _ = c.liveIssues(ctx)
		}
	}
}
