package clusters

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// What each kind of reader has of the sent alerts and messages: an empty scope never reads every cluster.
func TestOutgoingReaderByKindOfReader(t *testing.T) {
	r := serveRoles(t, strings.Replace(localClusters, "mode: local", "mode: local\n  super_admins: [root]", 1))
	r.addLocal("lea", auth.RoleReader, nil)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader})
	r.addLocal("dora", auth.RoleOperator, map[string]auth.Role{"b": auth.RoleReader, "c": auth.RoleNone})
	r.addLocal("root", auth.RoleReader, nil)

	h := &handlers{s: r.server, reg: r.reg}
	mails := []store.MessageSent{
		{Author: "x", Subject: "a", Clusters: `["a"]`},
		{Author: "x", Subject: "ab", Clusters: `["a","b"]`},
		{Author: "x", Subject: "c", Clusters: `["c"]`},
		{Author: "x", Subject: "free", Clusters: `[]`},
		{Author: "alice", Subject: "mine", Clusters: `[]`},
		{Author: "x", Subject: "gone", Clusters: `["removed"]`},
		{Author: "lea", Subject: "hers, removed", Clusters: `["removed"]`},
	}
	var operated, read []string
	var reserved bool
	var asked auth.User
	r.server.Handle("GET /api/v1/test/outgoing", api.Reader, func(w http.ResponseWriter, q *http.Request) {
		o := h.outgoingReader(q)
		asked, operated, reserved, read = h.s.User(q), o.operated, o.reserved, nil
		for _, m := range mails {
			if o.mail(m) {
				read = append(read, m.Subject)
			}
		}
	})
	check := func(who string, wantOperated []string, wantReserved bool, wantRead ...string) {
		t.Helper()
		if !slices.Equal(operated, wantOperated) || reserved != wantReserved || !slices.Equal(read, wantRead) {
			t.Errorf("%s: operated %q reserved %v read %q", who, operated, reserved, read)
		}
	}
	ask := func(name string) {
		t.Helper()
		if status, out := r.must(name, localPassword).do("GET", "/api/v1/test/outgoing", nil); status != 200 {
			t.Fatalf("%s: %d %s", name, status, out)
		}
	}
	none := []string{noCluster}
	ask("lea")
	check("reader", none, true, "hers, removed")
	ask("alice")
	check("operator of one", []string{"a"}, false, "a", "mine")
	ask("dora")
	check("default operator with an exception", []string{"a"}, false, "a")
	ask("root")
	check("super administrator who operates nothing", none, false, "free", "mine", "gone", "hers, removed")
	// A tool speaks for him without what makes him super.
	if status, _, err := r.server.Call(context.Background(), asked, "GET", "/api/v1/test/outgoing", nil); err != nil || status != 200 {
		t.Fatalf("call: %d %v", status, err)
	}
	check("super administrator through a tool", none, true)
}
