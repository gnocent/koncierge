package sim

import (
	"slices"

	"koncierge/internal/brokermetrics"
)

// A broker whose disk is slow: it takes longer to write at home (the leader step of the writes it receives), and the leaders that
// wait for it among the copies of their batches (acks=all) wait longer, for the partitions that have it in their ISR.

type slowDisk struct {
	LeaderMs, WaitMs float64
}

// busier is what the slow disk adds to the use of the request threads of its broker: up to 0.3.
func (s slowDisk) busier() float64 { return min(0.3, s.LeaderMs/100) }

// SetSlowDisk makes the disk of a broker slow: it takes leaderMs more to write its batches at the leader, and the other leaders
// wait waitMs for the copies of the batches whose partition has it in its ISR (their usual time for the others). 0 and 0 make it
// normal again. false when there is no such broker.
func (c *Cluster) SetSlowDisk(broker int32, leaderMs, waitMs float64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID[broker] == nil || leaderMs < 0 || waitMs < 0 {
		return false
	}
	if leaderMs == 0 && waitMs == 0 {
		delete(c.slowDisks, broker)
		return true
	}
	if c.slowDisks == nil {
		c.slowDisks = map[int32]slowDisk{}
	}
	c.slowDisks[broker] = slowDisk{leaderMs, waitMs}
	return true
}

// SetLateAnswers makes the answers to the writes of a broker leave ms later (the step of the sending of the response, the fifth): its
// request and network threads and its processor stay as they are, and so do the other brokers. 0 makes it normal again. false when
// there is no such broker or ms is negative.
func (c *Cluster) SetLateAnswers(broker int32, ms float64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byID[broker] == nil || ms < 0 {
		return false
	}
	if ms == 0 {
		delete(c.lateAnswers, broker)
		return true
	}
	if c.lateAnswers == nil {
		c.lateAnswers = map[int32]float64{}
	}
	c.lateAnswers[broker] = ms
	return true
}

// waitOf is the time that the leader of a partition waits for its copies, when a broker of its ISR has a slow disk (the longest
// of them): 0 when none does. A broker that is down or out of the ISR makes nobody wait. Called with mu held.
func (c *Cluster) waitOf(p *partition) float64 {
	var w float64
	for id, sd := range c.slowDisks {
		if id != p.leader && c.byID[id].up && slices.Contains(p.isr, id) {
			w = max(w, sd.WaitMs)
		}
	}
	return w
}

// p99Of is the 99th percentile of the produce requests of a broker, from the one it has without incident: about 2.3 times the time
// that its disk adds at home, and 1.8 times the wait of the leaders that wait for it, when a hundredth of their batches do.
func (c *Cluster) p99Of(b *broker, l *load, base float64) float64 {
	p := base + 2.3*c.slowDisks[b.id].LeaderMs + 2.3*c.lateAnswers[b.id]
	if l.lots > 0 && l.waitLots > 0 {
		p += 1.8 * l.maxWait * min(1, l.waitLots/l.lots*10)
	}
	return p
}

// perBatchOf is the mean number of messages of a batch of a partition: that of its shape, else that of its topic, else the default.
func (tp *topic) perBatchOf(p *partition) float64 {
	switch {
	case p.batches != nil && p.batches.PerBatch > 0:
		return max(float64(p.batches.PerBatch), 1)
	case tp.perBatch > 0:
		return max(tp.perBatch, 1)
	}
	return defaultPerBatch
}

// lotsOf is the batches per second that a partition receives.
func (tp *topic) lotsOf(p *partition) float64 { return p.rate / tp.perBatchOf(p) }

// SetPerBatch changes the mean number of messages of a batch of a topic from now on (0: the default); false when the topic does not
// exist or the number is negative.
func (c *Cluster) SetPerBatch(topic string, per float64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	tp := c.byName[topic]
	if tp == nil || per < 0 {
		return false
	}
	tp.perBatch = per
	return true
}

// countTopics adds to the counters of the topics asked of a broker what it received of them in dt seconds, at a swell k: the messages,
// the bytes and the batches of the partitions it leads. Called with mu held.
func (c *Cluster) countTopics(b *broker, ctr *brokerCounters, k, dt float64) {
	for name, n := range ctr.topics {
		tp := c.byName[name]
		if tp == nil {
			continue
		}
		for i := range tp.parts {
			if p := &tp.parts[i]; p.leader == b.id {
				n.Messages += p.rate * k * dt
				n.Bytes += p.rate * float64(tp.msgBytes) * k * dt
				n.Lots += tp.lotsOf(p) * k * dt
			}
		}
	}
}

// askTopics gives the counters of the topics asked (the valid ones, at most brokermetrics.MaxTopics) of which the broker leads a
// partition, and keeps them from now on. Called with mu held.
func (c *Cluster) askTopics(b *broker, ctr *brokerCounters, topics []string) map[string]brokermetrics.TopicCount {
	out := map[string]brokermetrics.TopicCount{}
	for _, name := range topics {
		tp := c.byName[name]
		if tp == nil || !brokermetrics.ValidTopic(name) || len(out) == brokermetrics.MaxTopics {
			continue
		}
		if !slices.ContainsFunc(tp.parts, func(p partition) bool { return p.leader == b.id }) {
			continue
		}
		if ctr.topics == nil {
			ctr.topics = map[string]*brokermetrics.TopicCount{}
		}
		n := ctr.topics[name]
		if n == nil {
			n = &brokermetrics.TopicCount{}
			ctr.topics[name] = n
		}
		out[name] = *n
	}
	return out
}
