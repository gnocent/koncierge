package sim

import "testing"

func TestPlacePreset(t *testing.T) {
	c, _ := preset(t, "place")
	topo := read(t, c)
	replicas := map[int32]int{}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			for _, id := range p.Replicas {
				replicas[id]++
			}
		}
	}
	racks := map[string]int{}
	for _, b := range topo.Brokers {
		racks[b.Rack] += replicas[b.ID]
	}
	if len(racks) != 9 {
		t.Fatalf("%d racks: %v", len(racks), racks)
	}
	for rack, n := range racks {
		if (n == 0) != (rack == PlaceEmptyRack) {
			t.Errorf("rack %s: %d replicas", rack, n)
		}
	}
	if _, ok := racks[PlaceLongRack]; !ok {
		t.Errorf("no rack %s: %v", PlaceLongRack, racks)
	}
}

func TestPlace12Preset(t *testing.T) {
	c, _ := preset(t, "place12")
	topo := read(t, c)
	machines := map[string]int{}
	for _, b := range topo.Brokers {
		machines[b.Host]++
	}
	if len(machines) != 3 {
		t.Fatalf("%d machines: %v", len(machines), machines)
	}
	for host, n := range machines {
		if n != 12 {
			t.Errorf("machine %s: %d brokers", host, n)
		}
	}
	leaders := map[int32]bool{}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			leaders[p.Leader] = true
		}
	}
	if len(leaders) != 36 {
		t.Errorf("%d brokers lead a partition", len(leaders))
	}
}
