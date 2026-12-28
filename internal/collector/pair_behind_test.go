package collector

import (
	"context"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
)

// The delay of a pair "group|topic" is written like the one of the group, from the estimated age of the pair.
func TestPairBehindIsWrittenFromTheAgeOfThePair(t *testing.T) {
	r := newRig(t)
	r.run(48)
	b := r.behind("clickstream-agg", "clickstream")
	if b == nil {
		t.Fatal("no delay for clickstream-agg on clickstream")
	}
	_, got, ok := r.coll.aggGroupPairBehind.Last("clickstream-agg|clickstream")
	if !ok {
		t.Fatal("no group_pair_behind for clickstream-agg|clickstream")
	}
	if b.Est <= 0 || b.Est >= b.Hi {
		t.Fatalf("no estimate inside the bounds: %+v", *b)
	}
	if want := max(b.Est/1000, 1); got != want {
		t.Errorf("pair delay %d, the age says %d", got, want)
	}
	if _, group, ok := r.coll.aggGroupBehind.Last("clickstream-agg"); !ok || group < got {
		t.Errorf("group delay %d, its pair is at %d", group, got)
	}
}

// A group that keeps up is late by what it has not read yet, not by the period of the readings, which is all the upper
// bound of the bracket says; and a delay under a second is written 1, never the 0 of a group up to date.
func TestAGroupThatKeepsUpIsNotLateByThePeriodOfTheReadings(t *testing.T) {
	clk := clock.NewManual(start)
	src, err := sim.New("large", clk) // the profile whose groups keep up with a few messages waiting
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, ctx: context.Background(), clk: clk, cfg: testConfig(), dir: t.TempDir(), sim: src}
	r.open()
	t.Cleanup(func() { r.hist.Close() })
	r.run(6)
	seen := 0
	for _, g := range r.coll.Live().Lags {
		if g.Lag == 0 || g.Behind == nil || g.Behind.Hi < 15_000 || g.Behind.Age() >= 15_000 {
			continue
		}
		seen++
		_, got, ok := r.coll.aggGroupPairBehind.Last(g.Group + "|" + g.Topic)
		// The series keeps the highest of its slice: not under the age read last, and still under the period of the readings.
		if least := max(g.Behind.Age()/1000, 1); !ok || got < least || got >= 15 {
			t.Errorf("%s on %s: series %d, age %d ms", g.Group, g.Topic, got, g.Behind.Age())
		}
	}
	if seen == 0 {
		t.Error("no late pair shown under the period of the readings")
	}
}
