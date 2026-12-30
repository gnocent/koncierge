package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

// failedSinks adds n sinks to f, each with its task 0 failed.
func failedSinks(f *connectfake.Connect, n int) []string {
	names := make([]string, n)
	for i := range n {
		names[i] = fmt.Sprintf("es-sink-%02d", i)
		f.Add(connectfake.Spec{Name: names[i], Type: "sink", Tasks: 2, Topics: []string{"orders"}, Config: map[string]string{"connector.class": "x.ElasticsearchSinkConnector", "topics": "orders"}})
		f.FailTask(names[i], 0, "boom")
	}
	return names
}

func bulkBody(op string, names ...string) actionBody {
	return actionBody{Kind: actConnectorBulk, Connect: "main", Op: op, Connectors: names}
}

func bulkViewIn(t *testing.T, p planIn) (before, after bulkView) {
	t.Helper()
	if err := json.Unmarshal(p.Before, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(p.After, &after); err != nil {
		t.Fatal(err)
	}
	return
}

func TestTheBulkPlanSaysWhatEachConnectorBecomesAndWhoIsSkipped(t *testing.T) {
	f := connectfake.Demo()
	names := failedSinks(f, 23)
	f.Heal(names[22]) // restarted since
	r := connectActing(t, f)
	r.c.ReadConnectNow(r.ctx)

	p := r.plan(bulkBody(bulkRestartFailed, names...))
	if len(p.Blockers) != 0 || p.Target != "main" || p.Reversible || p.Destructive || p.Kind != actConnectorBulk {
		t.Fatalf("plan: %+v", p)
	}
	before, after := bulkViewIn(t, p)
	if len(after.Items) != 22 || len(after.Skipped) != 1 || after.Skipped[0] != (bulkSkip{names[22], "not_failed"}) {
		t.Fatalf("22 and one skipped: %d items, %+v", len(after.Items), after.Skipped)
	}
	if v := before.Items[0].View; v.State != "RUNNING" || len(v.Tasks) != 1 || v.Tasks[0].State != "FAILED" || after.Items[0].View.Tasks[0].State != "RUNNING" {
		t.Errorf("only the task that failed is in the view: %+v -> %+v", v, after.Items[0].View)
	}
	if got := states(t, f, names[0]); got != "RUNNING FAILED,RUNNING" {
		t.Errorf("the plan wrote: %s", got)
	}

	// The others: a pause skips the stopped, a stop the stopped, a resume what runs; an unknown name is said.
	r.apply(connectBody(actConnectorStop, "orders-source"))
	r.c.ReadConnectNow(r.ctx)
	_, after = bulkViewIn(t, r.plan(bulkBody(bulkPause, "orders-source", "warehouse-sink", "clickstream-archive", "nope")))
	reasons := map[string]string{}
	for _, s := range after.Skipped {
		reasons[s.Connector] = s.Reason
	}
	if reasons["orders-source"] != "stopped" || reasons["clickstream-archive"] != "already_paused" || reasons["nope"] != "unknown_connector" || len(after.Items) != 1 {
		t.Errorf("pause: %+v %+v", reasons, after.Items)
	}
	_, after = bulkViewIn(t, r.plan(bulkBody(bulkStop, "orders-source", "warehouse-sink")))
	if len(after.Items) != 1 || after.Items[0].View.State != "STOPPED" || len(after.Items[0].View.Tasks) != 0 || after.Skipped[0].Reason != "already_stopped" {
		t.Errorf("stop: %+v %+v", after.Items, after.Skipped)
	}
	if p := r.plan(bulkBody(bulkResume, "warehouse-sink")); !p.blockedBy("no_change") {
		t.Errorf("a resume of what runs: %+v", p.Blockers)
	}
	_, after = bulkViewIn(t, r.plan(bulkBody(bulkResume, "orders-source", "clickstream-archive")))
	if len(after.Items) != 2 {
		t.Errorf("a resume takes the stopped and the paused: %+v", after.Items)
	}
}

func TestTheBulkPlanRefusesWhatIsTooBigOrReadTooLongAgo(t *testing.T) {
	f := connectfake.Demo()
	names := failedSinks(f, 201)
	r := connectActing(t, f)
	r.c.ReadConnectNow(r.ctx)

	if status, out := r.post("/api/v1/clusters/demo/actions/plan", bulkBody(bulkRestartFailed, names...)); status != 400 || !strings.Contains(string(out), "too_many") {
		t.Errorf("201 names: %d %s", status, out)
	}
	for name, body := range map[string]actionBody{
		"no op":        bulkBody("", "orders-source"),
		"another op":   bulkBody("delete", "orders-source"),
		"no names":     bulkBody(bulkPause),
		"a twin":       bulkBody(bulkPause, "orders-source", "orders-source"),
		"a connector":  {Kind: actConnectorBulk, Connect: "main", Connector: "orders-source", Op: bulkPause, Connectors: []string{"x"}},
		"no cluster":   {Kind: actConnectorBulk, Op: bulkPause, Connectors: []string{"x"}},
		"include_task": {Kind: actConnectorBulk, Connect: "main", Op: bulkPause, Connectors: []string{"x"}, IncludeTasks: true},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	// A reading of 70 seconds is too old to preview what a bulk would do.
	body := bulkBody(bulkRestartFailed, names[:5]...)
	if p := r.plan(body); len(p.Blockers) != 0 {
		t.Fatalf("fresh: %+v", p.Blockers)
	}
	r.clk.Advance(70 * time.Second)
	if p := r.plan(body); !p.blockedBy("connect_unreachable") {
		t.Errorf("old: %+v", p.Blockers)
	}
}

// A bulk lasts longer than the mark that keeps the history of a connector from telling a gesture of Koncierge as a change made outside
// (GestureSettle, 10 s): a reading falls in the middle of it, when the first connectors are past their mark. The entry of each
// connector is written right after its gesture, so that the reading finds it.
func TestABulkThatLastsMoreThanTenSecondsIsStillTheWorkOfKoncierge(t *testing.T) {
	f := connectfake.Demo()
	names := failedSinks(f, 30)
	var made atomic.Pointer[rig] // the first readings of the rig ask this Connect more than GETs, before there is a rig to act on
	var writes atomic.Int64
	r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if r := made.Load(); r != nil && q.Method != http.MethodGet {
			r.clk.Advance(time.Second) // each gesture takes a second at Connect
			if writes.Add(1) == 24 {
				r.c.readConnects(r.ctx, true) // the background reading, in the middle
			}
		}
		f.ServeHTTP(w, q)
	}))
	made.Store(r)
	r.c.ReadConnectNow(r.ctx)

	body := bulkBody(bulkRestartFailed, names...)
	p := r.plan(body)
	if len(p.Blockers) != 0 {
		t.Fatal(p.Blockers)
	}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var done struct{ Result bulkResult }
	if err := json.Unmarshal(out, &done); err != nil || done.Result.Done != 30 || len(done.Result.Items) != 30 {
		t.Fatalf("result: %s", out)
	}
	r.readAfter(31 * time.Second)
	r.readAfter(31 * time.Second)

	children := map[string]int64{}
	var parent int64
	for _, a := range r.audits() {
		switch {
		case a.Action == "action.connector.bulk":
			parent = a.ID
			if a.Target != "demo/main" || !strings.Contains(string(a.Details), `"done":30`) {
				t.Errorf("the entry of the bulk: %+v %s", a, a.Details)
			}
		case a.Action == "action.connector.restart":
			children[strings.TrimPrefix(a.Target, "demo/main/")] = a.ID
			var d struct {
				Bulk         int64
				IncludeTasks bool `json:"include_tasks"`
				OnlyFailed   bool `json:"only_failed"`
				After        connectView
			}
			if err := json.Unmarshal(a.Details, &d); err != nil || d.Bulk == 0 || !d.IncludeTasks || !d.OnlyFailed || len(d.After.Tasks) != 1 {
				t.Errorf("a child: %s", a.Details)
			}
		}
	}
	if len(children) != 30 || parent == 0 {
		t.Fatalf("%d children, parent %d", len(children), parent)
	}
	recovered := map[string]bool{}
	for _, e := range r.events("connector.recovered") {
		var d struct {
			By      string
			Actor   string
			AuditID int64 `json:"audit_id"`
		}
		json.Unmarshal(e.Details, &d)
		name := strings.TrimPrefix(e.Subject, "main/")
		if children[name] == 0 {
			continue // the connectors of Demo
		}
		recovered[name] = true
		if d.By != "koncierge" || d.Actor == "" || d.AuditID != children[name] {
			t.Errorf("%s: %+v (entry %d)", name, d, children[name])
		}
	}
	if len(recovered) != 30 {
		t.Errorf("%d connectors told as recovered", len(recovered))
	}
}

// A refusal does not stop the others, an answer that was lost is told as such, a connector that the operation no longer concerns is
// skipped and has no entry, and nothing is sent again.
func TestABulkTellsWhatConnectRefusedLostOrLeftAlone(t *testing.T) {
	f := connectfake.Demo()
	names := failedSinks(f, 10)
	var sent sync.Map
	r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodPost && strings.HasSuffix(q.URL.Path, "/restart") {
			n, _ := sent.LoadOrStore(q.URL.Path, new(atomic.Int64))
			n.(*atomic.Int64).Add(1)
			switch {
			case strings.Contains(q.URL.Path, names[3]):
				http.Error(w, `{"error_code":409,"message":"rebalance"}`, http.StatusConflict)
				return
			case strings.Contains(q.URL.Path, names[5]):
				f.ServeHTTP(httptest.NewRecorder(), q) // done, and the answer is lost
				http.Error(w, "gateway", http.StatusBadGateway)
				return
			}
		}
		f.ServeHTTP(w, q)
	}))
	r.c.ReadConnectNow(r.ctx)
	body := bulkBody(bulkRestartFailed, names...)
	p := r.plan(body)
	f.Heal(names[7]) // restarted by someone, after the preview

	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var done struct{ Result bulkResult }
	json.Unmarshal(out, &done)
	res := done.Result
	if res.Done != 7 || res.Refused != 1 || res.Unknown != 1 || res.Skipped != 1 {
		t.Fatalf("counts: %+v", res)
	}
	byName := map[string]bulkOutcome{}
	for _, o := range res.Items {
		byName[o.Connector] = o
	}
	if o := byName[names[3]]; o.Outcome != outcomeRefused || o.Reason != "rebalancing" || o.Status != 409 {
		t.Errorf("refused: %+v", o)
	}
	if o := byName[names[5]]; o.Outcome != outcomeUnknown {
		t.Errorf("lost: %+v", o)
	}
	if o := byName[names[7]]; o.Outcome != outcomeSkipped || o.Reason != "not_failed" {
		t.Errorf("skipped: %+v", o)
	}
	entries := map[string]string{}
	for _, a := range r.audits() {
		if strings.HasPrefix(a.Target, "demo/main/") {
			entries[strings.TrimPrefix(a.Target, "demo/main/")] += a.Action + " "
		}
	}
	if !strings.Contains(entries[names[3]], "action.failed.connector.restart") || !strings.Contains(entries[names[5]], "action.failed.connector.restart") || entries[names[7]] != "" || !strings.Contains(entries[names[0]], "action.connector.restart") {
		t.Errorf("entries: %v", entries)
	}
	for _, a := range r.audits() {
		if a.Target == "demo/main/"+names[5] && !strings.Contains(string(a.Details), `"state":"unknown"`) {
			t.Errorf("the lost answer: %s", a.Details)
		}
	}
	// Nothing is sent again: one request for each connector that was acted on, none for the one skipped.
	n, _ := sent.Load("/connectors/" + names[3] + "/restart")
	if n.(*atomic.Int64).Load() != 1 {
		t.Errorf("sent %d times", n.(*atomic.Int64).Load())
	}
	if _, ok := sent.Load("/connectors/" + names[7] + "/restart"); ok {
		t.Error("the connector that was skipped was written to")
	}
	// The one whose answer was lost did happen at Connect: its history says it may be Koncierge's.
	r.readAfter(31 * time.Second)
	r.readAfter(31 * time.Second)
	found := false
	for _, e := range r.events("connector.recovered") {
		if e.Subject == "main/"+names[5] {
			found = true
			var d map[string]any
			json.Unmarshal(e.Details, &d)
			if d["by"] != "koncierge_unsure" {
				t.Errorf("the lost answer is told %v", d["by"])
			}
		}
	}
	if !found {
		t.Error("the connector whose answer was lost has no recovered event")
	}
}

// A bulk is not cut by the 30 seconds of a request: each connector has the budget of an action. The one that is not sent before the end
// of the whole is told interrupted, and has no entry of failure.
func TestABulkThatLastsMoreThanTheBudgetOfARequestIsNotCutButItsEndIsTold(t *testing.T) {
	old := actionBudget
	actionBudget = 400 * time.Millisecond
	t.Cleanup(func() { actionBudget = old })
	f := connectfake.Demo()
	names := failedSinks(f, 16) // two rounds of 8
	var restarts atomic.Int64
	r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodPost && strings.HasSuffix(q.URL.Path, "/restart") {
			restarts.Add(1)
			time.Sleep(300 * time.Millisecond) // each gesture is under the budget, the whole is over it
		}
		f.ServeHTTP(w, q)
	}))
	r.c.ReadConnectNow(r.ctx)
	body := bulkBody(bulkRestartFailed, names...)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var done struct{ Result bulkResult }
	json.Unmarshal(out, &done)
	if done.Result.Done != 16 {
		t.Fatalf("a bulk of two rounds of 300 ms under a budget of 400 ms: %+v", done.Result)
	}

	// A connector that is reached after the end of the whole is told interrupted: nothing is sent, no entry of failure.
	cc := r.c.connectNamed("main")
	ctx, cancel := context.WithCancel(r.ctx)
	cancel()
	before := restarts.Load()
	var children int
	pp := &prepared{child: func(string, string, map[string]any) { children++ }}
	o := bulkOne(ctx, r.c, cc, pp, 0, body, names[0])
	if o.Outcome != outcomeSkipped || o.Reason != "interrupted" || restarts.Load() != before || children != 0 {
		t.Errorf("interrupted: %+v, sent %d, entries %d", o, restarts.Load()-before, children)
	}
}

// Under approval, each child entry of a bulk carries the one who approved (the actor), who asked, and the request.
func TestTheChildrenOfAnApprovedBulkCarryTheApproverTheAskerAndTheRequest(t *testing.T) {
	f := connectfake.Demo()
	names := failedSinks(f, 3)
	r := newConnectApprovalRig(t, f)
	c := r.mustCluster("k")
	c.readConnects(t.Context(), true)
	req := r.accepted(r.alice, "k", bulkBody(bulkRestartFailed, names...), "")
	if req.State != store.ApprovalPending || req.Kind != actConnectorBulk {
		t.Fatalf("request: %+v", req)
	}
	if status, out := r.approve(r.carol, "k", req.ID, ""); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	children := r.auditsOf("action.connector.restart")
	if len(children) != 3 {
		t.Fatalf("%d children", len(children))
	}
	for _, a := range children {
		var d struct {
			RequestedBy string `json:"requested_by"`
			Approval    int64
		}
		json.Unmarshal(a.Details, &d)
		if a.Actor != "carol" || d.RequestedBy != "alice" || d.Approval != req.ID {
			t.Errorf("%s: actor %s, %s", a.Target, a.Actor, a.Details)
		}
	}
}

// A Connect before 3.5 has no stop: the bulk that stops says so in the preview.
func TestABulkStopIsBlockedOnAConnectWithoutStop(t *testing.T) {
	f := connectfake.Demo()
	f.SetVersion("3.4.1")
	r := connectActing(t, f)
	r.c.ReadConnectNow(r.ctx)
	if p := r.plan(bulkBody(bulkStop, "orders-source", "warehouse-sink")); !p.blockedBy("unsupported") {
		t.Errorf("stop: %+v", p.Blockers)
	}
	if p := r.plan(bulkBody(bulkPause, "orders-source", "warehouse-sink")); p.blockedBy("unsupported") {
		t.Errorf("pause: %+v", p.Blockers)
	}
}

// The request of an approved bulk keeps the balance of its 200 connectors, so that the page of the request can show it.
func TestTheApprovalOfABulkKeepsItsWholeBalance(t *testing.T) {
	f := connectfake.Demo()
	names := failedSinks(f, 40)
	r := newConnectApprovalRig(t, f)
	c := r.mustCluster("k")
	c.readConnects(t.Context(), true)
	req := r.accepted(r.alice, "k", bulkBody(bulkRestartFailed, names...), "")
	if status, out := r.approve(r.carol, "k", req.ID, ""); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	row, _ := r.st.Approval(t.Context(), "k", req.ID)
	var res bulkResult
	if err := json.Unmarshal([]byte(row.Result), &res); err != nil || len(res.Items) != 40 || res.Done != 40 {
		t.Errorf("the result kept (%d bytes): %v %+v", len(row.Result), err, res.Done)
	}
}
