package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// scenario serves the cluster prod of the evaluation: the demo, a topic of a
// single copy, a group stopped with a lag.
func scenario(t *testing.T) *bench {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: demo\n    actions: {enabled: true}\n")
	ctx := context.Background()
	act := func(body map[string]any) {
		_, raw, _ := b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/prod/actions/plan", body)
		var p struct{ Fingerprint, Confirm string }
		json.Unmarshal(raw, &p)
		body["fingerprint"], body["confirm"] = p.Fingerprint, p.Confirm
		if code, raw, _ := b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/prod/actions/execute", body); code != 200 {
			t.Fatalf("%v: %d %s", body["kind"], code, raw)
		}
	}
	b.collect(72)
	act(map[string]any{"kind": "topic.create", "topic": "payments.audit", "partitions": 3, "replication": 1})
	act(map[string]any{"kind": "offsets.align", "group": "reporting-batch", "source": "clickstream-agg"})
	b.collect(24)
	return b
}

// Every kind of problem has its meaning, and the events tool names every
// type of event.
func TestMeaningsAndEventTypes(t *testing.T) {
	for _, k := range kindsIn(t, "../diag/issues.go", `\tKind\w+\s+= "([a-z_]+)"`) {
		if meanings[k] == "" {
			t.Errorf("no meaning for %s", k)
		}
	}
	var desc string
	for _, tool := range readTools() {
		if tool.Name == "events" {
			desc = fmt.Sprint(tool.Params)
		}
	}
	for _, k := range kindsIn(t, "../store/history_events.go", `\tEv\w+\s+= "([a-z_]+)"`) {
		if !strings.Contains(desc, k) {
			t.Errorf("the events tool does not name %s", k)
		}
	}
}

// The filters and groupings give in one call what the API gives in several.
func TestListFiltersAndGroupings(t *testing.T) {
	b := scenario(t)
	var all struct {
		Items []topicItem `json:"items"`
	}
	b.apiGet("/clusters/prod/topics?limit=10000", &all)

	if got := names(b.run("list_topics", `{"max_replication":1}`)["topics"], "name"); !slices.Equal(got, []string{"payments.audit"}) {
		t.Errorf("max_replication 1: %v", got)
	}
	var unread []string
	for _, tp := range all.Items {
		if tp.NoReader != nil && *tp.NoReader {
			unread = append(unread, tp.Name)
		}
	}
	got := names(b.run("list_topics", `{"max_readers":0,"sort":"name","limit":50}`)["topics"], "name")
	if !slices.Equal(got, unread) || len(got) == 0 {
		t.Errorf("max_readers 0: %v, want %v", got, unread)
	}
	broker := all.Items[0].Brokers[0]
	for _, n := range names(b.run("list_topics", fmt.Sprintf(`{"broker":%d,"limit":50}`, broker))["topics"], "name") {
		i := slices.IndexFunc(all.Items, func(tp topicItem) bool { return tp.Name == n })
		if !slices.Contains(all.Items[i].Brokers, broker) {
			t.Errorf("broker %d: %s has no replica there", broker, n)
		}
	}
	// Several brokers are all asked for: read as a number, the list stops at the comma, here at a broker that holds nothing.
	if got := names(b.run("list_topics", fmt.Sprintf(`{"broker":"999, %d"}`, broker))["topics"], "name"); len(got) == 0 {
		t.Error("broker 999 and another: no topic")
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "list_topics", json.RawMessage(`{"broker":"1,x"}`)); err == nil {
		t.Error("broker 1,x: not refused")
	}
	// Each reader comes with the link of its reading of the topic: the pair.
	readBy := map[string]string{}
	for _, tp := range b.run("list_topics", `{"min_readers":2,"reader_names":true}`)["topics"].([]any) {
		m := tp.(map[string]any)
		readBy[m["name"].(string)] = strings.Join(names(m["read_by"], "name"), " ")
		for _, l := range names(m["read_by"], "link") {
			if !strings.HasSuffix(l, "/t/"+m["name"].(string)) || !strings.Contains(l, "/g/") {
				t.Errorf("read_by link %s", l)
			}
		}
	}
	if len(readBy) != 2 || readBy["orders"] != "analytics billing" || readBy["clickstream"] != "clickstream-agg reporting-batch" {
		t.Errorf("reader_names: %v", readBy)
	}

	// Families: as many as the route, the largest first; one lists its topics.
	fams := b.run("families", `{}`)
	list := fams["families"].([]any)
	var page struct{ Total int }
	b.apiGet("/clusters/prod/families", &page)
	if int(fams["families_in_cluster"].(float64)) != page.Total || len(list) == 0 {
		t.Fatalf("families: %v", fams)
	}
	first := list[0].(map[string]any)
	if len(list) > 1 && first["disk_bytes"].(float64) < list[1].(map[string]any)["disk_bytes"].(float64) {
		t.Errorf("families not the largest first: %v", list)
	}
	inFamily := b.run("list_topics", fmt.Sprintf(`{"family":%q,"limit":50}`, first["name"]))
	if n := len(inFamily["topics"].([]any)); n != int(first["topics"].(float64)) {
		t.Errorf("family %s: %d topics listed, %v counted", first["name"], n, first["topics"])
	}

	// Groups: stopped, growing, reading a topic, by family.
	if got := names(b.run("list_groups", `{"stopped":true}`)["groups"], "name"); !slices.Contains(got, "reporting-batch") || slices.Contains(got, "clickstream-agg") {
		t.Errorf("stopped: %v", got)
	}
	growing := b.run("list_groups", `{"growing":true}`)["groups"].([]any)
	if gn := names(growing, "name"); !slices.Contains(gn, "clickstream-agg") {
		t.Errorf("growing: %v", gn)
	}
	byTopic := b.run("list_groups", `{"topic":"clickstream"}`)["groups"]
	readers := names(byTopic, "name")
	slices.Sort(readers)
	if !slices.Equal(readers, []string{"clickstream-agg", "reporting-batch"}) {
		t.Errorf("readers of clickstream: %v", readers)
	}
	for _, l := range names(byTopic, "link") {
		if !strings.HasSuffix(l, "/t/clickstream") {
			t.Errorf("a reader of clickstream links %s, not its reading", l)
		}
	}
	if behind := growing[0].(map[string]any)["topics_most_behind"]; behind == nil {
		t.Errorf("topics most behind: %v", growing[0])
	}
	gf := b.run("group_families", `{}`)
	total := 0
	for _, f := range gf["families"].([]any) {
		total += int(f.(map[string]any)["groups"].(float64))
	}
	var groups struct{ Total int }
	b.apiGet("/clusters/prod/groups", &groups)
	if total != groups.Total {
		t.Errorf("group families: %d groups, the cluster has %d", total, groups.Total)
	}

	// A rack gives the first topics of each of its brokers, and takes nothing of one broker's view.
	var placed struct{ Racks []struct{ Name string } }
	b.apiGet("/clusters/prod/map", &placed)
	inside := b.run("broker_inside", fmt.Sprintf(`{"rack":%q}`, placed.Racks[0].Name))
	if in := inside["brokers"].([]any); len(in) == 0 || len(in[0].(map[string]any)["topics"].([]any)) == 0 {
		t.Errorf("inside a rack: %v", inside)
	}
	for _, bad := range []string{`{}`, `{"rack":"r","broker":1}`, `{"rack":"r","cmp":"day"}`, `{"broker":1,"measure":"leaders"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "broker_inside", json.RawMessage(bad)); err == nil {
			t.Errorf("broker_inside %s: accepted", bad)
		}
	}

	// The loss of the broker of a single copy takes its partition offline.
	detail := b.run("topic_detail", `{"topic":"payments.audit"}`)
	var lone string
	for id := range detail["leaders_per_broker"].(map[string]any) {
		lone = id
	}
	lost := b.run("what_if_lost", fmt.Sprintf(`{"scope":"broker","name":%q}`, lone))
	if lost["partitions_offline"].(float64) < 1 || !strings.Contains(lost["verdict"].(string), "offline") {
		t.Errorf("what if broker %s is lost: %v", lone, lost)
	}
	// What the stop adds, who takes over and, at once, every domain.
	if lost["partitions_offline_added"].(float64) != lost["partitions_offline"].(float64) {
		t.Errorf("a healthy cluster loses only what the stop adds: %v", lost)
	}
	if _, ok := lost["leaders_taken_by"].([]any); !ok {
		t.Errorf("takers of broker %s: %v", lone, lost)
	}
	if q, ok := lost["quorum"].(map[string]any); !ok || q["need"].(float64) < 1 {
		t.Errorf("quorum: %v", lost["quorum"])
	}
	every := b.run("what_if_lost", `{"scope":"all"}`)
	for _, l := range names(every["brokers"], "link") {
		if !strings.HasPrefix(l, "/c/prod/b/") {
			t.Errorf("what_if_lost broker link: %s", l)
		}
	}
	if len(every["racks"].([]any)) == 0 || len(every["machines"].([]any)) == 0 || len(every["brokers"].([]any)) == 0 {
		t.Errorf("every domain: %v", every)
	}
	// Every object named comes with the link of its screen: a model given a
	// bare name wrote /c/x/topic/y, which leads nowhere.
	for _, l := range names(lost["topics_most_affected"], "link") {
		if !strings.HasPrefix(l, "/c/prod/t/") {
			t.Errorf("what_if_lost topic link: %s", l)
		}
	}
	for _, c := range b.run("list_clusters", `{}`)["clusters"].([]any) {
		for _, w := range c.(map[string]any)["worst"].([]any) {
			for _, l := range names(w.(map[string]any)["objects"], "link") {
				if !strings.HasPrefix(l, "/c/prod/t/") && !strings.HasPrefix(l, "/c/prod/g/") && !strings.HasPrefix(l, "/c/prod/b/") {
					t.Errorf("worst object link: %s", l)
				}
			}
		}
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "what_if_lost", json.RawMessage(`{"scope":"rack","name":"nowhere"}`)); err == nil {
		t.Error("an unknown rack must be an error")
	}

	// Events of one type; the read rate of a group on its only topic.
	ev := b.run("events", `{"types":["broker_left"],"from":"-1h"}`)
	for typ := range ev["by_type"].(map[string]any) {
		if typ != "broker_left" {
			t.Errorf("types: %s kept", typ)
		}
	}
	if len(ev["by_type"].(map[string]any)) == 0 {
		t.Error("no broker left in the demo")
	}
	if h := b.run("history", `{"measure":"group_read","object":"clickstream-agg","from":"-30m"}`); len(h["points"].([]any)) == 0 {
		t.Errorf("group_read: %v", h)
	}
	if h := b.run("history", `{"measure":"group_topic_lag","object":"clickstream-agg","topic":"clickstream","from":"-30m"}`); len(h["points"].([]any)) == 0 || h["link"] != "/c/prod/g/clickstream-agg/t/clickstream" {
		t.Errorf("group_topic_lag: %v", h)
	}
	// What each group read of one topic, with the link of their reading.
	act := b.run("activity", `{"of":"groups","topic":"clickstream","from":"-20m","min":1}`)
	for _, n := range names(act["items"], "name") {
		if n != "clickstream-agg" {
			t.Errorf("activity on clickstream: %s", n)
		}
	}
	for _, l := range names(act["items"], "link") {
		if l != "/c/prod/g/clickstream-agg/t/clickstream" {
			t.Errorf("activity link: %s", l)
		}
	}
	// A broker says the problems that name it.
	br := b.run("broker_detail", fmt.Sprintf(`{"broker":%s}`, lone))
	if br["problems"] == nil || br["replicas_out_of_isr"] == nil || br["topics_largest_here"] == nil {
		t.Errorf("broker %s: %v", lone, br)
	}
	// The meaning of each problem comes with it.
	status := b.run("cluster_status", `{}`)
	for _, p := range status["problems"].([]any) {
		if p.(map[string]any)["meaning"] == nil {
			t.Errorf("no meaning: %v", p)
		}
	}

	// Found by the review. A broker says only the problems of brokers, not
	// those of the topics it holds a replica of.
	for _, id := range []int{2, 3} {
		for _, k := range names(b.run("broker_detail", fmt.Sprintf(`{"broker":%d}`, id))["problems"], "kind") {
			if !slices.Contains(brokerProblems, k) {
				t.Errorf("broker %d: problem %s", id, k)
			}
		}
	}
	// A family counts all its topics, even listed one by one.
	if one := b.run("list_topics", fmt.Sprintf(`{"family":%q,"limit":1}`, first["name"])); one["matched"].(float64) != first["topics"].(float64) || one["topics_in_cluster"] != nil {
		t.Errorf("family counted: %v of %v", one["matched"], first["topics"])
	}
	// At a date, a group stopped still reads its topic.
	if got := names(b.run("list_groups", `{"topic":"clickstream","stopped":true,"at":"-1m"}`)["groups"], "name"); !slices.Contains(got, "reporting-batch") {
		t.Errorf("stopped readers of clickstream a minute ago: %v", got)
	}
	// The topics a problem of exposure names are judged exposed by the
	// diagnosis on their own replicas, whatever their rank in the problem.
	for _, p := range status["problems"].([]any) {
		m := p.(map[string]any)
		kind := m["kind"].(string)
		if !strings.HasPrefix(kind, "exposed_") {
			continue
		}
		for _, o := range m["objects"].([]any) {
			topic := o.(map[string]any)["name"].(string)
			d := b.run("diagnose_topic", fmt.Sprintf(`{"topic":%q}`, topic))
			if c := causes(d); !hasKey(c, kind) && !hasKey(c, "single_copy") {
				t.Errorf("%s is in %s, its diagnosis says %v", topic, kind, d["causes"])
			}
		}
	}
}

// fit keeps a list within the bound of an answer, and says what it left out.
func TestFit(t *testing.T) {
	type row struct{ Name, Link string }
	rows := make([]row, 50)
	for i := range rows {
		rows[i] = row{strings.Repeat("n", 200) + fmt.Sprint(i), "/c/x/t/" + strings.Repeat("n", 200)}
	}
	ans := fit(map[string]any{"cluster": "x"}, "items", rows)
	b, _ := json.Marshal(ans)
	if len(b) > MaxResult || ans["cut"] == nil || len(ans["items"].([]row)) == 0 {
		t.Errorf("fit: %d bytes, cut %v", len(b), ans["cut"])
	}
	small := fit(map[string]any{}, "items", rows[:3])
	if small["cut"] != nil || len(small["items"].([]row)) != 3 {
		t.Errorf("a small list is kept whole: %v", small)
	}
}
