package sim

import (
	"fmt"
	"slices"
)

// StallFrom stops the replication of broker from source: the copies of broker whose partition source leads leave the
// ISR, the two brokers staying up, and only ResumeFrom brings them back. A partition that source comes to lead later
// is not touched.
func (c *Cluster) StallFrom(source, broker int32) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	if c.byID[source] == nil || c.byID[broker] == nil || source == broker {
		return fmt.Errorf("sim: brokers %d and %d must be two known brokers", source, broker)
	}
	now := c.now()
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			if p.leader != source || !slices.Contains(p.replicas, broker) {
				continue
			}
			k := slices.IndexFunc(p.catch, func(cu catchup) bool { return cu.broker == broker })
			if k < 0 {
				p.catch = append(p.catch, catchup{broker: broker, at: now, paused: true})
				k = len(p.catch) - 1
			}
			p.catch[k].pause(now)
			p.catch[k].stalledFrom = source
			p.isr = slices.DeleteFunc(p.isr, func(b int32) bool { return b == broker })
		}
	}
	return nil
}

// ResumeFrom ends StallFrom: the copies copy what they missed and rejoin the ISR, those of a broker that is down when
// it comes back.
func (c *Cluster) ResumeFrom(source, broker int32) error {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.rethrottle()
	b := c.byID[broker]
	if c.byID[source] == nil || b == nil {
		return fmt.Errorf("sim: unknown broker %d or %d", source, broker)
	}
	now := c.now()
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			for k := range p.catch {
				if cu := &p.catch[k]; cu.broker == broker && cu.stalledFrom == source {
					cu.stalledFrom = 0
					if b.up && !c.replicaOff(tp, p, broker) {
						c.startCatchup(tp, p, broker, now, 0, false)
					}
					break
				}
			}
		}
	}
	return nil
}
