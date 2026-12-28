package assistant

import (
	"encoding/json"
	"testing"

	"koncierge/internal/diag"
)

// broker_load is bounded by limit and by the room of the answer, the gravest first, and is not added on its own.
func TestFlowToolBoundsTheLoadOfTheBrokers(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	if res := b.run("flow", `{"replication":true}`); res["broker_load"] != nil {
		t.Errorf("replication alone adds broker_load: %v", res["broker_load"])
	}
	res := b.run("flow", `{"brokers":true,"limit":1}`)
	if loads, _ := res["broker_load"].([]any); len(loads) != 1 || res["broker_load_total"] != res["whole"].(map[string]any)["brokers"] || res["broker_load_cut"] == nil {
		t.Errorf("limit 1: %v of %v", res["broker_load"], res["broker_load_total"])
	}
	many := make([]diag.BrokerLoad, 300)
	for i := range many {
		many[i] = diag.BrokerLoad{ID: int32(i), Rack: "rack-of-a-long-name", Partitions: 400, Replicas: 1200, Rate: float64(i), Read: 10, Replication: 10}
	}
	many[5].Down, many[7].Uneven = true, true
	ans := map[string]any{}
	brokerLoadInto(ans, many, 1000)
	out, _ := json.Marshal(ans)
	loads, _ := ans["broker_load"].([]map[string]any)
	if len(out) > MaxResult || len(loads) < 3 || loads[0]["id"] != int32(5) || loads[1]["id"] != int32(7) || loads[2]["id"] != int32(299) || ans["broker_load_total"] != 300 {
		t.Errorf("%d bytes, %d brokers: %v", len(out), len(loads), loads[:min(3, len(loads))])
	}
}
