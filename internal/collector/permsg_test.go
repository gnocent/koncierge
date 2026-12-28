package collector

import "testing"

// A partition of 10 messages of 100 bytes and one of 10 000 messages of 1 000 bytes: the mean of a message weighs each by its
// messages (999), not by its being a partition (550).
func TestPerMsgIsTheMeanOfTheMessagesOfThePartitionsThatGaveOne(t *testing.T) {
	c := &Cluster{routes: map[string]*route{
		"a": {perMsg: []float64{100, 0, 1000}, sized: 10*100 + 10000*1000, sizedHeld: 10 + 10000},
		"c": {perMsg: []float64{0, 0}}, // compacted or empty
	}}
	if v, ok := c.PerMsg("a"); !ok || v != 999 {
		t.Errorf("a: %v %v, want 999", v, ok)
	}
	for _, topic := range []string{"c", "unknown"} {
		if _, ok := c.PerMsg(topic); ok {
			t.Errorf("%s: a mean is told without a measure", topic)
		}
	}
}
