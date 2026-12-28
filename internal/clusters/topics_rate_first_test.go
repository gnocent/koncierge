package clusters

import "testing"

// At the first reading of a server nothing is measured yet, so a row has no rate: absent, never 0.
func TestTopicsHaveNoRateAtTheFirstReading(t *testing.T) {
	type list struct {
		Items []struct {
			Name string   `json:"name"`
			Rate *float64 `json:"rate"`
		} `json:"items"`
	}
	r := newRig(t)
	r.run(1)
	var first list
	if status := r.get("/api/v1/clusters/demo/topics?limit=100", &first); status != 200 {
		t.Fatalf("%d", status)
	}
	for _, it := range first.Items {
		if it.Rate != nil {
			t.Errorf("%s: a rate that nothing measured: %v", it.Name, *it.Rate)
		}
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
	}
	if rated == 0 {
		t.Error("no topic has a rate after nine readings")
	}
}

// A topic that the reading before lacks is neither given 0 nor lost: its rate is that of the readings the window holds, or it is not
// measured and absent.
func TestTopicsAbsentFromTheReadingBeforeHaveARateOrNone(t *testing.T) {
	type list struct {
		Items []struct {
			Name string   `json:"name"`
			Rate *float64 `json:"rate"`
		} `json:"items"`
	}
	r := newRig(t)
	r.run(8)
	get := func() (l list) {
		if status := r.get("/api/v1/clusters/demo/topics?limit=100&sort=rate&desc=true", &l); status != 200 {
			t.Fatalf("%d", status)
		}
		return l
	}
	busiest := get().Items[0]
	if busiest.Rate == nil || *busiest.Rate <= 0 {
		t.Fatalf("%s: no topic is written to", busiest.Name)
	}
	delete(r.c.coll.Latest().Previous.End, busiest.Name)
	for _, it := range get().Items {
		if it.Name != busiest.Name {
			continue
		}
		if it.Rate == nil {
			continue // not measured: absent is the honest answer
		}
		if *it.Rate <= 0 {
			t.Errorf("%s: rate %v, a topic absent from the reading before is not at 0", it.Name, *it.Rate)
		}
	}
}
