package sim

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// ReplicasMove starts moves, as Kafka: those it cannot start come back.
func (c *Cluster) ReplicasMove(ctx context.Context, moves []source.Move) (map[source.PartitionRef]error, error) {
	if _, err := c.readTime(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	refused := map[source.PartitionRef]error{}
	for _, m := range moves {
		if err := c.factorKept(m); err != nil {
			refused[m.PartitionRef] = err
			continue
		}
		if err := c.reassign(m.Topic, m.Partition, m.Replicas); err != nil {
			refused[m.PartitionRef] = err
		}
	}
	return refused, nil
}

// factorKept refuses a move that changes the replication factor when it does not say so, as
// Kafka 4.1 and later do, per partition (mu held). The size compared is that of the replicas
// in place; a partition already moving is refused by reassign anyway.
func (c *Cluster) factorKept(m source.Move) error {
	_, p, err := c.part(m.Topic, m.Partition)
	if err != nil || m.FactorChange || p.move != nil || len(m.Replicas) == len(p.replicas) {
		return nil // reassign says the rest
	}
	text := fmt.Sprintf("The replication factor is changed from %d to %d", len(p.replicas), len(m.Replicas))
	return kafkaclient.NewRefusal(38, &text)
}

// ReplicasCancel stops moves in progress: the replicas added go, those that
// were to leave stay, last, as Kafka leaves them.
func (c *Cluster) ReplicasCancel(ctx context.Context, parts []source.PartitionRef) (map[source.PartitionRef]error, error) {
	now, err := c.readTime(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	refused := map[source.PartitionRef]error{}
	for _, ref := range parts {
		_, p, err := c.part(ref.Topic, ref.Partition)
		if err == nil && p.move == nil {
			err = kafkaclient.NewRefusal(85, nil) // as Kafka: the code, no message
		}
		if err == nil && !slices.ContainsFunc(p.isr, func(b int32) bool { return slices.Contains(p.move.from, b) }) {
			// as Kafka without unclean elections: only replicas that arrive are in sync, reverting would elect one that is not
			err = refusal(39, "Reverting the reassignment of %s/%d would require an unclean leader election", ref.Topic, ref.Partition)
		}
		if err != nil {
			refused[ref] = err
			continue
		}
		from := p.move.from
		back := slices.DeleteFunc(slices.Clone(p.replicas), func(b int32) bool { return !slices.Contains(from, b) })
		p.move = nil
		p.replicas = back
		p.isr = slices.DeleteFunc(p.isr, func(b int32) bool { return !slices.Contains(from, b) })
		p.catch = slices.DeleteFunc(p.catch, func(cu catchup) bool { return !slices.Contains(from, cu.broker) })
		p.electAfterShrink(nil, now)
		p.epoch++
	}
	return refused, nil
}

// ReplicasMoving lists the moves in progress.
func (c *Cluster) ReplicasMoving(ctx context.Context) ([]source.PartitionRef, error) {
	if _, err := c.readTime(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []source.PartitionRef{}
	for _, tp := range c.topics {
		for i := range tp.parts {
			if tp.parts[i].move != nil {
				out = append(out, source.PartitionRef{Topic: tp.name, Partition: tp.parts[i].id})
			}
		}
	}
	return out, nil
}

// LeadersElect gives partitions back to their first replica, when it is in the
// ISR; one already led by it is no failure.
func (c *Cluster) LeadersElect(ctx context.Context, parts []source.PartitionRef) (map[source.PartitionRef]error, error) {
	if _, err := c.readTime(ctx); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	refused := map[source.PartitionRef]error{}
	for _, ref := range parts {
		_, p, err := c.part(ref.Topic, ref.Partition)
		if err != nil {
			refused[ref] = err
			continue
		}
		first := p.replicas[0]
		switch {
		case p.leader == first:
		case slices.Contains(p.isr, first):
			p.leader = first
			p.epoch++
		default:
			refused[ref] = refusal(80, "sim: preferred leader %d is not available", first)
		}
	}
	return refused, nil
}

// ThrottleBrokers sets the rate of a throttle: the moves in progress to
// these brokers go on at the new rate.
func (c *Cluster) ThrottleBrokers(_ context.Context, brokers []int32, rate int64) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	for _, id := range brokers {
		b := c.byID[id]
		if b == nil {
			return fmt.Errorf("sim: unknown broker %d", id)
		}
		b.throttle = rate
		// A reading shares the map: a change makes a new one.
		cfg := maps.Clone(b.config)
		if cfg == nil {
			cfg = map[string]string{}
		}
		for _, key := range source.ThrottleKeys[:2] {
			delete(cfg, key)
			if rate > 0 {
				cfg[key] = strconv.FormatInt(rate, 10)
			}
		}
		b.config = cfg
	}
	return nil
}

// rethrottle shares the throttle of each broker between the new replicas it
// is copying, from now on: called once a copy may have started or stopped, or
// the throttle changed (mu held).
func (c *Cluster) rethrottle() {
	now := c.now()
	c.share(c.newCopies(now), now)
}

// newCopies lists the new replicas being copied, not finished at after (mu
// held). The pointers hold until a catch list changes.
func (c *Cluster) newCopies(after time.Time) []*catchup {
	var out []*catchup
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			for k := range p.catch {
				if cu := &p.catch[k]; cu.fresh && !cu.paused && cu.until.After(after) {
					out = append(out, cu)
				}
			}
		}
	}
	return out
}

// share runs copies, all those of their brokers, each at its part of the
// throttle of its broker from at on (mu held).
func (c *Cluster) share(copies []*catchup, at time.Time) {
	n := map[int32]int64{}
	for _, cu := range copies {
		n[cu.broker]++
	}
	for _, cu := range copies {
		cu.run(at, c.copyRate(cu.broker, true, n[cu.broker]))
	}
}

// reshare has the copies under a throttle speed up as each of them ends, at
// that time, up to now (mu held).
func (c *Cluster) reshare(now time.Time) {
	copies := slices.DeleteFunc(c.newCopies(c.advanced), func(cu *catchup) bool { return c.byID[cu.broker].throttle <= 0 })
	for len(copies) > 0 {
		end := slices.MinFunc(copies, func(a, b *catchup) int { return a.until.Compare(b.until) }).until
		if end.After(now) {
			return
		}
		freed := map[int32]bool{}
		copies = slices.DeleteFunc(copies, func(cu *catchup) bool {
			done := !cu.until.After(end)
			freed[cu.broker] = freed[cu.broker] || done
			return done
		})
		c.share(slices.DeleteFunc(slices.Clone(copies), func(cu *catchup) bool { return !freed[cu.broker] }), end)
	}
}

// ThrottleTopics sets the replicas of a throttle.
func (c *Cluster) ThrottleTopics(ctx context.Context, topics map[string]source.TopicThrottle) error {
	refused := map[string]error{}
	for name, t := range topics {
		if policyRefuses(name) {
			refused[name] = policyRefusal(name)
			continue
		}
		c.mu.Lock()
		gone := c.byName[name] == nil
		c.mu.Unlock()
		if gone {
			continue
		}
		keys := map[string]*string{source.ThrottleKeys[2]: nil, source.ThrottleKeys[3]: nil}
		if t.Leader != "" {
			keys[source.ThrottleKeys[2]] = &t.Leader
		}
		if t.Follower != "" {
			keys[source.ThrottleKeys[3]] = &t.Follower
		}
		if err := c.TopicAlter(ctx, name, keys); err != nil {
			return err
		}
	}
	if len(refused) > 0 {
		return &kafkaclient.TopicsRefused{Topics: refused}
	}
	return nil
}
