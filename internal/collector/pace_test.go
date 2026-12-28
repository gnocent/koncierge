package collector

import (
	"math"
	"testing"
)

// batches is a counter of 20 msg/s that a writer adds to every period seconds, seen every 15 s over a full window, the first
// commit at offset seconds.
func batches(period, offset int64) []counter {
	w := make([]counter, lagWindow)
	for i := range w {
		t := int64(i) * 15
		w[i] = counter{t * 1000, 20 * period * ((t + offset) / period)}
	}
	return w
}

// The speed does not depend on the moment of the window at which a batch lands.
func TestCounterPaceOfBatchesIsExactInEveryPhase(t *testing.T) {
	for _, period := range []int64{5, 15, 60, 120} {
		for offset := int64(0); offset < period; offset += 15 {
			p := counterPace(batches(period, offset), 0)
			if !p.known || p.rough || math.Abs(p.rate-20) > 0.4 {
				t.Errorf("a commit every %d s from %d s: %+v, want 20 msg/s measured", period, offset, p)
			}
		}
	}
	// Five seconds is not a multiple of the samples: still the same speed.
	if p := counterPace(batches(5, 0), 0); math.Abs(p.rate-20) > 0.4 {
		t.Errorf("every 5 s: %v", p.rate)
	}
}

// A commit every 5 minutes moves once or twice in 6 minutes: with one step only, the speed is a rough one.
func TestCounterPaceOfAStepEvery300SecondsIsRoughOrExact(t *testing.T) {
	roughSeen := false
	for offset := int64(0); offset < 300; offset += 15 {
		p := counterPace(batches(300, offset), 0)
		switch {
		case !p.known:
			t.Errorf("offset %d: unknown", offset)
		case p.rough:
			roughSeen = true
		case math.Abs(p.rate-20) > 0.4:
			t.Errorf("offset %d: %v msg/s measured between two steps, want 20", offset, p.rate)
		}
	}
	if !roughSeen {
		t.Error("no phase of a commit every 5 minutes gave a rough speed")
	}
}

func TestCounterPaceStartsAfterAFall(t *testing.T) {
	w := []counter{{0, 1000}, {15_000, 1300}, {30_000, 1600}, {45_000, 100}, {60_000, 400}, {75_000, 700}}
	if p := counterPace(w, 0); !p.known || p.rough || math.Abs(p.rate-20) > 0.001 {
		t.Errorf("after the fall: %+v, want 20", p)
	}
	if p := counterPace(w[:4], 0); p.known {
		t.Errorf("a fall that is the last sample: %+v, want unknown", p)
	}
}

// After a fall the counter may stand still for long, then run again: the standstill is not in the speed of the restart.
func TestCounterPaceAfterAFallAStandstillAndARestart(t *testing.T) {
	w := []counter{{0, 5000}, {15_000, 5300}, {30_000, 0}, {45_000, 0}, {60_000, 0}, {75_000, 0}, {90_000, 300}, {105_000, 600}, {120_000, 900}}
	if p := counterPace(w, 0); !p.known || p.rough || math.Abs(p.rate-20) > 0.001 {
		t.Errorf("restart: %+v, want 20", p)
	}
	if p := counterPace(w[:6], 0); !p.known || p.rate != 0 {
		t.Errorf("standstill after the fall: %+v, want 0 measured", p)
	}
}

// A collection that stopped joins no two samples: the hole is not a speed.
func TestCounterPaceDoesNotJoinAcrossAHole(t *testing.T) {
	var w []counter
	for i := range 12 {
		w = append(w, counter{int64(i) * 15_000, int64(i) * 300})
	}
	hole := int64(2 * 3600 * 1000)
	for i := range 12 {
		w = append(w, counter{hole + int64(i)*15_000, 3600*20*2 + int64(i)*300})
	}
	if p := counterPace(w, 0); !p.known || math.Abs(p.rate-20) > 0.001 {
		t.Errorf("after the hole: %+v, want 20 from the samples that follow it", p)
	}
	if p := counterPace(w[:13], 0); p.known {
		t.Errorf("the first sample after the hole: %+v, want unknown", p)
	}
}

// Each action reads the cluster again: twelve readings in a few seconds do not make holes of the regular intervals around them.
func TestCounterPaceAfterABurstOfReadings(t *testing.T) {
	const every = 15_000
	at := func(ms int64) counter { return counter{ms, ms / 50} } // 20 msg/s
	var w []counter
	for i := range 12 {
		w = append(w, at(int64(i)*200))
	}
	for i := range 6 {
		w = append(w, at(int64(i+1)*every))
		if p := counterPace(w, every); !p.known || math.Abs(p.rate-20) > 0.001 {
			t.Errorf("%d regular readings after the burst: %+v, want 20", i+1, p)
		}
	}
	// A real hole stays one.
	if p := counterPace(append(w, at(3600*1000)), every); p.known {
		t.Errorf("the first reading after an hour without any: %+v, want unknown", p)
	}
}

func TestCounterPaceFlatAndShort(t *testing.T) {
	flat := []counter{{0, 7}, {15_000, 7}, {30_000, 7}}
	if p := counterPace(flat, 0); !p.known || p.rate != 0 || p.rough {
		t.Errorf("flat: %+v, want 0 measured", p)
	}
	for _, w := range [][]counter{nil, flat[:1]} {
		if p := counterPace(w, 0); p.known {
			t.Errorf("%d samples: %+v, want unknown", len(w), p)
		}
	}
}

// A counter that stops is not measured at its old speed until its last step leaves the window.
func TestCounterPaceOfACounterThatStops(t *testing.T) {
	w := batches(60, 0)
	last := w[len(w)-1]
	for i := 1; i <= 12; i++ { // 3 minutes of silence
		w = append(w, counter{last.at + int64(i)*15_000, last.v})
	}
	w = w[len(w)-lagWindow:]
	p := counterPace(w, 0)
	if !p.known || p.rate <= 0 || p.rate >= 15 {
		t.Errorf("3 minutes after the last of the commits of a minute: %+v, want a speed that falls well under 20", p)
	}
	// One period of silence is normal for a counter that moves by steps.
	w = batches(60, 0)
	if p := counterPace(w[:len(w)-3], 0); math.Abs(p.rate-20) > 0.4 {
		t.Errorf("silence of 45 s on steps of a minute: %v, want 20", p.rate)
	}
}
