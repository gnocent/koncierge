package assistant

import (
	"testing"
	"time"

	"koncierge/internal/config"
)

// cleanup_candidates answers the route on the preset cleanup: the topic that was never written is listed, with the totals
// by reason, and the limit bounds the list but not the totals.
func TestCleanupCandidatesTool(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: cleanup\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(12)
	// A topic is never written only once it has been known for the whole delay: the clock moves on, and a new reading follows.
	b.clk.Advance(2 * 24 * time.Hour)
	b.collect(2)
	out := b.run("cleanup_candidates", `{"cluster":"atelier","idle_days":1,"limit":1}`)
	cands, _ := out["candidates"].([]any)
	totals, _ := out["totals"].(map[string]any)
	byReason, _ := totals["by_reason"].(map[string]any)
	if len(cands) != 1 || byReason["never_written"] == nil {
		t.Errorf("cleanup_candidates: %v", out)
	}
	if n, _ := totals["candidates"].(float64); n < 2 {
		t.Errorf("the totals count the candidates that the limit hides: %v", totals)
	}
	if _, err := b.cat.Run(t.Context(), b.env(operator), "cleanup_candidates", []byte(`{"cluster":"atelier","idle_days":0}`)); err == nil {
		t.Error("idle_days 0 accepted")
	}
}

// The held objects are listed with what stops them, 20 at most, and their total tells the rest.
func TestCleanupCandidatesToolBoundsTheHeld(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: dense\n    sim: dense\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	b.clk.Advance(2 * 24 * time.Hour)
	b.collect(2)
	out := b.run("cleanup_candidates", `{"cluster":"dense","idle_days":1}`)
	held, _ := out["held"].([]any)
	if total, _ := out["held_total"].(float64); len(held) != 20 || total <= 20 {
		t.Fatalf("held: %d listed of %v", len(held), out["held_total"])
	}
	first, _ := held[0].(map[string]any)
	if gates, _ := first["gates"].(map[string]any); len(gates) == 0 {
		t.Errorf("a held object without its gates: %v", first)
	}
}
