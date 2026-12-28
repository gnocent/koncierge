package clusters

import (
	"fmt"
	"math"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
)

type curveOut struct {
	Speed  bool         `json:"speed"`
	Points []CurvePoint `json:"points"`
}

// The last point of a speed is that of a slice that is not over: its measure is the last one taken in it, a few
// cycles perhaps. Over the 300 s of a whole slice it showed a fraction of the speed (30 msg/s for 60 msg/s at the
// middle of the slice), and the header of the curve gave that number as the current one.
func TestTheSliceInProgressOfASpeedIsDividedByTheTimeItHasLasted(t *testing.T) {
	r := newRig(t)
	r.run(4*20 + 10) // 150 s into the slice that began at 12:20, the last capture at 135 s
	slice := t0.Add(20 * time.Minute).Unix()
	var out curveOut
	path := fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=clickstream&from=%d&to=%d", collector.KindTopicEnd, t0.UnixMilli(), r.clk.Now().UnixMilli())
	if status := r.get(path, &out); status != 200 || len(out.Points) < 3 {
		t.Fatalf("%d %+v", status, out)
	}
	last := out.Points[len(out.Points)-1]
	if last.T != slice || math.Abs(last.V-60) > 6 {
		t.Errorf("the slice in progress, 150 s old, shows %+v, want 60 msg/s at %d", last, slice)
	}
	for _, p := range out.Points {
		if math.Abs(p.V-60) > 6 {
			t.Errorf("clickstream produces 60 msg/s, not %v at %d", p.V, p.T)
		}
	}
}

// Under a minute, the speed of the slice in progress rests on a few measures: the point is not drawn.
func TestTheSliceInProgressUnderAMinuteIsNotDrawn(t *testing.T) {
	r := newRig(t)
	r.run(4*20 + 3) // 45 s into the slice, the last capture at 30 s
	slice := t0.Add(20 * time.Minute).Unix()
	var out curveOut
	path := fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=clickstream&from=%d&to=%d", collector.KindTopicEnd, t0.UnixMilli(), r.clk.Now().UnixMilli())
	if status := r.get(path, &out); status != 200 || len(out.Points) < 3 {
		t.Fatalf("%d %+v", status, out)
	}
	if last := out.Points[len(out.Points)-1]; last.T >= slice {
		t.Errorf("the slice in progress, 45 s old, is drawn: %+v", last)
	}
}

// A date that is past reads finished slices only (frozenEnd), and the slice in progress of a speed read at a
// whole slice is not cut: the rule is for the latest reading.
func TestAFinishedSliceKeepsItsSpeedAtADate(t *testing.T) {
	r := newRig(t)
	r.run(4*20 + 10)
	var out curveOut
	at := t0.Add(15 * time.Minute)
	path := fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=clickstream&from=%d&to=%d&at=%d", collector.KindTopicEnd, t0.UnixMilli(), at.UnixMilli(), at.UnixMilli())
	if status := r.get(path, &out); status != 200 || len(out.Points) < 2 {
		t.Fatalf("%d %+v", status, out)
	}
	if last := out.Points[len(out.Points)-1]; math.Abs(last.V-60) > 6 {
		t.Errorf("at a past date: %+v", last)
	}
}

// A slice of the ends of a partition (a minute over the last hours, a cycle within the fine retention) holds the
// first sample of its minute and no other: the slice in progress is read as whole as the ones before it, the rule of
// the slices of 5 minutes (the last measure taken in it) is not needed there.
func TestTheMinuteInProgressOfAPartitionIsAsWholeAsTheOthers(t *testing.T) {
	r := newRig(t)
	r.run(4*60*4 + 2) // four hours and 30 s: the minute in progress holds two cycles, one of them sampled
	now := r.clk.Now()
	minute := series.SpanStart(now.Unix(), int64(collector.StepCoarse))
	var out curveOut
	path := fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=clickstream/0&from=%d&to=%d", collector.KindEnd, now.Add(-4*time.Hour).UnixMilli(), now.UnixMilli())
	if status := r.get(path, &out); status != 200 || len(out.Points) < 10 {
		t.Fatalf("%d %d points", status, len(out.Points))
	}
	last, before := out.Points[len(out.Points)-1], out.Points[len(out.Points)-2]
	if last.T != minute || math.Abs(last.V-before.V) > 0.25*before.V {
		t.Errorf("last %+v, before %+v, the minute in progress began at %d", last, before, minute)
	}
}

// The counters estimated for a broker are written with the captures that date them: the speed of the slice in progress is
// that of the finished ones, taken in as given out, whatever its age.
func TestTheSliceInProgressOfAnEstimatedCounterShowsTheSpeedOfTheOthers(t *testing.T) {
	for _, cycles := range []int{5, 10, 19} {
		r := newRig(t)
		r.run(4*20 + cycles)
		slice := t0.Add(20 * time.Minute).Unix()
		for _, name := range []string{"messages_in", "messages_out", "bytes_in", "bytes_out"} {
			var open, before float64
			for b := 1; b <= 12; b++ {
				var out curveOut
				path := fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=%d%%7C%s&from=%d&to=%d", collector.KindBrokerEst, b, name, t0.UnixMilli(), r.clk.Now().UnixMilli())
				if status := r.get(path, &out); status != 200 || len(out.Points) < 4 {
					t.Fatalf("%d %+v", status, out)
				}
				last := out.Points[len(out.Points)-1]
				if last.T != slice {
					t.Fatalf("%s of broker %d: the slice in progress is missing: %+v", name, b, last)
				}
				open += last.V
				before += out.Points[len(out.Points)-2].V
			}
			if before <= 0 || math.Abs(open-before) > 0.04*before {
				t.Errorf("%s, %d cycles into the slice: %g in progress, %g before", name, cycles, open, before)
			}
		}
	}
}
