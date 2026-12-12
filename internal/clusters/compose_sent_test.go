package clusters

import (
	"context"
	"encoding/json"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The journal is read by the operators of every cluster a message names; a free message by its author, if they operate somewhere.
func TestComposeSentJournalRights(t *testing.T) {
	r, alice, bob := composeRig(t)
	r.addLocal("carol", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleOperator})
	carol := r.must("carol", localPassword)
	add := func(author, subject, clusters string) {
		t.Helper()
		if _, err := r.st.BeginMessageSent(context.Background(), store.MessageSent{Author: author, Subject: subject, Text: "text of " + subject, Pieces: "[]", Channels: "[]",
			Recipients: `["x@example.test"]`, Clusters: clusters, About: ""}); err != nil {
			t.Fatal(err)
		}
	}
	add("alice", "one", `["a"]`)
	add("alice", "two", `["a","b"]`)
	add("alice", "free", `[]`)
	add("carol", "free of carol", `[]`)
	subjects := func(p *person) map[string]bool {
		t.Helper()
		status, out := p.do("GET", "/api/v1/messages/sent", nil)
		var got struct{ Items []sentOut }
		if status != 200 || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("journal: %d %s", status, out)
		}
		m := map[string]bool{}
		for _, it := range got.Items {
			m[it.Subject] = true
		}
		return m
	}
	// alice operates a only: the message of the two clusters is absent, her own free message is there, that of carol is not.
	if got := subjects(alice); len(got) != 2 || !got["one"] || !got["free"] {
		t.Errorf("alice: %v", got)
	}
	if got := subjects(carol); len(got) != 3 || !got["one"] || !got["two"] || !got["free of carol"] {
		t.Errorf("carol: %v", got)
	}
	if got := subjects(bob); len(got) != 0 {
		t.Errorf("a reader reads nothing: %v", got)
	}
	if status, _ := alice.do("GET", "/api/v1/messages/sent?limit=0", nil); status != 400 {
		t.Errorf("limit 0: %d", status)
	}
}
