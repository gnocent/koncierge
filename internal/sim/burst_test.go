package sim

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func burstCluster(t *testing.T, b *Burst) (*Cluster, *clock.Manual) {
	t.Helper()
	clk := clock.NewManual(t0)
	spec, err := Preset("small")
	if err != nil {
		t.Fatal(err)
	}
	spec.Topics = []TopicSpec{{Name: "t", Partitions: 2, RateMsgsPerSec: 20, Burst: b}}
	spec.Groups = nil
	return NewSpec(spec, clk), clk
}

func endOf(t *testing.T, c *Cluster) int64 {
	t.Helper()
	var sum int64
	for _, e := range sample(t, c).End["t"] {
		sum += e
	}
	return sum
}

// A burst topic writes its messages in the first minute of each period and nothing in the
// silence, and keeps its mean rate.
func TestBurstShapeAndMeanRate(t *testing.T) {
	c, clk := burstCluster(t, &Burst{Every: 10 * time.Minute, Lasts: time.Minute})
	// The topic is 24 h old, a whole number of periods: at t0 a burst starts.
	last, grew := endOf(t, c), 0
	var ends []int64
	for range 60 * 60 {
		clk.Advance(time.Second)
		e := endOf(t, c)
		if e < last {
			t.Fatalf("the end went back: %d then %d", last, e)
		}
		if e > last {
			grew++
		}
		last = e
		ends = append(ends, e)
	}
	// Six periods of 10 minutes, each growing over a minute and quiet for nine.
	if grew < 6*55 || grew > 6*61 {
		t.Errorf("the end grew in %d seconds of 3600", grew)
	}
	if got, want := float64(ends[len(ends)-1]-ends[0]), 20.0*3600; math.Abs(got-want) > 0.01*want {
		t.Errorf("%v messages in an hour, the rate says %v", got, want)
	}
	if ends[8*60] != ends[5*60] {
		t.Errorf("not silent between bursts: %d then %d", ends[5*60], ends[8*60])
	}
}

// StopAfter ends the production for good.
func TestBurstStopsAfter(t *testing.T) {
	c, clk := burstCluster(t, &Burst{Every: time.Minute, Lasts: time.Minute, StopAfter: 24*time.Hour + 5*time.Minute})
	clk.Advance(10 * time.Minute)
	at10 := endOf(t, c)
	clk.Advance(time.Hour)
	if got := endOf(t, c); got != at10 {
		t.Errorf("the production went on after its stop: %d then %d", at10, got)
	}
}

// Without a Burst the production is the smooth one, as before.
func TestNoBurstIsSmooth(t *testing.T) {
	c, clk := burstCluster(t, nil)
	a := endOf(t, c)
	clk.Advance(time.Second)
	b := endOf(t, c)
	clk.Advance(time.Second)
	if d1, d2 := b-a, endOf(t, c)-b; d1 < 15 || d2 < 15 {
		t.Errorf("a smooth production writes at each second: %d and %d", d1, d2)
	}
}
