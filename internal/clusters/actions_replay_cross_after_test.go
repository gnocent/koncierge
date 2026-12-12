package clusters

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

// The warning about the ids of schema says its case in its detail: two registries that are not the same, and
// only one of the two clusters that has one (the target having none, or the source).
func TestACrossReplayWordsTheCaseOfTheRegistries(t *testing.T) {
	registry := func(url string) string { return fmt.Sprintf(", schema_registry: {urls: [%q]}", url) }
	for _, tc := range []struct {
		name           string
		aExtra, bExtra string
		want           string
	}{
		{"two registries", registry("http://ra:8081"), registry("http://rb:8081"), "b"},
		{"the target has none", registry("http://ra:8081"), "", "b:one_side"},
		{"the source has none", "", registry("http://rb:8081"), "b:one_side"},
	} {
		r := newCrossRig(t, crossOpts{aExtra: tc.aExtra, bExtra: tc.bExtra})
		fill(t, r.fa, "t", 3, 10)
		p, _ := r.planned(r.olga, "a", replayBody("t-in", "b"))
		if got := p.warning("schema_ids_untranslated"); got != tc.want {
			t.Errorf("%s: %+v", tc.name, p.Warnings)
		}
	}
}

// A request for a replay onto another cluster says which families of which clusters ask for the approval
// (only those that do), and the preview that it kept still has its warnings.
func TestACrossReplayRequestSaysWhoRequiresTheApproval(t *testing.T) {
	r := newCrossRig(t, crossOpts{
		aActions: ", approval: [destructive, topics]", bActions: ", approval: [messages]",
		aExtra: ", schema_registry: {urls: [\"http://ra:8081\"]}", bExtra: ", schema_registry: {urls: [\"http://rb:8081\"]}",
	})
	fill(t, r.fa, "t", 3, 10)
	body := replayBody("t-in", "b")
	p, _ := r.planned(r.olga, "a", body)
	status, out := r.execute(r.olga, "a", body, p)
	var made struct {
		Approval approvalOut `json:"approval"`
	}
	if status != 202 || json.Unmarshal([]byte(out), &made) != nil {
		t.Fatalf("execute: %d %s", status, out)
	}
	for _, who := range []*person{r.olga, r.rita, r.sam} {
		status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/a/approvals/%d", made.Approval.ID), nil)
		var d struct {
			TargetCluster string                `json:"target_cluster"`
			RequiredBy    []approvalRequirement `json:"required_by"`
			Preview       planIn                `json:"preview"`
		}
		if status != 200 || json.Unmarshal([]byte(out), &d) != nil {
			t.Fatalf("detail: %d %s", status, out)
		}
		want := []approvalRequirement{{"a", []string{"destructive"}}, {"b", []string{"messages"}}}
		if d.TargetCluster != "b" || !reflect.DeepEqual(d.RequiredBy, want) {
			t.Errorf("target %q, required by %+v", d.TargetCluster, d.RequiredBy)
		}
		if !d.Preview.warns("schema_ids_untranslated") {
			t.Errorf("the preview kept no warning: %+v", d.Preview.Warnings)
		}
	}

	// A request of one cluster says nothing of the kind.
	del := actionBody{Kind: actTopicDelete, Topic: "t-in"}
	status, out = r.plan(r.olga, "a", del)
	var dp planIn
	if status != 200 || json.Unmarshal([]byte(out), &dp) != nil {
		t.Fatalf("plan: %d %s", status, out)
	}
	status, out = r.execute(r.olga, "a", del, dp)
	if status != 202 || json.Unmarshal([]byte(out), &made) != nil {
		t.Fatalf("delete: %d %s", status, out)
	}
	status, out = r.rita.do("GET", fmt.Sprintf("/api/v1/clusters/a/approvals/%d", made.Approval.ID), nil)
	var plain map[string]json.RawMessage
	if status != 200 || json.Unmarshal([]byte(out), &plain) != nil {
		t.Fatalf("detail: %d %s", status, out)
	}
	if _, ok := plain["required_by"]; ok {
		t.Errorf("a request of one cluster says who requires it: %s", out)
	}
	if _, ok := plain["target_cluster"]; ok {
		t.Errorf("a request of one cluster has a target cluster: %s", out)
	}
}
