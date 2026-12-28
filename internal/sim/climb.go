package sim

import (
	"time"

	"koncierge/internal/kafkaclient"
)

// The climbs from 3.9 to 4.0 that the screen Versions draws: the agents say the fix each broker runs, and the metadata stays
// finalized in 3.9. They start an hour in, so that a replay has a before.

// climbStops plans the restart of each broker on 4.0, in the order given.
func climbStops(s *Spec, ids []int32, down, every time.Duration) {
	for i, id := range ids {
		at := time.Hour + time.Duration(i)*every
		s.Script = append(s.Script,
			Step{After: at, Do: func(c *Cluster) { _ = c.BrokerDown(id) }},
			Step{After: at + down, Do: func(c *Cluster) { _ = c.SetBrokerRelease(id, "4.0"); _ = c.BrokerUp(id) }})
	}
}

// climbBase is the cluster of rolling with that many brokers, all in 3.9, and no script.
func climbBase(brokers int32) Spec {
	s := rollingSpec()
	s.Script = nil
	s.Releases = map[int32]string{}
	for id := int32(1); id <= brokers; id++ {
		s.Releases[id] = "3.9"
	}
	s.Agents.Patches = map[string]string{"3.8": "3.8.1", "3.9": "3.9.1", "4.0": "4.0.1", "4.1": "4.1.0"}
	s.Features = &kafkaclient.Features{Levels: map[string]int16{"metadata.version": 21}, MetadataVersion: "3.9-IV0"}
	return s
}

func brokerRange(from, to int32) (ids []int32) {
	for id := from; id <= to; id++ {
		ids = append(ids, id)
	}
	return ids
}

// climbSpec is a climb under way: seven brokers of twelve are done, one every 21 minutes.
func climbSpec() Spec {
	s := climbBase(12)
	climbStops(&s, brokerRange(1, 7), 5*time.Minute, 21*time.Minute)
	return s
}

// climbedSpec is a climb whose twelve brokers run 4.0: the finalization remains.
func climbedSpec() Spec {
	s := climbBase(12)
	climbStops(&s, brokerRange(1, 12), 5*time.Minute, 21*time.Minute)
	return s
}

// climb96Spec is a crowd: 96 brokers on 24 machines, 31 done, and two that are out of the plan (one in 3.8, one already in 4.1).
func climb96Spec() Spec {
	s := climbBase(96)
	s.MachinesPerRack, s.BrokersPerMachine = 8, 4
	s.Releases[95], s.Releases[96] = "3.8", "4.1"
	climbStops(&s, brokerRange(1, 31), 2*time.Minute, 4*time.Minute)
	return s
}
