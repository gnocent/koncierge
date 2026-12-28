package clusters

import (
	"cmp"
	"math"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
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
	Produce *float64 `json:"produce,omitempty"`
	Read    *float64 `json:"read,omitempty"`
	// ReadPartial says that a group is not measured yet (a share group, one just seen): Read is a floor.
	ReadPartial bool          `json:"read_partial,omitempty"`
	Storage     *FleetStorage `json:"storage,omitempty"`
	// Replication is the replicas over the partitions of the topics that are not internal (those of `logical`), to the nearest tenth.
	Replication float64 `json:"replication,omitempty"`
	// Version is metadata.version, which only a KRaft cluster has.
	Version string `json:"version,omitempty"`
	// Kafka is the versions that the brokers in place run, as last read from each, the newest first ("3.9.1", or "3.9" when its fix
	// is not known): several during a rolling upgrade; nil when none was read.
	Kafka []string `json:"kafka,omitempty"`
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
			return math.Round(float64(fi.Counts.Partitions)*1000/float64(partitions)) / 10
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
		s.Replication = replicationOf(topo)
		if topo.Features != nil {
			s.Version = topo.Features.MetadataVersion
		}
		s.Storage = storageOf(topo)
		if c.coll != nil {
			s.Kafka = runBy(topo, c.coll.Releases())
		}
	}
	if in != nil {
		s.Produce, s.Read = ratesOf(topo, in)
		s.ReadPartial = readPartialOf(topo, in)
		s.Resorbing = resorbingOf(in)
	}
	s.Connect = c.connectOf()
	s.Registry = c.registryState()
	return s
}

// runBy is the versions of the brokers of the topology, each once, the newest first; nil when none was read.
func runBy(topo *source.Topology, rels []store.BrokerRelease) []string {
	in := make(map[int32]bool, len(topo.Brokers))
	for _, b := range topo.Brokers {
		in[b.ID] = true
	}
	var read []string
	for _, r := range rels {
		if v := cmp.Or(r.Patch, r.Line); in[r.Broker] && v != "" {
			read = append(read, v)
		}
	}
	return distinctVersions(read)
}

// replicationOf is the replicas over the partitions of the topics that are not internal: the partitions that the block shows
// beside it (logicalOf), to one decimal; 0 without any.
func replicationOf(topo *source.Topology) float64 {
	partitions, replicas := 0, 0
	for _, tp := range topo.Topics {
		if tp.Internal {
			continue
		}
		for _, p := range tp.Partitions {
			partitions++
			replicas += len(p.Replicas)
		}
	}
	if partitions == 0 {
		return 0
	}
	return math.Round(float64(replicas)*10/float64(partitions)) / 10
}

// storageOf adds up what the brokers say of their log directories, by the one reading of it (DiskBytes: two directories on
// one disk count once); nil when none answered.
func storageOf(topo *source.Topology) *FleetStorage {
	var st FleetStorage
	seen := map[int32]bool{}
	for _, d := range topo.LogDirs {
		if !seen[d.Broker] {
			seen[d.Broker] = true
			used, total, _ := topo.DiskBytes(d.Broker)
			st.Used, st.Total = st.Used+used, st.Total+total
		}
	}
	if st.Total == 0 {
		return nil
	}
	return &st
}

// ratesOf adds up what is written into the topics and what the groups read of them (not the internal ones), in msg/s. A side
// that nothing measures is nil: a zero would say that nothing goes through.
func ratesOf(topo *source.Topology, in *diag.Input) (produce, read *float64) {
	var p, r float64
	written := false
	for topic, rate := range in.Rates {
		if countedTopic(topo, in, topic) {
			p += rate
			written = written || !in.RateUnknown[topic]
		}
	}
	if !written {
		return nil, nil
	}
	pairs, measured := 0, 0
	for _, l := range in.Lags {
		// The internal topics are out of both sides: what is read of them is not what is written into the others.
		if !countedPair(topo, in, l) {
			continue
		}
		r += l.Rate
		pairs++
		if !l.RateUnknown {
			measured++
		}
	}
	if in.Lags == nil || pairs > 0 && measured == 0 {
		return &p, nil
	}
	return &p, &r
}

// countedTopic and countedPair leave out of the rates the internal topics and, at a date, what was no longer there: the
// points read cover the hour before it.
func countedTopic(topo *source.Topology, in *diag.Input, topic string) bool {
	if t := topo.Topic(topic); t != nil {
		return !t.Internal
	}
	return !in.Past
}

func countedPair(topo *source.Topology, in *diag.Input, l diag.GroupLag) bool {
	return countedTopic(topo, in, l.Topic) && (!in.Past || topo.Group(l.Group) != nil)
}

// producePartialOf says that a topic is not measured, so that the produce of ratesOf is a floor.
func producePartialOf(topo *source.Topology, in *diag.Input) bool {
	for topic := range in.RateUnknown {
		if countedTopic(topo, in, topic) {
			return true
		}
	}
	return false
}

// readPartialOf says that a group that reads a topic that is not internal is not measured, so that the read of ratesOf is a floor.
func readPartialOf(topo *source.Topology, in *diag.Input) bool {
	for _, l := range in.Lags {
		if l.RateUnknown && countedPair(topo, in, l) {
			return true
		}
	}
	return false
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
			read, produced := cu.OfTopic()
			out = append(out, FleetResorption{Group: name, Lag: lag[name], ETAMs: cu.ETA, Topic: cu.Topic, Read: read, Produced: produced})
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
