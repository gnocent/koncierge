package clusters

import (
	"encoding/json"
	"testing"

	"koncierge/internal/auth/ldaptest"
)

// One test by role: alice operates a, bob reads b. The gesture of the journal is given to the operator and never to the reader,
// and the memory of a minute does not hand one's answer to the other.
func TestChronicleRouteByRole(t *testing.T) {
	r := notesRig(t)
	alice, bob := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword)
	now := r.clk.Now().UnixMilli()
	for _, c := range []string{"a", "b"} {
		if _, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`, now-1000, "alice", "action.topic.config", c+"/orders", `{"secret":"x"}`); err != nil {
			t.Fatal(err)
		}
	}
	get := func(p *person, cluster string) (int, ChronicleAnswer) {
		s, out := p.do("GET", "/api/v1/clusters/"+cluster+"/chronicle?kind=topic&name=orders", nil)
		var a ChronicleAnswer
		json.Unmarshal([]byte(out), &a)
		return s, a
	}
	s, a := get(alice, "a")
	if s != 200 || !a.Gestures || len(a.Items) != 1 || a.Items[0].Source != "gesture" || a.Items[0].Actor != "alice" {
		t.Errorf("the operator sees the gesture: %d %+v", s, a)
	}
	s, b := get(bob, "b")
	if s != 200 || b.Gestures || len(b.Items) != 0 {
		t.Errorf("the reader sees none: %d %+v", s, b)
	}
	if s, _ := get(bob, "a"); s != 404 {
		t.Errorf("no role, no cluster: %d", s)
	}
	if s, _ := get(alice, "b"); s != 200 {
		t.Errorf("alice reads b: %d", s)
	} else if _, ab := get(alice, "b"); ab.Gestures || len(ab.Items) != 0 {
		t.Errorf("alice only reads b: %+v", ab)
	}
}

// Review 18: a note written, changed or removed is in the next chronicle (not after the minute of the memory), and a window with
// no `to` ends at the minute, so that the memory serves a second look.
func TestChronicleRouteSeesTheNoteAtOnceAndKeepsItsMemory(t *testing.T) {
	r := notesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	now := r.clk.Now().UnixMilli()
	get := func() ChronicleAnswer {
		_, out := alice.do("GET", "/api/v1/clusters/a/chronicle?kind=topic&name=orders", nil)
		var a ChronicleAnswer
		json.Unmarshal([]byte(out), &a)
		return a
	}
	if a := get(); len(a.Items) != 0 {
		t.Fatalf("nothing yet: %+v", a)
	}
	body := map[string]any{"nature": "note", "scope": "topic", "name": "orders", "from": now - 1000, "text": "deployed"}
	if s, out := alice.do("POST", "/api/v1/clusters/a/annotations", body); s != 200 && s != 201 {
		t.Fatalf("write: %d %s", s, out)
	}
	if a := get(); len(a.Items) != 1 || a.Items[0].Source != "annotation" {
		t.Errorf("the note is in the chronicle at once: %+v", a)
	}
}
