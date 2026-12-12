package clusters

import "testing"

func TestWhatHasNotEndedByTheEndOfTheWindowIsOngoing(t *testing.T) {
	for _, c := range []struct {
		end, to int64
		want    bool
	}{{0, 100, true}, {150, 100, true}, {100, 100, false}, {60, 100, false}} {
		if got := goesOn(c.end, c.to); got != c.want {
			t.Errorf("goesOn(%d, %d) = %v, want %v", c.end, c.to, got, c.want)
		}
	}
}
