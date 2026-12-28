package sim

// The presets of the screens of the physical view: place has more racks than a row holds, one of them just added and
// still empty, another with a long name; place12 has machines that hold twelve brokers each.
const (
	// PlaceLongRack is the rack of the preset place whose name does not fit a tile, PlaceEmptyRack the one without a
	// replica.
	PlaceLongRack  = "datacenter-paris-nord-a"
	PlaceEmptyRack = "dc-neuf"
)

func placeSpec() Spec {
	s := smallSpec()
	s.Racks = []string{"dc-a", "dc-b", "dc-c", "dc-d", "dc-e", "dc-f", "dc-g", PlaceLongRack, PlaceEmptyRack}
	s.BrokersPerMachine = 1
	// Every topic is assigned by hand, the internal ones too: the placement would fill the empty rack, the last broker.
	const filled = 8
	for i, ts := range s.Topics {
		if ts.Assignment != nil {
			continue
		}
		s.Topics[i].Assignment = make([][]int32, ts.Partitions)
		for p := range s.Topics[i].Assignment {
			for r := range ts.RF {
				s.Topics[i].Assignment[p] = append(s.Topics[i].Assignment[p], int32((i+p+r)%filled)+1)
			}
		}
	}
	return s
}

func place12Spec() Spec {
	s := smallSpec()
	s.BrokersPerMachine = 12
	// Enough partitions for each of the 36 brokers to lead some.
	s.Topics = append(s.Topics, TopicSpec{Name: "shipments", Partitions: 144, RF: 3, RateMsgsPerSec: 200, Messages: 40_000})
	return s
}
