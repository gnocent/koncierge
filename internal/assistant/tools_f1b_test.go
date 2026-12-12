package assistant

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The tool of the reassignments says, for a job that is not over, how many moves a broker takes at once, what each broker still has to
// receive and to send, and what caused a pause with the state of each partition now; nothing says a cause, nothing resumes.
func TestMovesSaysTheBrokersAndThePauseOfAJob(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	ctx := context.Background()
	id, err := b.st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.rebalance", Target: "family:orders", Actor: "alice", Rate: 1 << 20},
		[]store.MoveItem{{Topic: "orders", Partition: 0, Before: []int32{1}, After: []int32{2}, Bytes: 1 << 30}})
	if err != nil {
		t.Fatal(err)
	}
	detail, _ := json.Marshal(map[string]any{"total": 3, "partitions": []map[string]any{{"topic": "orders", "partition": 0}, {"topic": "gone", "partition": 1}}})
	if err := b.st.SetMovePause(ctx, id, store.MovePaused, "under_min_isr:3", detail); err != nil {
		t.Fatal(err)
	}
	out := b.run("moves", `{"cluster":"atelier"}`)
	list, _ := out["moves"].([]any)
	if len(list) != 1 {
		t.Fatalf("moves: %v", out)
	}
	m := list[0].(map[string]any)
	if m["per_broker_moves"] != float64(5) {
		t.Errorf("moves at once: %v", m["per_broker_moves"])
	}
	brokers, _ := m["brokers"].([]any)
	if len(brokers) < 2 {
		t.Fatalf("brokers: %v", m["brokers"])
	}
	got := map[float64]map[string]any{}
	for _, x := range brokers {
		if mm, ok := x.(map[string]any); ok && mm["broker"] != nil {
			got[mm["broker"].(float64)] = mm
		}
	}
	sends := 0
	for _, mm := range got {
		if mm["bytes_still_to_send_as_leader"] == float64(1<<30) {
			sends++
		}
	}
	if got[2]["bytes_still_to_receive"] != float64(1<<30) || sends != 1 {
		t.Errorf("brokers: %v", brokers)
	}
	pause, _ := m["pause"].(map[string]any)
	if pause == nil || pause["total"] != float64(3) || pause["note"] == nil {
		t.Fatalf("pause: %v", m["pause"])
	}
	parts, _ := pause["partitions"].([]any)
	if len(parts) != 2 || parts[1].(map[string]any)["state"] != "gone_from_the_cluster" {
		t.Errorf("partitions: %v", parts)
	}
	if pause["health_back_since"] != nil {
		t.Errorf("said back at once: %v", pause)
	}
	// A pause of the operator says nothing of the kind.
	if err := b.st.SetMovePause(ctx, id, store.MovePaused, "operator", nil); err != nil {
		t.Fatal(err)
	}
	out = b.run("moves", `{"cluster":"atelier"}`)
	if p := out["moves"].([]any)[0].(map[string]any)["pause"]; p != nil {
		t.Errorf("pause of the operator: %v", p)
	}
}

// The status of a cluster gives the objective of filling of its disks.
func TestClusterStatusSaysTheObjectiveOfFilling(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	out := b.run("cluster_status", `{"cluster":"atelier"}`)
	if out["disk_target_percent"] != float64(85) {
		t.Errorf("objective: %v", out["disk_target_percent"])
	}
}

// A change of replicas says the job of Koncierge that sent the partition, as a correlation; without one it is outside Koncierge, never an unknown author.
func TestAuditLineOfAChangeOfReplicasSaysItsJob(t *testing.T) {
	x := &exec{env: Env{Base: "https://k", Loc: time.UTC}}
	line := x.auditLine(auditItem{Ts: 1000, Action: "change.replicas_changed", Target: "atelier/orders/3", Nature: "change", Family: "moves", ChangeID: "atelier/w/1",
		Job: 48, JobKind: "placement.rebalance", JobTarget: "family:orders", JobActor: "alice"})
	by, _ := line["explained_by_job"].(map[string]any)
	if by == nil || by["job"] != int64(48) || by["by"] != "alice" || line["author"] != nil || line["note"] == nil {
		t.Errorf("tied: %v", line)
	}
	out := x.auditLine(auditItem{Ts: 1000, Action: "change.replicas_changed", Target: "atelier/orders/3", Nature: "change", Family: "moves", ChangeID: "atelier/w/2"})
	if out["author"] != "outside Koncierge" || out["explained_by_job"] != nil {
		t.Errorf("outside: %v", out)
	}
	topic := x.auditLine(auditItem{Ts: 1000, Action: "change.topic_created", Target: "atelier/orders", Nature: "change", ChangeID: "atelier/w/3"})
	if topic["author"] != "unknown" {
		t.Errorf("another change: %v", topic)
	}
}
