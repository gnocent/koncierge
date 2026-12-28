package diag

import (
	"reflect"
	"testing"

	"koncierge/internal/source"
)

// The readers of many topics at once are those of each topic asked alone: order, judgement, members without a position.
func TestTopicReadersOfIsTopicReaders(t *testing.T) {
	member := func(topics ...string) source.Member {
		m := source.Member{Assigned: map[string][]int32{}}
		for _, t := range topics {
			m.Assigned[t] = []int32{0}
		}
		return m
	}
	in := Input{
		Topology: &source.Topology{Groups: []source.Group{
			{Name: "a", State: "Stable", Members: []source.Member{member("t1", "t2"), member("t1")}},
			{Name: "b", State: "Empty"},
			{Name: "c", State: "Stable", Members: []source.Member{member("t3", "t1")}},
		}},
		Lags: []GroupLag{{Group: "a", Topic: "t1", Lag: 5, Rate: 1}, {Group: "b", Topic: "t1", Lag: 9}, {Group: "b", Topic: "t2"},
			{Group: "gone", Topic: "t2", Lag: 3}, {Group: "a", Topic: "other", Lag: 1}},
	}
	topics := []string{"t1", "t2", "t3", "none"}
	got := TopicReadersOf(in, topics)
	if len(got) != len(topics) {
		t.Errorf("topics: %v", got)
	}
	for _, topic := range topics {
		if want := TopicReaders(in, topic); !reflect.DeepEqual(got[topic], want) {
			t.Errorf("%s:\n%+v\nwant\n%+v", topic, got[topic], want)
		}
	}
	if len(got["t1"]) != 3 || len(got["t3"]) != 1 {
		t.Errorf("t1 %+v, t3 %+v", got["t1"], got["t3"])
	}
}
