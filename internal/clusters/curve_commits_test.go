package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// The curve of the commits of a group (v9, point 5): the series of the commits that the stream of
// __consumer_offsets read in each slice of 30 s, with the band of the time. The simulator plays the stream:
// the group billing commits to the 6 partitions of orders every 5 s, so 36 commits in a slice of 30 s,
// and analytics is stopped.

// slices takes n boundaries of 30 s, as the loop of the collector does.
func (r *rig) slices(n int) {
	for range n {
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
		r.c.coll.CollectCommits(r.ctx)
		r.clk.Advance(30 * time.Second)
	}
}

type commitsCurve struct {
	Speed  bool         `json:"speed"`
	Points []CurvePoint `json:"points"`
}

func (r *rig) commitsCurve(key string, from, to time.Time) (commitsCurve, int) {
	var out commitsCurve
	status := r.get(fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=%s&from=%d&to=%d", collector.KindGroupCommits, key, from.UnixMilli(), to.UnixMilli()), &out)
	return out, status
}

func TestCurveOfTheCommitsOfAGroupIsAPointEvery30Seconds(t *testing.T) {
	r := rigWith(t, streamYAML)
	r.slices(16)
	now := r.clk.Now()
	// Within the coarse retention (72 h): one point per slice, its count of commits, no speed.
	out, status := r.commitsCurve("billing", now.Add(-time.Hour), now)
	if status != 200 || out.Speed || len(out.Points) < 14 {
		t.Fatalf("billing: %d %+v", status, out)
	}
	for i, p := range out.Points {
		if p.V != 36 {
			t.Errorf("point %d: %v commits, want 36 (6 partitions, a round every 5 s)", i, p.V)
		}
		if i > 0 && p.T-out.Points[i-1].T != 30 {
			t.Errorf("point %d is %d s after the one before, want 30", i, p.T-out.Points[i-1].T)
		}
	}
	// A group that does not commit while the stream is live reads zero, not nothing.
	out, _ = r.commitsCurve("analytics", now.Add(-time.Hour), now)
	if len(out.Points) < 14 {
		t.Fatalf("analytics: %+v", out)
	}
	for _, p := range out.Points {
		if p.V != 0 {
			t.Errorf("a stopped group: %v", p)
		}
	}
	// The bands of 6 and 24 hours are at 30 s too, whatever the length of the window: a point per slice.
	for _, window := range []time.Duration{6 * time.Hour, 24 * time.Hour, 71 * time.Hour} {
		out, status = r.commitsCurve("billing", now.Add(-window), now)
		if status != 200 || len(out.Points) < 14 {
			t.Fatalf("%s: %d %+v", window, status, out)
		}
		for i, p := range out.Points {
			if p.V != 36 {
				t.Errorf("%s, point %d: %v commits, want 36", window, i, p.V)
			}
			if i > 0 && p.T-out.Points[i-1].T != 30 {
				t.Errorf("%s, point %d is %d s after the one before, want 30", window, i, p.T-out.Points[i-1].T)
			}
		}
	}
	// Beyond the coarse retention (7 days, or a window that begins 73 h ago): the mean of each five minutes,
	// in the same unit (commits per 30 s), not a hole.
	for _, window := range []time.Duration{73 * time.Hour, 7 * 24 * time.Hour} {
		out, status = r.commitsCurve("billing", now.Add(-window), now)
		if status != 200 || len(out.Points) < 2 || len(out.Points) > 4 {
			t.Fatalf("%s: %d %+v, want the two or three slots of five minutes of the 8 minutes read", window, status, out)
		}
		for i, p := range out.Points {
			if p.V < 35.9 || p.V > 36.1 {
				t.Errorf("%s, mean over five minutes: %v, want 36 per slice of 30 s", window, p)
			}
			if p.T%300 != 0 || i > 0 && p.T-out.Points[i-1].T != 300 {
				t.Errorf("%s, point %d at %d: not a slot of five minutes", window, i, p.T)
			}
		}
	}
}

// Without a stream the curve of the commits has no point, and it says so as an empty curve: the page says why.
func TestCurveOfTheCommitsWithoutAStreamIsEmpty(t *testing.T) {
	r := newRig(t)
	r.slices(8)
	now := r.clk.Now()
	out, status := r.commitsCurve("billing", now.Add(-time.Hour), now)
	if status != 200 || len(out.Points) != 0 {
		t.Errorf("%d %+v", status, out)
	}
}
