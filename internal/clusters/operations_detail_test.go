package clusters

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

// declare declares a restart of the brokers machine by machine and gives its number.
func (r *rig) declare(start int64) string {
	r.t.Helper()
	st, body := r.post("/api/v1/clusters/demo/operations", opBody("machine", 2, start))
	if st != http.StatusCreated {
		r.t.Fatalf("declare: %d %s", st, body)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(body, &made)
	return "/api/v1/clusters/demo/operations/" + strconv.FormatInt(made.ID, 10)
}

func TestOperationDetailCourse(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	path := r.declare(0)
	r.run(2) // captures after the start
	if err := r.c.ops.Step(r.ctx); err != nil {
		t.Fatal(err)
	}
	var d operationDetail
	if st := r.get(path, &d); st != 200 || d.Course == nil || d.Course.Most == nil || len(d.Course.Points) == 0 || d.Held != nil {
		t.Fatalf("in progress: %d %+v", st, d.Course)
	}
	if st, body := r.post(path+"/end", nil); st >= 300 {
		t.Fatalf("end: %d %s", st, body)
	}
	r.run(2)
	d = operationDetail{}
	if st := r.get(path, &d); st != 200 || d.State != "ended" || d.Course == nil || d.Forecast != nil {
		t.Fatalf("ended: %d %+v", st, d)
	}
	// Programmed: nothing went yet.
	path = r.declare(r.clk.Now().UnixMilli() + 3_600_000)
	d = operationDetail{}
	if st := r.get(path, &d); st != 200 || d.State != "programmed" || d.Course != nil || d.Held != nil {
		t.Fatalf("programmed: %d %+v", st, d)
	}
}

func TestOperationListReported(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	path := r.declare(0)
	list := func() (got []operationOut) {
		var out struct {
			Operations []operationOut `json:"operations"`
		}
		if st := r.get("/api/v1/clusters/demo/operations", &out); st != 200 {
			t.Fatalf("list: %d", st)
		}
		return out.Operations
	}
	told := func(o operationOut) bool { return o.Held != nil && o.NotPreferred != nil && o.Restarts != nil }
	r.run(2)
	if err := r.c.ops.Step(r.ctx); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got) != 1 || !told(got[0]) {
		t.Fatalf("in progress: %+v", got)
	}
	if st, body := r.post(path+"/end", nil); st >= 300 {
		t.Fatalf("end: %d %s", st, body)
	}
	r.run(2)
	if got := list(); len(got) != 1 || !got[0].Reported || !told(got[0]) {
		t.Fatalf("ended: %+v", got)
	}
	// Cancelled before its start: no report, nothing is told.
	path = r.declare(r.clk.Now().UnixMilli() + 3_600_000)
	if st, body := r.post(path+"/cancel", nil); st >= 300 {
		t.Fatalf("cancel: %d %s", st, body)
	}
	for _, o := range list() {
		if !o.Reported && (o.Held != nil || o.NotPreferred != nil || o.Restarts != nil) {
			t.Fatalf("cancelled: %+v", o)
		}
	}
}
