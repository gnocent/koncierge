package dashboard

import (
	"slices"
	"testing"
	"time"
)

func verdictOf(t *testing.T, vs []Verdict, form string) Verdict {
	t.Helper()
	for _, v := range vs {
		if v.Form == form {
			return v
		}
	}
	t.Fatalf("no verdict for %s", form)
	return Verdict{}
}

func verdictCheck(n int, keep time.Duration) Check {
	return Check{
		MaxWindow: func(string) time.Duration { return keep },
		Count:     func(Block) (int, bool, error) { return n, true, nil },
	}
}

func TestVerdictsCoverEveryFormAndNeverNilReduces(t *testing.T) {
	b := Block{Clusters: []string{"prod"}, Object: ObjBroker, Select: names("1", "2", "3"), Measure: "broker_disk", Window: "24h"}
	vs := Verdicts(verdictCheck(3, 15*24*time.Hour), b)
	if len(vs) != len(Forms) {
		t.Fatalf("%d verdicts for %d forms", len(vs), len(Forms))
	}
	for i, v := range vs {
		if v.Form != Forms[i].Name || v.Reduces == nil || v.OK != (len(v.Reduces) > 0) {
			t.Errorf("verdict %d: %+v", i, v)
		}
	}
	if v := verdictOf(t, vs, "bars"); !v.OK || v.Code != "" || !slices.Equal(v.Reduces, []string{"each"}) {
		t.Errorf("bars on 3 brokers: %+v", v)
	}
}

func TestVerdictsRefusals(t *testing.T) {
	twelve := make([]string, 12)
	for i := range twelve {
		twelve[i] = string(rune('a' + i))
	}
	cases := []struct {
		name    string
		b       Block
		n       int
		keep    time.Duration
		form    string
		code    string
		reduces []string
		min     int
		max     int
		count   int
	}{
		{"bars over 12 brokers", Block{Object: ObjBroker, Select: names(twelve...), Measure: "broker_disk", Window: "now"}, 12, 15 * 24 * time.Hour,
			"bars", CodeObjects, []string{}, 2, 10, 12},
		{"flow over a topic on 7d", Block{Object: ObjTopic, Select: names("t"), Window: "7d"}, 1, 15 * 24 * time.Hour,
			"flow", CodeWindow, []string{}, 0, 0, 0},
		{"treemap on a machine", Block{Object: ObjHost, Select: names("m1", "m2"), Measure: "host_cpu_busy", Window: "now"}, 2, 15 * 24 * time.Hour,
			"treemap", CodeMeasure, []string{}, 0, 0, 0},
		{"line beyond the retention", Block{Object: ObjTopic, Select: names("t"), Measure: "topic_size", Window: "15d"}, 1, 7 * 24 * time.Hour,
			"line", CodeRetention, []string{}, 0, 0, 0},
		{"topology on a topic", Block{Object: ObjTopic, Select: names("t"), Measure: "topic_size", Window: "now"}, 1, 15 * 24 * time.Hour,
			"topology", CodeObject, []string{}, 0, 0, 0},
		{"indicator over 12 brokers: only folded", Block{Object: ObjBroker, Select: names(twelve...), Measure: "broker_disk", Window: "now"}, 12, 15 * 24 * time.Hour,
			"indicator", CodeObjects, []string{"sum", "max"}, 1, 1, 12},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.b.Clusters = []string{"prod"}
			c.b.Reduce = "each"
			v := verdictOf(t, Verdicts(verdictCheck(c.n, c.keep), c.b), c.form)
			if v.Code != c.code || !slices.Equal(v.Reduces, c.reduces) || v.OK != (len(c.reduces) > 0) {
				t.Fatalf("%+v", v)
			}
			if v.Min != c.min || v.Max != c.max || v.N != c.count {
				t.Errorf("min %d max %d n %d: %+v", c.min, c.max, c.count, v)
			}
		})
	}
}

func TestVerdictsCodeFollowsTheReductionOfTheBlock(t *testing.T) {
	b := Block{Clusters: []string{"prod"}, Object: ObjBroker, Select: names("a", "b"), Measure: "broker_disk", Window: "now", Reduce: "sum"}
	vs := Verdicts(verdictCheck(2, 15*24*time.Hour), b)
	if v := verdictOf(t, vs, "indicator"); v.Code != "" || !v.OK {
		t.Errorf("indicator under sum: %+v", v)
	}
	if v := verdictOf(t, vs, "bars"); v.Code != CodeReduce || !slices.Equal(v.Reduces, []string{"each"}) {
		t.Errorf("bars under sum: %+v", v)
	}
}

func TestVerdictsAskTheCountOnce(t *testing.T) {
	calls := 0
	c := Check{Count: func(Block) (int, bool, error) { calls++; return 3, true, nil }}
	Verdicts(c, Block{Clusters: []string{"prod"}, Object: ObjTopic, Select: names("a", "b", "c"), Measure: "topic_size", Window: "24h"})
	if calls != 1 {
		t.Errorf("%d counts", calls)
	}
}

func TestVerdictsBareWhenOnlyTheMeasureRefuses(t *testing.T) {
	g := Block{Clusters: []string{"prod"}, Object: ObjGroup, Select: names("g1", "g2"), Measure: "group_lag", Window: "now", Reduce: "each"}
	vs := Verdicts(verdictCheck(2, 15*24*time.Hour), g)
	if v := verdictOf(t, vs, "matrix"); !v.OK || !v.Bare || v.Code != "" || len(v.Reduces) == 0 {
		t.Errorf("matrix on groups: %+v", v)
	}
	g.Window = "24h"
	if v := verdictOf(t, Verdicts(verdictCheck(2, 15*24*time.Hour), g), "line"); !v.OK || v.Bare {
		t.Errorf("line on groups: %+v", v)
	}
	tp := Block{Clusters: []string{"prod"}, Object: ObjTopic, Select: names("t"), Measure: "topic_size", Window: "now", Reduce: "each"}
	if v := verdictOf(t, Verdicts(verdictCheck(1, 15*24*time.Hour), tp), "flow"); !v.OK || !v.Bare {
		t.Errorf("flow on a topic: %+v", v)
	}
}

func TestVerdictsBareSaysTheOtherRefusal(t *testing.T) {
	g := Block{Clusters: []string{"prod"}, Object: ObjGroup, Select: Selection{Mode: "all"}, Measure: "group_lag", Window: "now", Reduce: "each"}
	if v := verdictOf(t, Verdicts(verdictCheck(2, 15*24*time.Hour), g), "matrix"); v.OK || v.Bare || v.Code != CodeSelection {
		t.Errorf("matrix on all the groups: the selection refuses it, not the measure: %+v", v)
	}
}

// The quadrant is offered before its vertical axis is chosen, and the other forms stay offered once it is.
func TestVerdictsOfferTheQuadrantBeforeItsVerticalAxisAndTheOthersAfter(t *testing.T) {
	b := Block{Clusters: []string{"prod"}, Object: ObjTopic, Select: names("a", "b", "c"), Measure: "topic_rate", Window: "now"}
	if v := verdictOf(t, Verdicts(verdictCheck(3, 15*24*time.Hour), b), "quadrant"); !v.OK {
		t.Errorf("quadrant without measure_y: %+v", v)
	}
	b.Form, b.MeasureY, b.MeasureSize = "quadrant", "topic_size", "topic_readers_lag"
	vs := Verdicts(verdictCheck(3, 15*24*time.Hour), b)
	for _, f := range []string{"quadrant", "bars", "indicator"} {
		if v := verdictOf(t, vs, f); !v.OK {
			t.Errorf("%s with the axes of a quadrant: %+v", f, v)
		}
	}
}
