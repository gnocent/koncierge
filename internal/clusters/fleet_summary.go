package clusters

import (
	"cmp"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// resorbingFrom is the shortest catch-up that the home screen shows as a lag that is being absorbed: under a
// minute a lag is gone before it is read.
const resorbingFrom = 60_000 // ms

// FleetResorption is a group that lags and reads faster than its topics are written: its lag is absorbed in ETAMs.
// It is not a problem (no count, no next action), and no other absorption is measured.
type FleetResorption struct {
	Group string `json:"group"`
	Lag   int64  `json:"lag"`
	ETAMs int64  `json:"eta_ms"`
	// Topic, Read and Produced are the base of the figure (msg/s), as diag.CatchUp gives it.
	Topic    string   `json:"topic,omitempty"`
	Read     *float64 `json:"read,omitempty"`
	Produced *float64 `json:"produced,omitempty"`
}

// FleetStorage is the room of the log directories that answered, in bytes.
type FleetStorage struct {
	Used  int64 `json:"used"`
	Total int64 `json:"total"`
}

// FleetConnect is what the last reading of the Connect clusters said, from memory.
type FleetConnect struct {
	Clusters    int `json:"clusters"`
	Unread      int `json:"unread"`      // no reading attempted yet
	Unreachable int `json:"unreachable"` // the last attempt failed
	Connectors  int `json:"connectors"`
	Failed      int `json:"failed"` // connectors, or one of their tasks, in the state FAILED
}

// FleetSummary is what characterizes a cluster without recomputing it: the line of the block. Every figure is nil, or
// zero and left out, when the reading does not give it, and the screen says "—".
type FleetSummary struct {
	Racks int `json:"racks,omitempty"`
	// Produce and Read are the messages per second written into the topics that are not internal, and read by the
	// groups that someone reads (the unit of the overview); nil while the offsets were not read twice.
	Produce *float64      `json:"produce,omitempty"`
	Read    *float64      `json:"read,omitempty"`
	Storage *FleetStorage `json:"storage,omitempty"`
	// Replication is the replicas over the partitions, to one decimal.
	Replication float64 `json:"replication,omitempty"`
	// Version is metadata.version, which only a KRaft cluster has.
	Version string `json:"version,omitempty"`
	// LeadersOff is the share of the partitions of the cluster led away from their preferred replica, in percent with one
	// decimal, when the problem leaders_not_preferred stands (preferred.go); 0 and left out otherwise.
	LeadersOff float64 `json:"leaders_off,omitempty"`
	// Resorbing is, in the memo, every group that is being absorbed (the search reads them all); served, three at most
	// (served), and ResorbingMore says how many were left out.
	Resorbing     []FleetResorption `json:"resorbing,omitempty"`
	ResorbingMore int               `json:"resorbing_more,omitempty"`
	Connect       *FleetConnect     `json:"connect,omitempty"`
	// Registry is the last probe of the Schema Registry; nil when the cluster declares none.
	Registry *FleetRegistry `json:"registry,omitempty"`
}

// resorbingLines is how many groups in resorption a block shows, the others being counted ("+ N").
const resorbingLines = 3

// served is the summary as the routes give it: the groups in resorption cut to resorbingLines, the rest counted. The memo
// is shared and never changed: the cut makes a view of it.
func (s FleetSummary) served() FleetSummary {
	if n := len(s.Resorbing); n > resorbingLines {
		s.ResorbingMore = n - resorbingLines
		s.Resorbing = s.Resorbing[:resorbingLines:resorbingLines]
	}
	return s
}

// leadersOffOf is the share of the partitions led away from their preferred replica, in percent with one decimal: the
// partitions of the problem leaders_not_preferred over those of the cluster; 0 when there is no such problem.
func leadersOffOf(items []FleetIssue, partitions int) float64 {
	if partitions <= 0 {
		return 0
	}
	for _, fi := range items {
		if fi.Kind == diag.KindLeadersNotPreferred {
			return float64(fi.Counts.Partitions*1000/partitions) / 10
		}
	}
	return 0
}

// summarize reads the summary out of what the pass of the alerts already gathered. in is nil when the topology is not
// read yet.
func (c *Cluster) summarize(topo *source.Topology, in *diag.Input) FleetSummary {
	var s FleetSummary
	if topo != nil {
		racks := map[string]bool{}
		for _, b := range topo.Brokers {
			if b.Rack != "" {
				racks[b.Rack] = true
			}
		}
		s.Racks = len(racks)
		if n := topo.Counts(); n.Partitions > 0 {
			s.Replication = float64(n.Replicas*10/n.Partitions) / 10
		}
		if topo.Features != nil {
			s.Version = topo.Features.MetadataVersion
		}
		s.Storage = storageOf(topo.LogDirs)
	}
	if in != nil {
		s.Produce, s.Read = ratesOf(topo, in)
		s.Resorbing = resorbingOf(in)
	}
	s.Connect = c.connectOf()
	s.Registry = c.registryState()
	return s
}

// storageOf adds up the log directories that answered; nil when none did.
func storageOf(dirs []source.LogDir) *FleetStorage {
	var st FleetStorage
	for _, d := range dirs {
		if d.Err == "" && d.Total > 0 {
			st.Total += d.Total
			st.Used += max(0, d.Total-d.Usable)
		}
	}
	if st.Total == 0 {
		return nil
	}
	return &st
}

// ratesOf adds up what is written into the topics (not the internal ones) and what the groups read, in msg/s.
func ratesOf(topo *source.Topology, in *diag.Input) (produce, read *float64) {
	if len(in.Rates) == 0 {
		return nil, nil
	}
	var p, r float64
	for topic, rate := range in.Rates {
		if t := topo.Topic(topic); t == nil || !t.Internal {
			p += rate
		}
	}
	for _, l := range in.Lags {
		r += l.Rate
	}
	return &p, &r
}

// resorbingOf lists the groups whose catch-up gives a time of a minute or more, the longest first.
func resorbingOf(in *diag.Input) []FleetResorption {
	lag := map[string]int64{}
	for _, l := range in.Lags {
		lag[l.Group] += l.Lag
	}
	var out []FleetResorption
	for name, cu := range diag.GroupCatchUps(*in) {
		if cu.State == diag.CatchEta && cu.ETA >= resorbingFrom && lag[name] > 0 {
			out = append(out, FleetResorption{Group: name, Lag: lag[name], ETAMs: cu.ETA, Topic: cu.Topic, Read: cu.Read, Produced: cu.Produced})
		}
	}
	slices.SortFunc(out, func(a, b FleetResorption) int {
		return cmp.Or(cmp.Compare(b.ETAMs, a.ETAMs), cmp.Compare(a.Group, b.Group))
	})
	return out
}

// connectOf says what the Connect clusters last read; nil when the cluster declares none.
func (c *Cluster) connectOf() *FleetConnect {
	if len(c.connects) == 0 {
		return nil
	}
	fc := &FleetConnect{Clusters: len(c.connects)}
	for _, cc := range c.connects {
		rd := cc.snapshot()
		switch {
		case !rd.tried:
			fc.Unread++
		case rd.err != nil:
			fc.Unreachable++
		}
		fc.Connectors += len(rd.list)
		for _, cn := range rd.list {
			if cn.Failed() {
				fc.Failed++
			}
		}
	}
	return fc
}
