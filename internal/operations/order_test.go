package operations

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

func TestOrder(t *testing.T) {
	unit := func(id, machine, rack string, broker int32) UnitDef {
		return UnitDef{ID: id, Kind: "broker", Brokers: []int32{broker}, Machine: machine, Rack: rack}
	}
	left := []UnitDef{
		unit("1", "m1", "a", 1), unit("2", "m2", "b", 2), unit("10", "m3", "b", 10),
		unit("5", "m4", "c", 5), unit("12", "m5", "c", 12), unit("3", "m6", "a", 3),
	}
	ids := func(u []UnitDef) []string {
		var out []string
		for _, d := range u {
			out = append(out, d.ID)
		}
		return out
	}
	// Broker 4 shares the machine of broker 12; the last one done is in rack b; broker 1 leads the quorum.
	done := []UnitDef{unit("4", "m5", "c", 4), unit("7", "m7", "b", 7)}
	for _, tc := range []struct {
		done []UnitDef
		q    *source.Quorum
		want []string
	}{
		{done, &source.Quorum{LeaderID: 1}, []string{"12", "2", "10", "3", "5", "1"}},
		{done, nil, []string{"12", "2", "10", "1", "3", "5"}},
		{nil, nil, []string{"1", "2", "3", "5", "10", "12"}},
	} {
		if got := ids(Order(left, tc.done, tc.q)); !slices.Equal(got, tc.want) {
			t.Errorf("done %v, quorum %v: %v, want %v", ids(tc.done), tc.q, got, tc.want)
		}
	}
	if left[0].ID != "1" || left[1].ID != "2" {
		t.Errorf("the units given are not changed: %v", ids(left))
	}
}
