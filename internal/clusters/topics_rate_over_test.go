package clusters

import "testing"

// The rate of a topic in a list is that of the last two readings of the offsets; at the first reading of a server there is none before,
// the rate is then that of the window of the flow, and the list says so (rate_over), so that its words name the right window.
func TestTopicsSayWhichWindowTheirRateIsOverAtTheFirstReading(t *testing.T) {
	type list struct {
		Items []struct {
			Name     string   `json:"name"`
			Rate     *float64 `json:"rate"`
			RateOver string   `json:"rate_over"`
		} `json:"items"`
	}
	r := newRig(t)
	r.run(1)
	var first list
	if status := r.get("/api/v1/clusters/demo/topics?limit=100", &first); status != 200 {
		t.Fatalf("%d", status)
	}
	flux := 0
	for _, it := range first.Items {
		if it.RateOver == "flux" {
			flux++
			if it.Rate == nil {
				t.Errorf("%s: a window without a rate", it.Name)
			}
		}
	}
	t.Logf("first reading: %d topics, %d over the window of the flow", len(first.Items), flux)
	if flux == 0 {
		t.Fatalf("no topic says its rate is over the window of the flow at the first reading: %+v", first.Items)
	}
	r.run(8)
	var later list
	if status := r.get("/api/v1/clusters/demo/topics?limit=100", &later); status != 200 {
		t.Fatalf("%d", status)
	}
	rated := 0
	for _, it := range later.Items {
		if it.Rate != nil {
			rated++
		}
		if it.RateOver != "" {
			t.Errorf("%s: rate over %q once there are readings before", it.Name, it.RateOver)
		}
	}
	if rated == 0 {
		t.Error("no topic has a rate after nine readings")
	}
}
