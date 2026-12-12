package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

func annotationIn(t *testing.T, body string) store.Annotation {
	t.Helper()
	var a store.Annotation
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatalf("an annotation: %v in %s", err, body)
	}
	return a
}

func annotationsPath(cluster string, id int64) string {
	if id == 0 {
		return "/api/v1/clusters/" + cluster + "/annotations"
	}
	return fmt.Sprintf("/api/v1/clusters/%s/annotations/%d", cluster, id)
}

// One test by role: alice operates a and reads b, bob reads b and d, carol operates c. A reader reads and cannot write; a person
// with no role on the cluster is told it does not exist; an annotation is not reachable through another cluster.
func TestAnnotationRoutesByRole(t *testing.T) {
	r := notesRig(t)
	alice, bob, carol := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword), r.must("carol", ldaptest.CarolPassword)
	body := map[string]any{"nature": "change", "scope": "topic", "name": "orders", "from": 1000, "to": 2000, "text": "partitions by hand", "ref": "CHG-7"}

	status, out := alice.do("POST", annotationsPath("a", 0), body)
	made := annotationIn(t, out)
	if status != 201 || made.ID == 0 || made.Cluster != "a" || made.Author != "alice" || made.Text != "partitions by hand" || made.Updated != made.Created {
		t.Fatalf("alice writes on a: %d %s", status, out)
	}
	if status, _ = alice.do("POST", annotationsPath("b", 0), body); status != 403 {
		t.Errorf("a reader does not write: %d", status)
	}
	if status, _ = alice.do("POST", annotationsPath("c", 0), body); status != 404 {
		t.Errorf("no role on c, no cluster c: %d", status)
	}
	other := annotationIn(t, mustOut(t, carol, "POST", annotationsPath("c", 0), body, 201))

	list := func(p *person, cluster string) (int, []store.Annotation) {
		s, out := p.do("GET", annotationsPath(cluster, 0)+"?from=0&to=100000", nil)
		var l struct{ Items []store.Annotation }
		json.Unmarshal([]byte(out), &l)
		return s, l.Items
	}
	if s, l := list(alice, "a"); s != 200 || len(l) != 1 || l[0].ID != made.ID {
		t.Errorf("alice reads a: %d %v", s, l)
	}
	if s, l := list(bob, "d"); s != 200 || len(l) != 0 {
		t.Errorf("bob reads d: %d %v", s, l)
	}
	for _, c := range []struct {
		p       *person
		cluster string
	}{{bob, "a"}, {alice, "c"}, {bob, "c"}} {
		if s, _ := list(c.p, c.cluster); s != 404 {
			t.Errorf("a cluster without a role is not found: %s %d", c.cluster, s)
		}
	}
	// An annotation is reached by its own cluster only.
	if s, _ := alice.do("PUT", annotationsPath("a", other.ID), body); s != 404 {
		t.Errorf("the annotation of c through a: %d", s)
	}
	if s, _ := alice.do("DELETE", annotationsPath("a", other.ID), map[string]any{}); s != 404 {
		t.Errorf("delete of the annotation of c through a: %d", s)
	}
	if s, _ := carol.do("GET", annotationsPath("c", 0), nil); s != 200 {
		t.Errorf("carol reads c: %d", s)
	}

	// A change keeps the stamp read: a second save from the same reading is a 409.
	r.clk.Advance(3600 * 1000)
	body["text"], body["updated"] = "partitions by hand, twice", made.Updated
	status, out = alice.do("PUT", annotationsPath("a", made.ID), body)
	saved := annotationIn(t, out)
	if status != 200 || saved.Text != "partitions by hand, twice" || saved.Updated <= made.Updated || saved.Created != made.Created {
		t.Fatalf("update: %d %s", status, out)
	}
	if status, out = alice.do("PUT", annotationsPath("a", made.ID), body); status != 409 || !strings.Contains(out, "conflict") {
		t.Errorf("a stale stamp: %d %s", status, out)
	}
	if status, _ = alice.do("PUT", annotationsPath("a", made.ID), map[string]any{"nature": "x"}); status != 400 {
		t.Errorf("a malformed body: %d", status)
	}

	// The journal says what and where, never the text.
	rows, err := r.st.Meta.QueryContext(t.Context(), `SELECT action, coalesce(details, '') FROM audit WHERE target = ? ORDER BY id`, "a/annotation/"+fmt.Sprint(made.ID))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	entries := 0
	for rows.Next() {
		var action, details string
		rows.Scan(&action, &details)
		entries++
		if strings.Contains(details, "partitions") || !strings.HasPrefix(action, "annotation.") {
			t.Errorf("entry: %s %s", action, details)
		}
	}
	if entries != 2 {
		t.Errorf("two entries (create, update): %d", entries)
	}

	if s, _ := bob.do("DELETE", annotationsPath("b", made.ID), map[string]any{}); s != 403 {
		t.Errorf("bob reads b, he does not delete: %d", s)
	}
	if s, _ := alice.do("DELETE", annotationsPath("a", made.ID), map[string]any{}); s != 204 {
		t.Errorf("delete: %d", s)
	}
	if s, _ := alice.do("DELETE", annotationsPath("a", made.ID), map[string]any{}); s != 404 {
		t.Errorf("deleted twice: %d", s)
	}
}

func mustOut(t *testing.T, p *person, method, path string, body any, want int) string {
	t.Helper()
	s, out := p.do(method, path, body)
	if s != want {
		t.Fatalf("%s %s: %d %s", method, path, s, out)
	}
	return out
}

// D4a web review 5: one annotation is read by its number (404 once removed), and a 409 says who saved it, when, and what it is now.
func TestAnnotationReadByNumberAndConflictSaysWho(t *testing.T) {
	r := notesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	body := map[string]any{"nature": "note", "scope": "cluster", "from": 100000, "text": "freeze"}
	made := annotationIn(t, mustOut(t, alice, "POST", annotationsPath("a", 0), body, 201))
	s, out := alice.do("GET", annotationsPath("a", made.ID), nil)
	if s != 200 || annotationIn(t, out).Text != "freeze" {
		t.Fatalf("get: %d %s", s, out)
	}
	r.clk.Advance(3600 * 1000)
	body["text"], body["updated"] = "freeze twice", made.Updated
	alice.do("PUT", annotationsPath("a", made.ID), body)
	s, out = alice.do("PUT", annotationsPath("a", made.ID), body)
	var got struct {
		By      string           `json:"by"`
		At      int64            `json:"at"`
		Current store.Annotation `json:"current"`
	}
	if err := json.Unmarshal([]byte(out), &got); s != 409 || err != nil || got.By == "" || got.At <= made.Updated || got.Current.Text != "freeze twice" {
		t.Errorf("conflict: %d %s", s, out)
	}
	alice.do("DELETE", annotationsPath("a", made.ID), map[string]any{})
	if s, _ = alice.do("GET", annotationsPath("a", made.ID), nil); s != 404 {
		t.Errorf("removed: %d", s)
	}
}
