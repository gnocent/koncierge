package assistant

import (
	"testing"

	"koncierge/internal/diag"
)

// The facts of the problems of the workers say what was observed, in both languages, and the count of tasks without a worker.
func TestConnectWorkerFacts(t *testing.T) {
	w := diag.Issue{Kind: diag.KindConnectWorkerUnusable, Subject: "main/w1:8083", Detail: "all_failed:kafka_acl", Counts: diag.Counts{FailedTasks: 2}}
	en := &diagnosing{cluster: "prod"}
	en.issueFacts(w)
	got := map[string]string{}
	for _, f := range en.facts {
		got[f.Label] = f.Value
	}
	if got["Failed tasks"] != "2" || got["Common cause"] != "kafka_acl" || got["Worker"] != "w1:8083" || got["Observed"] == "" {
		t.Errorf("en: %+v", en.facts)
	}
	fr := &diagnosing{cluster: "prod", fr: true}
	fr.issueFacts(w)
	if fr.facts[len(fr.facts)-1].Label == "" || fr.facts[1].Label != "Worker" {
		t.Errorf("fr: %+v", fr.facts)
	}
	for _, f := range fr.facts {
		if f.Label == "Failed tasks" || f.Label == "Common cause" {
			t.Errorf("label not translated: %+v", f)
		}
	}
	u := &diagnosing{cluster: "prod"}
	u.issueFacts(diag.Issue{Kind: diag.KindConnectTasksUnassigned, Subject: "main", Total: 3})
	if len(u.facts) != 2 || u.facts[1].Label != "Tasks without a worker" || u.facts[1].Value != "3" {
		t.Errorf("unassigned: %+v", u.facts)
	}
}
