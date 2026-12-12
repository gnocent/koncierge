package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The detail of an ended operation says its around: pending, then done, and never the numbers of the journal of audit.
func TestOperationAroundStates(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	st, out := r.post("/api/v1/clusters/demo/operations", opBody("machine", 2, 0))
	if st != http.StatusCreated {
		t.Fatalf("declare: %d %s", st, out)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(out, &made)
	url := "/api/v1/clusters/demo/operations/" + strconv.FormatInt(made.ID, 10)
	var d operationDetail
	r.get(url, &d)
	if d.Around != nil {
		t.Fatalf("active: %+v", d.Around)
	}
	if st, out := r.post(url+"/end", nil); st != http.StatusNoContent {
		t.Fatalf("end: %d %s", st, out)
	}
	r.get(url, &d)
	if d.Around == nil || d.Around.State != aroundPending || d.Around.DueAt <= d.Operation.Started {
		t.Fatalf("pending: %+v", d.Around)
	}
	raw := `{"grouped":[{"key":"leader_changed","count":3}],"head":[{"key":"acl_created","count":1,"via":[7]}]}`
	if err := r.server.Store().SetAround(context.Background(), made.ID, json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	r.get(url, &m)
	if strings.Contains(string(m["around"]), `"via"`) || !strings.Contains(string(m["around"]), `"state":"done"`) {
		t.Fatalf("done: %s", m["around"])
	}
	if _, has := m["operation"]; !has || strings.Contains(string(m["operation"]), `"around"`) {
		t.Fatalf("the column leaks: %s", m["operation"])
	}
}

// outside=0 reads no history; without a history, the list says so instead of showing no bar as nothing.
func TestOperationListOutsideFlags(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	var m map[string]json.RawMessage
	if st := r.get("/api/v1/clusters/demo/operations?outside=0", &m); st != 200 || string(m["outside"]) != "[]" || m["outside_missing"] != nil || m["jobs_more"] != nil {
		t.Fatalf("outside=0: %d %v", st, m)
	}
	if st := r.get("/api/v1/clusters/demo/operations", &m); st != 200 || string(m["outside"]) != "[]" {
		t.Fatalf("list: %d %v", st, m)
	}
}

// around?job= : a job is a number, known to the cluster, and finished.
func TestOperationAroundJobRefusals(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	for url, want := range map[string]int{
		"/api/v1/clusters/demo/operations/around":        400,
		"/api/v1/clusters/demo/operations/around?job=x":  400,
		"/api/v1/clusters/demo/operations/around?job=99": 404,
	} {
		if st := r.get(url, nil); st != want {
			t.Fatalf("%s: %d, want %d", url, st, want)
		}
	}
	id, err := r.server.Store().CreateMoveJob(context.Background(), store.MoveJob{Cluster: "demo", State: store.MoveRunning, Created: 1000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := r.get("/api/v1/clusters/demo/operations/around?job="+strconv.FormatInt(id, 10), nil); st != http.StatusConflict {
		t.Fatalf("unfinished job: %d", st)
	}
}

// A job of another cluster is unknown here, whatever its number.
func TestOperationAroundJobOfAnotherCluster(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	id, err := r.server.Store().CreateMoveJob(context.Background(), store.MoveJob{Cluster: "other", State: store.MoveDone, Created: 1000, Ended: 2000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := r.get("/api/v1/clusters/demo/operations/around?job="+strconv.FormatInt(id, 10), nil); st != http.StatusNotFound {
		t.Fatalf("job of another cluster: %d", st)
	}
}

// With 51 jobs in the period, the list holds 50 and says that older ones may be missing.
func TestOperationListJobsMore(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	for i := 0; i < jobsListed+1; i++ {
		id, err := r.server.Store().CreateMoveJob(context.Background(), store.MoveJob{Cluster: "demo", Created: int64(10_000 + i)}, nil)
		if err == nil {
			err = r.server.Store().SetMoveState(context.Background(), id, store.MoveDone, "")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	var m struct {
		Jobs     []store.MoveJob `json:"jobs"`
		JobsMore bool            `json:"jobs_more"`
	}
	if st := r.get("/api/v1/clusters/demo/operations?outside=0&from=1", &m); st != 200 || len(m.Jobs) != jobsListed || !m.JobsMore {
		t.Fatalf("51 jobs: %d, %d listed, more %v", st, len(m.Jobs), m.JobsMore)
	}
	// a window older than the 50 last jobs: no band, but the notice
	var old struct {
		Jobs     []store.MoveJob `json:"jobs"`
		JobsMore bool            `json:"jobs_more"`
	}
	if st := r.get("/api/v1/clusters/demo/operations?outside=0&from=1&to=5000", &old); st != 200 || len(old.Jobs) != 0 || !old.JobsMore {
		t.Fatalf("window older than the 50 last: %d, %d listed, more %v", st, len(old.Jobs), old.JobsMore)
	}
}

// A history that cannot be read is said, not shown as nothing outside Koncierge.
func TestOperationListOutsideMissing(t *testing.T) {
	ctx := context.Background()
	hist := &fakeHistory{err: errors.New("unreadable")}
	bars, missing, err := outsideBarsRead(ctx, []ChangeSource{{ID: "demo", History: hist}}, nil, func(string) time.Duration { return time.Minute }, 0, 0)
	if err != nil || !missing || len(bars) != 0 {
		t.Fatalf("unreadable: bars %v, missing %v, err %v", bars, missing, err)
	}
	r := rigWith(t, openCluster)
	r.ready()
	var m struct {
		OutsideMissing bool `json:"outside_missing"`
	}
	if st := r.get("/api/v1/clusters/demo/operations", &m); st != 200 {
		t.Fatalf("list: %d", st)
	}
	c, _ := r.reg.Get("demo")
	if m.OutsideMissing != (c.History() == nil) {
		t.Fatalf("outside_missing %v with history %v", m.OutsideMissing, c.History())
	}
}

// A real gesture of the journal of audit: the operator reads its name and its entry number, the reader neither; what the event
// says of itself (actor) stays open to the reader, as in Events.
func TestOperationAroundHidesTheJournalOfAuditFromAReader(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	ctx := context.Background()
	st, out := r.post("/api/v1/clusters/demo/operations", opBody("machine", 2, 0))
	if st != http.StatusCreated {
		t.Fatalf("declare: %d %s", st, out)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(out, &made)
	url := "/api/v1/clusters/demo/operations/" + strconv.FormatInt(made.ID, 10)
	if st, out := r.post(url+"/end", nil); st != http.StatusNoContent {
		t.Fatalf("end: %d %s", st, out)
	}
	if err := r.server.Store().Audit(ctx, "s.martin", "action.acl.create", "demo/acl", nil); err != nil {
		t.Fatal(err)
	}
	entries, err := r.server.Store().Audits(ctx, 1, 0)
	if err != nil || len(entries) != 1 {
		t.Fatalf("audit: %v %v", entries, err)
	}
	raw := `{"head":[{"key":"acl_added","count":1,"via":[` + strconv.FormatInt(entries[0].ID, 10) + `],"actors":["anne"]}]}`
	if err := r.server.Store().SetAround(ctx, made.ID, json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		who      auth.User
		operator bool
	}{{auth.User{Name: "alice", Role: auth.RoleOperator}, true}, {auth.User{Name: "rita", Role: auth.RoleReader}, false}} {
		code, body, err := r.server.Call(ctx, tc.who, "GET", url, nil)
		if err != nil || code != 200 {
			t.Fatalf("%s: %d %s %v", tc.who.Name, code, body, err)
		}
		s := string(body)
		if got := strings.Contains(s, "s.martin") && strings.Contains(s, "audit_ids"); got != tc.operator {
			t.Errorf("%s: name and entry number shown %v: %s", tc.who.Name, got, s)
		}
		if !strings.Contains(s, `"actors":["anne"]`) || strings.Contains(s, `"via"`) {
			t.Errorf("%s: actors kept, via never: %s", tc.who.Name, s)
		}
	}
}

// A cluster out of reach: with no capture for three intervals, the advice of the detail says it is old, never "go on".
func TestOperationAdviceIsOldWhenTheClusterIsOutOfReach(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	st, out := r.post("/api/v1/clusters/demo/operations", opBody("machine", 2, 0))
	if st != http.StatusCreated {
		t.Fatalf("declare: %d %s", st, out)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(out, &made)
	r.run(2)
	r.c.ops.Step(r.ctx)
	r.clk.Advance(10 * time.Minute) // no capture since
	r.c.ops.Step(r.ctx)
	var d struct {
		Advice *struct {
			Kind string `json:"kind"`
		} `json:"advice"`
	}
	r.get("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10), &d)
	if d.Advice == nil || d.Advice.Kind != "stale" {
		t.Fatalf("advice: %+v", d.Advice)
	}
}
