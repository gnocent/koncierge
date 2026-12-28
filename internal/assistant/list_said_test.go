package assistant

import "testing"

// list_groups says the verdict of the screen: what could not be told stays unknown, and none is not healthy.
func TestListGroupsSayTheVerdict(t *testing.T) {
	m := runFake(t, map[string]any{"/clusters/c/groups": map[string]any{"total": 3, "items": []any{
		map[string]any{"name": "a", "verdict": map[string]any{"name": "unknown"}},
		map[string]any{"name": "b", "verdict": map[string]any{"name": "stuck"}},
		map[string]any{"name": "d"},
	}}}, "list_groups", `{"cluster":"c","sort":"name"}`)
	got := map[string]any{}
	for _, g := range m["groups"].([]any) {
		row := g.(map[string]any)
		got[row["name"].(string)] = row["verdict"]
	}
	if got["a"] != "unknown" || got["b"] != "stuck" || got["d"] != nil {
		t.Errorf("verdicts: %v", got)
	}
}

// A speed that is not known is not 0: the total of a family then says "at least", or nothing.
func TestGroupFamiliesDoNotAddUnknownRatesAsZero(t *testing.T) {
	m := runFake(t, map[string]any{"/clusters/c/groups": map[string]any{"total": 4, "items": []any{
		map[string]any{"name": "a-1", "family": "a", "rate": 10},
		map[string]any{"name": "a-2", "family": "a", "rate_unknown": true},
		map[string]any{"name": "b-1", "family": "b", "rate_unknown": true},
		map[string]any{"name": "d-1", "family": "d"},
	}}}, "group_families", `{"cluster":"c","sort":"read"}`)
	got := map[string]map[string]any{}
	for _, f := range m["families"].([]any) {
		row := f.(map[string]any)
		got[row["name"].(string)] = row
	}
	if got["a"]["read_msg_s"] != 10.0 || got["a"]["read_partial"] != true {
		t.Errorf("a: %v", got["a"])
	}
	if v, there := got["b"]["read_msg_s"]; there {
		t.Errorf("b reads %v, not known", v)
	}
	if got["d"]["read_msg_s"] != 0.0 || got["d"]["read_partial"] != nil {
		t.Errorf("d: %v", got["d"])
	}
}
