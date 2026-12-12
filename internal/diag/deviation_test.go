package diag

import "testing"

// The examples are the ones the page of the spread of the overview is tested with (same figures, same gaps).
func TestDeviation(t *testing.T) {
	cases := []struct {
		name string
		in   []BrokerReading
		mean *float64
		gaps map[int32]*float64
	}{
		{"three brokers", []BrokerReading{{1, true, fp(10)}, {2, true, fp(20)}, {3, true, fp(30)}}, fp(20),
			map[int32]*float64{1: fp(-0.5), 2: fp(0), 3: fp(0.5)}},
		{"a lost broker is out of the mean and has no gap", []BrokerReading{{1, true, fp(10)}, {2, true, fp(30)}, {3, false, fp(1000)}}, fp(20),
			map[int32]*float64{1: fp(-0.5), 2: fp(0.5), 3: nil}},
		{"no figure is not zero", []BrokerReading{{1, true, fp(10)}, {2, true, nil}, {3, true, fp(30)}}, fp(20),
			map[int32]*float64{1: fp(-0.5), 2: nil, 3: fp(0.5)}},
		{"one broker: no gap", []BrokerReading{{1, true, fp(10)}}, fp(10), map[int32]*float64{1: nil}},
		{"a mean of zero: the values alone", []BrokerReading{{1, true, fp(0)}, {2, true, fp(0)}}, fp(0), map[int32]*float64{1: nil, 2: nil}},
		{"nobody", []BrokerReading{{1, false, nil}}, nil, map[int32]*float64{1: nil}},
	}
	for _, c := range cases {
		got := Deviation(c.in)
		if (got.Mean == nil) != (c.mean == nil) || (c.mean != nil && *got.Mean != *c.mean) {
			t.Errorf("%s: mean %v, want %v", c.name, got.Mean, c.mean)
		}
		for _, b := range got.Brokers {
			w := c.gaps[b.ID]
			if (b.Gap == nil) != (w == nil) || (w != nil && *b.Gap != *w) {
				t.Errorf("%s: broker %d gap %v, want %v", c.name, b.ID, b.Gap, w)
			}
		}
	}
}

func TestByGapPutsTheWidestFirstAndTheWithoutLast(t *testing.T) {
	s := Deviation([]BrokerReading{{1, true, fp(0)}, {2, true, fp(50)}, {3, false, nil}, {4, true, fp(25)}, {5, true, fp(25)}})
	ByGap(s.Brokers)
	var ids []int32
	for _, b := range s.Brokers {
		ids = append(ids, b.ID)
	}
	// mean 25: broker 1 -100 %, 2 +100 % (ties by id), 4 and 5 at 0, 3 without gap
	want := []int32{1, 2, 4, 5, 3}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("order %v, want %v", ids, want)
		}
	}
}
