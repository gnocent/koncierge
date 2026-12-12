package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The tool moves gives the pairs of a job with job and pairs, and refuses pairs without job.
func TestMovesToolGivesThePairsOfAJob(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	id, err := b.st.CreateMoveJob(context.Background(), store.MoveJob{Cluster: "atelier", Kind: "placement.move", Target: "orders", Actor: "alice", Rate: 1 << 20},
		[]store.MoveItem{
			{Topic: "orders", Partition: 0, Before: []int32{1, 2}, After: []int32{1, 3}, Bytes: 1000},
			{Topic: "orders", Partition: 1, Before: []int32{1}, After: []int32{1, 4}, Bytes: 500},
		})
	if err != nil {
		t.Fatal(err)
	}
	out := b.run("moves", fmt.Sprintf(`{"cluster":"atelier","job":%d,"pairs":true}`, id))
	pairs, _ := out["pairs"].([]any)
	if len(pairs) != 2 || out["total"] != float64(2) {
		t.Fatalf("pairs: %v", out)
	}
	first, _ := pairs[0].(map[string]any)
	second, _ := pairs[1].(map[string]any)
	if first["from"] != "new_copy" || first["to"] != float64(4) || first["left_bytes"] != float64(500) ||
		second["from"] != float64(2) || second["to"] != float64(3) || second["partitions"] != float64(1) {
		t.Errorf("pairs: %v", pairs)
	}
	if out["link"] == "" || out["dropped_replicas"] != float64(0) {
		t.Errorf("answer: %v", out)
	}
	// The same job without pairs is the list as before.
	if list := b.run("moves", `{"cluster":"atelier"}`); list["moves"] == nil || list["pairs"] != nil {
		t.Errorf("list: %v", list)
	}
	for _, args := range []string{`{"cluster":"atelier","pairs":true}`, `{"cluster":"atelier","pairs":true,"job":0}`, `{"cluster":"atelier","pairs":true,"job":99999}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "moves", json.RawMessage(args)); err == nil {
			t.Errorf("%s: accepted", args)
		}
	}
}
