package clusters

import (
	"context"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/connect"
)

// connector.bulk: one operation on the connectors that a person selected in the list of a Connect cluster, up to bulkMax, each
// one read again just before its turn (see the execution). The plan reads the last reading of the background, as the list does.

// The operations of a bulk, and the most connectors one takes.
const (
	bulkRestartFailed = "restart_failed"
	bulkPause         = "pause"
	bulkResume        = "resume"
	bulkStop          = "stop"
	bulkMax           = 200
)

// bulkReadingAge is how old the last reading of a Connect cluster may be for a bulk to be previewed: two readings.
const bulkReadingAge = 2 * connectEvery

// bulkItem is a connector of the bulk, as it is and as it would be.
type bulkItem struct {
	Connector string      `json:"connector"`
	Class     string      `json:"class,omitempty"`
	View      connectView `json:"view"`
}

// bulkSkip is a connector that the operation does not concern, and why: not_failed, already_paused, not_paused, already_stopped,
// stopped (a pause asked of a stopped connector), unknown_connector.
type bulkSkip struct {
	Connector string `json:"connector"`
	Reason    string `json:"reason"`
}

// bulkView is the connectors of a bulk before or after it.
type bulkView struct {
	Connect string     `json:"connect"`
	Op      string     `json:"op"`
	Items   []bulkItem `json:"items"`
	Skipped []bulkSkip `json:"skipped"`
}

// bulkMove says what an operation does to a connector that it concerns: the view to come, or why it does not. The reading it is given
// is the connector as it was read, in the plan, and as it is at Connect, at the moment of its turn.
func bulkMove(op, connectName string, cn connect.Connector) (before, after connectView, skip string) {
	var ids []int
	for _, t := range cn.Tasks {
		ids = append(ids, t.ID)
	}
	run := connect.Running
	if cn.State == connect.Paused {
		run = connect.Paused
	}
	switch op {
	case bulkRestartFailed:
		ids = nil
		for _, t := range cn.Tasks {
			if t.State == connect.Failed {
				ids = append(ids, t.ID)
			}
		}
		before = connectViewOf(connectName, cn, ids)
		if !before.failed() {
			return before, before, "not_failed"
		}
		after = before
		after.Tasks = before.moved(func(string) string { return run }).Tasks
		if cn.State == connect.Failed {
			after.State = run
		}
	case bulkPause:
		before = connectViewOf(connectName, cn, ids)
		switch {
		case cn.State == connect.Stopped:
			return before, before, "stopped"
		case cn.State == connect.Paused:
			return before, before, "already_paused"
		}
		after = before.moved(pausing)
		if before.same(after) {
			return before, before, "already_paused"
		}
	case bulkResume:
		before = connectViewOf(connectName, cn, ids)
		after = before.moved(resuming)
		if before.same(after) {
			return before, before, "not_paused"
		}
	case bulkStop:
		before = connectViewOf(connectName, cn, ids)
		if cn.State == connect.Stopped {
			return before, before, "already_stopped"
		}
		after = before
		after.State, after.Tasks = connect.Stopped, []connectTaskView{}
	}
	return before, after, ""
}

// bulkKind is the kind of audit entry of a connector that the operation acted on: the one of the same gesture alone.
func bulkKind(op string) string {
	switch op {
	case bulkPause:
		return actConnectorPause
	case bulkResume:
		return actConnectorResume
	case bulkStop:
		return actConnectorStop
	}
	return actConnectorRestart
}

func checkBulkBody(b actionBody) error {
	switch {
	case b.Connect == "":
		return api.BadRequest("connect is required: the name of a Kafka Connect cluster of this cluster")
	case b.Connector != "":
		return api.BadRequest("connector.bulk takes connectors, from one Connect cluster, not connector")
	case b.Task != nil || b.IncludeTasks || b.OnlyFailed:
		return api.BadRequest("task, include_tasks and only_failed apply to the restarts of one connector")
	case !slices.Contains([]string{bulkRestartFailed, bulkPause, bulkResume, bulkStop}, b.Op):
		return api.BadRequest("op is required: restart_failed, pause, resume or stop")
	case len(b.Connectors) == 0:
		return api.BadRequest("connectors is required: 1 to 200 names")
	case len(b.Connectors) > bulkMax:
		return api.Error(http.StatusBadRequest, "too_many", "a bulk takes 200 connectors at most")
	}
	seen := map[string]bool{}
	for _, name := range b.Connectors {
		switch {
		case name == "":
			return api.BadRequest("connectors: a name is empty")
		case seen[name]:
			return api.BadRequest("connectors: " + name + " is named twice")
		}
		seen[name] = true
	}
	return nil
}

func planConnectorBulk(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	if len(c.connects) == 0 {
		return nil, api.Error(http.StatusNotFound, "no_connect", "this cluster has no Kafka Connect")
	}
	if err := checkBulkBody(b); err != nil {
		return nil, err
	}
	cc := c.connectNamed(b.Connect)
	if cc == nil {
		return nil, api.NotFound("unknown Kafka Connect cluster")
	}
	if cc.client == nil {
		return nil, api.Error(http.StatusBadGateway, "connect_unreachable", "Kafka Connect not started: "+cc.err.Error())
	}
	p := &prepared{plan: planOut{Target: b.Connect, Reversible: false}, quiet: true}
	if b.Op == bulkStop && !gatesOf(cc.snapshot().info.Version).Stop {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "unsupported"}) // Connect before 3.5 has no stop
	}
	before := bulkView{Connect: b.Connect, Op: b.Op, Items: []bulkItem{}, Skipped: []bulkSkip{}}
	after := before
	after.Items = []bulkItem{}
	// A bulk is not stale for a connector that moved: each is read again before its turn. What it holds is the operation and the
	// names, which the fingerprint has through the request.
	rd := cc.snapshot()
	if !rd.tried || rd.err != nil || !rd.ok || c.clk.Now().UnixMilli()-rd.okAt > bulkReadingAge.Milliseconds() {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "connect_unreachable"})
	} else {
		byName := make(map[string]connect.Connector, len(rd.list))
		for _, cn := range rd.list {
			byName[cn.Name] = cn
		}
		for _, name := range b.Connectors {
			cn, ok := byName[name]
			if !ok {
				before.Skipped = append(before.Skipped, bulkSkip{name, "unknown_connector"})
				continue
			}
			was, will, skip := bulkMove(b.Op, b.Connect, cn)
			if skip != "" {
				before.Skipped = append(before.Skipped, bulkSkip{name, skip})
				continue
			}
			before.Items = append(before.Items, bulkItem{Connector: name, Class: cn.Class, View: was})
			after.Items = append(after.Items, bulkItem{Connector: name, Class: cn.Class, View: will})
		}
		if len(before.Items) == 0 {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
		}
	}
	after.Skipped = before.Skipped
	p.plan.Before, p.plan.After = before, after
	p.runAudited = func(ctx context.Context, entry int64) (any, error) {
		return runBulk(ctx, c, cc, p, entry, b, after)
	}
	return p, nil
}
