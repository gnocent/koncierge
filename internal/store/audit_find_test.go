package store

import (
	"context"
	"testing"
	"time"
)

func findStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	st, clk := open(t)
	put := func(actor, action, target string, d any) {
		clk.Advance(time.Minute)
		if err := st.Audit(ctx, actor, action, target, d); err != nil {
			t.Fatal(err)
		}
	}
	put("alice", "action.topic.create", "atelier/orders", map[string]any{"state": "done"})                                            // 1
	put("bob", "messages.read", "atelier/orders/2", map[string]any{"read": 50, "token": "ci", "requested_by": "carol"})               // 2
	put("alice", "assistant.tool", "atelier/list_topics", map[string]any{"via": "assistant"})                                         // 3
	put("alice", "action.failed.topic.config", "rewind/payments", map[string]any{"error": "TOPIC_AUTHORIZATION_FAILED: no"})          // 4
	put("carol", "approval.request", "atelier/orders", map[string]any{"kind": "topic.delete", "reason": "Sepa cleanup"})              // 5
	put("dave", "approval.refuse", "atelier/orders", map[string]any{"kind": "topic.delete", "requested_by": "carol", "reason": "no"}) // 6
	put("bob", "assistant.tool", "rewind/list", map[string]any{"platform": "agent", "via": "assistant"})                              // 7
	put("carol", "login.failure", "10.0.0.1", nil)                                                                                    // 8
	put("alice", "login", "", nil)                                                                                                    // 9
	put("alice", "action.offsets.reset", "atelier/billing-sink", map[string]any{"state": "done"})                                     // 10
	return st
}

func ids(p AuditPage) []int64 {
	out := []int64{}
	for _, e := range p.Entries {
		out = append(out, e.ID)
	}
	return out
}

func same(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAuditFindFilters(t *testing.T) {
	ctx := context.Background()
	st := findStore(t)
	atelier := AuditScope{Only: []string{"atelier/"}}
	cases := []struct {
		name string
		q    AuditQuery
		want []int64
	}{
		{"all", AuditQuery{}, []int64{10, 9, 8, 7, 6, 5, 4, 3, 2, 1}},
		{"scope", AuditQuery{Scope: atelier}, []int64{10, 6, 5, 3, 2, 1}},
		{"gestures", AuditQuery{Nature: NatureGesture}, []int64{10, 9, 8, 6, 5, 1}},
		{"reads", AuditQuery{Nature: NatureRead}, []int64{7, 3, 2}},
		{"denied", AuditQuery{Nature: NatureDenied}, []int64{4}},
		{"family topics", AuditQuery{Families: []string{FamilyTopics}}, []int64{4, 1}},
		{"two families", AuditQuery{Families: []string{FamilyTopics, FamilyGroups}}, []int64{10, 4, 1}},
		{"actor", AuditQuery{Actor: "alice"}, []int64{10, 9, 4, 3, 1}},
		{"cluster", AuditQuery{Clusters: []string{"rewind"}}, []int64{7, 4}},
		{"object", AuditQuery{Object: "orders"}, []int64{6, 5, 2, 1}},
		{"object is exact", AuditQuery{Object: "order"}, []int64{}},
		{"text in the details, any case", AuditQuery{Text: "SEPA"}, []int64{5}},
		{"text in the action", AuditQuery{Text: "approval."}, []int64{6, 5}},
		{"period", AuditQuery{From: t0.Add(3 * time.Minute).UnixMilli(), To: t0.Add(5 * time.Minute).UnixMilli()}, []int64{5, 4, 3}},
		{"via platform", AuditQuery{Via: ViaPlatform}, []int64{7}},
		{"via assistant", AuditQuery{Via: ViaAssistant}, []int64{3, 2}},
		{"via ui", AuditQuery{Via: ViaUI}, []int64{10, 9, 8, 6, 5, 4, 1}},
		// Mine: its own entries and those that name it as the requester, never the failed login whose actor was typed.
		{"mine carol", AuditQuery{Mine: "carol"}, []int64{6, 5, 2}},
		{"mine alice", AuditQuery{Mine: "alice"}, []int64{10, 9, 4, 3, 1}},
		{"combined", AuditQuery{Scope: atelier, Nature: NatureGesture, Actor: "alice", Object: "orders"}, []int64{1}},
		{"before", AuditQuery{Before: 5}, []int64{4, 3, 2, 1}},
		{"limit", AuditQuery{Limit: 3}, []int64{10, 9, 8}},
	}
	for _, c := range cases {
		got, err := st.AuditsFind(ctx, c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !same(ids(got), c.want) || got.Stopped {
			t.Errorf("%s: %v stopped=%v, want %v", c.name, ids(got), got.Stopped, c.want)
		}
	}
	// The nature and the family are filled.
	got, _ := st.AuditsFind(ctx, AuditQuery{Limit: 10})
	for _, e := range got.Entries {
		if e.ID == 4 && (e.Nature != NatureDenied || e.Family != FamilyTopics) {
			t.Errorf("entry 4: %s/%s", e.Nature, e.Family)
		}
	}
	// A failed login is the entry of nobody: the name was typed.
	if got, _ := st.AuditsFind(ctx, AuditQuery{Mine: "carol"}); func() bool {
		for _, e := range got.Entries {
			if e.Action == "login.failure" {
				return true
			}
		}
		return false
	}() {
		t.Error("a failed login is in the actions of the name that was typed")
	}
}

// A search that reads on its budget without a whole page stops and says where to go on; going on from there ends the
// search, with no gap and no repeat.
func TestAuditFindStopsOnItsBudget(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	for i := 1; i <= 100; i++ {
		clk.Advance(time.Second)
		who := "x"
		if i == 7 || i == 90 {
			who = "target"
		}
		st.Audit(ctx, who, "login", "", map[string]any{"i": i})
	}
	q := AuditQuery{Actor: "target", Limit: 5, Budget: 30, Slice: 10}
	p, err := st.AuditsFind(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	// 101..71 read: 90 found, then the budget is out at 71.
	if !same(ids(p), []int64{90}) || !p.Stopped || p.Cursor != 71 {
		t.Fatalf("first call: %v stopped=%v cursor=%d", ids(p), p.Stopped, p.Cursor)
	}
	if want := t0.Add(71 * time.Second).UnixMilli(); p.ScannedTo != want {
		t.Errorf("scanned to %d, want %d", p.ScannedTo, want)
	}
	var all []int64
	all = append(all, ids(p)...)
	for n := 0; p.Stopped && n < 10; n++ {
		q.Before = p.Cursor
		if p, err = st.AuditsFind(ctx, q); err != nil {
			t.Fatal(err)
		}
		all = append(all, ids(p)...)
	}
	if !same(all, []int64{90, 7}) || p.Stopped {
		t.Errorf("going on: %v stopped=%v", all, p.Stopped)
	}
	// The period ends the search: the numbers read stop at the date, so nothing is "stopped" for a recent period.
	q = AuditQuery{Actor: "nobody", From: t0.Add(95 * time.Second).UnixMilli(), Budget: 30, Slice: 10}
	if p, _ = st.AuditsFind(ctx, q); p.Stopped || len(p.Entries) != 0 {
		t.Errorf("a recent period: stopped=%v %v", p.Stopped, ids(p))
	}
	// The default budget is wide enough for a small journal.
	if p, _ = st.AuditsFind(ctx, AuditQuery{Actor: "nobody"}); p.Stopped {
		t.Error("stopped on a small journal")
	}
}

// The old contract of the route (the scope, one cluster, the cursor and the page, no filter of the page of the journal) reads on until the
// page is full, whatever the budget: it never stops, so it never makes an element "stopped". The same budget stops a filtered search.
func TestAuditFindWithoutANewFilterNeverStops(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	for i := 1; i <= 100; i++ {
		clk.Advance(time.Second)
		cluster := "other"
		if i == 3 {
			cluster = "atelier"
		}
		st.Audit(ctx, "x", "action.topic.create", cluster+"/t", nil)
	}
	for name, q := range map[string]AuditQuery{
		"the scope of a cluster":  {Scope: AuditScope{Prefix: "atelier/"}, Limit: 5, Budget: 10, Slice: 5},
		"the cluster and a scope": {Scope: AuditScope{Only: []string{"atelier/"}}, Clusters: []string{"atelier"}, Limit: 5, Budget: 10, Slice: 5},
		"nothing at all":          {Limit: 200, Budget: 10, Slice: 5},
	} {
		p, err := st.AuditsFind(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if p.Stopped || p.Cursor != 0 {
			t.Errorf("%s: stopped on a budget (cursor %d)", name, p.Cursor)
		}
		if name != "nothing at all" && !same(ids(p), []int64{3}) {
			t.Errorf("%s: %v", name, ids(p))
		}
		if name == "nothing at all" && len(p.Entries) != 100 {
			t.Errorf("%s: %d entries", name, len(p.Entries))
		}
	}
	// A new filter has the budget: the same journal, a text that is nowhere.
	p, _ := st.AuditsFind(ctx, AuditQuery{Text: "nowhere-at-all", Limit: 5, Budget: 10, Slice: 5})
	if !p.Stopped {
		t.Error("a text search did not stop on its budget")
	}
}

// "Mes actions" holds no entry of the technical actors, whatever the name of the person: an account made before those names were
// reserved reads none of what Koncierge did by itself.
func TestAuditFindMineLeavesOutTheTechnicalActors(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	put := func(actor, action, target string, d any) {
		clk.Advance(time.Second)
		st.Audit(ctx, actor, action, target, d)
	}
	for _, who := range []string{"system", "cli", "platform", "koncierge", "System", "t.durand"} {
		put(who, "action.topic.create", "atelier/"+who, map[string]any{"requested_by": who})
	}
	for _, who := range []string{"system", "cli", "platform", "koncierge", "System"} {
		p, err := st.AuditsFind(ctx, AuditQuery{Mine: who, Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Entries) != 0 {
			t.Errorf("mine of %s: %d entries of the machine", who, len(p.Entries))
		}
	}
	if p, _ := st.AuditsFind(ctx, AuditQuery{Mine: "t.durand", Limit: 20}); len(p.Entries) != 1 || p.Entries[0].Actor != "t.durand" {
		t.Errorf("mine of a person: %v", ids(p))
	}
	if !IsTechnicalActor(" System ") || IsTechnicalActor("t.durand") {
		t.Error("IsTechnicalActor")
	}
}
