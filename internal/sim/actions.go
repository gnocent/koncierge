package sim

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"koncierge/internal/kafkaclient"
)

// BrokerDown stops a broker: see down.
func (c *Cluster) BrokerDown(id int32) error { return c.down(c.findBroker(id)) }

// BrokerUp restarts a broker: see up.
func (c *Cluster) BrokerUp(id int32) error { return c.up(c.findBroker(id)) }

// MachineDown stops the brokers of a machine.
func (c *Cluster) MachineDown(name string) error { return c.down(c.findMachine(name)) }

// MachineUp restarts the brokers of a machine.
func (c *Cluster) MachineUp(name string) error { return c.up(c.findMachine(name)) }

// RackDown stops the brokers of a rack.
func (c *Cluster) RackDown(name string) error { return c.down(c.findRack(name)) }

// RackUp restarts the brokers of a rack.
func (c *Cluster) RackUp(name string) error { return c.up(c.findRack(name)) }

func (c *Cluster) findBroker(id int32) ([]*broker, error) {
	if b := c.byID[id]; b != nil {
		return []*broker{b}, nil
	}
	return nil, fmt.Errorf("sim: unknown broker %d", id)
}

func (c *Cluster) findMachine(name string) ([]*broker, error) {
	for _, m := range c.machines {
		if m.name == name {
			return m.brokers, nil
		}
	}
	return nil, fmt.Errorf("sim: unknown machine %q", name)
}

func (c *Cluster) findRack(name string) ([]*broker, error) {
	var out []*broker
	for _, b := range c.brokers {
		if b.rack == name {
			out = append(out, b)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("sim: unknown rack %q", name)
	}
	return out, nil
}

// down stops brokers: they leave every ISR and their copies in progress
// pause, a partition that lost its leader takes the first replica left in
// its ISR, or goes offline (leader -1) remembering its last ISR, and the
// quorum elects its first alive voter.
func (c *Cluster) down(list []*broker, err error) error {
	if err != nil {
		return err
	}
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	now := c.now()
	stopped := make([]bool, len(c.rackOf))
	for _, b := range list {
		if b.up {
			b.up, b.downSince = false, now
			stopped[b.id] = true
		}
	}
	c.updateQuorum()
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			var last []int32
			if len(p.isr) > 0 && !slices.ContainsFunc(p.isr, func(b int32) bool { return !stopped[b] }) {
				last = slices.Clone(p.isr)
			}
			p.isr = slices.DeleteFunc(p.isr, func(b int32) bool { return stopped[b] })
			for k := range p.catch {
				if stopped[p.catch[k].broker] {
					p.catch[k].pause(now)
				}
			}
			if p.leader >= 0 && stopped[p.leader] {
				p.electAfterShrink(last, now)
				p.epoch++
			}
		}
	}
	return nil
}

// up restarts brokers: their replicas rejoin the ISR once they have copied
// what they missed, a paused copy resuming where it stopped. A partition
// without a leader has nobody to copy from: it is led at once by the first
// replica back that was in its last ISR, as Kafka does without unclean
// elections, and the other replicas wait for it to copy.
func (c *Cluster) up(list []*broker, err error) error {
	if err != nil {
		return err
	}
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	now := c.now()
	started := make([]bool, len(c.rackOf))
	for _, b := range list {
		if !b.up {
			b.up = true
			started[b.id] = true
		}
	}
	c.updateQuorum()
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			elected := false
			if p.leader < 0 {
				for _, r := range p.replicas {
					if started[r] && !c.replicaOff(tp, p, r) && (len(p.lastISR) == 0 || slices.Contains(p.lastISR, r)) {
						p.catch = slices.DeleteFunc(p.catch, func(cu catchup) bool { return cu.broker == r })
						p.joinISR(r)
						p.leader, p.lastISR, elected = r, nil, true
						p.epoch++
						break
					}
				}
				if !elected {
					continue
				}
			}
			for _, r := range p.replicas {
				b := c.byID[r]
				if (!started[r] && !elected) || !b.up || slices.Contains(p.isr, r) || c.replicaOff(tp, p, r) {
					continue
				}
				var missed int64
				if !b.downSince.IsZero() {
					missed = int64(p.rate*now.Sub(b.downSince).Seconds()) * tp.msgBytes
				}
				c.startCatchup(tp, p, r, now, missed, false)
			}
		}
	}
	return nil
}

// refusal is an error of Kafka with the text of its broker, as the real client gives it.
func refusal(code int16, format string, args ...any) error {
	text := fmt.Sprintf(format, args...)
	return kafkaclient.NewRefusal(code, &text)
}

// part finds a partition.
func (c *Cluster) part(name string, id int32) (*topic, *partition, error) {
	tp := c.byName[name]
	if tp == nil {
		return nil, nil, refusal(3, "sim: unknown topic %q", name)
	}
	if id < 0 || int(id) >= len(tp.parts) {
		return nil, nil, refusal(3, "sim: unknown partition %s/%d", name, id)
	}
	return tp, &tp.parts[id], nil
}

// RefreshConfigs does nothing: every reading is fresh.
func (c *Cluster) RefreshConfigs() {}

// Features gives the finalized features of the spec: none for a cluster that announces none.
func (c *Cluster) Features(ctx context.Context) (*kafkaclient.Features, error) {
	return c.features, nil
}

// Reassign moves a partition to replicas, on live brokers. The new replicas
// are reported first, out of the ISR, and fill up; once all of the target is
// in the ISR the replicas that leave go, and the leader with them if it left.
func (c *Cluster) Reassign(name string, partition int32, replicas []int32) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	return c.reassign(name, partition, replicas)
}

// reassign is Reassign with mu held.
func (c *Cluster) reassign(name string, partition int32, replicas []int32) error {
	tp, p, err := c.part(name, partition)
	if err != nil {
		return err
	}
	if p.move != nil {
		return refusal(60, "sim: %s/%d is already being reassigned", name, partition)
	}
	if len(replicas) == 0 {
		return refusal(39, "sim: %s/%d: no replicas", name, partition)
	}
	for i, id := range replicas {
		if b := c.byID[id]; b == nil || !b.up {
			return refusal(39, "sim: %s/%d: broker %d is not available", name, partition, id)
		}
		if slices.Contains(replicas[:i], id) {
			return refusal(39, "sim: %s/%d: broker %d given twice", name, partition, id)
		}
	}
	now := c.now()
	size := tp.sizeAt(p, now)
	target := slices.Clone(replicas)
	all := slices.Clone(target)
	for _, r := range p.replicas {
		if !slices.Contains(target, r) {
			all = append(all, r)
		}
	}
	for _, r := range target {
		if !slices.Contains(p.replicas, r) {
			c.startCatchup(tp, p, r, now, size, true)
		}
	}
	isr := slices.Clone(p.isr)
	from := slices.Clone(p.replicas)
	p.replicas, p.isr = all, p.isr[:0]
	for _, r := range all {
		if slices.Contains(isr, r) {
			p.isr = append(p.isr, r)
		}
	}
	p.move = &move{target: target, from: from}
	if p.moveDone() {
		p.finishMove()
	}
	return nil
}

// ShrinkISR takes broker out of the ISR of up to partitions of those it follows, as a follower too slow to keep up does
// without stopping: it is back lasting later.
func (c *Cluster) ShrinkISR(broker int32, partitions int, lasting time.Duration) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.byID[broker]; b == nil || !b.up {
		return fmt.Errorf("sim: broker %d is not available", broker)
	}
	now := c.now()
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			if partitions <= 0 {
				return nil
			}
			if p.leader == broker || !slices.Contains(p.isr, broker) {
				continue
			}
			p.isr = slices.DeleteFunc(p.isr, func(id int32) bool { return id == broker })
			missed := int64(p.rate*lasting.Seconds()) * tp.msgBytes
			p.catch = append(p.catch, catchup{broker: broker, from: now, at: now, until: now.Add(lasting), total: missed})
			partitions--
		}
	}
	return nil
}

// SetGroupBehaviour changes how a group follows from its current positions.
func (c *Cluster) SetGroupBehaviour(name string, b Behaviour) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	if !b.valid() {
		return fmt.Errorf("sim: group %q: unknown behaviour %q", name, b)
	}
	now := c.now()
	c.reanchor(g, now)
	was := g.behaviour
	g.behaviour = b
	c.regroup(g, was, now)
	return nil
}

// SetGroupSlowHost makes the members of machine host (rank % hosts == host) read only factor of the production of their
// partitions, from the simulated instant of the call and until it is lifted (factor >= 1). It does not depend on the
// behaviour of the group. Limit: the partitions are listed at the call, as frozen ones are; a later rebalance does not
// compute them again.
func (c *Cluster) SetGroupSlowHost(name string, host int, factor float64) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	hosts := max(1, g.hosts)
	if host < 0 || host >= hosts {
		return fmt.Errorf("sim: group %q: machine %d out of 0..%d", name, host, hosts-1)
	}
	if factor <= 0 {
		return fmt.Errorf("sim: group %q: factor %v", name, factor)
	}
	now := c.now()
	c.reanchor(g, now)
	g.slow, g.slowFrom = nil, time.Time{}
	if factor >= 1 {
		return nil
	}
	var ranks []int
	for r := host; r < max(1, g.members); r += hosts {
		ranks = append(ranks, r)
	}
	parts := c.partitionsOfRanks(ranks, max(1, g.members), g.ranged, g.topics, g.idle)
	g.slow = map[tpart]slowPart{}
	sum := c.groupRate(g)
	for _, tp := range parts {
		t := c.byName[tp.topic]
		for i := range t.parts {
			if t.parts[i].id == tp.id {
				a := c.anchorsFor(g, t, now)
				g.slow[tp] = slowPart{base: g.commitAt(tp.topic, &t.parts[i], a[i], sum, now), factor: factor}
			}
		}
	}
	g.slowFrom = now
	return nil
}

// SetGroupMembers gives a group n members under new ids, as a rebalance does:
// its partitions are dealt again over them.
func (c *Cluster) SetGroupMembers(name string, n int) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.byGroup[name]
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", name)
	}
	if n < 1 {
		return fmt.Errorf("sim: group %q: %d members", name, n)
	}
	ids := make([]string, n)
	for i := range ids {
		ids[i] = g.name + "-" + hexID(c.rng)
	}
	went := g.memberIDs
	g.members, g.memberIDs = n, ids
	c.rebalanced(g, c.now(), ids, went)
	return nil
}

// CreateTopic creates a topic, over the live brokers unless ts has an
// Assignment; a positive Age backdates it.
func (c *Cluster) CreateTopic(ts TopicSpec) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.addTopic(ts, c.now())
}

// CreateGroup creates a consumer group, caught up on the topics it reads unless its
// spec says otherwise.
func (c *Cluster) CreateGroup(gs GroupSpec) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.addGroup(gs, c.now())
}

// DeleteTopic deletes a topic and the commits of its groups, which stay.
func (c *Cluster) DeleteTopic(name string) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	if c.byName[name] == nil {
		return fmt.Errorf("sim: unknown topic %q", name)
	}
	now := c.now()
	for _, g := range c.groupsOf(name) {
		c.reanchor(g, now)
		g.topics = slices.DeleteFunc(g.topics, func(s string) bool { return s == name })
		delete(g.anchors, name)
	}
	i := sort.Search(len(c.topics), func(i int) bool { return c.topics[i].name >= name })
	c.topics = slices.Delete(c.topics, i, i+1)
	delete(c.byName, name)
	return nil
}

// AddPartitions adds count empty partitions to a topic, placed over the live
// brokers. Each carries the mean production of the initial ones: the rate of
// a partition cannot be cut without moving its offsets back.
func (c *Cluster) AddPartitions(name string, count int) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	tp := c.byName[name]
	if tp == nil {
		return fmt.Errorf("sim: unknown topic %q", name)
	}
	if count <= 0 {
		return fmt.Errorf("sim: topic %q: cannot add %d partitions", name, count)
	}
	order := c.aliveOrder()
	if tp.rf > len(order) {
		return fmt.Errorf("sim: topic %q: replication factor %d exceeds the %d alive brokers", name, tp.rf, len(order))
	}
	now := c.now()
	// The groups keep their positions at the old rate of the topic.
	for _, g := range c.groupsOf(name) {
		c.reanchor(g, now)
	}
	for range count {
		id := len(tp.parts)
		tp.parts = append(tp.parts, partition{})
		c.initPartition(&tp.parts[id], int32(id), c.assign(order, tp.placeStart, tp.placeShift, id, tp.rf), now, tp.rateSpec/float64(tp.initial))
	}
	c.recomputeRate(tp)
	return nil
}

// Mute makes a broker say nothing to the collection, as one that does not answer within a step:
// it stays in the metadata and keeps serving, but the readings name it in their Mute, so that the
// collection shows it stale. For the preset mute and the end-to-end tests of the interface.
func (c *Cluster) Mute(id int32) error {
	if _, err := c.findBroker(id); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.Contains(c.mute, id) {
		c.mute = append(c.mute, id)
		slices.Sort(c.mute)
	}
	return nil
}

// Unmute makes a broker that Mute silenced answer again.
func (c *Cluster) Unmute(id int32) error {
	if _, err := c.findBroker(id); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mute = slices.DeleteFunc(c.mute, func(x int32) bool { return x == id })
	return nil
}

// Cut makes the cluster answer no reading from now on, as one that the network no longer reaches. For the preset
// coupe.
func (c *Cluster) Cut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cut = true
}

// ChangeID makes the cluster answer with another Kafka cluster id from now on, as an address that comes to
// serve another cluster. For the preset swapped and the end-to-end tests of the problem cluster_changed.
func (c *Cluster) ChangeID() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.id = newID(c.rng)
}
