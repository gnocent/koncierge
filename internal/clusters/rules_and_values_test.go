package clusters

import (
	"math"
	"testing"
)

// The problem of a rule with added conditions gives, for each object, the value of each condition.
func TestAndGivesTheValueOfEachConditionOnTheObject(t *testing.T) {
	r := rigRules(t, agentsYAML+`alerts:
  rules:
    - {name: both, metric: broker.process_cpu, op: ">", value: 0.4, and: [{metric: broker.network_idle, op: ">", value: -1}, {metric: broker.process_cpu, op: "<", value: 99}]}
    - {name: plain, metric: broker.process_cpu, op: ">", value: 0.4}
`)
	r.runEvaluating(2)
	var out struct {
		Items []struct {
			Subject string `json:"subject"`
			Items   []struct {
				Name    string     `json:"name"`
				Reading *float64   `json:"reading"`
				Added   *[]float64 `json:"added"`
			} `json:"items"`
			Rule *struct {
				And []struct {
					Metric string  `json:"metric"`
					Op     string  `json:"op"`
					Value  float64 `json:"value"`
					Unit   string  `json:"unit"`
				} `json:"and"`
			} `json:"rule"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 {
		t.Fatalf("issues: %d", status)
	}
	seen := 0
	for _, iss := range out.Items {
		switch iss.Subject {
		case "both":
			seen++
			if len(iss.Items) != 1 || iss.Items[0].Added == nil || len(*iss.Items[0].Added) != 2 || math.Abs((*iss.Items[0].Added)[1]-*iss.Items[0].Reading) > 1e-9 {
				t.Fatalf("both: %+v", iss.Items)
			}
			if iss.Rule == nil || len(iss.Rule.And) != 2 || iss.Rule.And[0].Metric != "broker.network_idle" || iss.Rule.And[0].Op != ">" || iss.Rule.And[1].Value != 99 {
				t.Errorf("rule: %+v", iss.Rule)
			}
		case "plain":
			seen++
			if iss.Items[0].Added != nil || iss.Rule.And != nil {
				t.Errorf("plain says and: %+v", iss)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("problems: %d of 2", seen)
	}
}
