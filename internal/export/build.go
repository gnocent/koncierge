package export

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// Input is one reading of a cluster, as the screens have it: the figures of the
// frame are the ones the API gives, computed the same way.
type Input struct {
	Cluster string
	Name    string
	// Snapshot is the latest reading; its Topology is required.
	Snapshot collector.Snapshot
	// Lags are the positions of the groups by topic, with no rate for a group
	// without members, and Rates what each topic produces: the live aggregates.
	Lags  []diag.GroupLag
	Rates map[string]float64
	// Known are the brokers ever seen, to name those that were lost.
	Known map[int32]source.Broker
	// Issues are the problems open.
	Issues []diag.Issue
	// Agents are the agents of metrics of the brokers and of the hosts, as the collection
	// last read them: the zero value is a cluster that reads none.
	Agents collector.Agents
}

// Build makes the frame of a cluster in one pass over its partitions and two
// over the commits of its groups (the first adds up their lag, the second keeps
// the positions the cap has room for), whatever the size of the cluster: it
// reads nothing from the stored series.
func Build(in Input, maxSeries int) Frame {
	topo, snap := in.Snapshot.Topology, &in.Snapshot
	f := Frame{Cluster: in.Cluster, Name: in.Name, KafkaID: topo.ClusterID}
	at := topo.At
	if o := snap.Offsets; o != nil {
		at = max(at, o.At)
	}
	f.At = time.UnixMilli(at).UTC()
	c := NewCap(maxSeries)
	c.Account(LevelCluster, 1, 1)

	brokers, topics, partitions := walkTopics(in, &f)
	groups, pairs := groupsAndPairs(in)
	walk := commitsOf(snap, topo.Groups, groups)
	f.Problems = problemsOf(in.Issues, &f.Totals)
	f.Failing = collectionFails(f.Problems)
	f.Totals.Groups = len(topo.Groups)

	f.Brokers = choose(c, LevelBroker, brokers, one[Broker], func(a, b *Broker) int {
		return cmp.Or(-compareBool(a.Online, b.Online), cmp.Compare(a.ID, b.ID))
	})
	// A series is a document of Elastic: one for a broker, and for a host one for its CPU,
	// one for its memory, and one for each of its file systems, disks and interfaces.
	f.BrokerMetrics = choose(c, LevelBrokerMetrics, brokerMetricsOf(in, f.Brokers), one[BrokerMetrics],
		func(a, b *BrokerMetrics) int { return cmp.Compare(a.Broker, b.Broker) })
	f.HostMetrics = choose(c, LevelHostMetrics, hostMetricsOf(in), (*HostMetrics).series,
		func(a, b *HostMetrics) int { return cmp.Compare(a.Host, b.Host) })
	f.Topics = choose(c, LevelTopic, topics, one[Topic], func(a, b *Topic) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Name, b.Name))
	})
	f.Groups = choose(c, LevelGroup, groups, one[Group], func(a, b *Group) int {
		return cmp.Or(cmp.Compare(b.Lag, a.Lag), cmp.Compare(a.ID, b.ID))
	})
	f.Pairs = choose(c, LevelPair, pairs, one[Pair], func(a, b *Pair) int {
		return cmp.Or(cmp.Compare(b.Lag, a.Lag), cmp.Compare(a.Group, b.Group), cmp.Compare(a.Topic, b.Topic))
	})
	// A partition has a series for each replica: the target keeps a document each.
	f.Partitions = choose(c, LevelPartition, partitions, func(p *Partition) int { return max(len(p.Replicas), 1) }, func(a, b *Partition) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.ID, b.ID))
	})
	f.Positions = walk.take(c)
	f.Series, f.Dropped, f.Cut = c.Used(), c.Dropped(), c.Cut()
	return f
}

// agentAddress is host:port of an address that the collection read, without scheme or path.
func agentAddress(addr string) string {
	addr = strings.TrimPrefix(strings.TrimPrefix(addr, "http://"), "https://")
	host, _, _ := strings.Cut(addr, "/")
	return host
}

// brokerMetricsOf lists what the agents of the brokers last said. An agent that is silent
// now has nothing in the frame: its values are old, and the problem says so.
func brokerMetricsOf(in Input, brokers []Broker) []BrokerMetrics {
	byID := make(map[int32]*Broker, len(brokers))
	for i := range brokers {
		byID[brokers[i].ID] = &brokers[i]
	}
	var out []BrokerMetrics
	for _, a := range in.Agents.Brokers {
		id, err := strconv.Atoi(a.Name)
		if err != nil || !a.OK || len(a.Values) == 0 {
			continue
		}
		m := BrokerMetrics{Broker: int32(id), Agent: agentAddress(a.Address), Values: a.Values}
		if b := byID[m.Broker]; b != nil {
			m.Rack, m.Host, m.Port = b.Rack, b.Host, b.Port
		}
		out = append(out, m)
	}
	return out
}

// hostMetricsOf lists what the agents of the hosts last said.
func hostMetricsOf(in Input) []HostMetrics {
	var out []HostMetrics
	for _, a := range in.Agents.Hosts {
		if !a.OK || len(a.Values) == 0 {
			continue
		}
		out = append(out, HostMetrics{Host: a.Name, Brokers: a.Brokers, Agent: agentAddress(a.Address), Values: a.Values})
	}
	return out
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// walkTopics passes once over the partitions: the brokers with what they hold,
// the topics and the partitions with their sizes, offsets and rates.
func walkTopics(in Input, f *Frame) (brokers []Broker, topics []Topic, partitions []Partition) {
	topo, snap := in.Snapshot.Topology, &in.Snapshot
	// What the replicas hold, as the API sums them: by topic and by partition.
	topicBytes := make(map[string]int64, len(topo.Topics))
	partBytes := make(map[source.PartitionRef]int64, len(topo.ReplicaSizes)/2+1)
	for i := range topo.ReplicaSizes {
		rs := &topo.ReplicaSizes[i]
		topicBytes[rs.Topic] += rs.Size
		partBytes[source.PartitionRef{Topic: rs.Topic, Partition: rs.Partition}] += rs.Size
	}

	brokers = make([]Broker, 0, len(topo.Brokers))
	index := make(map[int32]int, len(topo.Brokers))
	for _, b := range topo.Brokers {
		index[b.ID] = len(brokers)
		brokers = append(brokers, Broker{ID: b.ID, Rack: b.Rack, Host: b.Host, Port: b.Port, Online: true, DiskUsed: Unknown, DiskTotal: Unknown})
	}
	// A broker that a replica names, and that is not listed, is lost; so is a voter that the
	// history has seen as a broker, or that the quorum shows out of reach. A voter that fetches
	// and was never seen is a dedicated controller, no broker; one that is out of reach is the
	// problem controller_lost, no lost broker (diag.SilentControllers).
	broker := func(id int32) *Broker {
		i, ok := index[id]
		if !ok {
			b := Broker{ID: id, DiskUsed: Unknown, DiskTotal: Unknown}
			if k, known := in.Known[id]; known {
				b.Rack, b.Host, b.Port = k.Rack, k.Host, k.Port
			}
			i = len(brokers)
			index[id] = i
			brokers = append(brokers, b)
		}
		return &brokers[i]
	}

	count := 0
	for i := range topo.Topics {
		count += len(topo.Topics[i].Partitions)
	}
	topics = make([]Topic, 0, len(topo.Topics))
	partitions = make([]Partition, 0, count)
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		t := Topic{Name: tp.Name, Partitions: len(tp.Partitions), Bytes: topicBytes[tp.Name], Rate: Unknown}
		var ends, starts map[int32]int64
		if o := snap.Offsets; o != nil {
			ends, starts = o.End[tp.Name], o.Start[tp.Name]
		}
		var rate float64
		rated := false
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			for _, r := range p.Replicas {
				b := broker(r)
				b.Partitions++
				if r == p.Leader {
					b.Leaders++
				}
			}
			if p.Leader >= 0 && len(p.ISR) < len(p.Replicas) {
				t.UnderReplicated++
			}
			part := Partition{Topic: tp.Name, ID: p.ID, Leader: p.Leader, Replicas: p.Replicas, ISR: p.ISR,
				Bytes:        partBytes[source.PartitionRef{Topic: tp.Name, Partition: p.ID}],
				ReplicaBytes: replicaBytes(topo.ReplicaSizes, tp.Name, p.ID, p.Replicas),
				Newest:       Unknown, Oldest: Unknown, Rate: Unknown}
			if e, ok := ends[p.ID]; ok {
				part.Newest = e
			}
			if s, ok := starts[p.ID]; ok {
				part.Oldest = s
			}
			if r, ok := snap.Rate(tp.Name, p.ID); ok {
				part.Rate = r
				rate += r
				rated = true
			}
			partitions = append(partitions, part)
		}
		// A topic with no partition rated yet takes the speed of its end offsets.
		if r, ok := in.Rates[tp.Name]; !rated && ok {
			rate, rated = r, true
		}
		if rated {
			t.Rate = rate
		}
		topics = append(topics, t)
	}
	if q := topo.Quorum; q != nil {
		// A dedicated controller that is out of reach is controller_lost, no lost broker.
		ctl := diag.SilentControllers(q, in.Known, func(id int32) bool { _, ok := index[id]; return ok })
		for _, v := range q.Voters {
			if _, seen := in.Known[v]; (seen || q.Silent(v)) && !slices.Contains(ctl, v) {
				broker(v)
			}
		}
	}
	// An isolated broker (problem broker_fenced) is out of the listing and answers: it is no lost broker,
	// and is told by its problem. It stays in the list of brokers, not online, like a lost one.
	fenced := 0
	for _, f := range topo.Fenced {
		if b := broker(f.ID); !b.Online {
			fenced++
			if b.Host == "" {
				b.Rack, b.Host, b.Port = f.Rack, f.Host, f.Port
			}
		}
	}
	for _, d := range topo.LogDirs {
		// Total is -1 when the broker does not say; so is Usable.
		if i, ok := index[d.Broker]; ok && d.Total >= 0 && d.Usable >= 0 {
			brokers[i].DiskTotal = max(brokers[i].DiskTotal, 0) + d.Total
			brokers[i].DiskUsed = max(brokers[i].DiskUsed, 0) + d.Total - d.Usable
		}
	}
	slices.SortFunc(brokers, func(a, b Broker) int { return cmp.Compare(a.ID, b.ID) })
	f.Totals.BrokersOnline = len(topo.Brokers)
	f.Totals.BrokersLost = len(brokers) - len(topo.Brokers) - fenced
	f.Totals.Topics = len(topo.Topics)
	f.Totals.Partitions = count
	return brokers, topics, partitions
}

// replicaBytes gives what each replica of a partition holds, in the order of
// replicas, Unknown for one that its broker did not report, and nil when no
// replica size was read. sizes are sorted by topic, partition and broker, as the
// topology keeps them: a search in them costs no map on a cluster of 100,000
// partitions.
func replicaBytes(sizes []source.ReplicaSize, topic string, partition int32, replicas []int32) []int64 {
	if len(sizes) == 0 || len(replicas) == 0 {
		return nil
	}
	out := make([]int64, len(replicas))
	for i, broker := range replicas {
		out[i] = Unknown
		at, found := slices.BinarySearchFunc(sizes, source.ReplicaSize{Topic: topic, Partition: partition, Broker: broker}, func(a, b source.ReplicaSize) int {
			return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition), cmp.Compare(a.Broker, b.Broker))
		})
		if found {
			out[i] = sizes[at].Size
		}
	}
	return out
}

// groupsAndPairs turns the positions of the groups by topic into pairs, and
// adds them up for each group of the reading: what it reads, and how far behind
// its worst partition is. Lag of a group stays Unknown here, commitsOf sets it.
// A rate that could not be measured yet (a group seen once) is Unknown, not a
// group that reads nothing: a group is Unknown when none of its topics has a rate.
func groupsAndPairs(in Input) ([]Group, []Pair) {
	topo := in.Snapshot.Topology
	groups := make([]Group, len(topo.Groups))
	byID := make(map[string]int, len(topo.Groups))
	for i := range topo.Groups {
		g := &topo.Groups[i]
		groups[i] = Group{ID: g.Name, State: g.State, Members: len(g.Members), Lag: Unknown, Share: g.Type == "share"}
		byID[g.Name] = i
	}
	// Per group: no pair yet (the group reads nothing), pairs and no rate among them
	// (unknown), or a rate.
	const (
		noPair = iota
		unrated
		rated
	)
	reads := make([]uint8, len(groups))
	pairs := make([]Pair, len(in.Lags))
	for i := range in.Lags {
		l := &in.Lags[i]
		p := Pair{Group: l.Group, Topic: l.Topic, Lag: l.Lag, Read: l.Rate, Lost: l.Lost, Retention: l.Retention}
		if l.RateUnknown {
			p.Read = Unknown
		}
		if l.Behind != nil {
			p.Behind = &Behind{Lo: l.Behind.Lo, Hi: l.Behind.Hi, Open: l.Behind.Open}
			if p.Behind.Open {
				p.Behind.Hi = 0 // no end is known: the API does not serve one either (T5.10)
			}
		}
		if l.Unreadable != "" {
			p.Lag = Unknown // the lag of a share group that its broker did not give
		}
		if gi, ok := byID[l.Group]; ok {
			p.Share = groups[gi].Share
		}
		pairs[i] = p
		if gi, ok := byID[l.Group]; ok {
			g := &groups[gi]
			reads[gi] = max(reads[gi], unrated)
			if !l.RateUnknown {
				g.Read += l.Rate
				reads[gi] = rated
			}
			if l.Behind != nil {
				if g.Behind == nil {
					g.Behind = &Behind{}
				}
				g.Behind.Lo, g.Behind.Hi = max(g.Behind.Lo, l.Behind.Lo), max(g.Behind.Hi, l.Behind.Hi)
				g.Behind.Open = g.Behind.Open || l.Behind.Open
			}
		}
	}
	for i := range groups {
		if reads[i] == unrated {
			groups[i].Read = Unknown
		}
	}
	return groups, pairs
}

// commits is the walk over the positions of the groups on the partitions: the
// commit of each, against the end of its log.
type commits struct {
	snap   *collector.Snapshot
	groups []source.Group
	// total counts the positions.
	total int
}

// commitsOf adds up the lag of each group on all its partitions, as the groups
// list of the API does, and counts the positions. groups are those of the
// frame, in the order of the reading's.
func commitsOf(snap *collector.Snapshot, topoGroups []source.Group, groups []Group) *commits {
	cm := &commits{snap: snap, groups: topoGroups}
	if snap.Offsets == nil {
		return cm
	}
	// A group with no commit has no lag, which is not an unknown one.
	for i := range groups {
		groups[i].Lag = 0
	}
	cm.each(func(gi int, p Position) {
		cm.total++
		groups[gi].Lag += max(p.Lag, 0)
	})
	// A share group has no commit: its lag is the one its broker counts.
	for i := range topoGroups {
		if topoGroups[i].Type == "share" {
			groups[i].Lag = shareLag(snap.Offsets, topoGroups[i].Name)
		}
	}
	return cm
}

// shareLag adds up the lag of a share group on all its partitions, Unknown when its broker gave none
// of it or not all: a lag that was not read is not 0.
func shareLag(o *source.OffsetsSample, name string) int64 {
	sl, ok := o.Share[name]
	if !ok || sl.Unreadable != "" {
		return Unknown
	}
	var total int64
	for _, parts := range sl.Topics {
		for _, p := range parts {
			if p.Unreadable != "" {
				return Unknown
			}
			total += p.Lag
		}
	}
	return total
}

// each calls f with every position, and the index of its group.
func (cm *commits) each(f func(group int, p Position)) {
	o := cm.snap.Offsets
	for gi := range cm.groups {
		name := cm.groups[gi].Name
		for topic, parts := range o.Commits[name] {
			ends := o.End[topic]
			for partition, committed := range parts {
				lag := int64(Unknown)
				if end, ok := ends[partition]; ok {
					lag = max(end-committed, 0)
				}
				f(gi, Position{Group: name, Topic: topic, Partition: partition, Committed: committed, Lag: lag})
			}
		}
	}
}

// take keeps the positions that fit what the cap has left, the most behind
// first, with no list of them beyond that: the walk keeps the best as it goes.
func (cm *commits) take(c *Cap) []Position {
	room := c.Room()
	switch {
	case cm.total == 0:
		return nil
	case room == 0:
		c.Account(LevelPosition, 0, cm.total)
		return nil
	case cm.total <= room:
		out := make([]Position, 0, cm.total)
		cm.each(func(_ int, p Position) { out = append(out, p) })
		c.Account(LevelPosition, len(out), cm.total)
		return out
	}
	// The more behind one comes first; at the same lag, the smaller name does.
	best := newTopK(room, func(a, b *Position) bool {
		return cmp.Or(cmp.Compare(a.Lag, b.Lag), -cmp.Compare(a.Group, b.Group), -cmp.Compare(a.Topic, b.Topic), -cmp.Compare(a.Partition, b.Partition)) < 0
	})
	cm.each(func(_ int, p Position) { best.push(p) })
	c.Account(LevelPosition, len(best.heap), cm.total)
	return best.heap
}

// Unread makes the frame of a cluster that has never been read, such as one that
// cannot be reached from the start: the cluster level alone, with the problems
// that say why, and no count of its objects.
func Unread(cluster, name string, issues []diag.Issue) Frame {
	f := Frame{Cluster: cluster, Name: name, Series: 1, Light: true}
	f.Totals = Totals{BrokersOnline: Unknown, BrokersLost: Unknown, Topics: Unknown, Partitions: Unknown, Groups: Unknown}
	f.Problems = problemsOf(issues, &f.Totals)
	f.Failing = collectionFails(f.Problems)
	return f
}

// collectionFails says that a problem is the failure of the collection: the reading fails, or the address answers
// for another cluster than the one the history keeps (cluster_changed), whose last reading stays served, stale.
func collectionFails(problems []Problem) bool {
	return slices.ContainsFunc(problems, func(p Problem) bool {
		return p.Kind == diag.KindCollectionFailed || p.Kind == diag.KindClusterChanged
	})
}

// problemsOf lists the problems open and counts them by severity.
func problemsOf(issues []diag.Issue, totals *Totals) []Problem {
	out := make([]Problem, 0, len(issues))
	for i := range issues {
		is := &issues[i]
		p := Problem{ID: is.ID, Kind: is.Kind, Severity: is.Severity, Subject: is.Subject, Total: is.Total}
		if is.Since > 0 {
			p.Since = time.UnixMilli(is.Since).UTC()
		}
		out = append(out, p)
		switch is.Severity {
		case diag.Severe:
			totals.Severe++
		case diag.Warn:
			totals.Warn++
		case diag.Info:
			totals.Info++
		}
	}
	return out
}
