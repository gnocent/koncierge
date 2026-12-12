package clusters

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/source"
)

// A cancel that Kafka refused wholly rides with its result: the journal keeps the groups as JSON, the text of the broker intact
// (it holds ";" and ":"), and the error keeps its English line unchanged.
func TestTheRefusedCancelReturnsItsResultWithTheError(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	f := &flakyCancel{refuse: map[source.PartitionRef]error{}}
	for _, p := range b.Reassigned[0].Parts {
		f.refuse[source.PartitionRef{Topic: b.Reassigned[0].Topic, Partition: p.Partition}] = refusal39("a; b: c")
	}
	f.Source = r.c.src
	r.c.src = f
	res, err := r.c.cancelRun(b)(r.ctx)
	var all *allRefused
	if !errors.As(err, &all) || res == nil || res != all.Result {
		t.Fatalf("%v %v", res, err)
	}
	raw, _ := json.Marshal(res)
	var back cancelOutcome
	if json.Unmarshal(raw, &back) != nil || len(back.Refused) != 1 || back.Refused[0].Text != "a; b: c" || back.Refused[0].N != 3 {
		t.Fatalf("%s", raw)
	}
}

func TestTheRemovalOfThrottlesRefusedReturnsItsResultWithTheError(t *testing.T) {
	r := rigWith(t, openCluster)
	throttleSome(t, r)
	f := &flakyThrottle{refuseBroker: map[int32]error{1: deniedBy(31), 2: deniedBy(31)}}
	f.Source = r.c.src
	r.c.src = f
	res, err := r.c.unthrottleRun(r.c.unthrottleOf(r.ctx, r.topology(), actionBody{Kind: actUnthrottle, Brokers: []int32{1, 2}}))(r.ctx)
	var all *allRefused
	if !errors.As(err, &all) || res == nil || res != all.Result || !strings.HasPrefix(err.Error(), "kafka refused every object of the removal of throttles") {
		t.Fatalf("%v %v", res, err)
	}
}

// The two ends without a call to Kafka carry a code at the head of their text (the model of purge_past_group).
func TestTheCancelEndsWithoutACallCarryACode(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	src := r.c.src
	r.c.src = topoStale{Source: src, unread: true}
	_, err := r.c.cancelRun(b)(r.ctx)
	var he *api.HTTPError
	if !errors.As(err, &he) || he.Code != "cancel_unread" || !strings.HasPrefix(err.Error(), "cancel_unread") {
		t.Fatalf("%T %v", err, err)
	}
	r.c.src = src
	_, err = r.c.cancelRun(actionBody{Kind: actCancel})(r.ctx)
	if !errors.As(err, &he) || he.Code != "cancel_nothing" || !strings.HasPrefix(err.Error(), "cancel_nothing") {
		t.Fatalf("%T %v", err, err)
	}
}
