package clusters

import "testing"

// A rule of the method none hides nothing: the keys are told in clear, as a topic without a rule gives them.
func TestKeysRouteRuleNoneOnTheKeyHidesNothing(t *testing.T) {
	m := newMaskRigYAML(t, "auth:\n  mode: local\nmasking:\n  rules:\n    - {name: key-none, topics: [hot-events], fields: [key], method: none, category: pii}\nclusters:\n  - {id: demo, sim: small, schema_registry: {sim: true}}\n")
	m.produce("hot-events", "client-0", []byte(`{"id":1}`))
	status, out, body := m.keys(m.alice, "hot-events", "")
	if status != 200 || out.KeyHidden || len(out.Keys) == 0 || out.Keys[0].Key != "client-0" {
		t.Fatalf("%d %s", status, body)
	}
}
