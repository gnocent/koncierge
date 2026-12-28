package assistant

import "testing"

// A speed of reading that is not measured yet is left out of list_groups, not said to be 0.
func TestListGroupsLeavesOutAnUnmeasuredSpeed(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	b.collect(1)
	read := func() (known, all int) {
		for _, g := range b.run("list_groups", `{}`)["groups"].([]any) {
			if _, ok := g.(map[string]any)["read_msg_s"]; ok {
				known++
			}
			all++
		}
		return
	}
	if known, all := read(); all == 0 || known != 0 {
		t.Fatalf("one reading: %d speeds of %d consumer groups", known, all)
	}
	b.collect(3)
	if known, _ := read(); known == 0 {
		t.Fatal("no speed after several readings")
	}
}
