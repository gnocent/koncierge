package diag

import "testing"

func fp(f float64) *float64 { return &f }

func trendOfRows(stopped bool, rates map[string]float64, rows ...GroupLag) *CatchUp {
	in := catchInput(rows...)
	for k, v := range rates {
		in.Rates[k] = v
	}
	if stopped {
		in.Topology.Groups[0].Members = nil
	}
	return catchOfApp(in)
}

func checkTrend(t *testing.T, name string, c *CatchUp, trend string, pct, rate *float64) {
	t.Helper()
	if c == nil {
		t.Fatalf("%s: no catch-up", name)
	}
	if c.Trend != trend {
		t.Errorf("%s: trend %q, want %q (%+v)", name, c.Trend, trend, c)
	}
	same := func(a, b *float64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	if !same(c.NetPct, pct) {
		t.Errorf("%s: net_pct %v, want %v", name, c.NetPct, pct)
	}
	if !same(c.NetRate, rate) {
		t.Errorf("%s: net_rate %v, want %v", name, c.NetRate, rate)
	}
}

// The slope is read in the catch-up: one formula, the signs of net_pct and net_rate say that the lag rises when positive.
func TestTrendIsReadInTheCatchUp(t *testing.T) {
	// It reads 130 of the 100 produced: the lag falls by 30 % of the production.
	checkTrend(t, "eta", trendOfRows(false, map[string]float64{"a": 100}, GroupLag{Topic: "a", Lag: 3000, Rate: 130}), TrendFalling, fp(-30), fp(-30))
	// It reads 72 of 100: the lag rises by 28 %, since when it is known.
	c := trendOfRows(false, map[string]float64{"a": 100}, GroupLag{Topic: "a", Lag: 3000, Rate: 72, Growing: true, Since: 5000})
	checkTrend(t, "never", c, TrendRising, fp(28), fp(28))
	if c.Since != 5000 {
		t.Errorf("since %d", c.Since)
	}
	// Within 5 % and the collector sees the lag grow: it rises, with its since.
	c = trendOfRows(false, map[string]float64{"a": 100}, GroupLag{Topic: "a", Lag: 3000, Rate: 97, Growing: true, Since: 5000})
	checkTrend(t, "keeping pace, growing", c, TrendRising, fp(3), fp(3))
	if c.State != CatchNever || c.Since != 5000 {
		t.Errorf("within 5%% and growing: %+v", c)
	}
	// Within 5 % and the lag does not grow: stable, and no rise to date.
	c = trendOfRows(false, map[string]float64{"a": 100}, GroupLag{Topic: "a", Lag: 3000, Rate: 97})
	checkTrend(t, "keeping pace", c, TrendStable, fp(3), fp(3))
	if c.Since != 0 {
		t.Errorf("a stable lag has no since: %d", c.Since)
	}
	// Stopped with a production: it rises, by all of it.
	checkTrend(t, "stopped", trendOfRows(true, map[string]float64{"a": 40}, GroupLag{Topic: "a", Lag: 3000, Rate: 0}), TrendRising, fp(100), fp(40))
	// Stopped with no production: stable, nothing to compare.
	checkTrend(t, "stopped, quiet", trendOfRows(true, map[string]float64{"a": 0}, GroupLag{Topic: "a", Lag: 3000, Rate: 0}), TrendStable, nil, fp(0))
	// Stopped with a production that is not measured: no slope.
	checkTrend(t, "stopped, unknown production", trendOfRows(true, nil, GroupLag{Topic: "a", Lag: 3000, Rate: 0}), "", nil, nil)
	// Nothing produced and it reads: it falls, in msg/s without a percentage.
	checkTrend(t, "nothing produced", trendOfRows(false, map[string]float64{"a": 0}, GroupLag{Topic: "a", Lag: 3000, Rate: 50}), TrendFalling, nil, fp(-50))
	// Up to date, and a speed not measured: nothing.
	checkTrend(t, "up to date", trendOfRows(false, map[string]float64{"a": 10}, GroupLag{Topic: "a", Lag: 0, Rate: 10}), "", nil, nil)
	checkTrend(t, "unknown", trendOfRows(false, map[string]float64{"a": 10}, GroupLag{Topic: "a", Lag: 100, RateUnknown: true}), "", nil, nil)
}

// Several topics: a stopped group rises if one of its topics is produced into, on the one that lags most among those;
// one that falls and one that rises make a group that rises, on the one that rises.
func TestTrendOfSeveralTopics(t *testing.T) {
	rates := map[string]float64{"a": 0, "b": 20, "c": 50}
	checkTrend(t, "stopped on three topics", trendOfRows(true, rates,
		GroupLag{Topic: "a", Lag: 9000}, GroupLag{Topic: "b", Lag: 4000}, GroupLag{Topic: "c", Lag: 2000}), TrendRising, fp(100), fp(70))
	// The slope of the group is that of the sum: 220 read of 200 produced falls, while the state names the topic that rises.
	c := trendOfRows(false, map[string]float64{"a": 100, "b": 100},
		GroupLag{Topic: "a", Lag: 9000, Rate: 160}, GroupLag{Topic: "b", Lag: 100, Rate: 60})
	checkTrend(t, "one falls, one rises", c, TrendFalling, fp(-10), fp(-20))
	if c.State != CatchNever || c.Topic != "b" {
		t.Errorf("the sum falls, the topic b rises: %+v", c)
	}
	// A rising one is not the longest: the base is the one that lags most among those that do not catch up.
	checkTrend(t, "two that rise", trendOfRows(false, map[string]float64{"a": 100, "b": 100},
		GroupLag{Topic: "a", Lag: 9000, Rate: 80}, GroupLag{Topic: "b", Lag: 100, Rate: 10}), TrendRising, fp(55), fp(110))
}

// The since of a node, a link or a family, which gather positions, is the oldest of those that rise.
func TestTrendSinceOfWhatGathersPositions(t *testing.T) {
	var tally catchTally
	for _, since := range []int64{9000, 4000, 0, 7000} {
		tally.add(pairCatch{state: CatchNever, topic: "t", lag: 100, read: 10, produced: 100, known: true, since: since})
	}
	c := tally.value(false)
	if c.Trend != TrendRising || c.Since != 4000 {
		t.Errorf("gathered: %+v", c)
	}
	var other catchTally
	other.add(pairCatch{state: CatchNever, topic: "u", lag: 900, read: 10, produced: 100, known: true, since: 3000})
	tally.merge(other)
	if c := tally.value(false); c.Since != 3000 {
		t.Errorf("merged: %+v", c)
	}
}

func TestLagClass(t *testing.T) {
	for _, tc := range []struct{ trend, health, want string }{
		{TrendRising, StateOK, ""}, {TrendStable, StateOK, ""}, {TrendFalling, StateOK, ""},
		{TrendRising, StateWarn, ClassAct}, {TrendStable, StateBad, ClassAct}, {TrendFalling, StateBad, ClassEasing}, {TrendFalling, StateWarn, ClassEasing},
		{"", StateBad, ""}, {TrendRising, "", ""},
	} {
		if got := LagClass(tc.trend, tc.health); got != tc.want {
			t.Errorf("LagClass(%q, %q) = %q, want %q", tc.trend, tc.health, got, tc.want)
		}
	}
}

// Everything the figure says comes from one topic, the one that decides: one stopped at a big lag where nothing is produced, one
// that reads 60 of the 100 produced. The topic, the speeds, the net speed and the start of the rise are those of the second.
func TestTheBaseIsOneTopicForEveryFigure(t *testing.T) {
	c := trendOfRows(false, map[string]float64{"a": 0, "b": 100},
		GroupLag{Topic: "a", Lag: 9000, Rate: 0}, GroupLag{Topic: "b", Lag: 100, Rate: 60, Growing: true, Since: 7000})
	checkTrend(t, "stopped beside one that rises", c, TrendRising, fp(40), fp(40))
	if c.State != CatchNever || c.Topic != "b" || c.Read == nil || *c.Read != 60 || c.Produced == nil || *c.Produced != 100 || c.Since != 7000 {
		t.Errorf("one base, the topic b: %+v", c)
	}
	// A stopped one whose production is not measured does not decide either, and the figure is not the one of a topic it did not read.
	c = trendOfRows(false, map[string]float64{"b": 100},
		GroupLag{Topic: "a", Lag: 9000, Rate: 0}, GroupLag{Topic: "b", Lag: 100, Rate: 60})
	if c.Topic != "b" || c.NetPct == nil || *c.NetPct != 40 {
		t.Errorf("the topic b decides: %+v", c)
	}
}

// A production that is not measured is not a production of nothing: no time to catch up is told from it.
func TestAProductionNotMeasuredIsNotZero(t *testing.T) {
	in := catchInput(GroupLag{Topic: "a", Lag: 30000, Rate: 100, Growing: true, Since: 1000})
	in.Rates["a"] = 0
	in.RateUnknown = map[string]bool{"a": true}
	c := catchOfApp(in)
	if c == nil || c.State != CatchUnknown || c.ETA != 0 || c.Trend != "" {
		t.Fatalf("an unmeasured production tells nothing: %+v", c)
	}
	rows := in.Lags
	p, ok := slowProof(in, rows, 30000, 5000)
	if !ok {
		t.Fatal("no proof")
	}
	if p.Values["produced"] != nil {
		t.Errorf("the production that is not measured is not told: %+v", p)
	}
}

// The slope of a group is the sum of those of its topics: +15 and +400 msg/s make +415, and the topic that decides stays named.
func TestTheSlopeOfAGroupIsTheSumOfItsTopics(t *testing.T) {
	c := trendOfRows(false, map[string]float64{"a": 1000, "b": 5000},
		GroupLag{Topic: "a", Lag: 100000, Rate: 985, Growing: true, Since: 900}, GroupLag{Topic: "b", Lag: 300000, Rate: 4600, Growing: true, Since: 700})
	checkTrend(t, "two topics", c, TrendRising, fp(6.9), fp(415))
	if c.Topic != "b" || c.TopicNetRate == nil || *c.TopicNetRate != 400 || *c.Read != 5585 || *c.Produced != 6000 || c.Since != 700 {
		t.Errorf("the base stays b: %+v", c)
	}
	// A group of one topic says what it said: no speed of a topic apart.
	one := trendOfRows(false, map[string]float64{"a": 100}, GroupLag{Topic: "a", Lag: 3000, Rate: 72})
	if one.TopicRead != nil || one.TopicNetRate != nil || *one.Read != 72 {
		t.Errorf("one topic: %+v", one)
	}
	// Where a speed is not measured, the sum is partial.
	p := trendOfRows(false, map[string]float64{"a": 100, "b": 100}, GroupLag{Topic: "a", Lag: 3000, Rate: 72}, GroupLag{Topic: "b", Lag: 10, RateUnknown: true})
	if !p.Partial || *p.Read != 72 {
		t.Errorf("partial: %+v", p)
	}
}

// The slope of a group on 2000 topics: it reads 7070 of the 7466 produced, +5.3 %, not the +60 % of the topic that lags most.
func TestTheSlopeOfAGroupIsNotThatOfItsWorstTopic(t *testing.T) {
	c := trendOfRows(false, map[string]float64{"a": 25, "b": 7441},
		GroupLag{Topic: "a", Lag: 900000, Rate: 10, Growing: true, Since: 100}, GroupLag{Topic: "b", Lag: 100, Rate: 7060})
	checkTrend(t, "lakehouse", c, TrendRising, fp(5.3), fp(396))
	if c.Topic != "a" || *c.TopicRead != 10 {
		t.Errorf("the topic that decides: %+v", c)
	}
}
