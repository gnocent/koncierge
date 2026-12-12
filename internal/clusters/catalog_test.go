package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

const catalogYAML = `
auth:
  mode: local
clusters:
  - {id: a, sim: small}
  - {id: b, sim: small}
  - {id: c, sim: small}
`

// catalogRig has an operator of a, a reader of a, and a person who sees nothing of a.
func catalogRig(t *testing.T) (r *rolesRig, op, reader, stranger *person) {
	t.Helper()
	r = serveGovernance(t, catalogYAML)
	r.addLocal("olga", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone})
	r.addLocal("rita", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader, "b": auth.RoleReader, "c": auth.RoleNone})
	r.addLocal("sam", auth.RoleNone, map[string]auth.Role{"a": auth.RoleNone, "b": auth.RoleOperator, "c": auth.RoleNone})
	return r, r.must("olga", localPassword), r.must("rita", localPassword), r.must("sam", localPassword)
}

type catalogEntry struct {
	Topic       string   `json:"topic"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Author      string   `json:"author"`
	Updated     int64    `json:"updated"`
	Orphan      bool     `json:"orphan"`
}

func save(description string, tags ...string) map[string]any {
	return map[string]any{"description": description, "tags": tags}
}

func TestAnOperatorWritesTheCatalogAndItIsAudited(t *testing.T) {
	r, op, reader, _ := catalogRig(t)
	var entry catalogEntry
	if status := op.fetch("PUT", "/api/v1/clusters/a/topics/orders/catalog", save("Orders of the shop", "sales", "pii", "sales"), &entry); status != 200 {
		t.Fatalf("PUT: %d", status)
	}
	if entry.Topic != "orders" || entry.Description != "Orders of the shop" || !slices.Equal(entry.Tags, []string{"pii", "sales"}) || entry.Author != "olga" || entry.Updated == 0 {
		t.Errorf("saved: %+v", entry)
	}
	// A second save is audited with what it replaced.
	if status := op.fetch("PUT", "/api/v1/clusters/a/topics/orders/catalog", save("Orders", "sales"), nil); status != 200 {
		t.Fatalf("PUT again: %d", status)
	}
	journal, err := r.st.AuditsOf(context.Background(), "a/orders", 10, 0)
	if err != nil || len(journal) != 2 {
		t.Fatalf("journal: %+v %v", journal, err)
	}
	var d struct {
		Before, After struct {
			Description string   `json:"description"`
			Tags        []string `json:"tags"`
		}
	}
	if journal[0].Action != "catalog.update" || journal[0].Actor != "olga" || journal[0].Target != "a/orders" {
		t.Errorf("entry: %+v", journal[0])
	}
	if err := json.Unmarshal(journal[0].Details, &d); err != nil || d.Before.Description != "Orders of the shop" || !slices.Equal(d.Before.Tags, []string{"pii", "sales"}) ||
		d.After.Description != "Orders" || !slices.Equal(d.After.Tags, []string{"sales"}) {
		t.Errorf("before and after: %s %v", journal[0].Details, err)
	}
	if err := json.Unmarshal(journal[1].Details, &d); err != nil || d.Before.Description != "" || len(d.Before.Tags) != 0 || d.After.Description != "Orders of the shop" {
		t.Errorf("the first save had nothing before: %s", journal[1].Details)
	}

	// The reader reads it, in the topic, the list and the entry, and may not write it.
	var topic struct {
		Summary catalogEntry `json:"summary"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics/orders", nil, &topic); status != 200 || topic.Summary.Description != "Orders" || !slices.Equal(topic.Summary.Tags, []string{"sales"}) {
		t.Errorf("topic: %d %+v", status, topic)
	}
	var list struct {
		Items []struct {
			Name        string   `json:"name"`
			Tags        []string `json:"tags"`
			Description string   `json:"description"`
		} `json:"items"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics", nil, &list); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	for _, it := range list.Items {
		if it.Description != "" {
			t.Errorf("the list carries the description of %s", it.Name)
		}
		if (it.Name == "orders") != slices.Equal(it.Tags, []string{"sales"}) {
			t.Errorf("tags of %s: %v", it.Name, it.Tags)
		}
	}
	status, body := reader.do("PUT", "/api/v1/clusters/a/topics/orders/catalog", save("hijacked", "x"))
	if status != 403 || !strings.Contains(body, "forbidden") {
		t.Errorf("reader writes: %d %s", status, body)
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics/orders", nil, &topic); status != 200 || topic.Summary.Description != "Orders" {
		t.Errorf("a refused write changed the entry: %+v", topic.Summary)
	}
	if n, _ := r.st.AuditsOf(context.Background(), "a/orders", 10, 0); len(n) != 2 {
		t.Errorf("a refusal is not an update: %d entries", len(n))
	}
	// A topic without entry says nothing of it.
	topic.Summary = catalogEntry{}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics/payments", nil, &topic); status != 200 || topic.Summary.Description != "" || len(topic.Summary.Tags) != 0 {
		t.Errorf("empty entry: %d %+v", status, topic.Summary)
	}
}

// A cluster that one does not see answers as a cluster that does not exist.
func TestTheCatalogOfAHiddenClusterIsNotFound(t *testing.T) {
	_, op, _, sam := catalogRig(t)
	if status := op.fetch("PUT", "/api/v1/clusters/a/topics/orders/catalog", save("Orders", "secret"), nil); status != 200 {
		t.Fatalf("PUT: %d", status)
	}
	_, unknown := sam.do("GET", "/api/v1/clusters/zzz/summary", nil)
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/clusters/a/topics/orders"},
		{"GET", "/api/v1/clusters/a/topics?tag=secret"},
		{"PUT", "/api/v1/clusters/a/topics/orders/catalog"},
		{"GET", "/api/v1/clusters/a/catalog"},
		{"GET", "/api/v1/clusters/a/teams"},
	} {
		if status, body := sam.do(c.method, c.path, save("x", "y")); status != 404 || body != unknown {
			t.Errorf("%s %s: %d %s", c.method, c.path, status, body)
		}
	}
}

func TestTheCatalogRefusesWhatIsNotAnEntry(t *testing.T) {
	_, op, _, _ := catalogRig(t)
	for name, c := range map[string]struct {
		body map[string]any
		want int
	}{
		"upper case":       {save("x", "PII"), 400},
		"space":            {save("x", "two words"), 400},
		"slash":            {save("x", "a/b"), 400},
		"accent":           {save("x", "énorme"), 400},
		"long tag":         {save("x", strings.Repeat("a", 33)), 400},
		"tag at the limit": {save("x", strings.Repeat("a", 32)), 200},
		"too many":         {save("x", manyTags(21)...), 400},
		"as many as can":   {save("x", manyTags(20)...), 200},
		"allowed symbols":  {save("x", "a.b_c-d9"), 200},
		"long description": {save(strings.Repeat("é", 2001)), 400},
		"description only": {save(strings.Repeat("é", 2000)), 200},
		"unknown field":    {map[string]any{"description": "x", "owner": "me"}, 400},
		"tags not a list":  {map[string]any{"tags": "pii"}, 400},
	} {
		if status, out := op.do("PUT", "/api/v1/clusters/a/topics/orders/catalog", c.body); status != c.want {
			t.Errorf("%s: %d, want %d: %.100s", name, status, c.want, out)
		}
	}
	// No entry for a topic that does not exist.
	if status, out := op.do("PUT", "/api/v1/clusters/a/topics/ghost/catalog", save("x")); status != 404 {
		t.Errorf("unknown topic: %d %s", status, out)
	}
}

func manyTags(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("t%02d", i)
	}
	return out
}

// An entry whose topic is gone is marked, listed, and cleared by emptying it.
func TestACatalogEntryWhoseTopicIsGoneIsAnOrphan(t *testing.T) {
	r, op, reader, _ := catalogRig(t)
	if status := op.fetch("PUT", "/api/v1/clusters/a/topics/orders/catalog", save("Orders", "sales"), nil); status != 200 {
		t.Fatalf("PUT: %d", status)
	}
	// The topic goes (the entry is written behind the API, as a deletion would leave it).
	if _, err := r.st.PutCatalogEntry(context.Background(), store.CatalogEntry{Cluster: "a", Topic: "gone-topic", Description: "Was here", Tags: []string{"old"}, Author: "olga"}); err != nil {
		t.Fatal(err)
	}
	var page struct {
		Total int            `json:"total"`
		Items []catalogEntry `json:"items"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/catalog", nil, &page); status != 200 || page.Total != 2 {
		t.Fatalf("catalog: %d %+v", status, page)
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/catalog?orphan=true", nil, &page); status != 200 || page.Total != 1 || page.Items[0].Topic != "gone-topic" || !page.Items[0].Orphan || page.Items[0].Description != "Was here" {
		t.Errorf("orphans: %d %+v", status, page)
	}
	// It is not found in the lists of topics.
	var found struct {
		Items []struct{ Name string } `json:"items"`
	}
	reader.fetch("GET", "/api/v1/clusters/a/topics?tag=old", nil, &found)
	if len(found.Items) != 0 {
		t.Errorf("the topics list an orphan: %+v", found)
	}
	// Writing it again says nothing new about a topic that is not there; emptying it clears it.
	var entry catalogEntry
	if status, _ := op.do("PUT", "/api/v1/clusters/a/topics/gone-topic/catalog", save("Still here")); status != 404 {
		t.Errorf("a new text for a gone topic: %d", status)
	}
	if status := op.fetch("PUT", "/api/v1/clusters/a/topics/gone-topic/catalog", save(""), &entry); status != 200 || entry.Description != "" || len(entry.Tags) != 0 {
		t.Errorf("emptied: %d %+v", status, entry)
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/catalog?orphan=true", nil, &page); status != 200 || page.Total != 0 {
		t.Errorf("orphans left: %d %+v", status, page)
	}
	// The same name on another cluster is another entry.
	var other struct {
		Summary catalogEntry `json:"summary"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/b/topics/orders", nil, &other); status != 200 || other.Summary.Description != "" || len(other.Summary.Tags) != 0 {
		t.Errorf("cluster b: %d %+v", status, other.Summary)
	}
}

func TestTopicsByTag(t *testing.T) {
	_, op, reader, sam := catalogRig(t)
	for topic, tags := range map[string][]string{"orders": {"pii", "sales"}, "payments": {"pii"}, "audit-log": {"audit"}} {
		if status := op.fetch("PUT", "/api/v1/clusters/a/topics/"+topic+"/catalog", save("d", tags...), nil); status != 200 {
			t.Fatalf("PUT %s: %d", topic, status)
		}
	}
	// The same tag on another cluster stays on that cluster.
	if status := sam.fetch("PUT", "/api/v1/clusters/b/topics/clickstream/catalog", save("d", "pii"), nil); status != 200 {
		t.Fatalf("sam writes b: %d", status)
	}
	topics := func(query string) []string {
		t.Helper()
		var page struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		if status := reader.fetch("GET", "/api/v1/clusters/a/topics?"+query, nil, &page); status != 200 {
			t.Fatalf("topics?%s: %d", query, status)
		}
		var out []string
		for _, it := range page.Items {
			out = append(out, it.Name)
		}
		slices.Sort(out)
		return out
	}
	for query, want := range map[string][]string{
		"tag=pii":       {"orders", "payments"},
		"tag=PII":       {"orders", "payments"}, // the tags are kept in lower case, and so asked
		"tag=audit":     {"audit-log"},
		"tag=pii&q=pay": {"payments"},
		"tag=nothing":   nil,
	} {
		if got := topics(query); !slices.Equal(got, want) {
			t.Errorf("topics?%s: %v, want %v", query, got, want)
		}
	}
}

// slowdown stretches the time budgets under the race detector, which makes the code
// slower by an order of magnitude and says nothing of its speed (the same figure as the
// simulator's, whose budgets it stretches).
var slowdown time.Duration = 1

// 25,000 topics, thousands of them tagged: the search by tag answers within 3 s.
func TestTheSearchByTagOnALargeCluster(t *testing.T) {
	r := serveGovernance(t, "auth:\n  mode: local\nclusters:\n  - {id: big, sim: large}\n")
	r.addLocal("rita", auth.RoleReader, nil)
	p := r.must("rita", localPassword)
	var topics struct {
		Total int `json:"total"`
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/big/topics?limit=1&sort=name", nil, &topics); status != 200 || topics.Total < 25_000 {
		t.Fatalf("topics: %d, %d", status, topics.Total)
	}
	// Every fifth topic carries "hot", every 40th "rare".
	var names []string
	for off := 0; off < topics.Total; off += 10_000 {
		var page struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		p.fetch("GET", fmt.Sprintf("/api/v1/clusters/big/topics?limit=10000&offset=%d&sort=name", off), nil, &page)
		for _, it := range page.Items {
			names = append(names, it.Name)
		}
	}
	tagged := 0
	for i, name := range names {
		var tags []string
		if i%5 == 0 {
			tags = append(tags, "hot")
		}
		if i%40 == 0 {
			tags = append(tags, "rare")
		}
		if tags == nil {
			continue
		}
		tagged++
		if _, err := r.st.PutCatalogEntry(context.Background(), store.CatalogEntry{Cluster: "big", Topic: name, Description: "d", Tags: tags, Author: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if tagged < 5000 {
		t.Fatalf("%d topics tagged", tagged)
	}
	within := func(what, path string, check func(body string)) {
		t.Helper()
		begin := time.Now()
		status, body := p.do("GET", path, nil)
		took := time.Since(begin)
		t.Logf("%s: %s", what, took.Round(time.Millisecond))
		if status != 200 {
			t.Fatalf("%s: %d %.200s", what, status, body)
		}
		if took > 3*time.Second*slowdown {
			t.Errorf("%s: %s", what, took)
		}
		check(body)
	}
	total := func(body string) int {
		var page struct {
			Total int `json:"total"`
		}
		json.Unmarshal([]byte(body), &page)
		return page.Total
	}
	within("topics by a common tag", "/api/v1/clusters/big/topics?tag=hot&limit=100", func(body string) {
		if n := total(body); n != (len(names)+4)/5 {
			t.Errorf("hot: %d of %d", n, len(names))
		}
	})
	within("topics by a rare tag", "/api/v1/clusters/big/topics?tag=rare&sort=name", func(body string) {
		if n := total(body); n != (len(names)+39)/40 {
			t.Errorf("rare: %d", n)
		}
	})
	within("every topic with its tags", "/api/v1/clusters/big/topics?limit=200", func(string) {})
}

// A refusal on a route without {id} (the silences) is journaled on the cluster that the body names.
func TestARefusedSilenceIsJournaledOnItsCluster(t *testing.T) {
	r, op, _, _ := catalogRig(t)
	// Olga operates a, and only reads b: the guard of the route lets her in, the handler refuses her on b.
	if status, _ := op.do("POST", "/api/v1/alerts/silences", map[string]any{"cluster": "b", "object": "kafka-b", "minutes": 60, "reason": "x"}); status != 403 {
		t.Fatalf("a reader silences: %d", status)
	}
	all, err := r.st.Audits(context.Background(), 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if e.Action == "auth.denied" {
			if e.Target != "b/" || !strings.Contains(string(e.Details), `"have":"reader"`) {
				t.Errorf("the line of the refusal: %+v", e)
			}
			return
		}
	}
	t.Error("no auth.denied line for the refused silence")
}
