package clusters

import (
	"context"
	"slices"
	"testing"

	"koncierge/internal/store"
)

func TestCourseReadsOnlyTheNewCaptures(t *testing.T) {
	var stored []store.Capture
	var asked [][2]int64
	read := func(_ context.Context, from, to int64, _ int) ([]store.Capture, error) {
		asked = append(asked, [2]int64{from, to})
		var out []store.Capture
		for _, c := range stored {
			if c.TS >= from && c.TS <= to {
				out = append(out, c)
			}
		}
		return out, nil
	}
	var m courseMemory
	get := func(from, to int64, running bool) int {
		caps, err := m.captures(context.Background(), read, from, to, running)
		if err != nil {
			t.Fatal(err)
		}
		return len(caps)
	}
	stored = []store.Capture{{TS: 10}, {TS: 20}}
	n1 := get(10, 25, true)
	stored = append(stored, store.Capture{TS: 30})
	n2 := get(10, 35, true)
	// A finished window is read once.
	n3, n4 := get(20, 30, false), get(20, 30, false)
	want := [][2]int64{{10, 25}, {21, 35}, {20, 30}}
	if n1 != 2 || n2 != 3 || n3 != 2 || n4 != 2 || !slices.Equal(asked, want) {
		t.Fatalf("got %d %d %d %d, read %v", n1, n2, n3, n4, asked)
	}
}
