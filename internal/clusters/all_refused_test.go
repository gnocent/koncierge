package clusters

import (
	"errors"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// A cancel that Kafka refused wholly is an error for the journal, but it keeps the groups: the text of the broker, the code and
// the objects reach the caller and the journal (no English line that drops them).
func TestTheCancelAllRefusedKeepsTheTextTheCodeAndTheObjects(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	f := &flakyCancel{refuse: map[source.PartitionRef]error{}}
	for _, p := range b.Reassigned[0].Parts {
		f.refuse[source.PartitionRef{Topic: b.Reassigned[0].Topic, Partition: p.Partition}] = refusal39("unclean leader election")
	}
	_, err := runCancel(t, r, f, b)
	var all *allRefused
	if !errors.As(err, &all) {
		t.Fatalf("%v", err)
	}
	out, _ := all.Result.(*cancelOutcome)
	if out == nil || out.Status != "partial" || len(out.Refused) != 1 || out.Refused[0].Code != "INVALID_REPLICA_ASSIGNMENT" || out.Refused[0].Text != "unclean leader election" || len(out.Refused[0].Objects) == 0 {
		t.Fatalf("%+v", out)
	}
	if msg := err.Error(); !strings.Contains(msg, "unclean leader election") || !strings.Contains(msg, b.Reassigned[0].Topic+"/") || !strings.Contains(msg, "INVALID_REPLICA_ASSIGNMENT") {
		t.Errorf("%s", msg)
	}
}

func TestTheUnthrottleAllRefusedKeepsTheCodeAndTheObjects(t *testing.T) {
	r := rigWith(t, openCluster)
	throttleSome(t, r)
	f := &flakyThrottle{refuseBroker: map[int32]error{1: deniedBy(31), 2: deniedBy(31)}}
	_, err := runUnthrottle(t, r, f, actionBody{Kind: actUnthrottle, Brokers: []int32{1, 2}})
	var all *allRefused
	if !errors.As(err, &all) {
		t.Fatalf("%v", err)
	}
	out, _ := all.Result.(*unthrottleOutcome)
	if out == nil || out.Status != "partial" || out.refusedN() != 2 || !strings.Contains(err.Error(), "broker:1") {
		t.Fatalf("%+v %v", out, err)
	}
}
