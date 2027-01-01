package alerts

import (
	"os"
	"path/filepath"
	"testing"

	"koncierge/internal/store"
)

// genericSamples are one notification by phase, as the generic webhook receives them.
func genericSamples() map[string]Notification {
	const t0 = int64(1767123672000) // 2025-12-30T19:41:12Z
	start := Notification{Cluster: "kafka-dense-01", ID: "a-12", Kind: "rule_crossed", Severity: "warn", Subject: "retard-commandes",
		Phase: PhaseStart, Since: t0, At: t0 + 120000, Total: 4, Items: []string{"iot.metrics-app-0014", "iot.orders-app-0015", "iot.sync-app-0022", "logistics.events-app-0009"},
		Episode: 12, Link: "https://k.example/c/kafka-dense-01/alerts?a=12",
		Diagnosis: &Diagnosis{Summary: "La règle retard-commandes est franchie : group.lag_messages > 500 messages pendant 2 min (4 consumer groups).",
			Facts: []Fact{{Label: "Règle", Value: "retard-commandes : group.lag_messages > 500 messages pendant 2 min"}, {Label: "iot.metrics-app-0014", Value: "6088528 messages", Link: "/c/kafka-dense-01/g/iot.metrics-app-0014"}},
			Links: []Link{{Label: "Alertes", Path: "/c/kafka-dense-01/alerts"}}}}
	end := start
	end.Phase, end.At, end.Diagnosis = PhaseEnd, t0+3600000, nil
	comment := start
	comment.Phase, comment.Diagnosis = PhaseComment, nil
	comment.Comment = &Comment{Model: "qwen", Text: "Le retard vient du déploiement."}
	// A threshold that is crossed also tells its plain text and the kind of its objects.
	plain := start
	plain.Scope, plain.Plain = "group", &store.Plain{Summary: "Plus de 500 messages de retard pendant 2 min, sur 4 consumer groups.",
		Facts: []Fact{{Label: "iot.metrics-app-0014", Value: "6 088 528 messages"}}}
	return map[string]Notification{
		"rule_plain": plain, "start": start, "end": end, "comment": comment,
		"event": {Cluster: "c", ID: "event:r", Kind: "event", Severity: "info", Phase: PhaseEvent, Since: t0, At: t0 + 1000, Total: 2, Rule: "r", Subject: "r",
			Items: []string{"orders", "audit"}, Last: t0 + 500, By: "koncierge", Lang: "fr", EventTypes: []string{"topic_created"}},
		"digest": {Cluster: "c", ID: "digest", Kind: "digest", Severity: "info", Phase: PhaseDigest, Since: t0, At: t0 + 3600000, Total: 2,
			Digest: &Digest{Cap: 20, Hour: t0, List: []DigestEntry{{ID: "a-1", Kind: "disk_full", Severity: "severe", Items: []string{"1"}}, {ID: "a-2", Kind: "group_late", Severity: "warn", Ended: true}}}},
		"reminder": {Cluster: "c", ID: "reminder", Kind: "reminder", Severity: "warn", Phase: PhaseReminder, At: t0, Total: 1,
			Alerts: []ReminderAlert{{Episode: 3, ID: "a-3", Kind: "disk_full", Severity: "warn", Items: []string{"1", "2"}, Total: 2, Since: t0}}},
		"approval": {Cluster: "c", ID: "approval-7", Kind: "approval", Severity: "info", Phase: PhaseApproval, Since: t0, At: t0,
			Approval: &ApprovalInfo{ID: 7, State: "refused", Kind: "topic.delete", Target: "orders", Author: "ann", DecidedBy: "bob", DecisionReason: "not now"}},
		"trial": {ID: PhaseTrial, Kind: PhaseTrial, Severity: "info", Phase: PhaseTrial, Since: t0, At: t0},
	}
}

// What the generic webhook sends does not change, to the byte: the files of testdata/generic are what it sent before the
// clear text existed. GOLDEN_WRITE=1 writes them again.
func TestGenericBodyToTheByte(t *testing.T) {
	for name, n := range genericSamples() {
		got, err := genericBody(n)
		if err != nil {
			t.Fatal(name, err)
		}
		file := filepath.Join("testdata", "generic", name+".json")
		if os.Getenv("GOLDEN_WRITE") == "1" {
			if err := os.WriteFile(file, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(name, err)
		}
		if string(got) != string(want) {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
}
