package diag

import "testing"

// The usual speed of reading is the one of the whole group, all its topics: the hypothesis stands on the production of
// all of them, and says how many they are, while the base of the figure is the one topic that lags most. The two
// productions are two different things, and the hypothesis names its own.
func TestCatchUpHypothesisSaysTheTopicsItCovers(t *testing.T) {
	in := catchInput(
		GroupLag{Topic: "orders", Lag: 5000, Rate: 90},
		GroupLag{Topic: "clicks", Lag: 100, Rate: 40},
		GroupLag{Topic: "audit", Lag: 0, Rate: 5},
	)
	in.Rates["orders"], in.Rates["clicks"], in.Rates["audit"] = 100, 30, 5
	c := catchOfApp(in)
	if c.State != CatchNever || c.Topic != "orders" || c.TopicProduced == nil || *c.TopicProduced != 100 || *c.Produced != 135 {
		t.Fatalf("the base: %+v", c)
	}
	c.Habit(120, 7)
	h := c.Hypothesis
	if h == nil || h.Produced != 135 || h.Topics != 3 {
		t.Errorf("the hypothesis stands on the production of the 3 topics (135): %+v", h)
	}
	// One topic: the two productions are the same figure.
	one := catchInput(GroupLag{Topic: "orders", Lag: 5000, Rate: 90})
	one.Rates["orders"] = 100
	c = catchOfApp(one)
	c.Habit(120, 7)
	if h := c.Hypothesis; h == nil || h.Topics != 1 || h.Produced != *c.Produced {
		t.Errorf("one topic: %+v", h)
	}
}
