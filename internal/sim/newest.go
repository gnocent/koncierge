package sim

import (
	"context"
	"time"

	"koncierge/internal/kafkaclient"
)

// NewestShape fixes what a partition says of its largest timestamp (ListOffsets at -3), instead of the date of its last message:
// Ahead dates it from the reading (positive: a message in the future, negative: an old one), Empty makes the log empty (-1, -1), Denied
// answers TOPIC_AUTHORIZATION_FAILED, as a broker that refuses the right Describe does. The clock of the broker (LogAppendTime) is
// the configuration message.timestamp.type of the topic, which the date of the last message already follows here.
type NewestShape struct {
	Ahead  time.Duration
	Empty  bool
	Denied bool
}

// SetNewest sets the shape of the largest timestamp of a partition of a topic (a script step or a test); false when it does not exist.
func (c *Cluster) SetNewest(topic string, partition int32, s NewestShape) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, _, err := c.locate(topic, partition)
	if err != nil {
		return false
	}
	p.newest = &s
	return true
}

// NewestOf gives the largest timestamp of the partitions named and the position of its message (collector.NewestAsker): the date of the
// last message and its offset unless a shape says otherwise; a partition without a leader, one that is denied, or an unknown one is absent.
func (c *Cluster) NewestOf(ctx context.Context, parts map[string][]int32) (map[string]map[int32]kafkaclient.Newest, error) {
	now, err := c.readTime(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.anyUp() {
		return nil, errNoBroker
	}
	out := map[string]map[int32]kafkaclient.Newest{}
	for name, ids := range parts {
		tp := c.byName[name]
		if tp == nil {
			continue
		}
		for _, id := range ids {
			p, _, err := c.locate(name, id)
			if err != nil || p.leader < 0 {
				continue
			}
			if p.newest != nil && p.newest.Denied {
				if out[name] == nil {
					out[name] = map[int32]kafkaclient.Newest{}
				}
				out[name][id] = kafkaclient.Newest{At: -1, Offset: -1, Denied: true}
				continue
			}
			end := p.endAt(now)
			var n kafkaclient.Newest
			switch {
			case end <= tp.startAt(p, now) || (p.newest != nil && p.newest.Empty):
				n = kafkaclient.Newest{At: -1, Offset: -1}
			case p.newest != nil:
				n = kafkaclient.Newest{At: now.Add(p.newest.Ahead).UnixMilli(), Offset: end - 1}
			default:
				n = kafkaclient.Newest{At: p.timeOf(end-1, now).UnixMilli(), Offset: end - 1}
			}
			if out[name] == nil {
				out[name] = map[int32]kafkaclient.Newest{}
			}
			out[name][id] = n
		}
	}
	return out, nil
}
