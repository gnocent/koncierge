package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestLiftedSilenceStaysInThePast(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.UnixMilli(1000))
	st, err := Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.AddSilence(ctx, Silence{Cluster: "c", Until: 9000, Author: "me"})
	if err != nil {
		t.Fatal(err)
	}
	clk.Set(time.UnixMilli(3000))
	if err := st.LiftSilence(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Silences(ctx, "c", 3000); err != nil || len(got) != 0 {
		t.Errorf("still running: %+v %v", got, err)
	}
	for _, c := range []struct {
		clusters []string
		from, to int64
		n        int
	}{{[]string{"c"}, 2000, 5000, 1}, {nil, 0, 1001, 1}, {[]string{"c", "d"}, 2999, 3000, 1}, {[]string{"c"}, 3000, 5000, 0}, {[]string{"c"}, 0, 1000, 0}, {[]string{"d"}, 0, 5000, 0}} {
		got, err := st.SilencesBetween(ctx, c.clusters, c.from, c.to)
		if err != nil || len(got) != c.n || (c.n == 1 && got[0].Until != 3000) {
			t.Errorf("%+v: %+v %v", c, got, err)
		}
	}
}

func TestLiftingTwiceIsNotFound(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.UnixMilli(1000))
	st, err := Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.AddSilence(ctx, Silence{Cluster: "c", Until: 9000, Author: "me"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LiftSilence(ctx, id); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []int64{id, id + 1} {
		if err := st.LiftSilence(ctx, gone); !errors.Is(err, ErrNotFound) {
			t.Errorf("%d: %v", gone, err)
		}
	}
}
