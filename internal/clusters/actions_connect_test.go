package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/auth"
	connectfake "koncierge/internal/connect/fake"
)

// The cluster of these tests is open to actions and joins the fake Connect f over
// HTTP, which a test can break and heal on its own side.
const connectActingYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true}\n    connect: [{name: main, urls: ['%s']}]\n"

func connectActing(t *testing.T, h http.Handler) *rig {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	r := rigWith(t, fmt.Sprintf(connectActingYAML, srv.URL))
	r.run(2)
	r.c.readConnects(r.ctx, true)
	return r
}

func connectBody(kind, connector string) actionBody {
	return actionBody{Kind: kind, Connect: "main", Connector: connector}
}

func taskBody(connector string, id int) actionBody {
	b := connectBody(actTaskRestart, connector)
	b.Task = &id
	return b
}

func restartBody(connector string, includeTasks, onlyFailed bool) actionBody {
	b := connectBody(actConnectorRestart, connector)
	b.IncludeTasks, b.OnlyFailed = includeTasks, onlyFailed
	return b
}

func viewIn(t *testing.T, raw json.RawMessage) connectView {
	t.Helper()
	var v connectView
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("view %s: %v", raw, err)
	}
	return v
}

// states reads the state of a connector and of its tasks at the fake, as an operator who looks there would.
func states(t *testing.T, f *connectfake.Connect, name string) string {
	t.Helper()
	state, tasks, ok := f.State(name)
	if !ok {
		t.Fatalf("no connector %q", name)
	}
	return state + " " + strings.Join(tasks, ",")
}

func warnCodes(p planIn) []string {
	out := []string{}
	for _, n := range p.Warnings {
		out = append(out, n.Code)
	}
	return out
}

func TestAConnectorIsPausedAndResumedThroughAPreview(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	pause := connectBody(actConnectorPause, "orders-source")

	p := r.plan(pause)
	if len(p.Blockers) != 0 || p.Target != "main/orders-source" || !p.Reversible || p.Destructive || p.Fingerprint == "" || p.Kind != actConnectorPause {
		t.Fatalf("plan: %+v", p)
	}
	// It says what the connector is, and what it would be; a source that stops no longer writes to its topics.
	before, after := viewIn(t, p.Before), viewIn(t, p.After)
	if before.Connect != "main" || before.Connector != "orders-source" || before.State != "RUNNING" || len(before.Tasks) != 2 || before.Tasks[0] != (connectTaskView{0, "RUNNING"}) {
		t.Errorf("before: %+v", before)
	}
	if after.State != "PAUSED" || after.Tasks[0].State != "PAUSED" || after.Tasks[1].State != "PAUSED" {
		t.Errorf("after: %+v", after)
	}
	if len(p.Warnings) != 1 || p.Warnings[0] != (note{Code: "pause_source", Detail: "orders"}) {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	// A preview writes nothing.
	if got := states(t, f, "orders-source"); got != "RUNNING RUNNING,RUNNING" {
		t.Fatalf("the plan wrote: %s", got)
	}

	status, out := r.execute(pause, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if got := states(t, f, "orders-source"); got != "PAUSED PAUSED,PAUSED" {
		t.Errorf("Connect: %s", got)
	}
	// The answer is the state read again; the list and the problems know it at once, not 30 s later.
	var done struct{ Result connectView }
	if err := json.Unmarshal(out, &done); err != nil || done.Result.State != "PAUSED" || len(done.Result.Tasks) != 2 || done.Result.Tasks[1].State != "PAUSED" {
		t.Errorf("answer: %s", out)
	}
	for _, it := range r.connectList("").Items {
		if it.Name == "orders-source" && (it.State != "PAUSED" || it.Health != "PAUSED" || it.TaskStates["PAUSED"] != 2) {
			t.Errorf("the list after the pause: %+v", it)
		}
	}
	a := r.lastAudit()
	var details struct{ Before, After, Result connectView }
	if a.Action != "action.connector.pause" || a.Target != "demo/main/orders-source" {
		t.Fatalf("audit: %+v", a)
	}
	if err := json.Unmarshal(a.Details, &details); err != nil || details.Before.State != "RUNNING" || details.After.State != "PAUSED" || details.Result.State != "PAUSED" {
		t.Errorf("audit details: %s", a.Details)
	}

	// Paused already: nothing to do, for the preview and for the execution.
	again := r.plan(pause)
	if !again.blockedBy("no_change") || len(again.Warnings) != 0 {
		t.Errorf("again: %+v", again)
	}
	if status, out := r.execute(pause, again.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("execute again: %d %s", status, out)
	}

	resume := connectBody(actConnectorResume, "orders-source")
	p = r.plan(resume)
	if len(p.Blockers) != 0 || len(p.Warnings) != 0 || !p.Reversible {
		t.Fatalf("resume plan: %+v", p)
	}
	if status, out := r.execute(resume, p.Fingerprint, ""); status != 200 {
		t.Fatalf("resume: %d %s", status, out)
	}
	if got := states(t, f, "orders-source"); got != "RUNNING RUNNING,RUNNING" {
		t.Errorf("Connect after the resume: %s", got)
	}
	if a := r.lastAudit(); a.Action != "action.connector.resume" || a.Target != "demo/main/orders-source" {
		t.Errorf("audit of the resume: %+v", a)
	}
	if !r.plan(resume).blockedBy("no_change") {
		t.Error("a connector that runs has nothing to resume")
	}
}

func TestWhatAPauseAndAResumeSayAndRefuse(t *testing.T) {
	r := connectActing(t, connectfake.Demo())
	type want struct {
		blocked  bool
		warnings []string
		detail   string // of the first warning that has one
		after    string // the state of the connector and of its tasks
	}
	for name, tc := range map[string]struct {
		body actionBody
		want want
	}{
		"a sink says what it stops reading":           {connectBody(actConnectorPause, "warehouse-sink"), want{warnings: []string{"pause_sink"}, detail: "payments", after: "PAUSED PAUSED,PAUSED"}},
		"what failed stays failed":                    {connectBody(actConnectorPause, "audit-sink"), want{warnings: []string{"failed_stay_failed", "pause_sink"}, detail: "audit-log", after: "PAUSED PAUSED,FAILED"}},
		"a connector already paused":                  {connectBody(actConnectorPause, "clickstream-archive"), want{blocked: true, after: "PAUSED PAUSED"}},
		"a connector that runs has nothing to resume": {connectBody(actConnectorResume, "orders-source"), want{blocked: true, after: "RUNNING RUNNING,RUNNING"}},
		"a paused connector resumes":                  {connectBody(actConnectorResume, "clickstream-archive"), want{after: "RUNNING RUNNING"}},
		"a failed task is not resumed":                {connectBody(actConnectorResume, "audit-sink"), want{blocked: true, after: "RUNNING RUNNING,FAILED"}},
	} {
		p := r.plan(tc.body)
		if p.blockedBy("no_change") != tc.want.blocked {
			t.Errorf("%s: blockers %+v", name, p.Blockers)
		}
		if tc.want.blocked && len(p.Warnings) != 0 {
			t.Errorf("%s: a blocked plan warns %+v", name, p.Warnings)
		}
		if !tc.want.blocked && !slices.Equal(warnCodes(p), append([]string{}, tc.want.warnings...)) {
			t.Errorf("%s: warnings %v, want %v", name, warnCodes(p), tc.want.warnings)
		}
		if tc.want.detail != "" && !slices.ContainsFunc(p.Warnings, func(n note) bool { return n.Detail == tc.want.detail }) {
			t.Errorf("%s: no warning with %q: %+v", name, tc.want.detail, p.Warnings)
		}
		v := viewIn(t, p.After)
		got := v.State + " "
		for i, tk := range v.Tasks {
			if i > 0 {
				got += ","
			}
			got += tk.State
		}
		if got != tc.want.after {
			t.Errorf("%s: after %q, want %q", name, got, tc.want.after)
		}
	}
	// A failed connector that has only running tasks left has nothing to resume or pause but its tasks.
	f := connectfake.Demo()
	f.FailConnector("orders-source", "boom")
	r = connectActing(t, f)
	if p := r.plan(connectBody(actConnectorResume, "orders-source")); !p.blockedBy("no_change") {
		t.Errorf("resume of a failed connector: %+v", p)
	}
	if p := r.plan(connectBody(actConnectorPause, "orders-source")); p.blockedBy("no_change") || viewIn(t, p.After).State != "FAILED" || viewIn(t, p.After).Tasks[0].State != "PAUSED" {
		t.Errorf("pause of a failed connector: %+v", p)
	}
}

func TestAConnectorIsRestartedAloneWithItsTasksOrWithTheTasksThatFailed(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)

	// The instance alone: the tasks that failed stay as they are, and the preview says so.
	alone := restartBody("audit-sink", false, false)
	p := r.plan(alone)
	if len(p.Blockers) != 0 || p.Reversible || p.Destructive || !slices.Equal(warnCodes(p), []string{"restart_tasks_stay"}) || p.Warnings[0].Detail != "1" {
		t.Fatalf("alone: %+v", p)
	}
	if b, a := viewIn(t, p.Before), viewIn(t, p.After); b.State != "RUNNING" || len(b.Tasks) != 0 || a.State != "RUNNING" || len(a.Tasks) != 0 {
		t.Errorf("alone, before %+v after %+v", b, a)
	}
	if status, out := r.execute(alone, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute alone: %d %s", status, out)
	}
	if got := states(t, f, "audit-sink"); got != "RUNNING RUNNING,FAILED" {
		t.Errorf("after the instance alone: %s", got)
	}
	if a := r.lastAudit(); a.Action != "action.connector.restart" || a.Target != "demo/main/audit-sink" {
		t.Errorf("audit: %+v", a)
	}

	// The tasks that failed only: the task is the only one in the preview.
	failed := restartBody("audit-sink", true, true)
	p = r.plan(failed)
	b, a := viewIn(t, p.Before), viewIn(t, p.After)
	if len(p.Blockers) != 0 || len(p.Warnings) != 0 || len(b.Tasks) != 1 || b.Tasks[0] != (connectTaskView{1, "FAILED"}) || b.State != "RUNNING" || a.State != "RUNNING" || a.Tasks[0] != (connectTaskView{1, "RUNNING"}) {
		t.Fatalf("failed: %+v / %+v %+v", p, b, a)
	}
	if status, out := r.execute(failed, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute failed: %d %s", status, out)
	}
	if got := states(t, f, "audit-sink"); got != "RUNNING RUNNING,RUNNING" {
		t.Errorf("after the tasks that failed: %s", got)
	}
	// What is not failed any more is not offered a restart of the failed.
	if !r.plan(failed).blockedBy("nothing_failed") {
		t.Error("nothing failed: nothing to restart")
	}

	// All the tasks: every one is in the preview, and the connector too.
	f.FailTask("orders-source", 0, "boom")
	all := restartBody("orders-source", true, false)
	p = r.plan(all)
	b, a = viewIn(t, p.Before), viewIn(t, p.After)
	if len(p.Blockers) != 0 || len(p.Warnings) != 0 || len(b.Tasks) != 2 || b.Tasks[0].State != "FAILED" || a.Tasks[0].State != "RUNNING" || a.Tasks[1].State != "RUNNING" {
		t.Fatalf("all: %+v / %+v %+v", p, b, a)
	}
	if status, out := r.execute(all, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute all: %d %s", status, out)
	}
	if got := states(t, f, "orders-source"); got != "RUNNING RUNNING,RUNNING" {
		t.Errorf("after all the tasks: %s", got)
	}

	// A connector that failed itself: the instance alone is the restart, and the preview has it run.
	f.FailConnector("orders-source", "boom")
	p = r.plan(restartBody("orders-source", false, false))
	if b, a := viewIn(t, p.Before), viewIn(t, p.After); len(p.Warnings) != 0 || b.State != "FAILED" || a.State != "RUNNING" {
		t.Errorf("a connector that failed: %+v %+v %+v", p.Warnings, b, a)
	}
	// With "only what failed", the connector is restarted because it failed, and the tasks that did.
	p = r.plan(restartBody("orders-source", true, true))
	if b, a := viewIn(t, p.Before), viewIn(t, p.After); p.blockedBy("nothing_failed") || b.State != "FAILED" || a.State != "RUNNING" || len(b.Tasks) != 0 {
		t.Errorf("only what failed: %+v %+v %+v", p.Blockers, b, a)
	}
}

func TestARestartOfWhatRunsIsWarnedOfAndAPausedConnectorStaysPaused(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	for name, tc := range map[string]struct {
		body actionBody
		want []string
	}{
		"the instance of a connector that runs":  {restartBody("orders-source", false, false), []string{"restart_healthy"}},
		"all the tasks of a connector that runs": {restartBody("orders-source", true, false), []string{"restart_healthy"}},
		"a task that runs":                       {taskBody("orders-source", 0), []string{"restart_healthy"}},
		"a task that failed":                     {taskBody("audit-sink", 1), nil},
		"a task, the other failed":               {taskBody("audit-sink", 0), []string{"restart_healthy"}},
	} {
		if p := r.plan(tc.body); len(p.Blockers) != 0 || !slices.Equal(warnCodes(p), append([]string{}, tc.want...)) {
			t.Errorf("%s: %+v", name, p)
		}
	}
	// The restart does not resume: the preview shows the connector and its tasks still paused.
	p := r.plan(restartBody("clickstream-archive", true, false))
	if a := viewIn(t, p.After); a.State != "PAUSED" || a.Tasks[0].State != "PAUSED" {
		t.Errorf("a paused connector restarted: %+v", a)
	}
	p = r.plan(taskBody("clickstream-archive", 0))
	if a := viewIn(t, p.After); a.State != "PAUSED" || a.Tasks[0].State != "PAUSED" {
		t.Errorf("a paused task restarted: %+v", a)
	}
	// It is the task that is restarted: a task that runs under a connector that failed is a task that runs.
	f.FailConnector("orders-source", "boom")
	if p := r.plan(taskBody("orders-source", 0)); !slices.Equal(warnCodes(p), []string{"restart_healthy"}) {
		t.Errorf("a task under a connector that failed: %+v", p)
	}
}

func TestATaskIsRestartedThroughAPreview(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	body := taskBody("audit-sink", 1)
	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Warnings) != 0 || p.Target != "main/audit-sink/1" || p.Reversible || p.Destructive {
		t.Fatalf("plan: %+v", p)
	}
	b, a := viewIn(t, p.Before), viewIn(t, p.After)
	if b.Connector != "audit-sink" || b.State != "RUNNING" || len(b.Tasks) != 1 || b.Tasks[0] != (connectTaskView{1, "FAILED"}) || a.Tasks[0] != (connectTaskView{1, "RUNNING"}) {
		t.Errorf("before %+v after %+v", b, a)
	}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if got := states(t, f, "audit-sink"); got != "RUNNING RUNNING,RUNNING" {
		t.Errorf("Connect: %s", got)
	}
	var done struct{ Result connectView }
	if err := json.Unmarshal(out, &done); err != nil || len(done.Result.Tasks) != 1 || done.Result.Tasks[0] != (connectTaskView{1, "RUNNING"}) {
		t.Errorf("answer: %s", out)
	}
	if a := r.lastAudit(); a.Action != "action.task.restart" || a.Target != "demo/main/audit-sink/1" {
		t.Errorf("audit: %+v", a)
	}
	// The problem of the failed connector ends at once, and the journal says that it ran again.
	if _, ok := issueByID(t, r, "connector_failed:main/audit-sink"); ok {
		t.Error("the problem stays after the restart")
	}
	// The journal says it once the gesture is over and its audit entry stands: at the first reading after the settle.
	r.clk.Advance(11 * time.Second)
	r.run(2)
	r.c.ReadConnectNow(r.ctx)
	var recovered bool
	for _, e := range r.events("connector.recovered") {
		recovered = recovered || e.Subject == "main/audit-sink"
	}
	if !recovered {
		t.Error("no connector.recovered in the journal")
	}
}

// What the demonstration promises: the cause of the failure stays, so the task fails
// again a while after it was restarted, and the screens find it failed again.
func TestTheTaskOfTheDemonstrationFailsAgainAfterARestart(t *testing.T) {
	f := connectfake.Demo()
	var now atomic.Int64
	now.Store(time.Now().UnixNano())
	f.SetClock(func() time.Time { return time.Unix(0, now.Load()) })
	r := connectActing(t, f)
	r.apply(taskBody("audit-sink", 1))
	if got := states(t, f, "audit-sink"); got != "RUNNING RUNNING,RUNNING" {
		t.Fatalf("right after: %s", got)
	}
	now.Add(int64(connectfake.PoisonDelay + time.Second))
	// The detail does not read Connect: the failure comes with the next reading, 30 s at most after it.
	r.c.ReadConnectNow(r.ctx)
	var d connectorOut
	if status := r.get("/api/v1/clusters/demo/connect/main/audit-sink", &d); status != 200 || d.Tasks[1].State != "FAILED" || d.Health != "FAILED" {
		t.Fatalf("detail: %d %+v", status, d)
	}
	// The list and the problems follow it.
	if _, ok := issueByID(t, r, "connector_failed:main/audit-sink"); !ok {
		t.Error("the problem did not come back")
	}
}

func TestARequestThatSaysNothingUsableIsRefused(t *testing.T) {
	r := connectActing(t, connectfake.Demo())
	three := 3
	neg := -1
	for name, body := range map[string]actionBody{
		"no Connect cluster":        {Kind: actConnectorPause, Connector: "orders-source"},
		"no connector":              {Kind: actConnectorPause, Connect: "main"},
		"only_failed alone":         {Kind: actConnectorRestart, Connect: "main", Connector: "orders-source", OnlyFailed: true},
		"include_tasks on a pause":  {Kind: actConnectorPause, Connect: "main", Connector: "orders-source", IncludeTasks: true},
		"only_failed on a resume":   {Kind: actConnectorResume, Connect: "main", Connector: "orders-source", OnlyFailed: true},
		"include_tasks on a task":   {Kind: actTaskRestart, Connect: "main", Connector: "audit-sink", Task: &three, IncludeTasks: true},
		"a task of a pause":         {Kind: actConnectorPause, Connect: "main", Connector: "orders-source", Task: &three},
		"a task of a restart":       {Kind: actConnectorRestart, Connect: "main", Connector: "orders-source", Task: &three},
		"a task restart without it": {Kind: actTaskRestart, Connect: "main", Connector: "audit-sink"},
		"a task number below 0":     {Kind: actTaskRestart, Connect: "main", Connector: "audit-sink", Task: &neg},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	// What is not there is not found: the Connect cluster, the connector, the task.
	for name, body := range map[string]actionBody{
		"another Connect cluster": {Kind: actConnectorPause, Connect: "other", Connector: "orders-source"},
		"another connector":       {Kind: actConnectorRestart, Connect: "main", Connector: "nobody"},
		"another task":            {Kind: actTaskRestart, Connect: "main", Connector: "audit-sink", Task: &three},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 404 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	// A name with a slash is one name, and is not found.
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", connectBody(actConnectorPause, "a/b")); status != 404 {
		t.Errorf("a name with a slash: %d", status)
	}
}

func TestAClusterWithoutConnectHasNothingToPause(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	status, out := r.post("/api/v1/clusters/demo/actions/plan", connectBody(actConnectorPause, "orders-source"))
	if status != 404 || !strings.Contains(string(out), `"no_connect"`) {
		t.Errorf("%d %s", status, out)
	}
}

// The change needs an operator, an open cluster and a Connect: the answers tell which door is shut.
func TestOnlyAnOperatorOfAnOpenClusterActsOnConnect(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, actions: {enabled: true}, connect: [{name: main, sim: true}]}
  - {id: b, sim: small, actions: {enabled: true}, connect: [{name: main, sim: true}]}
  - {id: c, sim: small, connect: [{name: main, sim: true}]}
  - {id: d, sim: small, actions: {enabled: true}}
  - {id: e, sim: small, actions: {enabled: true}, connect: [{name: main, sim: true}]}
`)
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleOperator, "d": auth.RoleOperator, "e": auth.RoleNone})
	alice := rr.must("alice", localPassword)
	for _, body := range []actionBody{connectBody(actConnectorPause, "orders-source"), restartBody("audit-sink", true, true), taskBody("audit-sink", 1)} {
		for id, want := range map[string]map[string]int{
			"a": {"plan": 200, "execute": 409}, // the execution wants the fingerprint of a preview
			"b": {"plan": 403, "execute": 403}, // a reader
			"c": {"plan": 403, "execute": 403}, // actions are not enabled
			"d": {"plan": 404, "execute": 404}, // no Connect
			"e": {"plan": 404, "execute": 404}, // no role: a cluster that does not exist
		} {
			for path, status := range want {
				got, out := alice.do("POST", "/api/v1/clusters/"+id+"/actions/"+path, body)
				if got != status {
					t.Errorf("%s %s on %s: %d %s", body.Kind, path, id, got, out)
				}
				switch id {
				case "b":
					if !strings.Contains(out, `"forbidden"`) {
						t.Errorf("%s on b: %s", path, out)
					}
				case "c":
					if !strings.Contains(out, `"actions_disabled"`) {
						t.Errorf("%s on c: %s", path, out)
					}
				case "d":
					if !strings.Contains(out, `"no_connect"`) {
						t.Errorf("%s on d: %s", path, out)
					}
				}
			}
		}
	}
	// Nothing was written by the refusals.
	if entries, err := rr.st.Audits(context.Background(), 50, 0); err != nil {
		t.Fatal(err)
	} else {
		for _, e := range entries {
			if strings.HasPrefix(e.Action, "action.connector.") || strings.HasPrefix(e.Action, "action.task.") {
				t.Errorf("an action in the audit trail: %+v", e)
			}
		}
	}
}

// What was previewed is not run on a Connect that moved.
func TestThePlanOfAnActionGoesStaleWhenConnectMoves(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	pause := connectBody(actConnectorPause, "orders-source")

	// Someone pauses it first: the plan is stale, and so is nothing to do.
	p := r.plan(pause)
	f.Pause("orders-source")
	if status, out := r.execute(pause, p.Fingerprint, ""); status != 409 {
		t.Fatalf("paused meanwhile: %d %s", status, out)
	}

	// A task that fails meanwhile changes the preview of a restart of all.
	all := restartBody("warehouse-sink", true, false)
	p = r.plan(all)
	f.FailTask("warehouse-sink", 1, "boom")
	if status, out := r.execute(all, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("a task failed meanwhile: %d %s", status, out)
	}
	if got := states(t, f, "warehouse-sink"); got != "RUNNING RUNNING,FAILED" {
		t.Errorf("the stale plan restarted: %s", got)
	}

	// A fingerprint is for the request it was shown for: that of a pause does not run a restart.
	f.Heal("warehouse-sink")
	pauseSink := connectBody(actConnectorPause, "warehouse-sink")
	p = r.plan(pauseSink)
	if status, out := r.execute(all, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("another request: %d %s", status, out)
	}
	if status, out := r.execute(pauseSink, "", ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("without a fingerprint: %d %s", status, out)
	}
	if got := states(t, f, "warehouse-sink"); got != "RUNNING RUNNING,RUNNING" {
		t.Errorf("nothing should have run: %s", got)
	}
}

// Connect refuses while its workers rebalance: the failure is told, audited, and nothing changed.
func TestAConnectThatRefusesTheChangeIsToldAndAudited(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	for _, body := range []actionBody{connectBody(actConnectorPause, "orders-source"), restartBody("audit-sink", true, false), taskBody("audit-sink", 1)} {
		p := r.plan(body)
		f.Rebalance(true)
		status, out := r.execute(body, p.Fingerprint, "")
		if status != 502 || !strings.Contains(string(out), `"action_failed"`) || !strings.Contains(string(out), "worker rebalance") {
			t.Fatalf("%s refused: %d %s", body.Kind, status, out)
		}
		a := r.lastAudit()
		if a.Action != "action.failed."+body.Kind || !strings.HasPrefix(a.Target, "demo/main/") || !strings.Contains(string(a.Details), "worker rebalance") {
			t.Errorf("audit: %+v %s", a, a.Details)
		}
		f.Rebalance(false)
	}
	if got := states(t, f, "orders-source") + "|" + states(t, f, "audit-sink"); got != "RUNNING RUNNING,RUNNING|RUNNING RUNNING,FAILED" {
		t.Errorf("a refused change changed something: %s", got)
	}
	// And it goes through once the workers are done.
	body := connectBody(actConnectorPause, "orders-source")
	r.apply(body)
	if got := states(t, f, "orders-source"); got != "PAUSED PAUSED,PAUSED" {
		t.Errorf("after the rebalance: %s", got)
	}
}

func TestAConnectThatDoesNotAnswerIsABadGatewayForTheActionsToo(t *testing.T) {
	srv := httptest.NewServer(connectfake.Demo())
	r := rigWith(t, fmt.Sprintf(connectActingYAML, srv.URL))
	r.run(2)
	body := connectBody(actConnectorPause, "orders-source")
	p := r.plan(body)
	srv.Close()
	// Between the preview and the click: the execution reads again, and cannot.
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), `"connect_unreachable"`) {
		t.Errorf("execute: %d %s", status, out)
	}
	status, out = r.post("/api/v1/clusters/demo/actions/plan", body)
	if status != 502 || !strings.Contains(string(out), `"connect_unreachable"`) || !strings.Contains(string(out), "no address answers") {
		t.Errorf("plan: %d %s", status, out)
	}
	// A Connect that could not even be built says so.
	r = rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true}\n    connect: [{name: main, urls: ['https://connect:8083'], tls: {ca_file: /nope/ca.pem}}]\n")
	r.run(2)
	status, out = r.post("/api/v1/clusters/demo/actions/plan", body)
	if status != 502 || !strings.Contains(string(out), "not started") {
		t.Errorf("a Connect that was not built: %d %s", status, out)
	}
}

// A connector that is changed from outside is seen at the next reading: the detail, like the list, serves the last one. The person
// who has just acted on it asks for it read now (settle=1, an operator's), and the list, the problems and the journal follow.
func TestADetailThatDisagreesWithTheLastReadingHasConnectReadAgain(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	f.Pause("orders-source")
	if it := r.itemNamed("orders-source"); it.State != "RUNNING" {
		t.Fatalf("the list is the last reading: %+v", it)
	}
	var d connectorOut
	if status := r.get("/api/v1/clusters/demo/connect/main/orders-source", &d); status != 200 || d.State != "RUNNING" {
		t.Fatalf("the detail is the last reading too: %d %+v", status, d)
	}
	if it := r.itemNamed("orders-source"); it.State != "RUNNING" {
		t.Errorf("the list after the detail: %+v", it)
	}
	r.clk.Advance(31 * time.Second)
	r.c.ReadConnectNow(r.ctx)
	if status := r.get("/api/v1/clusters/demo/connect/main/orders-source", &d); status != 200 || d.State != "PAUSED" {
		t.Fatalf("detail after the next reading: %d %+v", status, d)
	}
	// With settle, by an operator: the connector is read now, and the list follows.
	f.SetState("orders-source", "RUNNING")
	f.SetTaskState("orders-source", 0, "RUNNING")
	f.SetTaskState("orders-source", 1, "RUNNING")
	if status := r.get("/api/v1/clusters/demo/connect/main/orders-source?settle=1", &d); status != 200 || d.State != "RUNNING" {
		t.Fatalf("detail settled: %d %+v", status, d)
	}
	if it := r.itemNamed("orders-source"); it.State != "RUNNING" || it.Health != "RUNNING" {
		t.Errorf("the list after the detail settled: %+v", it)
	}
	// A detail that agrees does not have Connect asked again.
	h := newPathCounter(f)
	r = connectActing(t, h)
	before := h.count("/connectors")
	r.get("/api/v1/clusters/demo/connect/main/orders-source?settle=1", nil)
	r.get("/api/v1/clusters/demo/connect/main/orders-source?settle=1", nil)
	if n := h.count("/connectors") - before; n != 0 {
		t.Errorf("the list was read %d times for details that agree", n)
	}
}

// settle is for the person who acts: a reader who sends it is refused, and one who does not reads the detail.
func TestOnlyAnOperatorSettlesTheDetailOfAConnector(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, actions: {enabled: true}, connect: [{name: main, sim: true}]}
`)
	rr.addLocal("rita", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	rr.addLocal("oscar", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	c, _ := rr.reg.Get("a")
	c.ReadConnectNow(context.Background())
	path := "/api/v1/clusters/a/connect/main/orders-source"
	rita, oscar := rr.must("rita", localPassword), rr.must("oscar", localPassword)
	if status, out := rita.do("GET", path, nil); status != 200 {
		t.Errorf("a reader reads the detail: %d %s", status, out)
	}
	if status, out := rita.do("GET", path+"?settle=1", nil); status != 403 {
		t.Errorf("a reader that settles: %d %s", status, out)
	}
	if status, out := oscar.do("GET", path+"?settle=1", nil); status != 200 {
		t.Errorf("an operator that settles: %d %s", status, out)
	}
}

func (r *rig) itemNamed(name string) connectorItem {
	r.t.Helper()
	for _, it := range r.connectList("").Items {
		if it.Name == name {
			return it
		}
	}
	r.t.Fatalf("no connector %q", name)
	return connectorItem{}
}

// The trail of an action holds the states, never a configuration, a trace or a secret - nor the
// secret that Connect repeats in the reason it gives for a refusal.
func TestNoSecretIsInTheAuditTrailOfAnAction(t *testing.T) {
	const secret = connectfake.Secret
	f := connectfake.Demo()
	f.FailTask("orders-source", 0, "org.postgresql.util.PSQLException: password authentication failed (password="+secret+")")
	var refuse atomic.Bool
	r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if refuse.Load() && req.Method == http.MethodPost {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error_code":500,"message":"Failed to restart connector (password=` + secret + `)"}`))
			return
		}
		f.ServeHTTP(w, req)
	}))
	r.apply(restartBody("orders-source", true, true))
	r.apply(connectBody(actConnectorPause, "orders-source"))
	r.apply(connectBody(actConnectorResume, "orders-source"))
	refuse.Store(true)
	body := taskBody("orders-source", 0)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || strings.Contains(string(out), secret) || !strings.Contains(string(out), "password="+"********") {
		t.Errorf("refused: %d %s", status, out)
	}
	_, audit := r.rawGet("/api/v1/audit?limit=500")
	for _, want := range []string{"action.connector.restart", "action.connector.pause", "action.connector.resume", "action.failed.task.restart"} {
		if !strings.Contains(string(audit), want) {
			t.Errorf("the audit trail does not hold %q: the search proves nothing", want)
		}
	}
	if strings.Contains(string(audit), secret) || strings.Contains(string(audit), "connection.password") {
		t.Errorf("the audit trail tells a secret: %s", audit)
	}
}

func TestAConnectorIsStoppedThroughAPreviewAndResumed(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	stop := connectBody(actConnectorStop, "audit-sink")

	p := r.plan(stop)
	if len(p.Blockers) != 0 || !p.Reversible || p.Destructive || p.Kind != actConnectorStop {
		t.Fatalf("plan: %+v", p)
	}
	before, after := viewIn(t, p.Before), viewIn(t, p.After)
	if before.State != "RUNNING" || len(before.Tasks) != 2 || after.State != "STOPPED" || len(after.Tasks) != 0 {
		t.Errorf("a stop frees every task, the one that failed too: %+v -> %+v", before, after)
	}
	if len(p.Warnings) != 1 || p.Warnings[0] != (note{Code: "stop_sink", Detail: "audit-log"}) {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	if got := states(t, f, "audit-sink"); got != "RUNNING RUNNING,FAILED" {
		t.Fatalf("the plan wrote: %s", got)
	}
	if status, out := r.execute(stop, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if got := states(t, f, "audit-sink"); got != "STOPPED " {
		t.Errorf("Connect: %q", got)
	}
	if a := r.lastAudit(); a.Action != "action.connector.stop" || a.Target != "demo/main/audit-sink" {
		t.Errorf("audit: %+v", a)
	}
	// A source says what stops being written; a connector that is stopped has nothing to stop.
	if w := r.plan(connectBody(actConnectorStop, "orders-source")).Warnings; len(w) != 1 || w[0].Code != "stop_source" {
		t.Errorf("source: %+v", w)
	}
	if !r.plan(stop).blockedBy("already_stopped") {
		t.Error("a stopped connector is not stopped again")
	}
	resume := connectBody(actConnectorResume, "audit-sink")
	if status, out := r.execute(resume, r.plan(resume).Fingerprint, ""); status != 200 {
		t.Fatalf("resume: %d %s", status, out)
	}
	if got := states(t, f, "audit-sink"); got != "RUNNING RUNNING,RUNNING" {
		t.Errorf("Connect after the resume: %s", got)
	}
}

func TestAClusterConnectDrivenByARepositoryWarnsOfAnOverwrite(t *testing.T) {
	for managed, want := range map[string]bool{"": false, "none": false, "repository": true} {
		f := connectfake.Demo()
		srv := httptest.NewServer(f)
		yaml := strings.Replace(fmt.Sprintf(connectActingYAML, srv.URL), "urls:", "managed: '"+managed+"', urls:", 1)
		r := rigWith(t, yaml)
		r.run(2)
		r.c.readConnects(r.ctx, true)
		for _, body := range []actionBody{connectBody(actConnectorPause, "orders-source"), connectBody(actConnectorStop, "orders-source"), restartBody("audit-sink", true, true), taskBody("audit-sink", 1)} {
			got := slices.Contains(warnCodes(r.plan(body)), "managed_elsewhere")
			if got != want {
				t.Errorf("managed %q, %s: warned %v", managed, body.Kind, got)
			}
		}
		if got := r.connectList("").Clusters[0].Managed; got != managed {
			t.Errorf("the list says %q for %q", got, managed)
		}
		srv.Close()
	}
}
