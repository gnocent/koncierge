package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/store"
)

// watch puts the count of every call to the source of a cluster of the rig between it and what holds it, and gives the counter.
func (r *approvalRig) watch(cluster string) *atomic.Int32 {
	c, _ := r.reg.Get(cluster)
	asked := &atomic.Int32{}
	src := askedSource{c.src, asked}
	c.src = src
	c.coll.SetSource(src)
	return asked
}

// stored=1 gives a request as it is kept: the cluster is asked nothing, there is no preview of now, and the preview kept is there.
func TestApprovalStoredAsksNothingOfTheCluster(t *testing.T) {
	r := newApprovalRig(t)
	first := r.accepted(r.alice, "a", deleteOrders, "one")
	asked := r.watch("a")

	status, out := r.carol.do("GET", fmt.Sprintf("/api/v1/clusters/a/approvals/%d?stored=1", first.ID), nil)
	if status != 200 {
		t.Fatalf("stored: %d %s", status, out)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("%d calls to the source for a request read as kept", n)
	}
	if p, _ := got["preview"].(map[string]any); p["fingerprint"] == nil || got["state"] != store.ApprovalPending {
		t.Errorf("the preview kept: %v", got)
	}
	for _, k := range []string{"preview_now", "plan_moved"} {
		if _, has := got[k]; has {
			t.Errorf("%s is of now: %s", k, out)
		}
	}
	if got["can_approve"] != false || got["can_decide"] != true {
		t.Errorf("can_approve %v can_decide %v", got["can_approve"], got["can_decide"])
	}

	// Without the parameter the route is what it was: the preview of now, and the cluster asked.
	if d := r.detail(r.carol, "a", first.ID); d.PreviewNow == nil || !d.CanApprove {
		t.Errorf("without stored: %+v", d)
	}
	if asked.Load() == 0 {
		t.Errorf("the preview of now did not ask the cluster: the count proves nothing")
	}
}

// The preview that a request to produce keeps has no content of the messages: no key, no value, no header, whoever reads.
func TestApprovalStoredOfAProduceKeepsNoContent(t *testing.T) {
	r := newApprovalRig(t)
	body := batchOf(2)
	body.Messages[0].Value = `{"secret":"s3cr3t-value"}`
	req := r.accepted(r.alice, "b", body, "")
	asked := r.watch("b")
	for _, who := range []*person{r.alice, r.carol} {
		status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d?stored=1", req.ID), nil)
		if status != 200 {
			t.Fatalf("stored: %d %s", status, out)
		}
		for _, leak := range []string{"cus-", "s3cr3t", "trace-id", `"content"`, "preview_now"} {
			if strings.Contains(out, leak) {
				t.Errorf("%q in a request read as kept: %s", leak, out)
			}
		}
		var d struct {
			Preview struct {
				After struct {
					Count    int              `json:"count"`
					Messages []map[string]any `json:"messages"`
				} `json:"after"`
			} `json:"preview"`
		}
		if err := json.Unmarshal([]byte(out), &d); err != nil || d.Preview.After.Count != 2 || len(d.Preview.After.Messages) != 2 {
			t.Fatalf("what the kept preview says: %v %s", err, out)
		}
		for _, m := range d.Preview.After.Messages {
			for _, k := range []string{"key", "value", "headers", "content"} {
				if _, has := m[k]; has {
					t.Errorf("%s in a message of the kept preview: %v", k, m)
				}
			}
		}
		t.Logf("a message of the kept preview carries: %v", m0(d.Preview.After.Messages))
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("%d calls to the source", n)
	}
}

func m0(ms []map[string]any) []string {
	var keys []string
	for k := range ms[0] {
		keys = append(keys, k)
	}
	return keys
}
