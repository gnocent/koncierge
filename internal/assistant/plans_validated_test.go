package assistant

import (
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The note of the validation says what was tried: an addition of partitions says that the creation policy is not judged,
// and each reason of not_validated has its words.
func TestValidatedNoteFollowsWhatTheClusterTried(t *testing.T) {
	for what, want := range map[string]string{"config": "configuration", "quota": "quota", "create": "creation policy", "partitions": "NOT judged", "": "throttle"} {
		if n := validatedNote(what); !strings.Contains(n, want) || !strings.Contains(n, "never that the plan is validated") {
			t.Errorf("%q: %s", what, n)
		}
	}
	if strings.Contains(validatedNote("config"), "NOT judged") || strings.Contains(validatedNote("create"), "NOT judged") {
		t.Error("the policy is not judged only at an addition")
	}
	got := notValidatedNote([]string{"mutation_quota", "quotas_unread", "throttled", ""})
	for _, r := range []string{"mutation_quota", "quotas_unread", "throttled", ""} {
		if got[r] == "" {
			t.Errorf("no words for %q", r)
		}
	}
	if !strings.Contains(got["mutation_quota"], "spent it") {
		t.Errorf("%v", got)
	}
	if got["something_new"] != "" || len(notValidatedNote([]string{"something_new"})) != 1 {
		t.Error("an unknown reason keeps the words of the silence")
	}
}

func TestPlansOfWritesCarryTheNoteOfWhatWasTried(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	cfg := b.run("plan_topic_config", `{"cluster":"atelier","topic":"orders","set":{"retention.ms":3600000}}`)
	if n, _ := cfg["validated_note"].(string); !strings.Contains(n, "configuration") || cfg["validated"] == nil {
		t.Errorf("config: %v", cfg)
	}
	add := b.run("plan_topic_partitions", `{"cluster":"atelier","topic":"orders","total":12}`)
	if n, _ := add["validated_note"].(string); !strings.Contains(n, "NOT judged") {
		t.Errorf("partitions: %v", add)
	}
}
