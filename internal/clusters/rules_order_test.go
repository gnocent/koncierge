package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

// The figures of an alert are cut worst first by their own measure, not by the order of the objects.
func TestMeasuresAreSortedByWhatTheyMeasure(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	item := func(name, what string, v float64) diag.Item {
		return diag.Item{Name: name, Measure: &diag.Measure{What: what, Value: v}}
	}
	issue := func(id string, items ...diag.Item) FleetIssue {
		return FleetIssue{Issue: diag.Issue{ID: id, Items: items}}
	}
	r.c.fleet.Store(&fleetMemo{Issues: []FleetIssue{
		issue("lag", item("c", "unread", 9e6), item("a", "age", 120), item("b", "age", 10800)),
		issue("risk", item("a", "margin", 7200), item("b", "margin", 60), item("c", "erased", 1)),
	}})
	for id, want := range map[string]string{"lag": "bac", "risk": "cba"} {
		got := ""
		for _, m := range r.c.measuresOf(id) {
			got += m.Name
		}
		if got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
}
