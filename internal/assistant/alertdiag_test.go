package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// demoProblems plays the scenario of the evaluation on a simulated cluster
// named prod: a topic of a single copy, a group stopped with a lag, another that
// reads slower than produced.
func demoProblems(t *testing.T) *bench {
	t.Helper()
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

// issue gives a problem of the cluster as the alerts engine reads it, from the
// API.
func (b *bench) issue(id string) diag.Issue {
	b.t.Helper()
	var is struct {
		Items []diag.Issue `json:"items"`
	}
	b.apiGet("/clusters/prod/issues", &is)
	for _, iss := range is.Items {
		if iss.ID == id {
			return iss
		}
	}
	b.t.Fatalf("no problem %q among %+v", id, is.Items)
	return diag.Issue{}
}

// fact finds a figure of a diagnosis by its label.
func fact(t *testing.T, facts []store.Fact, label string) store.Fact {
	t.Helper()
	for _, f := range facts {
		if f.Label == label {
			return f
		}
	}
	t.Fatalf("no fact %q in %+v", label, facts)
	return store.Fact{}
}

// The figures of a diagnosis are those of the API, whatever the kind of problem
// and whether a diagnostic tool or the problem alone says them.
func TestAlertDiagnosis(t *testing.T) {
	b := demoProblems(t)
	ctx := context.Background()
	dg := b.cat.AlertDiagnoser(b.clk.Now)

	// A group stopped with a lag: the group, its state, its lag, the cause.
	iss := b.issue("stopped_with_lag")
	d, err := dg.Diagnose(ctx, "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Summary struct {
			State   string `json:"state"`
			Members int    `json:"members"`
			Lag     int64  `json:"lag"`
		} `json:"summary"`
	}
	b.apiGet("/clusters/prod/groups/reporting-batch", &g)
	if g.Summary.Members != 0 || g.Summary.Lag == 0 {
		t.Fatalf("the scenario has changed: %+v", g.Summary)
	}
	if want := fmt.Sprintf("Group reporting-batch stopped with %d messages waiting. No member is connected", iss.Counts.Lag); !strings.HasPrefix(d.Summary, want) {
		t.Errorf("summary %q, want it to start with %q", d.Summary, want)
	}
	fs := d.Facts
	if f := fact(t, fs, "Lag"); f.Value != fmt.Sprintf("%d messages", g.Summary.Lag) {
		t.Errorf("lag %q, the API says %d", f.Value, g.Summary.Lag)
	}
	if f := fact(t, fs, "State"); f.Value != fmt.Sprintf("%s, 0 members", g.Summary.State) {
		t.Errorf("state %q, the API says %s", f.Value, g.Summary.State)
	}
	if f := fact(t, fs, "Group"); f.Value != "reporting-batch" || f.Link != "/c/prod/g/reporting-batch" {
		t.Errorf("group: %+v", f)
	}
	if f := fact(t, fs, "What to look at"); !strings.Contains(f.Value, "Start the consumers again") {
		t.Errorf("remedy: %+v", f)
	}
	if len(d.Facts) > 8 || len(d.Links) == 0 || d.Links[0].Path != "/c/prod?focus=stopped_with_lag" {
		t.Errorf("bounds and links: %d facts, %+v", len(d.Facts), d.Links)
	}

	// A lag that grows: since when, and the topic most behind, as the API reads it.
	iss = b.issue("growing_lag")
	d, err = dg.Diagnose(ctx, "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	fs = d.Facts
	var late struct {
		Readings []struct {
			Topic string `json:"topic"`
			Lag   int64  `json:"lag"`
		} `json:"readings"`
	}
	b.apiGet("/clusters/prod/groups/clickstream-agg", &late)
	if f := fact(t, fs, "Trend (6 h)"); !strings.HasPrefix(f.Value, "growing") {
		t.Errorf("trend: %+v", f)
	}
	if f := fact(t, fs, "Most behind"); !strings.HasPrefix(f.Value, fmt.Sprintf("%s: %d messages", late.Readings[0].Topic, late.Readings[0].Lag)) ||
		f.Link != "/c/prod/g/clickstream-agg/t/"+late.Readings[0].Topic {
		t.Errorf("most behind: %+v, the API says %+v", f, late.Readings[0])
	}
	if !strings.Contains(d.Summary, "slower") && !strings.Contains(d.Summary, "falls") {
		t.Errorf("a group that reads slower than produced: %q", d.Summary)
	}

	// A topic: its partitions as the API gives them, and the cause.
	iss = b.issue("under_min_isr")
	d, err = dg.Diagnose(ctx, "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	fs = d.Facts
	var tp struct {
		Summary struct {
			Partitions, Replication int
			MinISR                  int `json:"min_isr"`
		} `json:"summary"`
	}
	b.apiGet("/clusters/prod/topics/payments.audit", &tp)
	if f := fact(t, fs, "Partitions"); f.Value != fmt.Sprintf("%d, replication %d, min.insync.replicas %d", tp.Summary.Partitions, tp.Summary.Replication, tp.Summary.MinISR) {
		t.Errorf("partitions %q, the API says %+v", f.Value, tp.Summary)
	}
	if f := fact(t, fs, "Topic"); f.Value != "payments.audit" || f.Link != "/c/prod/t/payments.audit" {
		t.Errorf("topic: %+v", f)
	}
	if f := fact(t, fs, "Below min.insync.replicas"); f.Value != fmt.Sprint(iss.Counts.UnderMinISR) {
		t.Errorf("below min ISR: %+v, the problem says %d", f, iss.Counts.UnderMinISR)
	}
	if !strings.HasPrefix(d.Summary, "Partitions below min.insync.replicas: 3 (topic payments.audit).") || !strings.Contains(d.Summary, "replication factor (1)") {
		t.Errorf("summary: %q", d.Summary)
	}

	// Several topics: the tool spoke of the first one, and the summary says which.
	several := iss
	several.Total, several.Items = 2, []diag.Item{{Name: "payments.audit", Value: 3}, {Name: "orders", Value: 1}}
	d, err = dg.Diagnose(ctx, "prod", several)
	if err != nil || !strings.HasPrefix(d.Summary, "Partitions below min.insync.replicas: 3 (2 topics). Worst, payments.audit: Its replication factor (1)") {
		t.Errorf("several topics: %q %v", d.Summary, err)
	}
	if f := fact(t, d.Facts, "Topics"); !strings.HasPrefix(f.Value, "2, the most affected first: payments.audit (3), orders (1)") {
		t.Errorf("topics: %+v", f)
	}

	// A topic that no group reads is worded from the problem.
	d, err = dg.Diagnose(ctx, "prod", b.issue("no_reader"))
	if err != nil {
		t.Fatal(err)
	}
	if f := fact(t, d.Facts, "Topics"); !strings.HasPrefix(f.Value, "audit-log, hot-events, legacy-events") {
		t.Errorf("topics: %+v", f)
	}
	if d, err = dg.Diagnose(ctx, "prod", b.issue("exposed_machine")); err != nil || !strings.Contains(d.Summary, "loss of one host") {
		t.Errorf("exposed machine: %q %v", d.Summary, err)
	}

	// Whatever the kind, a diagnosis fits its bounds and says something.
	var is struct {
		Items []diag.Issue `json:"items"`
	}
	b.apiGet("/clusters/prod/issues", &is)
	for _, iss := range is.Items {
		d, err := dg.Diagnose(ctx, "prod", iss)
		if err != nil || d.Summary == "" || len(d.Facts) == 0 || len(d.Facts) > 8 {
			t.Errorf("%s: %q %d facts %v", iss.ID, d.Summary, len(d.Facts), err)
		}
		t.Logf("%s: %s %+v %+v", iss.ID, d.Summary, d.Facts, d.Links)
	}
}

// The kinds that no diagnostic tool covers are worded from the problem itself.
func TestAlertDiagnosisFromTheProblem(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	dg := b.cat.AlertDiagnoser(b.clk.Now)
	ctx := context.Background()
	for _, tc := range []struct {
		name    string
		iss     diag.Issue
		summary string
		facts   map[string]string
	}{
		{"broker", diag.Issue{ID: "broker_lost:4", Kind: diag.KindBrokerLost, Subject: "4", Total: 2, Counts: diag.Counts{Partitions: 30, Offline: 2, UnderReplicated: 28},
			Focus: diag.Focus{Machine: "kafka-b"}, Items: []diag.Item{{Name: "orders", Value: 20}, {Name: "billing", Value: 10}}},
			// The map of this bench has no reading yet: the host is the one the problem names.
			"Broker 4 is lost; partitions affected: 30. On host kafka-b. Partitions without a leader: 2.",
			map[string]string{"Host": "kafka-b", "Without leader": "2", "Under-replicated": "28", "Topics": "orders (20 partitions), billing (10 partitions)"}},
		{"machine", diag.Issue{ID: "machine_lost:kafka-b", Kind: diag.KindMachineLost, Subject: "kafka-b", Total: 1, Counts: diag.Counts{Brokers: 3, Partitions: 1, UnderMinISR: 1},
			Items: []diag.Item{{Name: "orders", Value: 1}}},
			"Host kafka-b is lost; partitions affected: 1. Partitions below min.insync.replicas: 1 (writes with acks=all are refused).",
			map[string]string{"Host": "kafka-b, all 3 brokers lost", "Below min.insync.replicas": "1", "Topics": "orders (1 partition)"}},
		{"late replicas", diag.Issue{ID: "replicas_out_of_isr:2", Kind: diag.KindOutOfISR, Subject: "2", Total: 1, Counts: diag.Counts{Partitions: 5, UnderReplicated: 5},
			Focus: diag.Focus{Brokers: []int32{2}}, Items: []diag.Item{{Name: "orders", Value: 5}}},
			"Partitions with a replica out of sync: 5 (topic orders).",
			map[string]string{"Brokers": "2", "Under-replicated": "5"}},
		{"disk", diag.Issue{ID: "disk_full", Kind: diag.KindDiskFull, Total: 2, Items: []diag.Item{{Name: "3", Value: 97}, {Name: "7", Value: 88}}},
			"2 disks are almost full.",
			map[string]string{"Broker 3": "97% used", "Broker 7": "88% used"}},
		{"collection", diag.Issue{ID: "collection_failed", Kind: diag.KindCollectionFailed, Subject: "all brokers down"},
			"Koncierge cannot read the cluster.", map[string]string{"Reason": "all brokers down"}},
		{"paused", diag.Issue{ID: "move_paused", Kind: diag.KindMovePaused, Subject: "broker_lost"},
			"A reassignment is paused.", map[string]string{"Reason": "broker_lost"}},
		{"paused by a refusal", diag.Issue{ID: "move_paused", Kind: diag.KindMovePaused, Subject: "kafka:INVALID_REPLICA_ASSIGNMENT"},
			"A reassignment is paused.", map[string]string{"Reason": "Kafka refused (INVALID_REPLICA_ASSIGNMENT)"}},
		{"reading incomplete", diag.Issue{ID: "reading_incomplete", Kind: diag.KindReadingIncomplete, Reading: &diag.ReadingInfo{Topics: 4, Partitions: 16, Broker: i32(2)}},
			"The reading of the cluster is incomplete: it lacks 16 partitions of 4 topics, which broker 2 still holds. The actions computed on the whole cluster are refused.",
			map[string]string{"Topics lacking": "4", "Partitions lacking": "16", "Broker that holds them": "2"}},
		{"reading in doubt", diag.Issue{ID: "reading_incomplete", Kind: diag.KindReadingIncomplete, Reading: &diag.ReadingInfo{Topics: 1, Partitions: 1}},
			"The reading of the cluster is incomplete: it lacks 1 partition of 1 topic, and no other broker could say what the cluster holds. The actions computed on the whole cluster are refused.",
			map[string]string{"Topics lacking": "1", "Partitions lacking": "1"}},
		{"first reading incomplete", diag.Issue{ID: "reading_incomplete", Kind: diag.KindReadingIncomplete, Reading: &diag.ReadingInfo{Partitions: 20, Broker: i32(5)}},
			"The reading of the cluster is incomplete: it lacks 20 partitions, which broker 5 still holds. The actions computed on the whole cluster are refused.",
			map[string]string{"Partitions lacking": "20", "Broker that holds them": "5"}},
		{"group without position", diag.Issue{ID: "group_no_position", Kind: diag.KindGroupNoPosition, Total: 1, Items: []diag.Item{{Name: "billing", Value: 1, Topics: topicsPtr("orders")}}},
			"Group billing has members assigned topic orders, which is written to, and no committed position on it. Restart the consumers of the group: a client that starts again asks the broker for the topic afresh. A consumer that never commits by choice is reported too.",
			map[string]string{"Group": "billing", "Topics without position": "orders"}},
		{"replay paused", diag.Issue{ID: "replay_paused", Kind: diag.KindReplayPaused, Subject: "operator"},
			"A replay of messages is paused.", map[string]string{"Reason": "operator"}},
		// The group has left since the problem was read: the problem's own figures.
		{"group gone", diag.Issue{ID: "stopped_with_lag", Kind: diag.KindStoppedWithLag, Total: 1, Counts: diag.Counts{Lag: 12}, Items: []diag.Item{{Name: "ghost", Value: 12}}},
			"Group ghost stopped with 12 messages waiting.", map[string]string{"Groups": "ghost", "Total lag": "12"}},
		{"late gone", diag.Issue{ID: "group_late", Kind: diag.KindGroupLate, Total: 1, Counts: diag.Counts{Lag: 12}, Items: []diag.Item{{Name: "ghost", Value: 12}}},
			"Group ghost is late: the oldest unread message is more than 5 minutes old; messages waiting: 12.", map[string]string{"Groups": "ghost", "Total lag": "12"}},
	} {
		d, err := dg.Diagnose(ctx, "prod", tc.iss)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if d.Summary != tc.summary {
			t.Errorf("%s: summary %q, want %q", tc.name, d.Summary, tc.summary)
		}
		got := map[string]string{}
		for _, f := range d.Facts {
			got[f.Label] = f.Value
		}
		for label, want := range tc.facts {
			if got[label] != want {
				t.Errorf("%s: %s = %q, want %q (all: %v)", tc.name, label, got[label], want, got)
			}
		}
		if len(d.Links) == 0 || !strings.HasPrefix(d.Links[0].Path, "/c/prod?focus=") {
			t.Errorf("%s: links %+v", tc.name, d.Links)
		}
	}
	// Its time is the engine's: a context that ended gives no diagnosis.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := dg.Diagnose(cancelled, "prod", diag.Issue{ID: "disk_full", Kind: diag.KindDiskFull}); err == nil {
		t.Error("a diagnosis out of time must be an error")
	}
}

// A fleet of one cluster lists all the problems that are not information:
// "is everything fine?" must not miss one. In a larger fleet three are
// listed a cluster, and the rest are counted with a pointer to cluster_status.
func TestListClustersProblems(t *testing.T) {
	one := demoProblems(t).run("list_clusters", `{}`)
	c := one["clusters"].([]any)[0].(map[string]any)
	raw, _ := json.Marshal(c["worst"])
	if n := len(c["worst"].([]any)); n != 5 || !strings.Contains(string(raw), "growing_lag") || !strings.Contains(string(raw), "clickstream-agg") {
		t.Errorf("one cluster: %d problems listed: %s", n, raw)
	}
	if _, cut := c["problems_not_listed"]; cut {
		t.Errorf("one cluster: problems_not_listed: %v", c)
	}

	// The same cluster among two: three are listed, two are counted.
	b := newBench(t, "clusters:\n  - id: prod\n    sim: demo\n    actions: {enabled: true}\n  - {id: dr, sim: demo}\n")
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
	for _, c := range b.run("list_clusters", `{}`)["clusters"].([]any) {
		c := c.(map[string]any)
		listed, cut := len(c["worst"].([]any)), c["problems_not_listed"]
		switch c["id"] {
		case "prod":
			if listed != 3 || cut != float64(2) {
				t.Errorf("prod: %d listed, problems_not_listed %v", listed, cut)
			}
		case "dr":
			if cut != nil {
				t.Errorf("dr: problems_not_listed %v", cut)
			}
		}
	}
}
