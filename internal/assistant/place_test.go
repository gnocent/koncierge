package assistant

import (
	"fmt"
	"reflect"
	"testing"

	"koncierge/internal/sim"
)

// Three brokers, the third one without a value in the second column: a missing measure makes the sum partial, a
// stopped broker (replicas out of the ISR, no count of replicas) only when the measure is not one of traffic.
func TestPlaceSumSaysWhatItLacks(t *testing.T) {
	v := 1.0
	all, gap, none := []*float64{&v, &v}, []*float64{&v, nil}, []*float64{nil, nil}
	values := [][]*float64{all, all, gap}
	for name, c := range map[string]struct {
		out, listed [][]*float64
		traffic     bool
		want        *partialCount
	}{
		"missing measure":  {[][]*float64{nil, nil, all}, [][]*float64{nil, nil, all}, true, &partialCount{Measured: 2, Of: 3}},
		"nothing said":     {[][]*float64{nil, nil, none}, [][]*float64{nil, nil, none}, false, &partialCount{Measured: 2, Of: 3}},
		"stopped, traffic": {[][]*float64{nil, nil, all}, [][]*float64{nil, nil, gap}, true, nil},
		"stopped, disk":    {[][]*float64{nil, nil, all}, [][]*float64{nil, nil, gap}, false, &partialCount{Measured: 2, Of: 3, Stopped: 1}},
	} {
		got := partialColumns(values, c.out, c.listed, c.traffic)
		if len(got) != 2 || got[0] != nil || !reflect.DeepEqual(got[1], c.want) {
			t.Errorf("%s: %+v, want %+v in the second column", name, got, c.want)
		}
	}
}

// The history of a rack with a stopped broker: its disk is partial, what it takes in is whole.
func TestHistoryOfARackWithAStoppedBroker(t *testing.T) {
	b, s := lostBench(t)
	b.collect(100)
	rack, ids, _, _ := b.placeOf("prod")
	s.BrokerDown(ids[0])
	b.collect(100)
	last := func(measure string) map[string]any {
		h := b.run("history", fmt.Sprintf(`{"cluster":"prod","measure":%q,"rack":%q,"from":"-40m"}`, measure, rack))
		l, ok := h["last"].(map[string]any)
		if !ok {
			t.Fatalf("%s: %v", measure, h)
		}
		return l
	}
	want := map[string]any{"measured": float64(len(ids) - 1), "of": float64(len(ids)), "stopped": 1.0}
	if got := last("broker_disk")["partial"]; !reflect.DeepEqual(got, want) {
		t.Errorf("broker_disk: partial %v, want %v", got, want)
	}
	for _, measure := range []string{"broker_in", "broker_served"} {
		if got, has := last(measure)["partial"]; has {
			t.Errorf("%s: partial %v on a whole total", measure, got)
		}
	}
}

// The history of the bytes of a broker whose messages have no known size holds no 0, and marks a partial rate.
func TestHistoryOfMessagesWithoutSize(t *testing.T) {
	b, s := lostBench(t)
	b.collect(1)
	for _, tp := range []string{"state", "events"} {
		spec := sim.TopicSpec{Name: "unsized-" + tp, Compact: tp == "state", RateMsgsPerSec: 100, Assignment: [][]int32{{1, 2, 3}}}
		if tp == "events" {
			spec.Assignment = [][]int32{{2, 1, 3}}
		}
		if err := s.CreateTopic(spec); err != nil {
			t.Fatal(err)
		}
	}
	b.collect(100)
	h := b.run("history", `{"cluster":"prod","measure":"broker_replicated","object":"3","from":"-15m"}`)
	if last, _ := h["last"].(map[string]any); last["some_messages_unsized"] != true {
		t.Errorf("broker 3 copies: %v", h["last"])
	}
}
