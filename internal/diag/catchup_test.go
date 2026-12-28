package diag

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// catchInput is one group of two members on the topics given, each with its lag, its speed of reading and what is
// produced into it.
func catchInput(rows ...GroupLag) Input {
	topo := &source.Topology{Groups: []source.Group{{Name: "app", Type: "classic", State: "Stable", Members: []source.Member{{ID: "m"}}}}}
	in := Input{Topology: topo, Rates: map[string]float64{}}
	for _, r := range rows {
		topo.Topics = append(topo.Topics, source.Topic{Name: r.Topic, Partitions: make([]source.Partition, 2)})
		r.Group = "app"
		in.Lags = append(in.Lags, r)
	}
	return in
}

func catchOfApp(in Input) *CatchUp { return GroupCatchUp(in, "app") }

func TestCatchUpIsTheLagOverWhatItGains(t *testing.T) {
	in := catchInput(GroupLag{Topic: "orders", Lag: 6000, Rate: 60})
	in.Rates["orders"] = 10
	c := catchOfApp(in)
	if c == nil || c.State != CatchEta || c.ETA != 120000 || c.Topic != "orders" || c.Read == nil || *c.Read != 60 || c.Produced == nil || *c.Produced != 10 {
		t.Fatalf("catch-up: %+v", c)
	}
	// Not the delay: that is the age of the oldest unread message.
	in.Lags[0].Behind = &Behind{Lo: 100_000, Hi: 100_000, Est: 100_000}
	if d, _ := judge(in.Lags[0], true); d == nil || *d != 100 {
		t.Fatalf("delay: %v", d)
	}
}

// Within 5 % of what is produced, a group neither catches up nor falls behind in a way that can be measured: it keeps
// pace, with no time (its lag is stable) and no hypothesis. "Does not catch up" is for a group that reads under what is
// produced by more than 5 %, whose lag rises.
func TestCatchUpNeedsAGainOfFivePercent(t *testing.T) {
	for _, tc := range []struct {
		read  float64
		state string
	}{{105, CatchKeepingPace}, {105.1, CatchEta}, {100, CatchKeepingPace}, {95, CatchKeepingPace}, {94.9, CatchNever}, {10, CatchNever}, {640, CatchNever}} {
		in := catchInput(GroupLag{Topic: "orders", Lag: 5000, Rate: tc.read})
		in.Rates["orders"] = 100
		if tc.read == 640 {
			in.Rates["orders"] = 900
		}
		if c := catchOfApp(in); c == nil || c.State != tc.state {
			t.Errorf("read %v: %+v, want %s", tc.read, c, tc.state)
		}
	}
	in := catchInput(GroupLag{Topic: "orders", Lag: 1560000, Rate: 640})
	in.Rates["orders"] = 900
	c := catchOfApp(in)
	if c.ETA != 0 || *c.Read != 640 || *c.Produced != 900 {
		t.Errorf("a group that does not catch up gives no time and its base: %+v", c)
	}
}

func TestCatchUpOfTheLongestTopic(t *testing.T) {
	in := catchInput(GroupLag{Topic: "a", Lag: 600, Rate: 20}, GroupLag{Topic: "b", Lag: 3000, Rate: 20}, GroupLag{Topic: "c", Lag: 0, Rate: 1})
	in.Rates["a"], in.Rates["b"], in.Rates["c"] = 10, 15, 1
	c := catchOfApp(in)
	if c.State != CatchEta || c.ETA != 600000 || c.Topic != "b" || *c.TopicRead != 20 || *c.TopicProduced != 15 || *c.Read != 41 || *c.Produced != 26 {
		t.Errorf("the longest is b, 3000 over 5 msg/s; the group reads 41 of the 26 produced: %+v", c)
	}
	// One topic that does not gain: the group does not catch up, whatever the others do.
	in.Rates["a"] = 25
	if c := catchOfApp(in); c.State != CatchNever || c.Topic != "a" || c.ETA != 0 {
		t.Errorf("a topic that does not gain: %+v", c)
	}
}

func TestCatchUpWithoutAFigure(t *testing.T) {
	in := catchInput(GroupLag{Topic: "orders", Lag: 0, Rate: 5})
	in.Rates["orders"] = 5
	if c := catchOfApp(in); c.State != CatchUpToDate || c.ETA != 0 || c.Read != nil {
		t.Errorf("nothing waits: %+v", c)
	}
	// Stopped: nobody reads it, whatever the window still says of its speed.
	in = catchInput(GroupLag{Topic: "orders", Lag: 41000, Rate: 12})
	in.Rates["orders"] = 5
	in.Topology.Groups[0].Members = nil
	if c := catchOfApp(in); c.State != CatchStopped || c.ETA != 0 {
		t.Errorf("no member: %+v", c)
	}
	// A member that reads nothing.
	in = catchInput(GroupLag{Topic: "orders", Lag: 41000, Rate: 0})
	in.Rates["orders"] = 5
	if c := catchOfApp(in); c.State != CatchStopped {
		t.Errorf("a speed of 0: %+v", c)
	}
	// Not measured yet: the speed of reading, or what is produced.
	in = catchInput(GroupLag{Topic: "orders", Lag: 1240, RateUnknown: true})
	in.Rates["orders"] = 5
	if c := catchOfApp(in); c.State != CatchUnknown || c.Read != nil {
		t.Errorf("a speed not measured: %+v", c)
	}
	in = catchInput(GroupLag{Topic: "orders", Lag: 1240, Rate: 50})
	if c := catchOfApp(in); c.State != CatchUnknown {
		t.Errorf("a production not known is not a production of 0: %+v", c)
	}
	// A share group has no speed of reading, and a lag that was not read is not a lag of 0.
	in = catchInput(GroupLag{Topic: "orders", Lag: 10})
	in.Topology.Groups[0].Type = "share"
	if c := catchOfApp(in); c != nil {
		t.Errorf("a share group: %+v", c)
	}
	in = catchInput(GroupLag{Topic: "orders", Unreadable: "denied"}, GroupLag{Topic: "other", Lag: 0, Rate: 1})
	in.Rates["other"] = 1
	if c := catchOfApp(in); c.State != CatchUpToDate {
		t.Errorf("an unread lag counts for nothing: %+v", c)
	}
	if c := GroupCatchUp(catchInput(), "app"); c != nil {
		t.Errorf("no position: %+v", c)
	}
}

func TestCatchUpHypothesis(t *testing.T) {
	in := catchInput(GroupLag{Topic: "orders", Lag: 1560000, Rate: 640})
	in.Rates["orders"] = 900
	c := catchOfApp(in)
	c.Habit(1100, 7)
	h := c.Hypothesis
	if h == nil || h.ETA != 7800000 || h.ReadP95 != 1100 || h.Produced != 900 || h.Days != 7 {
		t.Fatalf("hypothesis: %+v", h)
	}
	// Even at its usual speed, it does not exceed what is produced: the speed is said, no time.
	c = catchOfApp(in)
	c.Habit(800, 5)
	if h := c.Hypothesis; h == nil || h.ETA != 0 || h.ReadP95 != 800 {
		t.Errorf("a usual speed under the production: %+v", h)
	}
	// An exact figure is never given with a hypothesis.
	in.Lags[0].Rate = 1000
	c = catchOfApp(in)
	c.Habit(1100, 7)
	if c.State != CatchEta || c.Hypothesis != nil {
		t.Errorf("exact and hypothesis: %+v", c)
	}
	var none *CatchUp
	none.Habit(1, 7) // nothing to say, nothing to break
}

func TestCatchUpOfTheFlow(t *testing.T) {
	in := flowInput()
	in.Lags[0].Behind = &Behind{Lo: 30_000, Hi: 30_000, Est: 30_000}
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{})
	agg := node(fl.Groups, "gf:agg")
	if agg == nil || agg.CatchUp == nil || agg.CatchUp.State != CatchNever || *agg.CatchUp.Read != 30 || *agg.CatchUp.Produced != 60 {
		t.Fatalf("a family that reads under what is produced: %+v", agg)
	}
	// The delay is the age of the oldest unread message, apart from the catch-up.
	if agg.Delay == nil || *agg.Delay != 30 {
		t.Errorf("delay: %v", agg.Delay)
	}
	if an := node(fl.Groups, "gf:analytics"); an == nil || an.CatchUp == nil || an.CatchUp.State != CatchStopped {
		t.Errorf("a stopped group: %+v", an)
	}
	// A topic that a faster group reads.
	in.Lags[2] = GroupLag{Group: "billing", Topic: "orders.eu.events", Lag: 500, Rate: 60}
	fl = BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics})
	if n := node(fl.Groups, "g:billing"); n == nil || n.CatchUp == nil || n.CatchUp.State != CatchEta || n.CatchUp.ETA != 10000 || n.CatchUp.Topic != "orders.eu.events" {
		t.Errorf("billing: %+v", n)
	}
	var link *FlowLink
	for _, l := range readLinks(fl) {
		if l.Target == "g:billing" && l.Source == "t:orders.eu.events" {
			link = &l
		}
	}
	if link == nil || link.CatchUp == nil || link.CatchUp.State != CatchEta || link.CatchUp.Topic != "" {
		t.Errorf("a link: %+v", link)
	}
	if bt := GroupTopics(in, "billing"); len(bt) != 2 || bt[0].CatchUp == nil || bt[0].CatchUp.State != CatchEta {
		t.Errorf("the topics of a group: %+v", bt)
	}
	if r := TopicReaders(in, "orders.eu.events"); len(r) != 2 || r[0].CatchUp == nil {
		t.Errorf("the readers of a topic: %+v", r)
	}
	if fam := BuildFamilies(in, model.NewFamilies(config.Families{})); len(fam) == 0 || node(fl.Topics, "t:orders.eu.events") == nil {
		t.Errorf("families: %+v", fam)
	}
}

// The verdict gives what its figure rests on.
func TestVerdictCatchingUpSaysItsBase(t *testing.T) {
	in := verdictGroup(2, 6000, &Activity{State: ActivityActive})
	in.Lags[0].Rate, in.Rates["orders"] = 60, 10
	p := proofOf(verdictOf(t, in), "catching_up")
	if p == nil || p.Values["read"] != 60.0 || p.Values["produced"] != 10.0 || p.Values["topic"] != "orders" {
		t.Errorf("proof: %+v", p)
	}
	// Reading as fast as what is produced: no time, the proof says that it keeps pace, with its base.
	in.Lags[0].Rate = 10
	if p := proofOf(verdictOf(t, in), "keeping_pace"); p == nil || p.Values["eta_ms"] != nil || p.Values["read"] != 10.0 || p.Values["produced"] != 10.0 || p.Values["topic"] != "orders" {
		t.Errorf("no gain: %+v", p)
	}
}

// The hypothesis follows the same rule as the figure: a usual speed of reading that exceeds the production by less
// than the margin of 5 % gains nothing worth a time, so no time is given (the screen says it does not catch up, even
// at that speed).
func TestCatchUpHypothesisHasTheSameMarginAsTheFigure(t *testing.T) {
	in := catchInput(GroupLag{Topic: "orders", Lag: 1560000, Rate: 640})
	in.Rates["orders"] = 900
	for _, tc := range []struct {
		usual float64
		eta   bool
	}{{909, false}, {945, false}, {946, true}, {1100, true}} {
		c := catchOfApp(in)
		c.Habit(tc.usual, 7)
		if h := c.Hypothesis; h == nil || (h.ETA != 0) != tc.eta {
			t.Errorf("usual %v against 900 produced: %+v, a time is expected: %v", tc.usual, h, tc.eta)
		}
	}
}

// A group that keeps pace on a topic, and gains on another, keeps pace as a whole (no time can be told); one that falls
// behind on any topic does not catch up; a speed not measured says nothing yet.
func TestCatchUpKeepingPaceAmongOtherTopics(t *testing.T) {
	in := catchInput(GroupLag{Topic: "a", Lag: 600, Rate: 20}, GroupLag{Topic: "b", Lag: 3000, Rate: 100}, GroupLag{Topic: "c", Lag: 50, Rate: 1})
	in.Rates["a"], in.Rates["b"], in.Rates["c"] = 10, 102, 1
	c := catchOfApp(in)
	if c.State != CatchKeepingPace || c.ETA != 0 || c.Topic != "b" || *c.TopicRead != 100 || *c.TopicProduced != 102 {
		t.Errorf("keeping pace on b, the topic with most lag of those that do: %+v", c)
	}
	in.Rates["c"] = 5
	if c := catchOfApp(in); c.State != CatchNever || c.Topic != "c" {
		t.Errorf("c falls behind: %+v", c)
	}
	in.Rates["c"] = 1
	in.Lags[0].RateUnknown = true
	if c := catchOfApp(in); c.State != CatchUnknown {
		t.Errorf("a speed not measured: %+v", c)
	}
}

// A group that keeps pace has no hypothesis: nothing is wrong to explain.
func TestCatchUpKeepingPaceHasNoHypothesis(t *testing.T) {
	in := catchInput(GroupLag{Topic: "orders", Lag: 5000, Rate: 57.8})
	in.Rates["orders"] = 57.9
	c := catchOfApp(in)
	c.Habit(120, 7)
	if c.State != CatchKeepingPace || c.Hypothesis != nil {
		t.Errorf("%+v", c)
	}
}

// A speed of reading that is a rough one (the position moved once in the window) does not rank the catch-up: the group is not
// said to keep pace or to never catch up on it.
func TestCatchUpDoesNotRestOnARoughSpeed(t *testing.T) {
	in := catchInput(GroupLag{Topic: "orders", Lag: 6000, Rate: 5, RateRough: true})
	in.Rates["orders"] = 50
	if c := catchOfApp(in); c == nil || c.State != CatchUnknown || c.ETA != 0 {
		t.Errorf("a rough speed: %+v, want unknown", c)
	}
}
