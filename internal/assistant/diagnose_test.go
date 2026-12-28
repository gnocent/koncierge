package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// causes lists the causes of a diagnosis, and the plan tool of each.
func causes(d map[string]any) map[string]string {
	out := map[string]string{}
	for _, c := range d["causes"].([]any) {
		m := c.(map[string]any)
		plan, _ := m["plan_tool"].(string)
		out[m["cause"].(string)] = plan
	}
	return out
}

// The scenario of the evaluation: a group late because it reads slower than
// produced, a group stopped with a lag, a topic of a single copy.
func TestDiagnose(t *testing.T) {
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

	// Stopped: the first cause, with the reset as its plan, and its sheet in full.
	d := b.run("diagnose_group", `{"group":"reporting-batch"}`)
	if c := causes(d); c["stopped"] != "plan_offsets_reset" || d["members"].(float64) != 0 || d["lag"].(float64) == 0 {
		t.Errorf("stopped group: %v", d["causes"])
	}
	if first := d["causes"].([]any)[0].(map[string]any); first["cause"] != "stopped" {
		t.Errorf("stopped first: %v", first)
	}
	if g := d["guide"].([]any); len(g) == 0 || !strings.Contains(g[0].(map[string]any)["text"].(string), "lag") {
		t.Errorf("guide: %v", d["guide"])
	}
	// At a date, the lag comes from its readings: still stopped, not fine.
	if past := b.run("diagnose_group", `{"group":"reporting-batch","at":"-1m"}`); !hasKey(causes(past), "stopped") || past["lag"].(float64) == 0 {
		t.Errorf("stopped a minute ago: lag %v, %v", past["lag"], past["causes"])
	}
	// It reads one topic: its flow is that of its reading.
	if !strings.HasPrefix(d["flow_link"].(string), "/c/prod/g/reporting-batch/t/clickstream?view=flow") || d["opened_link"] != nil {
		t.Errorf("flow link: %v, opened %v", d["flow_link"], d["opened_link"])
	}
	// Asked to, it opens that flow, highlighted, as open_screen would.
	d = b.run("diagnose_group", `{"group":"reporting-batch","open":true}`)
	raw, _ := json.Marshal(d)
	if want := "/c/prod/g/reporting-batch/t/clickstream?hl=flow&view=flow"; d["opened_link"] != want || navigation("diagnose_group", raw) != want {
		t.Errorf("opened: %v", d["opened_link"])
	}
	if raw, _ := json.Marshal(b.run("topic_detail", `{"topic":"payments","open":true}`)); navigation("topic_detail", raw) != "/c/prod/t/payments" {
		t.Errorf("topic_detail open: %s", raw)
	}
	if raw, _ := json.Marshal(b.run("broker_detail", `{"broker":2}`)); navigation("broker_detail", raw) != "" {
		t.Errorf("a detail not asked to open opens nothing: %s", raw)
	}

	// Late: it reads slower than produced, its lag grows, and the reading of
	// its topic says by how much.
	d = b.run("diagnose_group", `{"group":"clickstream-agg"}`)
	if _, ok := causes(d)["slower_than_producers"]; !ok {
		t.Errorf("late group: %v", d["causes"])
	}
	// It grows since the start of the history: since before it, not since
	// the collector noticed (a regression the evaluation caught).
	if tr := d["lag_trend_6h"].(map[string]any); tr["direction"] != "growing" || tr["growing_since_before"] != t0.Format(time.RFC3339) || tr["growing_since"] != nil {
		t.Errorf("trend: %v", tr)
	}
	r := d["topics_most_behind"].([]any)[0].(map[string]any)
	if r["topic"] != "clickstream" || r["produced_msg_s"] == nil || r["falls_behind_msg_s"] == nil {
		t.Errorf("reading: %v", r)
	}
	for _, p := range d["problems"].([]any) {
		if k := p.(map[string]any)["kind"]; k != "growing_lag" && k != "retention_risk" {
			t.Errorf("a problem that does not name the group: %v", p)
		}
	}

	// A single copy: the cause and its remedy, with the problems that name it.
	d = b.run("diagnose_topic", `{"topic":"payments.audit"}`)
	if c := causes(d); !hasKey(c, "single_copy") || !hasKey(c, "under_min_isr") {
		t.Errorf("single copy: %v", d["causes"])
	}
	if ev := d["causes"].([]any)[0].(map[string]any)["evidence"].(string); !strings.Contains(ev, "replication factor (1)") {
		t.Errorf("under min ISR by its replication factor: %s", ev)
	}
	if !strings.Contains(strings.Join(names(d["problems"], "kind"), " "), "exposed_broker") {
		t.Errorf("problems of payments.audit: %v", d["problems"])
	}
	// A topic in good health: nothing abnormal.
	d = b.run("diagnose_topic", `{"topic":"payments"}`)
	if c := causes(d); !hasKey(c, "nothing_abnormal") && !hasKey(c, "reader_late") {
		t.Errorf("payments: %v", d["causes"])
	}
	if _, err := b.cat.Run(ctx, b.env(operator), "diagnose_group", json.RawMessage(`{"cluster":"prod","group":"missing"}`)); err == nil {
		t.Error("a missing group must be an error")
	}
}

// A group of thousands of partitions: the route gives a page of the most
// behind. The worst partition is in it; the count of those without a member is
// theirs, and the evidence says so.
func TestDiagnoseGroupPageOfPositions(t *testing.T) {
	page := func(total int) map[string]any {
		return map[string]any{"at": t0.UnixMilli(), "summary": map[string]any{"state": "Stable", "members": 1, "lag": 90000},
			"positions_total": total,
			"positions": []any{
				map[string]any{"topic": "a", "partition": 0, "lag": 60000, "member": "m1"},
				map[string]any{"topic": "a", "partition": 1, "lag": 300},
				map[string]any{"topic": "b", "partition": 1, "lag": 100, "member": "m1"},
			},
			"topics":   []any{map[string]any{"topic": "a", "partitions": 2, "lag": 60300}, map[string]any{"topic": "b", "partitions": 34000, "lag": 100}},
			"readings": []any{map[string]any{"topic": "a", "lag": 89900, "health": "bad"}},
		}
	}
	bodies := map[string]any{"/clusters/c/groups/g": page(36000), "/clusters/c/issues": map[string]any{"items": []any{}}}
	evidence := func(d map[string]any, cause string) string {
		for _, c := range d["causes"].([]any) {
			if m := c.(map[string]any); m["cause"] == cause {
				return m["evidence"].(string)
			}
		}
		return ""
	}
	d := runFake(t, bodies, "diagnose_group", `{"cluster":"c","group":"g"}`)
	if got := evidence(d, "partitions_without_member"); !strings.Contains(got, "Among the 3 most behind of the 36000 partitions") || !strings.Contains(got, ", 1 are assigned to no member") {
		t.Errorf("partitions_without_member: %q", got)
	}
	if got := evidence(d, "one_partition_behind"); !strings.Contains(got, "Partition 0 of a holds 66% of the lag") {
		t.Errorf("one_partition_behind: %q", got)
	}
	if !strings.Contains(d["note"].(string), "most behind of the 36000") {
		t.Errorf("note: %q", d["note"])
	}
	// The whole group in the page: the evidence counts them all.
	bodies["/clusters/c/groups/g"] = page(3)
	d = runFake(t, bodies, "diagnose_group", `{"cluster":"c","group":"g"}`)
	if got := evidence(d, "partitions_without_member"); !strings.HasPrefix(got, "1 partitions it has positions on") {
		t.Errorf("partitions_without_member of a whole group: %q", got)
	}
}

func hasKey(m map[string]string, k string) bool {
	_, ok := m[k]
	return ok
}

// At a past date the API judges no manual group (`active` is absent): the assistant does not call it
// stopped for that, it says it is not judged. Live, the same group with a judgement of "inactive" is.
func TestDiagnoseAManualGroupAtAPastDateIsNotJudged(t *testing.T) {
	group := func(summary map[string]any) map[string]any {
		summary["state"], summary["members"] = "Empty", 0
		return map[string]any{"at": t0.UnixMilli(), "summary": summary, "positions_total": 0,
			"readings": []any{map[string]any{"topic": "a", "lag": 400, "health": "bad"}}}
	}
	causes := func(summary map[string]any) map[string]string {
		bodies := map[string]any{"/clusters/c/groups/g": group(summary), "/clusters/c/issues": map[string]any{"items": []any{}}}
		out := map[string]string{}
		for _, c := range runFake(t, bodies, "diagnose_group", `{"cluster":"c","group":"g","at":"-1m"}`)["causes"].([]any) {
			m := c.(map[string]any)
			out[m["cause"].(string)] = m["evidence"].(string)
		}
		return out
	}
	past := causes(map[string]any{"coordination": "manual"})
	if _, ok := past["stopped_manual"]; ok {
		t.Errorf("a group that is not judged is not stopped: %v", past)
	}
	if got := past["manual_not_judged"]; !strings.Contains(got, "not judged at this date") {
		t.Errorf("manual_not_judged: %q (%v)", got, past)
	}
	if live := causes(map[string]any{"coordination": "manual", "active": "inactive", "active_source": "stream"}); live["stopped_manual"] == "" {
		t.Errorf("a group judged inactive is stopped: %v", live)
	}
}

// A diagnosis with every cause has no room for two sheets in full: the last text goes, never a cause nor a title.
func TestADiagnosisKeepsItsCausesWhenTheSheetsDoNotFit(t *testing.T) {
	sheet := func(title string, n int) map[string]string {
		return map[string]string{"title": title, "text": strings.Repeat("a", n)}
	}
	causes := strings.Repeat("c", 4000)
	size := func(m map[string]any) int {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return len(b)
	}
	small := map[string]any{"causes": causes, "guide": []map[string]string{sheet("one", 6000), sheet("two", 6000)}}
	want := size(small)
	if got := size(fitGuide(small)); got != want {
		t.Errorf("an answer that fits changed: %d, was %d", got, want)
	}
	ans := fitGuide(map[string]any{"causes": causes, "guide": []map[string]string{sheet("one", 6500), sheet("two", 6500)}})
	guide := ans["guide"].([]map[string]string)
	if size(ans) > MaxResult || ans["causes"] != causes || len(guide[0]["text"]) != 6500 || guide[1]["title"] != "two" || strings.HasPrefix(guide[1]["text"], "aaa") {
		t.Errorf("%d bytes, sheets %q %d and %q %q", size(ans), guide[0]["title"], len(guide[0]["text"]), guide[1]["title"], guide[1]["text"])
	}
}
