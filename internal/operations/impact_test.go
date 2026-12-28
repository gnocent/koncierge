package operations

import (
	"reflect"
	"testing"

	"koncierge/internal/diag"
)

func TestImpactOf(t *testing.T) {
	f := newFake(1)
	before := f.snap(nil)
	f.stop(1)
	f.start(false, 1) // back, out of the ISR, the leaders elsewhere
	in, cur := f.input(), f.snap(nil)
	gainer := int32(2) // a broker that took over leaders
	for gainer < 8 && cur.Leaders[gainer] == before.Leaders[gainer] {
		gainer++
	}
	defs := []UnitDef{{ID: "m1", Brokers: []int32{1, 2}}, {ID: "next", Brokers: []int32{gainer}}}
	both, one := 0, 0 // partitions with a replica on m1, and on broker 1
	for _, p := range in.Topology.Topics[0].Partitions {
		a, b := false, false
		for _, r := range p.Replicas {
			a, b = a || r == 1, b || r == 1 || r == 2
		}
		if a {
			one++
		}
		if b {
			both++
		}
	}
	got := ImpactOf(in, defs, before, []string{"next"})
	must(t, got["m1"].Missing == Missing{Left: one, Of: both} && one > 0, "%+v, of %d left %d", got["m1"], both, one)
	must(t, got["m1"].Leaders == before.Leaders[1]+before.Leaders[2], "%+v", got["m1"])
	must(t, got["next"].Leaders == cur.Leaders[gainer] && cur.Leaders[gainer] != before.Leaders[gainer], "a unit to come has today's leaders: %+v", got["next"])
	must(t, ImpactOf(diag.Input{}, defs, before, nil) == nil, "no capture, no impact")
}

func TestAhead(t *testing.T) {
	impact := map[string]Impact{"1": {Missing: Missing{Of: 15}}, "2": {Missing: Missing{Of: 10}}, "3": {Missing: Missing{Of: 5}}}
	got := Ahead([]UnitForecast{{Unit: "1", Back: 200, Synced: 300}, {Unit: "2", Down: 400, Back: 500, Synced: 600},
		{Unit: "3", Down: 400, Back: 500, Synced: 600}}, impact, 3, 18, 100)
	want := [][2]int64{{100, 18}, {200, 18}, {300, 3}, {400, 3}, {400, 18}, {500, 18}, {600, 3}}
	must(t, reflect.DeepEqual(got, want), "%v", got)
	must(t, Ahead(nil, nil, 0, 0, 100) == nil, "no capture, no course to come")
}
