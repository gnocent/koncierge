package assistant

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The three plans of the end of the reassignments prepare through the preview of the API and say plainly when there is nothing to
// prepare; plan_move carries what the cluster validated.
func TestPlanOutside(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n  - id: closed\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	ctx := context.Background()

	for name, c := range map[string]struct{ tool, args, want string }{
		"no job":            {"plan_retry", `{"cluster":"atelier"}`, "job is required"},
		"a job that is not": {"plan_retry", `{"cluster":"atelier","job":999}`, ""},
		"nothing to cancel": {"plan_cancel_outside", `{"cluster":"atelier"}`, "no reassignment outside"},
		"no throttle":       {"plan_unthrottle", `{"cluster":"atelier"}`, "no throttle outside"},
		"closed":            {"plan_unthrottle", `{"cluster":"closed","brokers":[1]}`, "actions_disabled"},
	} {
		_, err := b.cat.Run(ctx, b.env(operator), c.tool, []byte(c.args))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// What is named is prepared, whatever the capture says: the API reads the cluster again.
	out := b.run("plan_unthrottle", `{"cluster":"atelier","brokers":[1]}`)
	if link, _ := out["link"].(string); !strings.HasPrefix(link, "/c/atelier/moves?plan=") || out["kind"] != "placement.unthrottle" {
		t.Errorf("unthrottle: %v", out)
	}
	mv := b.run("plan_move", `{"cluster":"atelier","broker":2,"drain":true}`)
	if _, ok := mv["validated"]; !ok {
		t.Errorf("plan_move without validated: %v", mv)
	}
	// The list of the moves keeps its shape when nothing is outside.
	list := b.run("moves", `{"cluster":"atelier"}`)
	if list["outside"] != nil {
		t.Errorf("outside on a cluster with nothing outside: %v", list["outside"])
	}
}

// The description of plan_retry does not promise a typed number for every job: only a destructive job asks for it.
func TestPlanRetryDescriptionSaysTheNumberIsTypedOnlyForADestructiveJob(t *testing.T) {
	for _, tool := range outsidePlanTools() {
		if tool.Name != "plan_retry" {
			continue
		}
		if !strings.Contains(tool.Description, "only if the job was destructive") {
			t.Fatalf("description: %s", tool.Description)
		}
		return
	}
	t.Fatal("plan_retry not found")
}

// A plan that takes only part of what is outside says so: n of N, the rest is for the next call.
func TestAPlanThatTakesPartOfWhatIsOutsideSaysSo(t *testing.T) {
	out, err := withCut(map[string]any{"kind": "placement.cancel"}, nil, "partitions", 10, 25)
	if m := out.(map[string]any); err != nil || !strings.Contains(m["cut"].(string), "10 partitions of 25") {
		t.Errorf("%v %v", out, err)
	}
	if out, _ = withCut(map[string]any{}, nil, "partitions", 25, 25); out.(map[string]any)["cut"] != nil {
		t.Errorf("whole: %v", out)
	}
}

// A failed reading of what is outside is said, never read as "nothing outside" (the list of the moves keeps its shape otherwise).
func TestTheMovesSayWhenTheReadingOfWhatIsOutsideFailed(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	// No capture yet: the page of what is outside answers an error.
	list := b.run("moves", `{"cluster":"atelier"}`)
	out, ok := list["outside"].(map[string]any)
	if !ok || out["reading_failed"] == nil || !strings.Contains(out["note"].(string), "NOT 'nothing outside'") {
		t.Fatalf("outside: %v", list["outside"])
	}
}
