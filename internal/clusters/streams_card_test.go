package clusters

import (
	"testing"

	"koncierge/internal/streams"
)

func TestStreamCardBackOfBoundsTheReturn(t *testing.T) {
	app := &streams.Application{Name: "a"}
	rep := &streamsReport{Apps: map[string]*streamsAppReport{"a": {
		Estimates: []streamEstimateView{{Known: true, MinMs: 10, MaxMs: 30}, {Known: false, MinMs: 1, MaxMs: 99}, {Known: true, MinMs: 5, MaxMs: 20}},
	}}}
	if back := streamCardBackOf(rep, app); back == nil || back.LoMs != 5 || back.HiMs != 30 {
		t.Fatalf("back: %+v", back)
	}
	rep.Apps["a"] = &streamsAppReport{Estimates: []streamEstimateView{{Known: false}}}
	if back := streamCardBackOf(rep, app); back != nil {
		t.Fatalf("unknown: %+v", back)
	}
	if back := streamCardBackOf(rep, &streams.Application{Name: "b"}); back != nil {
		t.Fatalf("no report: %+v", back)
	}
}
