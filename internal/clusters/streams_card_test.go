package clusters

import (
	"testing"

	"koncierge/internal/streams"
)

func TestStreamCardExtraOfCarriesTheHourOfThePassAndBoundsTheReturn(t *testing.T) {
	app := &streams.Application{Name: "a"}
	rep := &streamsReport{Apps: map[string]*streamsAppReport{"a": {
		LagHour:   []int64{11, 22, 33},
		Estimates: []streamEstimateView{{Known: true, MinMs: 10, MaxMs: 30}, {Known: false, MinMs: 1, MaxMs: 99}, {Known: true, MinMs: 5, MaxMs: 20}},
	}}}
	hour, back := streamCardExtraOf(rep, app)
	if len(hour) != 3 || hour[0] != 11 || hour[2] != 33 {
		t.Fatalf("hour: %v", hour)
	}
	if back == nil || back.LoMs != 5 || back.HiMs != 30 {
		t.Fatalf("back: %+v", back)
	}
	rep.Apps["a"] = &streamsAppReport{LagHour: []int64{7}, Estimates: []streamEstimateView{{Known: false}}}
	if hour, back = streamCardExtraOf(rep, app); hour != nil || back != nil {
		t.Fatalf("unknown: %v %+v", hour, back)
	}
	if hour, back = streamCardExtraOf(rep, &streams.Application{Name: "b"}); hour != nil || back != nil {
		t.Fatalf("no report: %v %+v", hour, back)
	}
}
