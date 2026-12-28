package sim

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"koncierge/internal/source"
)

// The variants of video-prod-par1 where something moved without Koncierge: the replicas are moved by another tool.

const (
	// VideoPar1Moving has a move under way at the end of the replay, held by a throttle, and one that ended the day before.
	VideoPar1Moving = "video-prod-par1-moving"
	// VideoPar1Throttled has a throttle that stayed set on a broker, with nothing moving.
	VideoPar1Throttled = "video-prod-par1-throttled"
)

const (
	movingBroker = int32(9)
	movingRate   = 2 << 20 // bytes per second
	movingParts  = 8
	movingSince  = 40 * time.Minute
)

// beforeEnd is an event that long before the end of the replay.
func beforeEnd(d time.Duration, do func(*Cluster)) videoEvent {
	return videoEvent{At: func(v videoCtx) time.Time { return v.end.Add(-d) }, Do: do}
}

func videoPar1Moving() videoCluster {
	m := videoPar1()
	m.Events = append(m.Events,
		// Two small partitions, without a throttle: over long before the move under way starts.
		evAt(1, 10, 0, func(c *Cluster) { c.moveWithinRack("payments.refunded.v1", movingBroker, 2) }),
		// Eight large partitions to broker 9, which a throttle set too low holds for about a day.
		beforeEnd(movingSince, func(c *Cluster) {
			ctx := context.Background()
			_ = c.ThrottleBrokers(ctx, []int32{movingBroker}, movingRate)
			const name = "web.clickstream.raw.v1"
			_ = c.ThrottleTopics(ctx, map[string]source.TopicThrottle{name: c.moveWithinRack(name, movingBroker, movingParts)})
		}),
	)
	return m
}

func videoPar1Throttled() videoCluster {
	m := videoPar1()
	m.Events = append(m.Events, beforeEnd(movingSince, func(c *Cluster) {
		_ = c.ThrottleBrokers(context.Background(), []int32{movingBroker}, movingRate)
	}))
	return m
}

// moveWithinRack reassigns the first n partitions of a topic that may take
// broker to in the place of a follower of its rack, and gives the throttled
// replicas that a tool would declare for them.
func (c *Cluster) moveWithinRack(name string, to int32, n int) source.TopicThrottle {
	moves := map[int32][]int32{}
	var ids []int32
	var leaders, followers []string
	c.mu.Lock()
	if tp := c.byName[name]; tp != nil {
		for i := range tp.parts {
			p := &tp.parts[i]
			if len(ids) == n || p.move != nil || slices.Contains(p.replicas, to) {
				continue
			}
			k := slices.IndexFunc(p.replicas, func(b int32) bool { return b != p.leader && c.byID[b].rack == c.byID[to].rack })
			if k < 0 {
				continue
			}
			for _, b := range p.replicas {
				leaders = append(leaders, fmt.Sprintf("%d:%d", p.id, b))
			}
			followers = append(followers, fmt.Sprintf("%d:%d", p.id, to))
			reps := slices.Clone(p.replicas)
			reps[k] = to
			moves[p.id], ids = reps, append(ids, p.id)
		}
	}
	c.mu.Unlock()
	for _, id := range ids {
		_ = c.Reassign(name, id, moves[id])
	}
	return source.TopicThrottle{Leader: strings.Join(leaders, ","), Follower: strings.Join(followers, ",")}
}
