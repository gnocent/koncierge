package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// T14.8: two questions at the same instant get the same figures from the tool of the activity, whoever asks:
// what differs from one answer to another is the instant of the question (a window of 5 minutes over measures
// taken every 5 minutes), which each answer gives as measured_from and measured_to.
func TestActivityAnswersTheSameAtTheSameInstant(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n  - id: wide\n    sim: wide\n")
	b.collect(60)
	for _, args := range []string{
		`{"cluster":"prod","of":"groups","from":"-5m"}`, `{"cluster":"prod","of":"topics","from":"-5m"}`,
		`{"cluster":"wide","of":"groups","from":"-5m"}`, `{"cluster":"wide","of":"topics","from":"-5m","limit":50}`,
	} {
		first, err := b.cat.Run(context.Background(), b.env(operator), "activity", json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 20; i++ {
			if out, _ := b.cat.Run(context.Background(), b.env(operator), "activity", json.RawMessage(args)); string(out) != string(first) {
				t.Fatalf("%s: the answer changed with the clock still:\n%s\n%s", args, first, out)
			}
		}
		if !strings.Contains(string(first), `"measured_from"`) || !strings.Contains(string(first), `"measured_to"`) {
			t.Errorf("%s: the measures used are not told: %s", args, first)
		}
	}
}

// T14.25: the groups of group_rebalancing are groups, with the screen of a group, and are not taken for a topic.
func TestRebalancingIsAProblemOfGroups(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	x := &exec{c: b.cat, env: b.env(operator)}
	it := issue{ID: "group_rebalancing", Kind: "group_rebalancing", Severity: "warn", Items: []json.RawMessage{json.RawMessage(`{"name":"billing","value":7}`)}}
	it.Focus.Groups = []string{"billing"}
	got := x.objects("prod", it, it.Items)
	if len(got) != 1 || got[0].Link != "/c/prod/g/billing" {
		t.Errorf("objects: %+v", got)
	}
	if n := naming([]issue{it}, "billing", true); len(n) != 1 {
		t.Errorf("the problem does not name its group: %v", n)
	}
	if n := naming([]issue{it}, "billing", false); len(n) != 0 {
		t.Errorf("the problem names a topic of that name: %v", n)
	}
}

// T14.26: a broker or a host of a cluster with no agent still has its screen: the answer gives its link, and
// opens it when the question asked to show it.
func TestBrokerMetricsWithoutAgentKeepsTheScreen(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	got := b.run("broker_metrics", `{"broker":1,"open":true}`)
	if got["state"] != "none" || got["link"] != "/c/demo/b/1" || got["opened_link"] != "/c/demo/b/1" {
		t.Errorf("broker: %v", got)
	}
	got = b.run("broker_metrics", `{"host":"h1"}`)
	if got["state"] != "none" || got["link"] != "/c/demo/m/h1" || got["opened_link"] != nil {
		t.Errorf("host: %v", got)
	}
}

// The date of an object is said as a date for every kind of problem, never as the milliseconds of the API: a group stuck says since
// when, a group whose lag rises says rising_since, and none of them leaves a number.
func TestTheSinceOfAnObjectIsADateForEveryKind(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	x := &exec{c: b.cat, env: b.env(operator)}
	const ms = 1_790_000_000_000
	for kind, item := range map[string]string{
		"group_stuck":      `{"name":"billing","since":1790000000000}`,
		"growing_lag":      `{"name":"billing","trend":"rising","since":1790000000000,"drain_ms":120000}`,
		"stopped_with_lag": `{"name":"billing","since":1790000000000}`,
	} {
		it := issue{ID: kind, Kind: kind, Severity: "warn", Items: []json.RawMessage{json.RawMessage(item)}}
		raw, _ := json.Marshal(x.objects("prod", it, it.Items))
		var got []map[string]any
		if err := json.Unmarshal(raw, &got); err != nil || len(got) != 1 {
			t.Fatalf("%s: %s", kind, raw)
		}
		date := x.date(ms)
		switch {
		case kind == "growing_lag" && (got[0]["rising_since"] != date || got[0]["since"] != nil || got[0]["drain_s"] != 120.0):
			t.Errorf("%s: %s", kind, raw)
		case kind != "growing_lag" && got[0]["since"] != date:
			t.Errorf("%s: %s", kind, raw)
		}
	}
}

// Fix 7 of B3b: the objects of members_unbalanced say the cause and the factor in its unit (2.5, not 250); those of
// group_coordinator_lost say the broker that coordinated the group.
func TestUnbalancedObjectsSayTheCauseAndTheFactor(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	x := &exec{c: b.cat, env: b.env(operator)}
	raw := []json.RawMessage{json.RawMessage(`{"name":"billing","value":250,"reading":2.5,"cause":"partitions"}`)}
	got := x.objects("prod", issue{Kind: "members_unbalanced"}, raw)
	if len(got) != 1 || got[0].Cause != "partitions" || got[0].Value != 0 || got[0].Reading == nil || *got[0].Reading != 2.5 {
		t.Errorf("members_unbalanced: %+v", got)
	}
	out, _ := json.Marshal(x.objects("prod", issue{Kind: "group_coordinator_lost"}, []json.RawMessage{json.RawMessage(`{"name":"billing","broker":3,"cause":"no_leader"}`)}))
	if !strings.Contains(string(out), `"broker":3`) || !strings.Contains(string(out), `"cause":"no_leader"`) {
		t.Errorf("group_coordinator_lost: %s", out)
	}
}

// eager_rebalances is a problem of groups: its objects link to the group and say their count of rebalances of the day.
func TestEagerRebalancesObjectsAreGroupsWithTheirCount(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	x := &exec{c: b.cat, env: b.env(operator)}
	got := x.objects("prod", issue{Kind: "eager_rebalances"}, []json.RawMessage{json.RawMessage(`{"name":"billing","value":12}`)})
	out, _ := json.Marshal(got)
	if len(got) != 1 || got[0].Value != 12 || !strings.Contains(string(out), "/g/billing") {
		t.Errorf("eager_rebalances: %s", out)
	}
}
