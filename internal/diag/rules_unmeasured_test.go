package diag

import "testing"

func TestAnUnmeasuredObjectKeepsItsLastValueAndSaysSo(t *testing.T) {
	v := 0.95
	info := RuleInfo{Metric: "broker.cpu", Op: ">", Value: 0.9, Unit: "ratio"}
	iss := RuleIssue("hot", "warn", info, []Crossing{{Object: "1", Value: v, Unmeasured: true, MeasuredAt: 1000}})
	it := iss.Items[0]
	if !it.Unmeasured || it.MeasuredAt != 1000 || it.Reading == nil || *it.Reading != v {
		t.Fatalf("%+v", it)
	}
}
