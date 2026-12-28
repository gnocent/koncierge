package sim

import (
	"slices"
	"time"
)

// stuckAgain is how long after broker 3 stops that broker 7 stops too.
const stuckAgain = 10 * time.Minute

// stuckSpec is the cluster of rolling (twelve brokers, factor 3) where a restart goes wrong: brokers 1 then 2 are stopped
// and come back as in rolling, broker 3 is stopped and does not come back, broker 7 is stopped stuckAgain later. The topic
// ledger is left out: its minimum equal to its factor would make each stop a loss that no operation expects.
func stuckSpec() Spec {
	s := rollingSpec()
	s.Topics = slices.DeleteFunc(s.Topics, func(t TopicSpec) bool { return t.Name == "ledger" })
	stop := func(after time.Duration, id int32) Step {
		return Step{After: after, Do: func(c *Cluster) { _ = c.BrokerDown(id) }}
	}
	start := func(after time.Duration, id int32) Step {
		return Step{After: after, Do: func(c *Cluster) { _ = c.BrokerUp(id) }}
	}
	third := rollingStart + 2*rollingEvery
	s.Script = []Step{
		stop(rollingStart, 1), start(rollingStart+rollingDown, 1),
		stop(rollingStart+rollingEvery, 2), start(rollingStart+rollingEvery+rollingDown, 2),
		stop(third, 3), stop(third+stuckAgain, 7),
	}
	return s
}
