package sim

import (
	"context"
	"time"
)

// The preset fleet is small and what an operator finds on the home screen of the fleet that is neither a problem nor
// nothing (lot A1 of the v29):
//   - a reassignment that does not end (the topic archives, whose copy is throttled to a trickle, on three brokers);
//   - a limit of rate on those three brokers;
//   - leaders away from their preferred replica, from the second restart of a broker (broker 2 goes down and comes back);
//   - a group (reindex) that catches up a lag and needs hours to do it;
//
// and the problems of small beside them.
const (
	// FleetMovedTopic is the topic whose first partition is being moved.
	FleetMovedTopic = "archives"
	// FleetCatchUpGroup is the group that catches up.
	FleetCatchUpGroup = "reindex"
	// FleetThrottle is the limit of rate of the brokers 1, 2 and 3, in bytes per second.
	FleetThrottle = 2000
	// fleetRestart is the broker that restarts, and fleetDownAt and fleetUpAt its hours since the creation.
	fleetRestart = 2
	fleetDownAt  = 10 * time.Second
	fleetUpAt    = 25 * time.Second
)

func fleetSpec() Spec {
	s := smallSpec()
	s.Topics = append(s.Topics,
		TopicSpec{Name: FleetMovedTopic, Partitions: 3, RF: 3, Messages: 6_000_000, MsgBytes: 1000, Assignment: [][]int32{{1, 2, 4}, {2, 3, 1}, {3, 1, 2}}},
		TopicSpec{Name: "telemetry", Partitions: 6, RF: 3, RateMsgsPerSec: 40},
	)
	// It reads 100 msg/s against the 40 written: 60 msg/s gained on 480,000 left, a little over 2 hours.
	s.Groups = append(s.Groups, GroupSpec{Name: FleetCatchUpGroup, Topics: []string{"telemetry"}, Behaviour: Growing, RateMsgsPerSec: 100, Lag: 80_000})
	s.Script = Script{
		{0, func(c *Cluster) {
			ctx := context.Background()
			_ = c.ThrottleBrokers(ctx, []int32{1, 2, 3}, FleetThrottle)
			_ = c.Reassign(FleetMovedTopic, 0, []int32{1, 2, 3}) // the copy goes to broker 3, which is limited
		}},
		{fleetDownAt, func(c *Cluster) { _ = c.BrokerDown(fleetRestart) }},
		{fleetUpAt, func(c *Cluster) { _ = c.BrokerUp(fleetRestart) }},
	}
	return s
}
