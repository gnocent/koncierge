package store

import (
	"fmt"
	"testing"
)

// A kind is read the same whether its series ids are nearly consecutive (indexed by id) or far
// apart (a map): the blocks of its series come, those of the series between them do not.
func TestAKindIsReadWithDenseAndSparseIDs(t *testing.T) {
	e := newHEnv(t)
	start := hist0.Unix()
	put := func(kind, key string, data byte) {
		t.Helper()
		if err := e.h.PutSeries(e.ctx, kind, []SeriesBlock{{Key: key, Start: start, Step: 300, Data: []byte{data}}}); err != nil {
			t.Fatal(err)
		}
	}
	// dense: three ids in a row, a hole of one id (a series of another kind), then one more.
	put("dense", "d1", 1)
	put("dense", "d2", 2)
	put("dense", "d3", 3)
	put("other", "x", 90)
	put("dense", "d4", 4)
	// sparse: two ids with fifty series of another kind between them.
	put("sparse", "s1", 11)
	for i := range 50 {
		put("other", fmt.Sprintf("o%02d", i), 100)
	}
	put("sparse", "s2", 12)
	for _, c := range []struct {
		kind string
		want []string
	}{
		{"dense", []string{"d1=1", "d2=2", "d3=3", "d4=4"}},
		{"sparse", []string{"s1=11", "s2=12"}},
	} {
		var got []string
		if err := e.h.EachSeriesBlock(e.ctx, c.kind, 300, start, start+60, func(b SeriesBlock) error {
			got = append(got, fmt.Sprintf("%s=%d", b.Key, b.Data[0]))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %v, want %v", c.kind, got, c.want)
		}
	}
}
