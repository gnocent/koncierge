package moves

import (
	"testing"
	"time"

	"koncierge/internal/store"
)

var etaNow = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

// readings makes one reading every 30 s ending at etaNow, the copied bytes growing by perStep, 2 brokers receiving.
func readings(n int, perStep int64) []store.MoveSample {
	out := make([]store.MoveSample, n)
	for i := range out {
		out[i] = store.MoveSample{At: etaNow.Add(-time.Duration(n-1-i) * 30 * time.Second).UnixMilli(), Copied: int64(i) * perStep, Running: true, Receivers: 2, Rate: 1 << 20}
	}
	return out
}

func inSeconds(ms int64) float64 { return float64(ms-etaNow.UnixMilli()) / 1000 }

func TestETASteadySpeed(t *testing.T) {
	// 3,000 bytes every 30 s: 100 B/s in all, 50 B/s for each of the two brokers; 10,000 left: 100 s.
	e := Estimate(ETAInput{Samples: readings(40, 3000), LeftBytes: 10_000, LeftParts: 5, BytesKnown: true, Now: etaNow})
	if e.State != ETARunning || e.Rate < 99.9 || e.Rate > 100.1 || e.RatePerReceiver < 49.9 || e.RatePerReceiver > 50.1 || e.Receivers != 2 {
		t.Fatalf("%+v", e)
	}
	if got := inSeconds(e.EndMs); got < 99 || got > 101 {
		t.Errorf("end in %v s", got)
	}
	if e.EndLowMs != e.EndMs || e.EndHighMs != e.EndMs {
		t.Errorf("a regular speed has no range: %+v", e)
	}
	// The window is 15 minutes of running, not the whole job.
	if e.WindowS < 900 || e.WindowS > 960 {
		t.Errorf("window %d s", e.WindowS)
	}
}

func TestETAWindowIsTheLastFifteenMinutes(t *testing.T) {
	s := readings(120, 3000) // one hour; the first 45 minutes were ten times faster
	for i := 1; i < 90; i++ {
		s[i].Copied = s[i-1].Copied + 30_000
	}
	for i := 90; i < 120; i++ {
		s[i].Copied = s[i-1].Copied + 3000
	}
	e := Estimate(ETAInput{Samples: s, LeftBytes: 100_000, BytesKnown: true, Now: etaNow})
	if e.Rate < 99 || e.Rate > 101 {
		t.Errorf("rate %v, want the 100 B/s of the last 15 minutes", e.Rate)
	}
	// The range takes the slices of the last hour: the fast ones too.
	if !(e.EndLowMs < e.EndMs && e.EndMs <= e.EndHighMs) {
		t.Errorf("no range: %+v", e)
	}
}

// A pause in the window is left out: neither its time nor what was copied while it lasted.
func TestETAPauseInTheWindowIsLeftOut(t *testing.T) {
	s := readings(60, 3000)
	for i := 20; i < 40; i++ {
		s[i].Running = false
	}
	// Kafka went on during the pause: a jump that the running speed must not take.
	for i := 40; i < 60; i++ {
		s[i].Copied += 500_000
	}
	e := Estimate(ETAInput{Samples: s, LeftBytes: 10_000, BytesKnown: true, Now: etaNow})
	if e.State != ETARunning || e.Rate < 99 || e.Rate > 101 {
		t.Errorf("%+v", e)
	}
}

func TestETAPausedSuspendsTheEnd(t *testing.T) {
	s := readings(40, 3000)
	s[39].Running = false
	if e := Estimate(ETAInput{Samples: s, LeftBytes: 10_000, BytesKnown: true, Now: etaNow}); e.State != ETAPaused || e.EndMs != 0 {
		t.Errorf("last reading paused: %+v", e)
	}
	// Paused since the last reading: the job knows it, the readings do not yet.
	if e := Estimate(ETAInput{Samples: readings(40, 3000), LeftBytes: 10_000, Paused: true, BytesKnown: true, Now: etaNow}); e.State != ETAPaused || e.EndMs != 0 {
		t.Errorf("paused now: %+v", e)
	}
}

func TestETAStalled(t *testing.T) {
	e := Estimate(ETAInput{Samples: readings(40, 0), LeftBytes: 10_000, LeftParts: 3, BytesKnown: true, Now: etaNow})
	if e.State != ETAStalled || e.EndMs != 0 {
		t.Errorf("nothing copied for 20 minutes: %+v", e)
	}
	// Nothing yet, but not for 15 minutes: too early to say.
	if e := Estimate(ETAInput{Samples: readings(10, 0), LeftBytes: 10_000, BytesKnown: true, Now: etaNow}); e.State != ETAMeasuring {
		t.Errorf("five minutes of nothing: %+v", e)
	}
}

func TestETAFewerThanThreeReadings(t *testing.T) {
	for _, n := range []int{0, 1, 2} {
		if e := Estimate(ETAInput{Samples: readings(n, 3000), LeftBytes: 10_000, BytesKnown: true, Now: etaNow}); e.State != ETAMeasuring || e.EndMs != 0 {
			t.Errorf("%d readings: %+v", n, e)
		}
	}
	if e := Estimate(ETAInput{Samples: readings(3, 3000), LeftBytes: 10_000, BytesKnown: true, Now: etaNow}); e.State != ETARunning || e.EndMs == 0 {
		t.Errorf("3 readings: %+v", e)
	}
}

// Empty partitions are left to move: no bytes to divide, the pace of the lots does.
func TestETAEmptyPartitionsLeft(t *testing.T) {
	e := Estimate(ETAInput{Samples: readings(10, 3000), LeftBytes: 0, LeftParts: 400, BytesKnown: true, Now: etaNow})
	if e.State != ETARunning || e.EndMs == 0 {
		t.Fatalf("%+v", e)
	}
	// 400 partitions, 5 at a time on one broker at worst: 80 lots of 5 s; on two brokers, 40.
	if got := inSeconds(e.EndMs); got != 400 {
		t.Errorf("end in %v s", got)
	}
	if got := inSeconds(e.EndLowMs); got != 200 {
		t.Errorf("low end in %v s", got)
	}
	if e := Estimate(ETAInput{Samples: readings(10, 3000), LeftBytes: 0, LeftParts: 0, BytesKnown: true, Now: etaNow}); e.EndMs != etaNow.UnixMilli() {
		t.Errorf("nothing left: %+v", e)
	}
}

// With no size read, only the partitions that are done show: the end follows them, and is said so.
func TestETABytesUnknown(t *testing.T) {
	s := readings(40, 0)
	for i := range s {
		s[i].Copied = int64(i/10) * 1000 // a partition of 1,000 bytes done every 5 minutes
	}
	e := Estimate(ETAInput{Samples: s, LeftBytes: 5000, LeftParts: 5, BytesKnown: false, Now: etaNow})
	if e.State != ETABytesUnknown || e.EndMs == 0 {
		t.Errorf("%+v", e)
	}
	// Nothing done yet and no size: no end.
	if e := Estimate(ETAInput{Samples: readings(40, 0), LeftBytes: 5000, LeftParts: 5, BytesKnown: false, Now: etaNow}); e.State != ETABytesUnknown || e.EndMs != 0 {
		t.Errorf("nothing done: %+v", e)
	}
}

func TestETAAbsurdEndIsBounded(t *testing.T) {
	e := Estimate(ETAInput{Samples: readings(40, 1), LeftBytes: 1 << 60, BytesKnown: true, Now: etaNow})
	if e.EndMs <= etaNow.UnixMilli() || inSeconds(e.EndMs) > etaFarthest.Seconds()+1 {
		t.Errorf("%+v", e)
	}
}

// A reading of the sizes that fails for 90 minutes leaves the last speed, old: no end is told from it, however the clock goes.
func TestETAInterruptedWhenNoSizesAreReadAnymore(t *testing.T) {
	s := readings(40, 3000)
	in := ETAInput{Samples: s, LeftBytes: 10_000, LeftParts: 5, BytesKnown: true, SizesEvery: 30 * time.Second, Now: etaNow}
	if e := Estimate(in); e.State != ETARunning || e.EndMs == 0 {
		t.Fatalf("read as it should: %+v", e)
	}
	// Three intervals are allowed; a bit more is a silence.
	in.Now = etaNow.Add(90 * time.Second)
	if e := Estimate(in); e.State != ETARunning {
		t.Errorf("three intervals: %+v", e)
	}
	var ends []int64
	for _, silence := range []time.Duration{2 * time.Minute, 10 * time.Minute, 90 * time.Minute} {
		in.Now = etaNow.Add(silence)
		e := Estimate(in)
		if e.State != ETAInterrupted || e.EndMs != 0 || e.EndLowMs != 0 || e.EndHighMs != 0 || e.Rate != 0 || e.RatePerReceiver != 0 {
			t.Errorf("%v of silence: %+v", silence, e)
		}
		if e.SizesAt != etaNow.UnixMilli() {
			t.Errorf("the date of the last reading is %d, want %d", e.SizesAt, etaNow.UnixMilli())
		}
		ends = append(ends, e.EndMs)
	}
	if ends[0] != ends[2] {
		t.Errorf("an end that slides: %v", ends)
	}
	// A pause is a pause, whatever the silence.
	in.Paused = true
	if e := Estimate(in); e.State != ETAPaused {
		t.Errorf("paused: %+v", e)
	}
	// Without the interval of the readings, no silence is told.
	in.Paused, in.SizesEvery = false, 0
	if e := Estimate(in); e.State != ETARunning {
		t.Errorf("no interval known: %+v", e)
	}
}

// A receiver that the collection has set aside has its sizes kept, flat: not a speed of zero, and what follows when it is back
// (the whole catch-up in one reading) is not a speed either.
func TestETAPartialWhileAReceiverIsMuted(t *testing.T) {
	s := readings(60, 3000)
	for i := 30; i < 40; i++ { // broker 7 silent: its sizes are kept, only the other broker's copy shows
		s[i].Muted = 1
		s[i].Copied = s[i-1].Copied + 1500
	}
	// Back: the readings after the silence carry what was missed in one step, 600,000 bytes.
	for i := 40; i < 60; i++ {
		s[i].Copied = s[39].Copied + 600_000 + int64(i-40)*3000
	}
	now := ETAInput{Samples: s[:40], LeftBytes: 10_000, BytesKnown: true, SizesEvery: 30 * time.Second, Muted: []int32{7}, Now: time.UnixMilli(s[39].At)}
	e := Estimate(now)
	if e.State != ETAPartial || len(e.Muted) != 1 || e.Muted[0] != 7 || e.EndMs != 0 || e.Rate != 0 {
		t.Errorf("a receiver is muted: %+v", e)
	}
	// Not "stalled", even when the readings of the muted stretch copy nothing.
	flat := readings(60, 3000)
	for i := 30; i < 60; i++ {
		flat[i].Muted, flat[i].Copied = 1, flat[29].Copied
	}
	if e := Estimate(ETAInput{Samples: flat, LeftBytes: 10_000, BytesKnown: true, Muted: []int32{7}, Now: etaNow}); e.State != ETAPartial {
		t.Errorf("flat but muted: %+v", e)
	}
	// Back, one minute later: the catch-up is left out of the speed and of the range.
	back := Estimate(ETAInput{Samples: s[:42], LeftBytes: 10_000, BytesKnown: true, SizesEvery: 30 * time.Second, Now: time.UnixMilli(s[41].At)})
	if back.State == ETAPartial || back.Rate > 1000 {
		t.Errorf("the catch-up pulls the speed: %+v", back)
	}
	full := Estimate(ETAInput{Samples: s, LeftBytes: 10_000, BytesKnown: true, SizesEvery: 30 * time.Second, Now: etaNow})
	if full.State != ETARunning || full.Rate < 99 || full.Rate > 101 {
		t.Errorf("a quarter of an hour after the return: %+v", full)
	}
	if full.EndLowMs != full.EndMs || full.EndHighMs != full.EndMs {
		t.Errorf("the catch-up stretches the range: %+v", full)
	}
}

// The speed of each receiving broker over the slices of the last hour gives the range that the band says (« sur la dernière heure »),
// and a speed that never varies says none.
func TestETAHourRangeForEachReceiver(t *testing.T) {
	s := readings(120, 3000) // one hour, 2 receivers: 50 B/s each
	for i := 60; i < 120; i++ {
		s[i].Copied = s[i-1].Copied + 4000 // the last half hour faster: about 66 B/s each
	}
	e := Estimate(ETAInput{Samples: s, LeftBytes: 100_000, BytesKnown: true, Now: etaNow})
	if e.HourLow < 49 || e.HourLow > 51 || e.HourHigh < 65 || e.HourHigh > 68 {
		t.Errorf("range of the hour %v to %v", e.HourLow, e.HourHigh)
	}
	if e := Estimate(ETAInput{Samples: readings(120, 3000), LeftBytes: 100_000, BytesKnown: true, Now: etaNow}); e.HourLow != 0 || e.HourHigh != 0 {
		t.Errorf("a steady speed has no range: %v %v", e.HourLow, e.HourHigh)
	}
}
