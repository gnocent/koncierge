package sim

import "time"

// The preset restarts is what the screens of the restarts and of the settings of a broker show, played in a quarter of an
// hour: six brokers on three racks. Broker 3 restarts, then the file of the brokers changes the retention and the others
// restart one after the other to take it, all asked but broker 5, which is killed: broker 3 waits for another restart.
// Brokers 4 and 6 also hold a setting of their own, and at the end copies of broker 6 fall behind.
const (
	RestartsWaiting = int32(3)
	RestartsKilled  = int32(5)
	RestartsLate    = int32(6)
	// RestartsSetting is the key that waits for a restart: it goes from 168 to 72.
	RestartsSetting = "log.retention.hours"

	restartsStart  = time.Minute
	restartsEvery  = 2 * time.Minute
	restartsDown   = 40 * time.Second
	restartsLateAt = 13 * time.Minute
	restartsBehind = 30 * time.Minute
)

func restartsSpec() Spec {
	s := Spec{
		Seed:              59,
		BrokersPerMachine: 2,
		Runs:              true,
		BrokerConfig:      map[string]string{RestartsSetting: "168"},
		BrokerOverrides: map[int32]map[string]string{
			4:            {"num.io.threads": "16"},
			RestartsLate: {"num.replica.fetchers": "4"},
		},
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 12, Compact: true, Internal: true},
			{Name: "orders", Partitions: 24, RateMsgsPerSec: 200, MsgBytes: 1024},
			{Name: "clickstream", Partitions: 24, RateMsgsPerSec: 400},
			{Name: "payments", Partitions: 6, Messages: 600},
		},
		Groups: []GroupSpec{{Name: "billing", Topics: []string{"orders"}, Members: 2}},
	}
	for k, id := range []int32{RestartsWaiting, 1, 2, 4, RestartsKilled, RestartsLate} {
		at := restartsStart + time.Duration(k)*restartsEvery
		stop := (*Cluster).StopBroker
		if id == RestartsKilled {
			stop = (*Cluster).KillBroker
		}
		s.Script = append(s.Script,
			Step{After: at, Do: func(c *Cluster) { _ = stop(c, id) }},
			Step{After: at + restartsDown, Do: func(c *Cluster) {
				if id != RestartsWaiting { // it starts before the file changes
					_ = c.SetBrokerConfig(id, RestartsSetting, "72")
				}
				_ = c.StartBroker(id, DirsSame)
			}})
	}
	s.Script = append(s.Script, Step{After: restartsLateAt, Do: func(c *Cluster) { _ = c.ShrinkISR(RestartsLate, 8, restartsBehind) }})
	return s
}
