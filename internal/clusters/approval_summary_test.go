package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/store"
)

func TestTheSummaryOfARequest(t *testing.T) {
	for _, tc := range []struct {
		name, kind, preview, want string
	}{
		{"a deletion", actTopicDelete, `{"before":{"partitions":3,"bytes":0,"messages":12,"readers":["a","b"]}}`,
			`[{"code":"partitions","n":3},{"code":"bytes","n":0},{"code":"messages","n":12},{"code":"readers","n":2}]`},
		{"a deletion without offsets", actTopicDelete, `{"before":{"partitions":3,"bytes":5,"readers":[]}}`,
			`[{"code":"partitions","n":3},{"code":"bytes","n":5},{"code":"readers","n":0}]`},
		{"settings", actTopicConfig, `{"before":[{"key":"retention.ms","before":"100","after":"50"},{"key":"segment.ms","before":"9","after":null}]}`,
			`[{"code":"config:retention.ms","before":"100","after":"50"},{"code":"config:segment.ms","before":"9"}]`},
		{"partitions", actTopicPartitions, `{"before":{"partitions":3},"after":{"partitions":6}}`, `[{"code":"partitions","before":3,"after":6}]`},
		{"a purge", actTopicPurge, `{"after":{"partitions":[{}],"messages":10,"removed":10}}`,
			`[{"code":"partitions","n":1},{"code":"messages","before":10,"after":0}]`},
		{"rights", actACLCreate, `{"after":{"bindings":[{},{}]}}`, `[{"code":"rights","n":2}]`},
		{"positions", actOffsetsReset, `{"changes":[{"group":"g","partition":0},{"group":"g","partition":1}]}`,
			`[{"code":"partitions","n":2},{"code":"readers","n":1}]`},
		{"messages to produce", actProduce, `{"after":{"messages":[{"value":"hidden-value","headers":{"h":"hidden-value"}}]}}`, `[{"code":"messages","n":1}]`},
		{"an account", actSCRAMUpsert, `{"after":{"exists":true,"mechanisms":[{"salt":"hidden-value"}]}}`, `null`},
		{"a connector", actConnectorConfig, `{"after":{"settings":{"password":"hidden-value"}}}`, `null`},
	} {
		got, err := json.Marshal(approvalFacts(store.Approval{Kind: tc.kind, Preview: json.RawMessage(tc.preview)}))
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: %s %v", tc.name, got, err)
		}
	}
}

func TestTheListSaysWhyARequestIsNotDecidedAndWhatItDoes(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	for who, want := range map[*person]struct{ cannot, summary string }{r.alice: {"own", "partitions"}, r.carol: {"", "partitions"}} {
		items, _ := r.list(who, "a", "")
		if len(items) != 1 || items[0].Cannot != want.cannot || items[0].CanDecide != (want.cannot == "") || len(items[0].Preview) != 0 {
			t.Fatalf("list: %+v", items)
		}
		b, _ := json.Marshal(items[0].Summary)
		if !strings.Contains(string(b), `"code":"`+want.summary+`"`) || !strings.Contains(string(b), `"code":"messages"`) {
			t.Errorf("summary: %s", b)
		}
	}
	d := r.detail(r.carol, "a", req.ID)
	r.approveWith(r.carol, "a", req.ID, d.PreviewNow.Fingerprint, d.PreviewNow.Confirm)
	if items, _ := r.list(r.alice, "a", "?state=all"); len(items) != 1 || items[0].Cannot != "" {
		t.Errorf("closed: %+v", items)
	}

	x := newCrossRig(t, crossOpts{bActions: ", approval: [messages]"})
	fill(t, x.fa, "t", 3, 4)
	body := replayBody("t-in", "b")
	p, _ := x.planned(x.olga, "a", body)
	if status, out := x.execute(x.olga, "a", body, p); status != 202 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if got := x.requests(x.sam, "a"); len(got) != 1 || got[0].Cannot != "target_role" || got[0].CannotCluster != "b" {
		t.Errorf("an operator of the source alone: %+v", got)
	}
}

func TestTheSummaryOfACopyNamesItsTwoAccounts(t *testing.T) {
	preview := `{"after":{"bindings":[{},{},{}],"copy":{"from":"User:contractor","to":"User:prestataire-2","held":1}}}`
	got, err := json.Marshal(approvalFacts(store.Approval{Kind: actACLCreate, Preview: json.RawMessage(preview)}))
	want := `[{"code":"rights","n":3},{"code":"copy","before":"User:contractor","after":"User:prestataire-2","n":1}]`
	if err != nil || string(got) != want {
		t.Errorf("summary of a copy: %s %v", got, err)
	}
}
