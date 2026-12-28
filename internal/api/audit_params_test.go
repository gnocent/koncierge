package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// auditEnv has a journal of every nature and an operator of everything.
func auditEnv(t *testing.T) (*env, func(path string) ([]store.AuditEntry, int)) {
	t.Helper()
	e := localEnv(t)
	e.srv.SetClusterLookup(func(id string) bool { return id == "atelier" || id == "rewind" })
	ctx := context.Background()
	put := func(actor, action, target string, d any) {
		e.clk.Advance(time.Minute)
		if err := e.st.Audit(ctx, actor, action, target, d); err != nil {
			t.Fatal(err)
		}
	}
	put("alice", "action.topic.create", "atelier/orders", map[string]any{"state": "done"})
	put("bob", "messages.read", "atelier/orders/2", map[string]any{"read": 50})
	put("alice", "action.failed.topic.config", "rewind/payments", map[string]any{"error": "TOPIC_AUTHORIZATION_FAILED"})
	put("alice", "login", "", nil)
	put("alice", "action.offsets.reset", "rewind/billing", map[string]any{"state": "done"})
	e.addLocal("alice", auth.RoleOperator)
	e.addLocal("lena", auth.RoleReader)
	cookie, _, code := e.login("alice", testPassword)
	if code != 200 {
		t.Fatal(code)
	}
	return e, func(path string) ([]store.AuditEntry, int) {
		rec := e.do(call{method: "GET", path: path, cookie: cookie})
		var out []store.AuditEntry
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out, rec.Code
	}
}

func idsOf(es []store.AuditEntry) []int64 {
	out := []int64{}
	for _, e := range es {
		out = append(out, e.ID)
	}
	return out
}

// Without a new parameter the route serves what it served, in the same order, and each entry says its nature and family; the
// filters keep what they say, and the wrong values are refused.
func TestAuditRouteFilters(t *testing.T) {
	_, get := auditEnv(t)
	all, code := get("/api/v1/audit")
	if code != 200 || !slices.Equal(idsOf(all), []int64{6, 5, 4, 3, 2, 1}) {
		t.Fatalf("without a parameter: %d %v", code, idsOf(all))
	}
	byID := map[int64]store.AuditEntry{}
	for _, en := range all {
		byID[en.ID] = en
	}
	if g := byID[3]; g.Nature != store.NatureDenied || g.Family != store.FamilyTopics {
		t.Errorf("a failure for a right: %s/%s", g.Nature, g.Family)
	}
	if g := byID[2]; g.Nature != store.NatureRead || g.Family != store.FamilyMessages {
		t.Errorf("a reading: %s/%s", g.Nature, g.Family)
	}
	for q, want := range map[string][]int64{
		"show=actions":                      {6, 5, 4, 1},
		"show=reads":                        {2},
		"show=denied":                       {3},
		"show=changes":                      {},
		"kind=topics":                       {3, 1},
		"kind=topics&kind=groups":           {5, 3, 1},
		"actor=bob":                         {2},
		"actor=unknown":                     {},
		"object=orders":                     {2, 1},
		"q=billing":                         {5},
		"cluster=rewind":                    {5, 3},
		"cluster=rewind&cluster=atelier":    {5, 3, 2, 1},
		"cluster=atelier&show=actions":      {1},
		"show=all&limit=2":                  {6, 5},
		"limit=2&before=4":                  {3, 2},
		"cluster=atelier&kind=topics&q=ord": {1},
	} {
		got, code := get("/api/v1/audit?" + q)
		if code != 200 || !slices.Equal(idsOf(got), want) {
			t.Errorf("%s: %d %v, want %v", q, code, idsOf(got), want)
		}
	}
	from := time.Date(2026, 10, 30, 12, 3, 0, 0, time.UTC).UnixMilli()
	if got, _ := get("/api/v1/audit?from=" + url.QueryEscape(itoa(from))); !slices.Equal(idsOf(got), []int64{6, 5, 4, 3}) {
		t.Errorf("from: %v", idsOf(got))
	}
	for _, bad := range []string{"show=x", "kind=x", "kind=topics&kind=x", "from=5&to=3", "from=abc", "to=-1", "limit=0", "before=x"} {
		if _, code := get("/api/v1/audit?" + bad); code != 400 {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	if _, code := get("/api/v1/audit?cluster=nowhere"); code != 404 {
		t.Errorf("an unknown cluster: %d", code)
	}
}

// With changes=1 the page also holds the changes of the clusters the caller operates, merged by date, and only when the filters
// leave room for them: not with a chosen author, not for a platform access, not for a nature that is not one.
func TestAuditRouteChanges(t *testing.T) {
	e, get := auditEnv(t)
	var asked []AuditChangeRequest
	// The change 2 is explained by the gesture 1; the change 1 is not.
	at := func(n, ts int64) AuditChange {
		return AuditChange{ID: fmt.Sprintf("atelier/w/%d", n), Cluster: "atelier", Cursor: fmt.Sprintf("%d/%d/atelier", ts, n), Gesture: n - 1,
			Event: store.Event{ID: n, TsHi: ts, Type: store.EvTopicCreated, Subject: "orders"}}
	}
	e.srv.SetAuditChanges(func(ctx context.Context, req AuditChangeRequest) (AuditChangePage, error) {
		asked = append(asked, req)
		if req.After == "bad" {
			return AuditChangePage{}, BadRequest("invalid cbefore=bad")
		}
		return AuditChangePage{Changes: []AuditChange{at(2, t0.Add(150*time.Second).UnixMilli()), at(1, t0.Add(90*time.Second).UnixMilli())}}, nil
	})
	if got, _ := get("/api/v1/audit"); len(asked) != 0 || len(got) != 6 {
		t.Errorf("without changes=1: %d calls, %d entries", len(asked), len(got))
	}
	got, code := get("/api/v1/audit?changes=1&limit=100")
	if code != 200 || len(got) != 8 || len(asked) != 1 {
		t.Fatalf("with changes=1: %d, %d entries, %d calls", code, len(got), len(asked))
	}
	// Merged by date: gestures at 60..300 s, changes at 150 s and 90 s.
	var seq string
	for _, en := range got {
		seq += map[bool]string{true: "c", false: "g"}[en.Action == "change.topic_created"]
	}
	if seq != "ggggcgcg" {
		t.Errorf("order: %s", seq)
	}
	if r := asked[0]; r.Operates == nil || !r.Operates("atelier") || r.Limit != 100 || r.After != "" {
		t.Errorf("the request: %+v", r)
	}
	for _, q := range []string{"changes=1&actor=bob", "changes=1&show=actions", "changes=1&show=reads", "changes=1&platform=agent"} {
		asked = nil
		get("/api/v1/audit?" + q)
		if len(asked) != 0 {
			t.Errorf("%s reads the changes", q)
		}
	}
	// Only the changes: no gesture.
	asked = nil
	if got, _ := get("/api/v1/audit?changes=1&show=changes"); len(asked) != 1 || len(got) != 2 || got[0].Nature != store.NatureChange {
		t.Errorf("show=changes: %d calls, %d entries", len(asked), len(got))
	}
	// An unknown author: only the changes that no gesture explains (here the change 1), and no gesture at all.
	asked = nil
	got, _ = get("/api/v1/audit?changes=1&actor=unknown")
	if len(asked) != 1 || len(got) != 1 || got[0].Action != "change.topic_created" || got[0].Ts != t0.Add(90*time.Second).UnixMilli() {
		t.Errorf("actor=unknown: %d calls, %d entries %+v", len(asked), len(got), got)
	}
	asked = nil
	get("/api/v1/audit?changes=1&cbefore=77/3/atelier&kind=topics&object=orders&q=x&from=5&to=900")
	if r := asked[0]; r.After != "77/3/atelier" || !slices.Equal(r.Families, []string{"topics"}) || r.Object != "orders" || r.Text != "x" || r.From != 5 || r.To != 900 {
		t.Errorf("the filters reach the changes: %+v", r)
	}
	if _, code := get("/api/v1/audit?changes=1&cbefore=bad"); code != 400 {
		t.Errorf("a bad cursor: %d", code)
	}
}

// actor=unknown fills its page from the changes that no gesture explains, reading on past the pages that hold only explained ones, and
// says it stopped when the rounds run out before the page is full.
func TestAuditRouteUnknownAuthorReadsOnPastExplainedChanges(t *testing.T) {
	e, get := auditEnv(t)
	calls := 0
	// Pages of two changes, newest first: only every fourth change has no gesture.
	e.srv.SetAuditChanges(func(ctx context.Context, req AuditChangeRequest) (AuditChangePage, error) {
		calls++
		from := int64(1000)
		if req.After != "" {
			fmt.Sscanf(req.After, "%d/", &from)
		}
		var page AuditChangePage
		for n := from - 1; n > 0 && len(page.Changes) < 2; n-- {
			c := AuditChange{ID: fmt.Sprintf("atelier/w/%d", n), Cluster: "atelier", Cursor: fmt.Sprintf("%d/%d/atelier", n, n), Event: store.Event{ID: n, TsHi: n, Type: store.EvTopicCreated, Subject: "orders"}}
			if n%4 != 0 {
				c.Gesture = 7
			}
			page.Changes = append(page.Changes, c)
		}
		if len(page.Changes) == 2 {
			page.Cursor = page.Changes[1].Cursor
		}
		return page, nil
	})
	got, code := get("/api/v1/audit?changes=1&actor=unknown&limit=2&from=0")
	if code != 200 || len(got) != 2 || got[0].Ts != 996 || got[1].Ts != 992 || calls != 4 {
		t.Errorf("a page of 2 unexplained changes: %d %+v after %d reads", code, got, calls)
	}
	// Five rounds of two cannot find more than two of them: the page stops and says where it goes on.
	calls = 0
	got, _ = get("/api/v1/audit?changes=1&actor=unknown&limit=3")
	last := got[len(got)-1]
	if calls != unknownRounds || last.Action != ScanStopped {
		t.Errorf("rounds out: %d reads, last %q", calls, last.Action)
	}
}

// A cluster whose history cannot be read is told in the page that asked for the changes, and only there.
func TestAuditRouteServesTheClustersWithoutHistory(t *testing.T) {
	e, get := auditEnv(t)
	e.srv.SetAuditChanges(func(ctx context.Context, req AuditChangeRequest) (AuditChangePage, error) {
		return AuditChangePage{Missing: []string{"rewind"}}, nil
	})
	has := func(path string) bool {
		got, code := get(path)
		if code != 200 {
			t.Fatalf("%s: %d", path, code)
		}
		for _, en := range got {
			if en.Action == ChangesMissing {
				return strings.Contains(string(en.Details), `"rewind"`)
			}
		}
		return false
	}
	if !has("/api/v1/audit?changes=1") || !has("/api/v1/audit?changes=1&actor=unknown") {
		t.Error("the unreadable cluster is not served")
	}
	if has("/api/v1/audit") {
		t.Error("a page that did not ask for the changes holds the element")
	}
}

// What a job of moves explains is not of an unknown author either.
func TestUnexplainedChangesDropWhatAJobExplains(t *testing.T) {
	e, get := auditEnv(t)
	e.srv.SetAuditChanges(func(context.Context, AuditChangeRequest) (AuditChangePage, error) {
		var page AuditChangePage
		for n, job := range []int64{3, 0} {
			page.Changes = append(page.Changes, AuditChange{ID: fmt.Sprintf("atelier/w/%d", n), Cluster: "atelier", Cursor: fmt.Sprintf("%d/%d/atelier", 9-n, n), Job: job,
				Event: store.Event{ID: int64(n), TsHi: int64(9 - n), Type: store.EvReplicasChanged, Subject: "orders/0"}})
		}
		return page, nil
	})
	got, code := get("/api/v1/audit?changes=1&actor=unknown&from=0")
	if code != 200 || len(got) != 1 || got[0].Ts != 8 {
		t.Errorf("actor=unknown: %d %+v", code, got)
	}
}
