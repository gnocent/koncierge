package clusters

import (
	"koncierge/internal/collector"
	"koncierge/internal/rules"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The read of the fleet leaves the internal topics out as the produced does, and says that it is a floor when a group is not measured.
func TestTheFleetReadLeavesOutInternalTopicsAndSaysWhenItIsAFloor(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "__consumer_offsets", Internal: true}, {Name: "orders"}}}
	in := &diag.Input{Rates: map[string]float64{"orders": 10}, Lags: []diag.GroupLag{
		{Group: "a", Topic: "orders", Rate: 4},
		{Group: "b", Topic: "__consumer_offsets", Rate: 100},
		{Group: "c", Topic: "orders", RateUnknown: true},
	}}
	p, r := ratesOf(topo, in)
	partial := readPartialOf(topo, in)
	if *p != 10 || *r != 4 || !partial {
		t.Errorf("produce %v, read %v, partial %v: want 10, 4, true", *p, *r, partial)
	}
	in.Lags = in.Lags[:1]
	if _, r = ratesOf(topo, in); *r != 4 || readPartialOf(topo, in) {
		t.Errorf("read %v: want 4, not partial", *r)
	}
}

// What nothing measures is not a zero: no topic measured gives no rate at all, no group measured gives no reading, and one of
// each makes the two sides floors. A cluster whose groups are not known has no reading either, one without group reads nothing.
func TestTheRatesOfTheClusterSayNothingRatherThanZero(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "new"}, {Name: "orders"}}}
	in := &diag.Input{Rates: map[string]float64{"new": 0, "orders": 0}, RateUnknown: map[string]bool{"new": true, "orders": true},
		Lags: []diag.GroupLag{{Group: "a", Topic: "orders", RateUnknown: true}}}
	if m := mapRatesOf(topo, in); m != nil {
		t.Errorf("no topic measured: %+v", m)
	}
	in.Rates["orders"], in.RateUnknown = 10, map[string]bool{"new": true}
	if m := mapRatesOf(topo, in); m == nil || m.Produce != 10 || !m.ProducePartial || m.Read != nil || !m.ReadPartial {
		t.Errorf("no group measured: %+v", m)
	}
	in.Lags = append(in.Lags, diag.GroupLag{Group: "b", Topic: "orders", Rate: 4})
	if m := mapRatesOf(topo, in); m == nil || m.Read == nil || *m.Read != 4 || !m.ReadPartial {
		t.Errorf("one group measured: %+v", m)
	}
	in.Lags = nil
	if m := mapRatesOf(topo, in); m == nil || m.Read != nil {
		t.Errorf("groups not known: %+v", m)
	}
	in.Lags = []diag.GroupLag{}
	if m := mapRatesOf(topo, in); m == nil || m.Read == nil || *m.Read != 0 || m.ReadPartial {
		t.Errorf("no group: %+v", m)
	}
}

// At a date the points read cover the hour before it: a topic or a group deleted since is not counted. Live, a topic that the
// last topology does not list yet is.
func TestTheRatesOfADateLeaveOutWhatWasDeletedBefore(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders"}}, Groups: []source.Group{{Name: "a"}}}
	in := &diag.Input{Past: true, Rates: map[string]float64{"orders": 10, "gone": 50}, Lags: []diag.GroupLag{
		{Group: "a", Topic: "orders", Rate: 4}, {Group: "left", Topic: "orders", Rate: 100}, {Group: "a", Topic: "gone", Rate: 50, RateUnknown: true}}}
	if m := mapRatesOf(topo, in); m == nil || m.Produce != 10 || *m.Read != 4 || m.ProducePartial || m.ReadPartial {
		t.Errorf("at a date: %+v", m)
	}
	in.Past = false
	if m := mapRatesOf(topo, in); m == nil || m.Produce != 60 || *m.Read != 154 || !m.ReadPartial {
		t.Errorf("live: %+v", m)
	}
}

// A topic whose rate is not measured yet reads 0 in no rule of the messages produced: it is no reading.
func TestARuleOfTheMessagesProducedSkipsATopicWhoseRateIsNotMeasured(t *testing.T) {
	s := &ruleSources{now: 1000, v: &view{Snapshot: collector.Snapshot{Offsets: &source.OffsetsSample{At: 1000}}},
		in: diag.Input{Rates: map[string]float64{"new": 0, "still": 0}, RateUnknown: map[string]bool{"new": true}}}
	got := s.topicReadings(&rules.Rule{Def: rules.Metric{Name: rules.TopicProduced}})
	if len(got) != 1 || got[0].Object != "still" {
		t.Errorf("readings %+v: want the topic that is measured at 0 only", got)
	}
}
