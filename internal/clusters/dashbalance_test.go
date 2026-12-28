package clusters

import (
	"math"
	"testing"

	"koncierge/internal/diag"
)

func balanceMap() diag.Map {
	br := func(id int32, lost bool) diag.MapBroker { return diag.MapBroker{ID: id, Lost: lost} }
	mc := func(b ...diag.MapBroker) []diag.MapMachine { return []diag.MapMachine{{Name: "m", Brokers: b}} }
	return diag.Map{Racks: []diag.MapRack{
		{Name: "", Machines: mc(br(5, false))},
		{Name: "b", Machines: mc(br(3, true), br(2, false))},
		{Name: "a", Machines: mc(br(1, false), br(4, false))},
	}}
}

func TestBalanceOfMeanOverBrokersThatRun(t *testing.T) {
	// broker 3 is stopped (its value, stale, is out of the mean), broker 5 has no rack
	d := balanceOf(balanceMap(), map[string]float64{"1": 10, "2": 20, "3": 500, "4": 30, "5": 40}, "u")
	if len(d.Racks) != 3 || d.Racks[0].Name != "a" || d.Racks[1].Name != "b" || d.Racks[2].Name != "" {
		t.Fatalf("racks %+v", d.Racks)
	}
	if d.Mean != 25 || d.Band != 0.2 || d.Unit != "u" {
		t.Errorf("mean %v band %v unit %q", d.Mean, d.Band, d.Unit)
	}
	if b := d.Racks[1].Brokers; b[0].ID != 2 || b[1].ID != 3 {
		t.Fatalf("by id: %+v", b)
	}
	if s := d.Racks[1].Brokers[1]; s.Up || s.Off != nil || s.Value == nil {
		t.Errorf("stopped broker: %+v", s)
	}
	if o := d.Racks[0].Brokers[0].Off; o == nil || math.Abs(*o-(-0.6)) > 1e-9 {
		t.Errorf("broker 1: %v", o)
	}
	if o := d.Racks[2].Brokers[0]; o.ID != 5 || o.Off == nil || math.Abs(*o.Off-0.6) > 1e-9 {
		t.Errorf("broker with no rack: %+v", o)
	}
}

func TestBalanceOfNullMeanHasNoGap(t *testing.T) {
	d := balanceOf(balanceMap(), map[string]float64{"1": 0, "2": 0, "4": 0, "5": 0}, "u")
	if d.Mean != 0 {
		t.Errorf("mean %v", d.Mean)
	}
	for _, r := range d.Racks {
		for _, b := range r.Brokers {
			if b.Off != nil {
				t.Errorf("%+v", b)
			}
		}
	}
	// no value at all: no mean, no gap, no pointer to a value
	d = balanceOf(balanceMap(), nil, "u")
	if d.Mean != 0 || d.Racks[0].Brokers[0].Value != nil || d.Racks[0].Brokers[0].Off != nil {
		t.Errorf("%+v", d)
	}
}

// The brokers that stand out are those the gaps screen names (median of the lot, empty brokers apart), not those off a band.
func TestBalanceOfNamesTheBrokersOfTheGapsScreen(t *testing.T) {
	// the case of kafka-prod-par1: 26, 20, 20 among 16 and a broker that holds nothing
	mp := diag.Map{Racks: []diag.MapRack{{Name: "r", Machines: []diag.MapMachine{{Name: "m", Brokers: []diag.MapBroker{
		{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}, {ID: 6}, {ID: 7}}}}}}}
	d := balanceOf(mp, map[string]float64{"1": 26, "2": 20, "3": 20, "4": 15, "5": 14, "6": 15, "7": 0}, "u")
	for _, b := range d.Racks[0].Brokers {
		if b.Out != "" {
			t.Errorf("broker %d is with the others: %q", b.ID, b.Out)
		}
		if b.Empty != (b.ID == 7) {
			t.Errorf("broker %d empty %v", b.ID, b.Empty)
		}
	}
	d = balanceOf(mp, map[string]float64{"1": 60, "2": 20, "3": 20, "4": 15, "5": 14, "6": 15, "7": 0}, "u")
	if d.Racks[0].Brokers[0].Out != diag.LotOver {
		t.Errorf("broker 1 at three times the median: %+v", d.Racks[0].Brokers[0])
	}
}
