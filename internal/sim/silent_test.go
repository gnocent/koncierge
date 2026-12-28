package sim

import (
	"testing"
	"time"

	"koncierge/internal/clock"
)

// SetTopicRate stops the producers of a topic where its log stands, and starts them again from
// there: the end never goes back, nothing is written in between, and the rate that follows is
// the one given, spread as the old one was.
func TestSetTopicRateStopsAndRestartsTheProduction(t *testing.T) {
	c, clk := burstCluster(t, &Burst{Every: 10 * time.Minute, Lasts: 10 * time.Minute})
	clk.Advance(time.Hour)
	before := endOf(t, c)
	if err := c.SetTopicRate("t", 0); err != nil {
		t.Fatal(err)
	}
	if got := endOf(t, c); got != before {
		t.Errorf("the end jumped at the stop: %d then %d", before, got)
	}
	clk.Advance(30 * time.Minute)
	if got := endOf(t, c); got != before {
		t.Errorf("written while stopped: %d then %d", before, got)
	}
	if err := c.SetTopicRate("t", 10); err != nil {
		t.Fatal(err)
	}
	clk.Advance(100 * time.Second)
	if got := endOf(t, c); got != before+1000 {
		t.Errorf("100 s at 10 msgs/s from %d: %d", before, got)
	}
	if err := c.SetTopicRate("nope", 1); err == nil {
		t.Error("an unknown topic is refused")
	}
	if err := c.SetTopicRate("t", -1); err == nil {
		t.Error("a negative rate is refused")
	}
}

// The preset silent writes to its topic for 7 days, then stops: the end rises up to the 7th day and
// stays where it is after, the other topics go on.
func TestSilentPresetStopsItsTopicAfterSevenDays(t *testing.T) {
	spec, err := Preset("silent")
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(t0)
	c := NewSpec(spec, clk)
	sum := func(topic string) int64 {
		var n int64
		for _, e := range sample(t, c).End[topic] {
			n += e
		}
		return n
	}
	clk.Advance(7*24*time.Hour - time.Hour)
	before := sum(SilentTopicName)
	if before < 7*24*3600*9 {
		t.Fatalf("written at about 10 msgs/s for 7 days, end %d", before)
	}
	clk.Advance(time.Hour + time.Minute)
	stopped := sum(SilentTopicName)
	clk.Advance(2 * time.Hour)
	if got := sum(SilentTopicName); got != stopped {
		t.Errorf("written after the 7th day: %d then %d", stopped, got)
	}
	if clickstream := sum("clickstream"); clickstream < 7*24*3600*50 {
		t.Errorf("clickstream stopped too: %d", clickstream)
	}
}

// The end of the log at a past date stays what it was when the rate changes: the history is written.
func TestAChangeOfRateDoesNotRewriteThePast(t *testing.T) {
	for name, burst := range map[string]*Burst{"smooth": nil, "burst": {}} {
		c, clk := burstCluster(t, burst)
		clk.Advance(time.Hour)
		p := &c.byName["t"].parts[0]
		past := clk.Now().Add(-30 * time.Minute)
		before := p.endAt(past)
		if err := c.SetTopicRate("t", 100); err != nil {
			t.Fatal(err)
		}
		if got := p.endAt(past); got != before {
			t.Errorf("%s: end 30 min ago %d then %d", name, before, got)
		}
	}
}
