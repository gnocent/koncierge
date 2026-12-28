package collector

import (
	"context"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// feedLag adds a reading to a track as trackShare does: a window of lagWindow, then the verdict.
func feedLag(tr *lagTrack, lag int64) {
	if len(tr.lags) == lagWindow {
		tr.lags = tr.lags[1:]
	}
	tr.lags = append(tr.lags, lag)
	tr.slow = tr.judge()
}

// stopAndCatchUp feeds a lag that is flat, rises by `rise` per reading for `stopped` readings (the group is stopped), then
// falls by `fall` per reading, and gives the verdict after each reading.
func stopAndCatchUp(flat, stopped int, rise, fall int64, catchUp int) (verdicts []bool) {
	tr := &lagTrack{}
	lag := int64(500)
	for i := 0; i < flat; i++ {
		feedLag(tr, lag)
	}
	for i := 0; i < stopped; i++ {
		lag += rise
		feedLag(tr, lag)
		verdicts = append(verdicts, tr.slow)
	}
	for i := 0; i < catchUp; i++ {
		lag -= fall
		feedLag(tr, lag)
		verdicts = append(verdicts, tr.slow)
	}
	return verdicts
}

// A group stopped for 10 minutes (50 000 msg/s, read every 15 s) is growing while its lag rises, and is not any more a few
// readings after the lag starts to fall by 100 msg/s, though the lag is still huge and its peak still in the window.
func TestGrowingLagFallsWhenAHugeLagIsCaughtUp(t *testing.T) {
	const stopped = 40
	v := stopAndCatchUp(12, stopped, 750_000, 1_500, 12)
	if !v[stopped-1] {
		t.Fatal("not growing at the end of the stop")
	}
	for i := stopped + 3; i < len(v); i++ { // 3 readings of fall are needed to tell a fall from noise
		if v[i] {
			t.Errorf("still growing %d readings after the lag started to fall", i-stopped+1)
		}
	}
}

// A lag that really rises, with noise, is growing from its 8th reading to the last, whatever the speed.
func TestGrowingLagHoldsWhileTheLagRises(t *testing.T) {
	tr := &lagTrack{}
	lag := int64(1000)
	for i := 0; i < 80; i++ {
		lag += 2000 - int64(i%4)*1500 // up 2000, up 500, down 1000, down 2500: net +2000 per 4 readings...
		lag += 1500                   // ...made +3500 per 4 readings
		feedLag(tr, lag)
		if i >= 12 && !tr.slow {
			t.Fatalf("not growing at reading %d (lag %d)", i, lag)
		}
	}
}

// A date in the catch-up is read by the same rule: the lag at 4 slices, the last of them just under the peak.
func TestAggregatesAtJudgesACaughtUpLagLikeALiveOne(t *testing.T) {
	r := newRig(t)
	t0 := start.Unix() / 300 * 300
	step := int64(StepAgg)
	lags := []int64{0, 15_000_000, 30_000_000, 45_000_000, 60_000_000, 59_970_000, 59_940_000, 59_910_000}
	for i, l := range lags {
		r.coll.aggGroupLag.Add("app|clickstream", t0+int64(i)*step, l)
	}
	growingAt := func(slices int) bool { // the date is the slice after the `slices`-th point
		a, err := r.coll.AggregatesAt(context.Background(), (t0+int64(slices)*step)*1000)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range a.Lags {
			if g.Group == "app" && g.Topic == "clickstream" {
				return g.Growing
			}
		}
		t.Fatal("no lag at that date")
		return false
	}
	if !growingAt(4) { // 0, 15M, 30M, 45M
		t.Error("not growing while the lag rises")
	}
	if growingAt(6) { // 30M, 45M, 60M, 59.97M
		t.Error("growing while the lag has turned down")
	}
}

// A lag under what the group reads between two commits does not enter, whatever its samples say (the lab: 39 messages of
// lag at 20 msg/s, called growing three minutes after another group restarted); above the noise, or with no noise known
// (speed unknown or nil), the verdict of the samples is told.
func TestALagUnderTheNoiseOfTheCommitsDoesNotEnter(t *testing.T) {
	small := []int64{3, 5, 4, 6, 12, 20, 31, 39}
	if judgeLags(small, false, lagMinSamples, lagNoise(20, false)) {
		t.Error("39 messages at 20 msg/s: growing")
	}
	if !judgeLags(small, false, lagMinSamples, lagNoise(20, true)) || !judgeLags(small, false, lagMinSamples, lagNoise(0, false)) {
		t.Error("no speed known: the samples are not told")
	}
	big := []int64{300, 500, 400, 600, 1200, 2000, 3100, 3900}
	if !judgeLags(big, false, lagMinSamples, lagNoise(20, false)) {
		t.Error("3 900 messages at 20 msg/s: not growing")
	}
}

// In the hold, three readings going down inside the noise of the commits do not end a rise (a group that reads 1 000 msg/s
// of 1 100: +1 500 a reading, a sawtooth of up to 5 000); the same three readings going down by more than the noise do.
func TestTheHoldOfAGrowingLagIgnoresAFallInsideTheNoise(t *testing.T) {
	rising := []int64{10_000, 12_000, 13_000, 15_000, 16_000, 18_000, 19_000, 21_000, 22_000, 24_000, 25_000, 27_000, 31_000, 30_000, 29_000, 28_000}
	if !judgeLags(rising, true, lagMinSamples, lagNoise(1000, false)) {
		t.Error("a fall of 3 000 with a noise of 10 000: the hold is left")
	}
	if judgeLags(rising, true, lagMinSamples, lagNoise(100, false)) {
		t.Error("a fall of 3 000 with a noise of 1 000: the hold is kept")
	}
}

// The series of the delay of the pairs starts at its first point: before, the delay of a date is not known, and the flow of
// that date says none, its state unchanged.
func TestAPastFlowWithoutPairBehindHasNoDelay(t *testing.T) {
	r := newRig(t)
	t0 := start.Unix() / 300 * 300
	step := int64(StepAgg)
	for i := range int64(4) {
		r.coll.aggGroupLag.Add("app|orders", t0+i*step, 600)
		r.coll.aggGroupCommit.Add("app|orders", t0+i*step, i*3000) // 10 msg/s
	}
	at := func(slices int64) diag.GroupLag {
		a, err := r.coll.AggregatesAt(context.Background(), (t0+slices*step)*1000)
		if err != nil || len(a.Lags) != 1 {
			t.Fatalf("aggregates: %+v (%v)", a, err)
		}
		return a.Lags[0]
	}
	past := at(2)
	if past.Behind != nil {
		t.Errorf("no point of the series: %+v", past.Behind)
	}
	// 600 messages read at 10 msg/s: to watch, and no delay.
	in := diag.Input{Topology: &source.Topology{Groups: []source.Group{{Name: "app", State: "Stable", Members: []source.Member{{ID: "m"}}}}}, Lags: []diag.GroupLag{past}}
	if got := diag.GroupTopics(in, "app"); len(got) != 1 || got[0].Delay != nil || got[0].Health != diag.StateWarn {
		t.Errorf("flow of that date: %+v", got)
	}
	r.coll.aggGroupPairBehind.Add("app|orders", t0+2*step, 95) // seconds
	if g := at(3); g.Behind == nil || *g.Behind != (diag.Behind{Lo: 95_000, Hi: 95_000, Est: 95_000}) {
		t.Errorf("a point of the series: %+v", g.Behind)
	}
	// A slice where the delay was not known does not take the one of an earlier slice.
	if g := at(4); g.Behind != nil {
		t.Errorf("no point at the slice of the lag: %+v", g.Behind)
	}
}
