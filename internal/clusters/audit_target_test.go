package clusters

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"koncierge/internal/store"
)

// The journal keeps the entries of a cluster from whoever has no role on it by
// the prefix "cluster/" of their target: lifting a silence is one of them.
func TestLiftingASilenceIsInTheJournalOfItsCluster(t *testing.T) {
	r := newRig(t)
	if status, body := r.post("/api/v1/alerts/silences", map[string]any{"cluster": "demo", "object": "kafka-b", "minutes": 60}); status != 201 {
		t.Fatalf("add: %d %s", status, body)
	}
	var out alertsOut
	r.get("/api/v1/alerts?cluster=demo", &out)
	if len(out.Silences) != 1 {
		t.Fatalf("silences: %+v", out.Silences)
	}
	id := out.Silences[0].ID
	req, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/v1/alerts/silences/%d", r.http.URL, id), nil)
	req.Header.Set("X-Requested-With", "koncierge")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatalf("delete: %d", resp.StatusCode)
	}

	// Whoever operates demo reads it under demo.
	mine, err := r.server.Store().AuditsIn(r.ctx, store.AuditScope{Prefix: "demo/"}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range mine {
		if e.Action == "alert.unsilence" {
			found = e.Target == "demo/"+strconv.FormatInt(id, 10)
			if !found {
				t.Errorf("target %q", e.Target)
			}
		}
	}
	if !found {
		t.Errorf("not in the journal of demo: %+v", mine)
	}
	// An operator of the clusters who has no role on demo does not read it.
	others, err := r.server.Store().AuditsIn(r.ctx, store.AuditScope{Except: []string{"demo/"}}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range others {
		if e.Action == "alert.unsilence" {
			t.Errorf("read without a role on demo: %+v", e)
		}
	}
}
