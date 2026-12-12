package selfwatch

import "testing"

// The table has its 36 lines, each with a group, a status and what it needs; a function that asks something of Kafka names the right.
func TestFunctionsTableIsWhole(t *testing.T) {
	if len(Functions) != 36 {
		t.Errorf("the table holds %d functions, the plan says 36 (34, schema-history of the lot E2, messages-batches of the lot C3b)", len(Functions))
	}
	ids, kinds := map[string]bool{}, map[string]string{}
	for _, f := range Functions {
		if f.ID == "" || ids[f.ID] {
			t.Errorf("function %q: empty or twice", f.ID)
		}
		ids[f.ID] = true
		if f.Group != "read" && f.Group != "write" && f.Group != "service" {
			t.Errorf("%s: group %q", f.ID, f.Group)
		}
		if f.Status == "" || len(f.Requests) == 0 {
			t.Errorf("%s: no status or no request", f.ID)
		}
		if f.Group == "write" && (len(f.Actions) == 0 || len(f.Needs) == 0) {
			t.Errorf("%s: a gesture names its actions and its rights", f.ID)
		}
		if f.Group == "read" && f.ID != "connection" && len(f.Needs) == 0 {
			t.Errorf("%s: a read that asks Kafka names its right", f.ID)
		}
		for _, a := range f.Actions {
			if other, ok := kinds[a]; ok {
				t.Errorf("action %s is in %s and in %s", a, other, f.ID)
			}
			kinds[a] = f.ID
		}
	}
}
