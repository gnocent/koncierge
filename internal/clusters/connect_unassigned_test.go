package clusters

import (
	"testing"

	"koncierge/internal/connect"
)

// Found by the real run with two workers of Connect (recette/eco_v9_test.go): when a worker leaves,
// its connectors and tasks are UNASSIGNED until the others take them, which the cooperative
// rebalancing delays by scheduled.rebalance.max.delay.ms (5 minutes by default). A connector can then
// run on a worker that stays while its only task has nowhere to run: Connect says RUNNING for the
// connector and UNASSIGNED for the task, and the list said RUNNING, with nothing to show that nothing
// moves. A connector is running when it and all its tasks run.
func TestAConnectorWhoseTaskHasNowhereToRunIsNotHealthy(t *testing.T) {
	task := func(state string) connect.Task { return connect.Task{State: state} }
	for name, tc := range map[string]struct {
		cn   connect.Connector
		want string
	}{
		"all running":              {connect.Connector{State: connect.Running, Tasks: []connect.Task{task("RUNNING"), task("RUNNING")}}, healthRunning},
		"no task":                  {connect.Connector{State: connect.Running}, healthRunning},
		"a task unassigned":        {connect.Connector{State: connect.Running, Tasks: []connect.Task{task("RUNNING"), task("UNASSIGNED")}}, healthOther},
		"the only task unassigned": {connect.Connector{State: connect.Running, Tasks: []connect.Task{task("UNASSIGNED")}}, healthOther},
		"a task restarting":        {connect.Connector{State: connect.Running, Tasks: []connect.Task{task("RESTARTING")}}, healthOther},
		"the connector unassigned": {connect.Connector{State: "UNASSIGNED", Tasks: []connect.Task{task("RUNNING")}}, healthOther},
		"a task failed first":      {connect.Connector{State: connect.Running, Tasks: []connect.Task{task("UNASSIGNED"), task("FAILED")}}, healthFailed},
		"paused":                   {connect.Connector{State: connect.Paused, Tasks: []connect.Task{task("PAUSED")}}, healthPaused},
	} {
		if got := healthOf(tc.cn); got != tc.want {
			t.Errorf("%s: %s, wanted %s", name, got, tc.want)
		}
	}
}
