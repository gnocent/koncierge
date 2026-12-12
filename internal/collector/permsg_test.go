package collector

import "testing"

func TestPerMsgIsTheMeanOfThePartitionsThatGaveOne(t *testing.T) {
	c := &Cluster{routes: map[string]*route{
		"a": {perMsg: []float64{100, 0, 300}},
		"c": {perMsg: []float64{0, 0}}, // compacted or empty
	}}
	if v, ok := c.PerMsg("a"); !ok || v != 200 {
		t.Errorf("a: %v %v", v, ok)
	}
	for _, topic := range []string{"c", "unknown"} {
		if _, ok := c.PerMsg(topic); ok {
			t.Errorf("%s: a mean is told without a measure", topic)
		}
	}
}
