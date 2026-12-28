package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/sim"
)

// One free filter reads the name, the family and the team of a topic, in the four routes; a family found by one of its topics stays whole.
func TestFreeFilterIsTheSameInTheFourRoutes(t *testing.T) {
	r := newRig(t)
	for _, name := range []string{"duo.x.a", "duo.x.b"} {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: name, Partitions: 2, RF: 3, RateMsgsPerSec: 30}); err != nil {
			t.Fatal(err)
		}
	}
	r.reg.SetTeams([]config.Team{{Name: "zorbax", Topics: []string{"duo.x.a"}}})
	r.run(4 * 40)

	// By the team: the topic has its curve, and the partitioning counts it.
	if g, st := orgGrid(t, r, "of=topics&by=produced&q=zorbax"); st != 200 || len(g.Rows) != 1 || g.Rows[0].Name != "duo.x.a" {
		t.Errorf("curve of a topic found by its team: %d %+v", st, g.Rows)
	}
	var part partitioningView
	if st := r.get("/api/v1/clusters/demo/partitioning?q=zorbax", &part); st != 200 || part.Header.Judged != 1 {
		t.Errorf("partitioning of a topic found by its team: %d %+v", st, part.Header)
	}
	var list struct {
		Total int `json:"total"`
	}
	if st := r.get("/api/v1/clusters/demo/topics?q=zorbax", &list); st != 200 || list.Total != 1 {
		t.Errorf("list: %d %+v", st, list)
	}

	// A family found by one of its topics keeps both: in the list and in the curve, the sum of the two.
	var fams struct {
		Items []struct {
			Name   string `json:"name"`
			Topics int    `json:"topics"`
		} `json:"items"`
	}
	if st := r.get("/api/v1/clusters/demo/families?q=zorbax", &fams); st != 200 || len(fams.Items) != 1 || fams.Items[0].Name != "duo.x" || fams.Items[0].Topics != 2 {
		t.Fatalf("list of the families: %d %+v", st, fams)
	}
	curve, st := orgGrid(t, r, "of=families&by=produced&q=zorbax")
	whole, _ := orgGrid(t, r, "of=families&by=produced&q=duo.x")
	if st != 200 || len(curve.Rows) != 1 || curve.Rows[0].Topics != 2 || len(whole.Rows) != 1 {
		t.Fatalf("curve of the families: %d %+v", st, curve.Rows)
	}
	for i, c := range curve.Rows[0].Cells {
		if w := whole.Rows[0].Cells[i]; (c == nil) != (w == nil) || c != nil && fmt.Sprint(*c) != fmt.Sprint(*w) {
			t.Errorf("column %d: %v is not %v", i, c, w)
		}
	}
}
