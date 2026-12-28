package clusters

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/operations"
	"koncierge/internal/source"
)

// readCounter counts what the cluster is asked: an operation's routes answer from the collection and read nothing.
type readCounter struct {
	source.Source
	n atomic.Int64
}

func (c *readCounter) Topology(ctx context.Context) (*source.Topology, error) {
	c.n.Add(1)
	return c.Source.Topology(ctx)
}

func (c *readCounter) Offsets(ctx context.Context, groups, topics []string) (*source.OffsetsSample, error) {
	c.n.Add(1)
	return c.Source.Offsets(ctx, groups, topics)
}

func allBrokers() []int32 { return []int32{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12} }

func opBody(unit string, hours int, start int64) map[string]any {
	return map[string]any{"kind": "rolling_restart", "brokers": allBrokers(), "unit": unit, "parallel": 1, "hours": hours, "start": start}
}

func (r *rig) ready() *readCounter {
	r.t.Helper()
	r.run(6)
	rc := &readCounter{Source: r.c.src}
	r.c.src = rc
	return rc
}

func TestOperationDeclareFollowAndEnd(t *testing.T) {
	r := rigWith(t, openCluster)
	rc := r.ready()
	var list struct {
		Operations []operationOut `json:"operations"`
		Outside    []OutsideBar   `json:"outside"`
	}
	if st := r.get("/api/v1/clusters/demo/operations", &list); st != 200 || len(list.Operations) != 0 || list.Outside == nil {
		t.Fatalf("empty list: %d %+v", st, list)
	}
	st, out := r.post("/api/v1/clusters/demo/operations", opBody("machine", 2, 0))
	if st != http.StatusCreated {
		t.Fatalf("declare: %d %s", st, out)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(out, &made)
	if made.ID == 0 {
		t.Fatalf("declare: %s", out)
	}
	// An overlapping declaration is refused.
	if st, out := r.post("/api/v1/clusters/demo/operations", opBody("broker", 1, 0)); st != http.StatusConflict {
		t.Fatalf("overlap: %d %s", st, out)
	}
	r.get("/api/v1/clusters/demo/operations", &list)
	if len(list.Operations) != 1 || list.Operations[0].State != "active" || list.Operations[0].Units["pending"] != 3 {
		t.Fatalf("list: %+v", list.Operations)
	}
	var d operationDetail
	if st := r.get("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10), &d); st != 200 || len(d.Units) != 3 || d.Operation.Author == "" || d.State != "active" {
		t.Fatalf("detail: %d %+v", st, d)
	}
	if st := r.get("/api/v1/clusters/demo/operations/999", nil); st != 404 {
		t.Fatalf("unknown: %d", st)
	}
	// A unit said done by a person.
	if st, out := r.post("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10)+"/units/kafka-a/mark", nil); st != http.StatusNoContent {
		t.Fatalf("mark: %d %s", st, out)
	}
	r.get("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10), &d)
	for _, u := range d.Units {
		if u.Unit == "kafka-a" && (u.State != "marked" || u.MarkedBy == "") {
			t.Fatalf("marked: %+v", u)
		}
	}
	if st, _ := r.post("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10)+"/cancel", nil); st != http.StatusConflict {
		t.Fatalf("cancel of an active one: %d", st)
	}
	if st, out := r.post("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10)+"/end", nil); st != http.StatusNoContent {
		t.Fatalf("end: %d %s", st, out)
	}
	if st, _ := r.post("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10)+"/end", nil); st != http.StatusConflict {
		t.Fatalf("end twice: %d", st)
	}
	if st, _ := r.post("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10)+"/units/kafka-a/mark", nil); st != http.StatusConflict {
		t.Fatalf("mark after the end: %d", st)
	}
	r.get("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10), &d)
	if d.State != "ended" || d.Operation.EndedBy != "person" || d.Operation.Closer == "" {
		t.Fatalf("ended: %+v", d.Operation)
	}
	if n := rc.n.Load(); n != 0 {
		t.Fatalf("the routes read the cluster %d times", n)
	}
}

// A programmed operation is cancelled; a declaration that does not hold is refused.
func TestOperationProgrammedCancelAndRefusals(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	in := r.clk.Now().Add(2 * time.Hour).UnixMilli()
	st, out := r.post("/api/v1/clusters/demo/operations", opBody("rack", 3, in))
	if st != http.StatusCreated {
		t.Fatalf("programmed: %d %s", st, out)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(out, &made)
	var d operationDetail
	r.get("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10), &d)
	if d.State != "programmed" {
		t.Fatalf("state %q", d.State)
	}
	// It holds its window: another one over it is refused, one outside it is not.
	if st, _ := r.post("/api/v1/clusters/demo/operations", opBody("machine", 1, in+3600_000)); st != http.StatusConflict {
		t.Fatalf("inside the window: %d", st)
	}
	if st, _ := r.post("/api/v1/clusters/demo/operations", opBody("machine", 1, 0)); st != http.StatusCreated {
		t.Fatalf("now, outside: %d", st)
	}
	if st, _ := r.post("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10)+"/cancel", nil); st != http.StatusNoContent {
		t.Fatalf("cancel: %d", st)
	}
	r.get("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10), &d)
	if d.State != "ended" || d.Operation.EndedBy != "cancelled" {
		t.Fatalf("cancelled: %+v", d.Operation)
	}
	bad := []map[string]any{
		{"kind": "reboot", "brokers": allBrokers(), "unit": "machine", "parallel": 1, "hours": 1},
		{"kind": "rolling_restart", "brokers": allBrokers(), "unit": "pod", "parallel": 1, "hours": 1},
		{"kind": "rolling_restart", "brokers": allBrokers(), "unit": "rack", "parallel": 2, "hours": 1},
		{"kind": "rolling_restart", "brokers": allBrokers(), "unit": "machine", "parallel": 1, "hours": 13},
		{"kind": "rolling_restart", "brokers": []int32{}, "unit": "machine", "parallel": 1, "hours": 1},
		{"kind": "rolling_restart", "brokers": []int32{99}, "unit": "broker", "parallel": 1, "hours": 1},
	}
	for i, b := range bad {
		if st, out := r.post("/api/v1/clusters/demo/operations", b); st != http.StatusBadRequest {
			t.Errorf("refusal %d: %d %s", i, st, out)
		}
	}
}

// The preview says, unit by unit, what is expected and what goes out, and reads nothing from the cluster.
func TestOperationPreviewReadsNothing(t *testing.T) {
	r := rigWith(t, openCluster)
	rc := r.ready()
	st, out := r.post("/api/v1/clusters/demo/operations/preview", opBody("machine", 2, 0))
	if st != 200 {
		t.Fatalf("preview: %d %s", st, out)
	}
	var p operationPreviewOut
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Units) != 3 || p.Before.Brokers != 12 {
		t.Fatalf("preview: %+v", p)
	}
	// legacy-events keeps a single replica on broker 1: the machine that holds it goes out, with partitions offline.
	var goes int
	for _, u := range p.Units {
		if !u.Expected {
			goes++
			if u.Offline+u.UnderMinISR == 0 {
				t.Errorf("a unit that goes out without a partition: %+v", u)
			}
		}
	}
	if goes == 0 || p.Safe {
		t.Fatalf("nothing goes out? %+v", p)
	}
	if rc.n.Load() != 0 {
		t.Fatalf("the preview read the cluster %d times", rc.n.Load())
	}
	// Nothing is written: no operation.
	var list struct {
		Operations []operationOut `json:"operations"`
	}
	r.get("/api/v1/clusters/demo/operations", &list)
	if len(list.Operations) != 0 {
		t.Fatalf("a preview declared: %+v", list)
	}
}

// An upgrade keeps the version it was declared for; a declaration without one is unchanged, and what is no version is refused.
func TestAnUpgradeKeepsItsVersion(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	body := opBody("broker", 2, 0)
	body["kind"], body["version"] = "version_upgrade", "latest"
	if st, out := r.post("/api/v1/clusters/demo/operations", body); st != http.StatusBadRequest {
		t.Fatalf("not a version: %d %s", st, out)
	}
	body["version"] = "4.0.1"
	st, out := r.post("/api/v1/clusters/demo/operations", body)
	var made struct{ ID int64 }
	_ = json.Unmarshal(out, &made)
	if st != http.StatusCreated || made.ID == 0 {
		t.Fatalf("declare: %d %s", st, out)
	}
	var d operationDetail
	r.get("/api/v1/clusters/demo/operations/"+strconv.FormatInt(made.ID, 10), &d)
	var scope operations.Scope
	if err := json.Unmarshal(d.Operation.Scope, &scope); err != nil || scope.Version != "4.0.1" || len(scope.Brokers) == 0 {
		t.Fatalf("%v %+v", err, scope)
	}
}
