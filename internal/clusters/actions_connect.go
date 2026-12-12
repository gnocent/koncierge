package clusters

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/connect"
)

// The pause, the resume and the restarts of the connectors of Kafka Connect, and
// the restart of one of their tasks. They take the road of the other actions (a
// plan that writes nothing, a confirmation, an audit) on a cluster open to
// actions, for the operator. They write nothing to Kafka and do not touch the
// configuration of a connector: they ask Connect to change the state of a
// connector or of its tasks, which Connect does a moment later.

// connectSettle bounds the new reading of Connect that follows an action.
const connectSettle = 5 * time.Second

// topicsNamed bounds the topics a warning names.
const topicsNamed = 3

// connectView is the state of a connector and of the tasks an action concerns, as
// a plan shows it before and after. It holds neither configuration nor trace.
type connectView struct {
	Connect   string            `json:"connect"`
	Connector string            `json:"connector"`
	State     string            `json:"state"`
	Tasks     []connectTaskView `json:"tasks"`
}

type connectTaskView struct {
	ID    int    `json:"id"`
	State string `json:"state"`
}

// connectViewOf shows a connector with those of its tasks that are in ids.
func connectViewOf(connectName string, cn connect.Connector, ids []int) connectView {
	v := connectView{Connect: connectName, Connector: cn.Name, State: cn.State, Tasks: []connectTaskView{}}
	for _, t := range cn.Tasks {
		if slices.Contains(ids, t.ID) {
			v.Tasks = append(v.Tasks, connectTaskView{ID: t.ID, State: t.State})
		}
	}
	return v
}

// moved gives the view with every state that move maps to another changed.
func (v connectView) moved(move func(state string) string) connectView {
	out := v
	out.State = move(v.State)
	out.Tasks = make([]connectTaskView, len(v.Tasks))
	for i, t := range v.Tasks {
		out.Tasks[i] = connectTaskView{ID: t.ID, State: move(t.State)}
	}
	return out
}

func (v connectView) same(o connectView) bool {
	return v.State == o.State && slices.Equal(v.Tasks, o.Tasks)
}

// failed says whether the connector, or one of the tasks the view holds, failed.
func (v connectView) failed() bool {
	return v.State == connect.Failed || slices.ContainsFunc(v.Tasks, func(t connectTaskView) bool { return t.State == connect.Failed })
}

// pausing is where a pause takes a state: what failed stays failed, until it is restarted.
func pausing(state string) string {
	if state == connect.Paused || state == connect.Failed {
		return state
	}
	return connect.Paused
}

// resuming is where a resume takes a state: what was paused (or stopped) runs.
func resuming(state string) string {
	if state == connect.Paused || state == connect.Stopped {
		return connect.Running
	}
	return state
}

// checkConnectBody refuses a request that says what Connect cannot do with.
func checkConnectBody(b actionBody) error {
	switch {
	case b.Connect == "":
		return api.BadRequest("connect is required: the name of a Kafka Connect cluster of this cluster")
	case b.Connector == "":
		return api.BadRequest("connector is required")
	case b.Kind == actTaskRestart && (b.Task == nil || *b.Task < 0):
		return api.BadRequest("task is required: the number of the task, from 0")
	case b.Kind != actTaskRestart && b.Task != nil:
		return api.BadRequest("task applies to task.restart")
	case b.Kind != actConnectorRestart && (b.IncludeTasks || b.OnlyFailed):
		return api.BadRequest("include_tasks and only_failed apply to connector.restart")
	case b.OnlyFailed && !b.IncludeTasks:
		return api.BadRequest("only_failed goes with include_tasks: it restarts the tasks that failed, and the connector itself if it failed")
	}
	return nil
}

func planConnect(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	if len(c.connects) == 0 {
		return nil, api.Error(http.StatusNotFound, "no_connect", "this cluster has no Kafka Connect")
	}
	if err := checkConnectBody(b); err != nil {
		return nil, err
	}
	cc := c.connectNamed(b.Connect)
	if cc == nil {
		return nil, api.NotFound("unknown Kafka Connect cluster")
	}
	if cc.client == nil {
		return nil, api.Error(http.StatusBadGateway, "connect_unreachable", "Kafka Connect not started: "+cc.err.Error())
	}
	// The state is read from Connect, not from the last reading: it is too old to touch anything.
	cn, err := cc.client.Connector(ctx, b.Connector)
	if err != nil {
		return nil, connectError(err)
	}

	// The tasks the action concerns, and where what it restarts comes back: to
	// running, or to paused for a connector that is paused, a restart not resuming it.
	var ids []int
	for _, t := range cn.Tasks {
		ids = append(ids, t.ID)
	}
	run := connect.Running
	if cn.State == connect.Paused {
		run = connect.Paused
	}
	backToRun := func(string) string { return run }
	target := b.Connect + "/" + b.Connector

	p := &prepared{plan: planOut{Target: target, Reversible: b.Kind == actConnectorPause || b.Kind == actConnectorResume || b.Kind == actConnectorStop}, quiet: true}
	var before, after connectView
	switch b.Kind {
	case actConnectorPause:
		before = connectViewOf(b.Connect, cn, ids)
		after = before.moved(pausing)
	case actConnectorResume:
		before = connectViewOf(b.Connect, cn, ids)
		after = before.moved(resuming)
	case actConnectorStop:
		before = connectViewOf(b.Connect, cn, ids)
		// Connect frees every task of a connector that it stops, those that failed too: it is STOPPED with none.
		after = before
		after.State, after.Tasks = connect.Stopped, []connectTaskView{}
	case actTaskRestart:
		if !slices.Contains(ids, *b.Task) {
			return nil, api.NotFound("unknown task: " + strconv.Itoa(*b.Task) + " of " + target)
		}
		ids = []int{*b.Task}
		p.plan.Target = target + "/" + strconv.Itoa(*b.Task)
		before = connectViewOf(b.Connect, cn, ids)
		after = before
		after.Tasks = before.moved(backToRun).Tasks
	case actConnectorRestart:
		switch {
		case !b.IncludeTasks: // the instance of the connector alone
			ids = nil
			before = connectViewOf(b.Connect, cn, ids)
			after = before
			after.State = run
		case !b.OnlyFailed: // the connector and all its tasks
			before = connectViewOf(b.Connect, cn, ids)
			after = before.moved(backToRun)
		default: // the tasks that failed, and the connector if it failed
			ids = nil
			for _, t := range cn.Tasks {
				if t.State == connect.Failed {
					ids = append(ids, t.ID)
				}
			}
			before = connectViewOf(b.Connect, cn, ids)
			after = before
			after.Tasks = before.moved(backToRun).Tasks
			if cn.State == connect.Failed {
				after.State = run
			}
		}
	}
	p.plan.Before, p.plan.After, p.basis = before, after, before

	switch b.Kind {
	case actConnectorPause, actConnectorResume:
		if before.same(after) {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
			break
		}
		if before.failed() {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "failed_stay_failed"})
		}
		if b.Kind == actConnectorPause {
			if topics := topicsOfConnector(cn, cc.snapshot().topics[cn.Name]); len(topics) > 0 {
				code := "pause_source"
				if cn.Type == connect.Sink {
					code = "pause_sink"
				}
				p.plan.Warnings = append(p.plan.Warnings, note{Code: code, Detail: namedTopics(topics)})
			}
		}
	case actConnectorStop:
		if cn.State == connect.Stopped {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "already_stopped"})
			break
		}
		code := "stop_source"
		if cn.Type == connect.Sink {
			code = "stop_sink"
		}
		if topics := topicsOfConnector(cn, cc.snapshot().topics[cn.Name]); len(topics) > 0 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: code, Detail: namedTopics(topics)})
		}
	case actTaskRestart:
		// The connector may have failed itself: it is the task that is restarted.
		if before.Tasks[0].State != connect.Failed {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "restart_healthy"})
		}
	case actConnectorRestart:
		switch {
		case b.OnlyFailed && !before.failed():
			// A connector that runs with no task that failed: nothing for Connect to do.
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "nothing_failed"})
		case !b.OnlyFailed && cn.State != connect.Failed && cn.FailedTasks() == 0:
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "restart_healthy"})
		case !b.IncludeTasks && cn.FailedTasks() > 0:
			// The instance alone does not restart the tasks that failed.
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "restart_tasks_stay", Detail: strconv.Itoa(cn.FailedTasks())})
		}
	}

	p.run = func(ctx context.Context) (any, error) {
		defer cc.gesture(b.Connector)() // its history is left to the reading that follows the gesture and its audit entry
		var err error
		switch b.Kind {
		case actConnectorPause:
			err = cc.client.Pause(ctx, b.Connector)
		case actConnectorResume:
			err = cc.client.Resume(ctx, b.Connector)
		case actConnectorStop:
			err = cc.client.Stop(ctx, b.Connector)
		case actConnectorRestart:
			err = cc.client.Restart(ctx, b.Connector, b.IncludeTasks, b.OnlyFailed)
		default:
			err = cc.client.RestartTask(ctx, b.Connector, *b.Task)
		}
		if err != nil {
			return nil, err
		}
		// What the screens and the problems know of Connect is read again now, not at the
		// next reading: Connect changes the state a moment later, and the screen follows.
		rctx, cancel := context.WithTimeout(ctx, connectSettle)
		defer cancel()
		c.refreshConnect(rctx, cc, true)
		rd := cc.snapshot()
		if rd.err != nil {
			return nil, nil // written, and not seen again: the audit trail has what was asked
		}
		for _, read := range rd.list {
			if read.Name == b.Connector {
				return connectViewOf(b.Connect, read, ids), nil
			}
		}
		return nil, nil
	}
	return p, nil
}

// namedTopics names the first topics of a list, and how many follow.
func namedTopics(topics []string) string {
	if len(topics) <= topicsNamed {
		return strings.Join(topics, ", ")
	}
	return strings.Join(topics[:topicsNamed], ", ") + " +" + strconv.Itoa(len(topics)-topicsNamed)
}
