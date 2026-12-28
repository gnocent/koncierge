package sim

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/source"
)

// errNoBroker is what a reading gets once every broker is down.
var errNoBroker = errors.New("sim: no broker available")

var errCut = errors.New("sim: no answer from the cluster")

// ClusterID gives the id of the cluster, as a broker that is up tells it.
func (c *Cluster) ClusterID(ctx context.Context) (string, error) {
	if _, err := c.readTime(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.anyUp() {
		return "", errNoBroker
	}
	return c.id, nil
}

// Topology reads the structure as Kafka reports it: a broker that is down
// is absent from Brokers and only seen through Errors and its LogDirs entry.
// The first reading after the loss of a coordinator misses its groups and
// says so in GroupsIncomplete; the next one finds them on a live broker.
// Every call builds a new reading, except the config maps, shared read-only.
func (c *Cluster) Topology(ctx context.Context) (*source.Topology, error) {
	now, err := c.readTime(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.anyUp() {
		return nil, errNoBroker
	}
	t := &source.Topology{At: now.UnixMilli(), ClusterID: c.id, Quorum: c.quorum(now.UnixMilli()), Mute: slices.Clone(c.mute), Features: c.features}
	c.readQuorumLost(t)
	t.Config = source.ConfigState{At: t.At, EveryMs: 30_000, AdviceMs: 30_000}
	up := make([]bool, len(c.rackOf))
	t.Brokers = make([]source.Broker, 0, len(c.brokers))
	for _, b := range c.brokers {
		up[b.id] = b.up
		if b.up {
			t.Brokers = append(t.Brokers, source.Broker{ID: b.id, Host: b.host, Port: b.port, Rack: b.rack, Config: b.config, Settings: b.settings(false)})
		} else {
			t.Errors = append(t.Errors, source.BrokerDown(int32(b.id), b.host, int32(b.port)))
		}
	}
	dirUsed := make([][2]int64, len(c.rackOf))
	c.readTopics(t, up, dirUsed, now)
	c.readELR(t)
	c.readFenced(t)
	c.readGroups(t)
	t.LogDirs = make([]source.LogDir, 0, len(c.brokers))
	full := c.fullBrokers()
	for _, b := range c.brokers {
		t.LogDirs = append(t.LogDirs, logDirsOf(b, full[b.id], dirUsed[b.id])...)
	}
	t.LogDirsAt = now.UnixMilli()
	t.LogDirsEvery = simSizesEvery.Milliseconds() // read at every capture
	t.Sort()
	return t, nil
}

// simSizesEvery is the period of the captures of the simulated cluster, so how often its sizes are read.
const simSizesEvery = 30 * time.Second

// readTime applies what is due and gives the time of a reading; called
// from a script step, it applies nothing and gives the step's time, as sync.
func (c *Cluster) readTime(ctx context.Context) (time.Time, error) {
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	c.mu.Lock()
	step := c.override
	c.mu.Unlock()
	if !step.IsZero() {
		return step, nil
	}
	now := c.clk.Now().UTC()
	c.catchUp(now)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cut {
		return time.Time{}, errCut
	}
	return now, nil
}

func (c *Cluster) anyUp() bool {
	return slices.ContainsFunc(c.brokers, func(b *broker) bool { return b.up })
}

// quorum is the quorum read at the date at (ms): a voter that is up and is not the leader has
// just fetched, as a real follower does every second; a voter that is down has no date.
func (c *Cluster) quorum(at int64) *source.Quorum {
	q := &source.Quorum{LeaderID: c.qLeader, LeaderEpoch: c.qEpoch, Voters: slices.Clone(c.voters)}
	for _, v := range c.voters {
		if v != c.qLeader && c.voterUp(v) {
			if q.LastFetch == nil {
				q.LastFetch = map[int32]int64{}
			}
			q.LastFetch[v] = at
		}
	}
	c.fetchesOfRuns(q, at)
	for _, b := range c.brokers {
		if b.up && !slices.Contains(c.voters, b.id) {
			q.Observers = append(q.Observers, b.id)
		}
	}
	// The observers fetch too: with controllers that do not answer, the date of their fetch is
	// what shows it, even when the leader is the only voter left.
	if len(c.ctlDown) > 0 && len(q.Observers) > 0 {
		q.Newest = at
	}
	return q
}

// readTopics fills Topics and ReplicaSizes and adds the bytes of the replicas
// to dirUsed by broker and log directory (logdir.go): a replica of a directory that has failed is offline, and is not
// read. Every partition and replica list is cut from a single allocation,
// so that 100,000 partitions cost a few allocations and not a few hundred
// thousand.
func (c *Cluster) readTopics(t *source.Topology, up []bool, dirUsed [][2]int64, now time.Time) {
	nparts, nreplicas := 0, 0
	for _, tp := range c.topics {
		nparts += len(tp.parts)
		for i := range tp.parts {
			nreplicas += len(tp.parts[i].replicas)
		}
	}
	t.Topics = make([]source.Topic, len(c.topics))
	t.ReplicaSizes = make([]source.ReplicaSize, 0, nreplicas)
	parts := make([]source.Partition, nparts)
	ids := make([]int32, 0, 3*nreplicas) // replicas, ISR and offline, at most
	take := func(from int) []int32 { return ids[from:len(ids):len(ids)] }
	var sorted []int32
	twoDirs := c.brokers[0].dir2 != "" // all or none: Spec.SecondLogDir
	next := 0
	for ti, tp := range c.topics {
		first := next
		for i := range tp.parts {
			p := &tp.parts[i]
			out := &parts[next]
			next++
			out.ID, out.Leader, out.LeaderEpoch = p.id, p.leader, p.epoch
			from := len(ids)
			ids = append(ids, p.replicas...)
			out.Replicas = take(from)
			from = len(ids)
			ids = append(ids, p.isr...)
			out.ISR = take(from)
			from = len(ids)
			dir := 0
			if twoDirs {
				dir = dirOf(tp.name, p.id)
			}
			for _, r := range p.replicas {
				if !up[r] || c.dirOff(r, dir) {
					ids = append(ids, r)
				}
			}
			if len(ids) > from {
				out.Offline = take(from)
			}
			if p.move != nil {
				for _, r := range p.move.target {
					if !slices.Contains(p.isr, r) {
						out.Adding = append(out.Adding, r)
					}
				}
				for _, r := range p.replicas {
					if !slices.Contains(p.move.target, r) {
						out.Removing = append(out.Removing, r)
					}
				}
			}
			full := tp.sizeAt(p, now)
			sorted = append(sorted[:0], p.replicas...)
			slices.Sort(sorted)
			for _, r := range sorted {
				if up[r] && !c.dirOff(r, dir) {
					size := p.replicaSize(r, full, now)
					dirUsed[r][dir] += size
					rs := source.ReplicaSize{Topic: tp.name, Partition: p.id, Broker: r, Size: size}
					if twoDirs {
						rs.Dir = c.byID[r].dirAt(dir)
					}
					t.ReplicaSizes = append(t.ReplicaSizes, rs)
				}
			}
		}
		topic := source.Topic{
			Name: tp.name, ID: tp.id, Internal: tp.internal, Config: tp.config, MinISR: tp.minISR,
			Partitions: parts[first:next:next],
			// The limits in force, as a real reading gives them: -1 for none. RetentionMs is left unread, as it always was: the screens that
			// need it take it from the configuration (retention.go, effectiveRetentionOf).
			RetentionBytes: tp.retentionBytes(), SegmentBytes: tp.segBytes, MaxMessageBytes: tp.maxMessageBytes(),
			TimestampType: cmp.Or(tp.config["message.timestamp.type"], "CreateTime"),
			CleanupPolicy: cmp.Or(tp.config["cleanup.policy"], "delete"),
		}
		// A topic with a partition that says its largest timestamp (newest.go) is read in full: the diagnosis of a message dated in the
		// future (K-2) needs the retention.
		if c.resolveRetention || slices.ContainsFunc(tp.parts, func(p partition) bool { return p.newest != nil }) {
			topic.RetentionMs, topic.RetentionRead = simRetentionMs(tp.config), true
		}
		if tp.undescribable {
			topic = source.Topic{Name: tp.name, Internal: tp.internal, Err: "undescribable", Undescribable: true}
		}
		t.Topics[ti] = topic
	}
}

// readGroups fills Groups. A group whose coordinator is down is missed by
// this reading and moved to the next live broker, where the next one finds it.
func (c *Cluster) readGroups(t *source.Topology) {
	t.Groups = make([]source.Group, 0, len(c.groups))
	refused := 0
	for _, g := range c.groups {
		if c.offsetsLeaderLost(g) { // its partition has no leader alive: not listed, and no coordinator failed to answer
			continue
		}
		c.followOffsetsLeader(g)
		coord := c.brokers[g.coord]
		if !coord.up {
			t.GroupsIncomplete = true
			c.moveCoordinator(g)
			continue
		}
		out := source.Group{Name: g.name, State: "Empty", Type: "classic", ProtocolType: "consumer", Coordinator: coord.id}
		if g.manual {
			out.ProtocolType = "" // all that Kafka keeps of a consumer that only commits
		} else if g.behaviour != Stopped {
			out.State, out.Protocol, out.Members = "Stable", g.protocol, c.members(g)
		}
		g.rebal.describe(&out, c.now())
		c.describeType(g, &out)
		if g.state != "" {
			out.State = g.state
		}
		if c.refused[g.name] {
			// Listed, but not described: the account lacks the right on it.
			out.Undescribed, out.ProtocolType, out.Protocol, out.Members = true, "", "", nil
			refused++
		}
		t.Groups = append(t.Groups, out)
	}
	if refused > 0 {
		t.Errors = append(t.Errors, fmt.Sprintf("members: %d refused: %v", refused, RefusedGroup))
	}
}

// moveCoordinator gives g to the leader of its partition of __consumer_offsets, else to the next live broker; one exists during a reading.
func (c *Cluster) moveCoordinator(g *group) {
	if i := c.leaderOfOffsets(g); i >= 0 { // the new leader of its partition of __consumer_offsets
		g.coord = i
		return
	}
	for k := 1; k < len(c.brokers); k++ {
		if i := (g.coord + k) % len(c.brokers); c.brokers[i].up {
			g.coord = i
			return
		}
	}
}

// members deals the partitions of g over its members (rankOf), which
// declare their racks in turn, from a rack of their own for each group.
func (c *Cluster) members(g *group) []source.Member {
	out := make([]source.Member, g.members)
	for i, id := range g.memberIDs {
		k := i
		if g.rackPerHost {
			k = g.machineOf(i) % max(1, g.hosts)
		}
		rack := c.racks[(g.rackBase+k)%len(c.racks)]
		inst := ""
		if i < len(g.instances) {
			inst = g.instances[i]
		}
		out[i] = source.Member{ID: id, InstanceID: inst, ClientID: g.clientIDOf(i, c.now()), ClientHost: g.hostOf(g.machineOf(i)), Rack: rack, Assigned: map[string][]int32{}}
	}
	k := 0
	for _, name := range g.topics {
		if g.idle[name] {
			continue
		}
		tp := c.byName[name]
		for i := range tp.parts {
			assigned := out[rankOf(g.ranged, k, i, len(tp.parts), g.members)].Assigned
			assigned[name] = append(assigned[name], tp.parts[i].id)
			k++
		}
	}
	return out
}

// Offsets reads the end and start offsets of topics and the commits of
// groups; nil means all of them, unknown names are skipped. A partition
// without a leader has neither, reported by one line in Errors whatever
// their number; a group whose coordinator is down is in GroupErrors.
func (c *Cluster) Offsets(ctx context.Context, topics []string, groups []string) (*source.OffsetsSample, error) {
	now, err := c.readTime(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.anyUp() {
		return nil, errNoBroker
	}
	selTopics := c.topics
	if topics != nil {
		selTopics = make([]*topic, 0, len(topics))
		for _, name := range topics {
			if tp := c.byName[name]; tp != nil {
				selTopics = append(selTopics, tp)
			}
		}
	}
	s := &source.OffsetsSample{
		At:      now.UnixMilli(),
		End:     make(map[string]map[int32]int64, len(selTopics)),
		Start:   make(map[string]map[int32]int64, len(selTopics)),
		Commits: map[string]map[string]map[int32]int64{},
		Mute:    slices.Clone(c.mute),
	}
	offline := 0
	for _, tp := range selTopics {
		end := make(map[int32]int64, len(tp.parts))
		start := make(map[int32]int64, len(tp.parts))
		for i := range tp.parts {
			p := &tp.parts[i]
			if p.leader < 0 {
				offline++
				continue
			}
			end[p.id], start[p.id] = p.endAt(now), tp.startAt(p, now)
		}
		s.End[tp.name], s.Start[tp.name] = end, start
	}
	if offline > 0 {
		s.Errors = append(s.Errors, fmt.Sprintf("%d partitions without a leader", offline))
	}
	selGroups := c.groups
	if groups != nil {
		selGroups = make([]*group, 0, len(groups))
		for _, name := range groups {
			if g := c.byGroup[name]; g != nil {
				selGroups = append(selGroups, g)
			}
		}
	}
	for _, g := range selGroups {
		c.followOffsetsLeader(g)
		if coord := c.brokers[g.coord]; !coord.up {
			if s.GroupErrors == nil {
				s.GroupErrors = map[string]string{}
			}
			s.GroupErrors[g.name] = fmt.Sprintf("coordinator %d is not available", coord.id)
			continue
		}
		if c.refused[g.name] {
			if s.GroupErrors == nil {
				s.GroupErrors = map[string]string{}
			}
			s.GroupErrors[g.name] = RefusedGroup.Error()
			continue
		}
		if g.typ == "share" {
			c.addShare(s, g, now)
			continue
		}
		s.Commits[g.name] = c.commits(g, now)
	}
	return s, nil
}

// Producers gives the producers of the topics that have a rate: those of a
// family share their IDs, the first ones of the family's own range. Producer k
// writes to partition k modulo the partitions of the topic, so a topic counts
// its producers once over its partitions. No transaction is open and every
// partition answers.
func (c *Cluster) Producers(ctx context.Context, topics []string) (map[string]map[int32]source.PartitionProducers, error) {
	if _, err := c.readTime(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.anyUp() {
		return nil, errNoBroker
	}
	out := make(map[string]map[int32]source.PartitionProducers, len(topics))
	for _, name := range topics {
		tp := c.byName[name]
		if tp == nil {
			continue
		}
		parts := make(map[int32]source.PartitionProducers, len(tp.parts))
		for p := range tp.parts {
			parts[int32(p)] = source.PartitionProducers{OpenTxn: -1}
		}
		if tp.rate > 0 {
			family := name
			if i := strings.LastIndexByte(name, '.'); i > 0 {
				family = name[:i]
			}
			h := fnv.New32a()
			h.Write([]byte(family))
			base := int64(h.Sum32()) * 100
			for k := range tp.producers {
				p := int32(k % len(tp.parts))
				pp := parts[p]
				pp.Active = append(pp.Active, base+int64(k))
				parts[p] = pp
			}
		}
		out[name] = parts
	}
	return out, nil
}

// commits reads the positions of g on its topics.
func (c *Cluster) commits(g *group, now time.Time) map[string]map[int32]int64 {
	sum := c.groupRate(g)
	out := make(map[string]map[int32]int64, len(g.topics))
	for _, name := range g.topics {
		tp := c.byName[name]
		a := c.anchorsFor(g, tp, now)
		m := make(map[int32]int64, len(tp.parts))
		for i := range tp.parts {
			if v := g.commitAt(name, &tp.parts[i], a[i], sum, now); v != noCommit {
				m[tp.parts[i].id] = v
			}
		}
		if len(m) > 0 { // a topic without any position is absent, as Kafka answers
			out[name] = m
		}
	}
	return out
}

// clientID is the client.id of member rank: the name of the group and the rank (from 1). A group with Churn changes its names with
// the simulated time, all of them each Churn (a fleet whose names carry a build or a pod hash); the same time gives the same names.
func (g *group) clientID(rank int, now time.Time) string {
	if g.churn <= 0 {
		return g.name + "-" + strconv.Itoa(rank+1)
	}
	return g.name + "-" + strconv.Itoa(int(now.Sub(g.born)/g.churn)*100+rank+1)
}

// hostOf is the address of member i: the address of the group for the first machine, then the next addresses of the same
// network (the last number goes up, wrapping at 250), as many machines as the group declares.
func (g *group) hostOf(i int) string {
	k := i % max(1, g.hosts)
	if k == 0 {
		return g.host
	}
	cut := strings.LastIndexByte(g.host, '.')
	last, err := strconv.Atoi(g.host[cut+1:])
	if cut < 0 || err != nil {
		return g.host
	}
	return g.host[:cut+1] + strconv.Itoa((last-1+k)%250+1)
}

// simRetentionMs is retention.ms as the topic has it: the key set on it, else the default of Kafka (7 days).
func simRetentionMs(config map[string]string) int64 {
	if n, err := strconv.ParseInt(config["retention.ms"], 10, 64); err == nil {
		return n
	}
	return 7 * 24 * 3600 * 1000
}
