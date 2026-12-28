package alerts

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// The episode of an alert keeps the worst that its figures were.
func TestTheEpisodeKeepsTheWorstMeasures(t *testing.T) {
	r := newRig(t)
	value := "10"
	r.e.SetMeasures(func(cluster, alert string) []byte {
		if cluster != "c" || alert != "growing_lag" {
			t.Errorf("asked for %s %s", cluster, alert)
		}
		return []byte(`[{"name":"g","what":"age","value":` + value + `,"unit":"s"}]`)
	})
	iss := diag.Issue{ID: "growing_lag", Kind: diag.KindGrowingLag, Severity: diag.Warn, Total: 1, Items: []diag.Item{{Name: "g"}}}
	for _, v := range []string{"10", "30", "20"} {
		value = v
		if err := r.e.Observe(r.ctx, "c", []diag.Issue{iss}, true); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(3 * time.Minute)
	}
	eps, err := r.st.OpenEpisodes(r.ctx, []string{"c"})
	if err != nil || len(eps) != 1 || string(eps[0].Measures) != `[{"name":"g","what":"age","value":30,"unit":"s"}]` {
		t.Errorf("%v %+v", err, eps)
	}
}
