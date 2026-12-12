package clusters

import (
	"koncierge/internal/store"
	"strings"
	"testing"

	"koncierge/internal/streams"
)

// D1b: the receiver that stops holding a partition it received is dated, within the window of the reading only.
func TestStreamsStartsDateWhenTheReceiverLostAPartitionItReceived(t *testing.T) {
	spans := []store.GroupSpan{
		gspan(0, tDay, "consumer", asg("h1", map[string][]int32{"in": {0}}), asg("h2", map[string][]int32{"in": {1}})),
		gspan(tDay, tDay+20*tMin, "consumer", asg("h1", map[string][]int32{"in": {0, 1}}), asg("h2", map[string][]int32{"in": {}})),
		gspan(tDay+20*tMin, 2*tDay, "consumer", asg("h1", map[string][]int32{"in": {0}}), asg("h2", map[string][]int32{"in": {1}})),
	}
	var h1 *streamsStart
	got := streamsStartsFrom(spans)
	for i := range got {
		if strings.Contains(got[i].Receiver, "h1") && got[i].At == tDay {
			h1 = &got[i]
		}
	}
	if h1 == nil || h1.Lost["in/1"] != tDay+20*tMin {
		t.Fatalf("lost at +20 min: %+v", got)
	}
	if _, ok := h1.Lost["in/0"]; ok {
		t.Fatalf("a partition it had is not received: %+v", h1.Lost)
	}
	// after the window of the reading, a loss is not seen
	spans[1].To, spans[2].From = tDay+420*tMin, tDay+420*tMin
	for _, s := range streamsStartsFrom(spans) {
		if strings.Contains(s.Receiver, "h1") && s.At == tDay && len(s.Lost) > 0 {
			t.Fatalf("beyond the window: %+v", s.Lost)
		}
	}
}

// D1b: a task reads every topic of its sub-topology at its number, received or not, within the partitions of the topic.
func TestStreamsCaseATaskReadsAllTheTopicsOfItsSubTopologyAtItsNumber(t *testing.T) {
	app := &streams.Application{
		Subtopologies: []streams.Subtopology{{Index: 0}},
		Sources:       []streams.Source{{Topic: "left", Partitions: 4}, {Topic: "right", Partitions: 4}, {Topic: "small", Partitions: 1}},
		Stores:        []streams.Store{{Name: "a", Changelog: "a-changelog"}},
	}
	st := streamsStart{Receiver: "h1", At: 10, Parts: map[string][]int32{"left": {2}}, Lost: map[string]int64{"right/2": 99}}
	rc := streamsCaseOf(app, st, map[string][]int64{"a-changelog": {0, 0, 40}}, nil, nil)
	if len(rc.Received) != 2 || rc.Received[0].Topic != "left" || rc.Received[1].Topic != "right" {
		t.Fatalf("both joined topics, not the one too small: %+v", rc.Received)
	}
	if rc.Received[0].Bytes+rc.Received[1].Bytes != 40 || rc.Received[1].LostAt != 99 || rc.Received[0].Sub != 0 {
		t.Fatalf("the bytes once, the loss carried: %+v", rc.Received)
	}
}
