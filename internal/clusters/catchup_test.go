package clusters

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// catchRig is the rig of the usual values, run for a while, with clickstream-agg (30 msg/s read for 60 produced into
// clickstream: it does not catch up) given a usual speed of 100 msg/s over 7 days.
func catchRig(t *testing.T, usual float64) (*rig, map[string]groupOut) {
	t.Helper()
	r := usualRig(t)
	r.seedRate(collector.KindGroupCommit, "clickstream-agg|clickstream", t0.AddDate(0, 0, -12), t0, func(time.Time) float64 { return usual })
	r.run(9)
	r.get("/api/v1/clusters/demo/groups", nil) // starts the pass of the usual values
	r.c.bgWG.Wait()
	var l struct {
		Items []groupOut `json:"items"`
	}
	if s := r.get("/api/v1/clusters/demo/groups", &l); s != 200 {
		t.Fatalf("groups: %d", s)
	}
	m := map[string]groupOut{}
	for _, o := range l.Items {
		m[o.Name] = o
	}
	return r, m
}

func TestGroupListCarriesItsCatchUp(t *testing.T) {
	r, groups := catchRig(t, 100)
	agg := groups["clickstream-agg"]
	c := agg.CatchUp
	// What is produced is the rate that the list of the topics gives (the simulator writes 60 a second), said rounded here.
	var topics struct {
		Items []struct {
			Name string
			Rate float64
		}
	}
	if s := r.get("/api/v1/clusters/demo/topics?q=clickstream", &topics); s != 200 || len(topics.Items) != 1 {
		t.Fatalf("topics: %d, %+v", s, topics.Items)
	}
	produced := topics.Items[0].Rate
	if math.Abs(produced-60) > 0.3 {
		t.Fatalf("clickstream is written at %v, 60 expected", produced)
	}
	if c == nil || c.State != diag.CatchNever || c.ETA != 0 || c.Read == nil || *c.Read != 30 || c.Produced == nil || math.Abs(*c.Produced-produced) > 0.06 || c.Topic != "clickstream" {
		t.Fatalf("clickstream-agg does not catch up, on its base: %+v", c)
	}
	// The hypothesis, at the usual speed of the group (the 95th percentile over 7 days), on the production of its topics.
	h := c.Hypothesis
	if h == nil || h.ReadP95 != 100 || h.Days != 7 || math.Abs(h.Produced-produced) > 0.06 || agg.Lag == nil {
		t.Fatalf("hypothesis: %+v (lag %v)", h, agg.Lag)
	}
	if want := float64(*agg.Lag) / (100 - produced) * 1000; math.Abs(float64(h.ETA)-want) > 2 || h.ETA == 0 {
		t.Errorf("hypothesis time %d ms, want %.0f", h.ETA, want)
	}
	if c := groups["billing"].CatchUp; c == nil || c.State != diag.CatchUpToDate || c.Hypothesis != nil {
		t.Errorf("billing is up to date: %+v", c)
	}
	if c := groups["analytics"].CatchUp; c == nil || c.State != diag.CatchStopped || c.Hypothesis != nil {
		t.Errorf("analytics is stopped: %+v", c)
	}
	// The header of the page says the same.
	var page struct {
		Summary groupOut          `json:"summary"`
		Reads   []diag.GroupTopic `json:"readings"`
	}
	if s := r.get("/api/v1/clusters/demo/groups/clickstream-agg", &page); s != 200 {
		t.Fatalf("group: %d", s)
	}
	if c := page.Summary.CatchUp; c == nil || c.State != diag.CatchNever || c.Hypothesis == nil || c.Hypothesis.ETA != h.ETA {
		t.Errorf("header: %+v", c)
	}
	if len(page.Reads) != 1 || page.Reads[0].CatchUp == nil || page.Reads[0].CatchUp.State != diag.CatchNever || page.Reads[0].Delay == nil {
		t.Errorf("the reading of a topic carries its catch-up, and still its delay: %+v", page.Reads)
	}
}

func TestCatchUpHypothesisWithoutAHabit(t *testing.T) {
	// A usual speed under what is produced: the speed is said, and no time.
	_, groups := catchRig(t, 50)
	if h := groups["clickstream-agg"].CatchUp.Hypothesis; h == nil || h.ReadP95 != 50 || h.ETA != 0 {
		t.Errorf("a usual speed that does not exceed the production: %+v", h)
	}
	// No habit known (no series): no hypothesis, and the group is still told not to catch up.
	r := usualRig(t)
	r.run(9)
	var l struct {
		Items []groupOut `json:"items"`
	}
	r.get("/api/v1/clusters/demo/groups?q=clickstream-agg", &l)
	if len(l.Items) != 1 || l.Items[0].CatchUp == nil || l.Items[0].CatchUp.State != diag.CatchNever || l.Items[0].CatchUp.Hypothesis != nil {
		t.Errorf("without a habit: %+v", l.Items)
	}
}

func TestGroupListSortsByCatchUp(t *testing.T) {
	r, _ := catchRig(t, 100)
	names := func(q string) []string {
		var l struct {
			Items []groupOut `json:"items"`
		}
		if s := r.get("/api/v1/clusters/demo/groups?"+q, &l); s != 200 {
			t.Fatalf("groups %s: %d", q, s)
		}
		var out []string
		for _, o := range l.Items {
			out = append(out, o.Name)
		}
		return out
	}
	// Does not catch up first, then up to date; the stopped one, with no figure, last.
	asc := names("sort=catchup")
	if len(asc) != 4 || asc[0] != "clickstream-agg" || asc[3] != "analytics" {
		t.Errorf("ascending: %v", asc)
	}
	desc := names("sort=catchup&desc=true")
	if len(desc) != 4 || desc[0] == "clickstream-agg" || desc[3] != "analytics" || desc[2] != "clickstream-agg" {
		t.Errorf("descending: %v", desc)
	}
}

func TestCatchRank(t *testing.T) {
	got := []int{catchRank(nil), catchRank(&diag.CatchUp{State: diag.CatchNever}), catchRank(&diag.CatchUp{State: diag.CatchEta}),
		catchRank(&diag.CatchUp{State: diag.CatchUpToDate}), catchRank(&diag.CatchUp{State: diag.CatchStopped}), catchRank(&diag.CatchUp{State: diag.CatchUnknown}), catchRank(&diag.CatchUp{State: diag.CatchKeepingPace})}
	// The order of the list: does not catch up, the times (longest first), keeping pace, up to date, and no figure last.
	if want := []int{4, 0, 1, 3, 4, 4, 2}; !equalInts(got, want) {
		t.Errorf("ranks %v, want %v", got, want)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
