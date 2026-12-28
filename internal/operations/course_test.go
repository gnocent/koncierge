package operations

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"koncierge/internal/store"
)

func TestCourse(t *testing.T) {
	cap := func(ts int64, under int) store.Capture { return store.Capture{TS: ts, UnderReplicated: under} }

	// The worst of each column; a column with no capture has no point.
	got := CourseOf(CourseInput{From: 0, To: 2399, EveryMs: 5, Captures: []store.Capture{
		{TS: 0, UnderReplicated: 3}, {TS: 5, UnderReplicated: 9, UnderMinISR: 2}, {TS: 9, Offline: 1}, {TS: 2399}}})
	must(t, got.StepMs == 10 && *got.Most == 9 && *got.Before == 3, "%+v", got)
	must(t, reflect.DeepEqual(got.Points, [][4]int64{{0, 9, 2, 1}, {2390, 0, 0, 0}}), "%v", got.Points)
	must(t, reflect.DeepEqual(got.Gaps, [][2]int64{{9, 2399}}), "%v", got.Gaps)

	// A failed capture is a hole, not a zero, even between two close ones.
	failed := cap(15, 0)
	failed.Status = store.CaptureFailed
	got = CourseOf(CourseInput{From: 10, To: 20, EveryMs: 5, Captures: []store.Capture{cap(10, 4), failed, cap(20, 4)}})
	must(t, reflect.DeepEqual(got.Points, [][4]int64{{10, 4, 0, 0}, {20, 4, 0, 0}}), "%v", got.Points)
	must(t, reflect.DeepEqual(got.Gaps, [][2]int64{{10, 20}}), "%v", got.Gaps)

	// Nothing measured: the most is not known, not zero.
	got = CourseOf(CourseInput{From: 10, To: 20, EveryMs: 5, Captures: []store.Capture{failed}})
	raw, _ := json.Marshal(got)
	must(t, !strings.Contains(string(raw), `"most"`), "%s", raw)

	// Leaders not seen led again: the step holds, and the last point is what was measured.
	away := 7
	got = CourseOf(CourseInput{From: 0, To: 100, EveryMs: 50, Away: &away, Captures: []store.Capture{cap(0, 0), cap(90, 0)},
		Stops: []LeaderStop{{Down: 10, LedAt: 30, Leaders: 5}, {Down: 40, Leaders: 8}, {}}})
	must(t, reflect.DeepEqual(got.Lead, [][2]int64{{0, 0}, {10, 5}, {30, 0}, {40, 8}, {90, 7}}), "%v", got.Lead)

	must(t, CourseOf(CourseInput{From: 100, To: 200, EveryMs: 5, Captures: []store.Capture{cap(50, 1)}}) == nil, "an empty window has no course")
}

// Twelve hours of captures, one every five seconds.
func BenchmarkCourse(b *testing.B) {
	caps := make([]store.Capture, 8640)
	for i := range caps {
		caps[i] = store.Capture{TS: int64(i) * 5000, UnderReplicated: i % 17}
	}
	for b.Loop() {
		CourseOf(CourseInput{Captures: caps, From: 0, To: 8640 * 5000, EveryMs: 5000})
	}
}
