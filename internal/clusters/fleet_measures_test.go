package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
)

func TestMeasuresOfAnAlert(t *testing.T) {
	r := newRig(t)
	r.run(8)
	_, in, _, err := r.c.issuesNow(r.ctx)
	if err != nil || in == nil {
		t.Fatalf("issues: %v %v", in, err)
	}
	items := []diag.Issue{
		{ID: diag.KindDiskFull, Kind: diag.KindDiskFull, Items: []diag.Item{{Name: "2", Value: 97}, {Name: "1", Value: 90}}, Total: 2},
		{ID: "broker_lost:3", Kind: diag.KindBrokerLost, Items: []diag.Item{{Name: "orders", Value: 4}}, Total: 1},
	}
	r.c.remember(r.ctx, items, in)
	want := []NamedMeasure{
		{Name: "2", Measure: diag.Measure{What: "used", Value: 0.97, Unit: "ratio"}},
		{Name: "1", Measure: diag.Measure{What: "used", Value: 0.9, Unit: "ratio"}},
	}
	if got := r.c.measuresOf(diag.KindDiskFull); !slices.Equal(got, want) {
		t.Errorf("disk_full: %+v", got)
	}
	for _, id := range []string{"broker_lost:3", "disk_imbalance"} {
		if got := r.c.measuresOf(id); got != nil {
			t.Errorf("%s: %+v", id, got)
		}
	}
	if items[0].Items[0].Measure != nil {
		t.Errorf("the items of the pass were written to: %+v", items[0].Items[0])
	}
}
