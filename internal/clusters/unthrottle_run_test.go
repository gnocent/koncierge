package clusters

import (
	"context"
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// flakyThrottle writes what a test says: refuseBroker and refuseTopic are what Kafka refuses, cutTopics and cutBrokers lose the
// answer (after writing when applied says so).
type flakyThrottle struct {
	source.Source
	refuseBroker map[int32]error
	refuseTopic  map[string]error
	cutTopics    bool
	cutBrokers   bool
	applied      bool
	look         func()
}

func (f *flakyThrottle) ThrottleTopics(ctx context.Context, topics map[string]source.TopicThrottle) error {
	if f.look != nil {
		f.look()
	}
	if f.cutTopics {
		if f.applied {
			f.Source.ThrottleTopics(ctx, topics)
		}
		return errors.New("connection reset")
	}
	if err := f.Source.ThrottleTopics(ctx, topics); err != nil {
		return err
	}
	if len(f.refuseTopic) > 0 {
		return &kafkaclient.TopicsRefused{Topics: f.refuseTopic}
	}
	return nil
}

func (f *flakyThrottle) ThrottleBrokers(ctx context.Context, brokers []int32, rate int64) error {
	if f.cutBrokers {
		if f.applied {
			f.Source.ThrottleBrokers(ctx, brokers, rate)
		}
		return errors.New("connection reset")
	}
	var rest []int32
	for _, id := range brokers {
		if f.refuseBroker[id] == nil {
			rest = append(rest, id)
		}
	}
	if err := f.Source.ThrottleBrokers(ctx, rest, rate); err != nil {
		return err
	}
	if len(f.refuseBroker) > 0 {
		return &kafkaclient.BrokersRefused{Brokers: f.refuseBroker}
	}
	return nil
}

func runUnthrottle(t *testing.T, r *rig, f *flakyThrottle, b actionBody) (*unthrottleOutcome, error) {
	t.Helper()
	f.Source = r.c.src
	r.c.src = f
	topo := r.topology()
	set := r.c.unthrottleOf(r.ctx, topo, b)
	res, err := r.c.unthrottleRun(set)(r.ctx)
	if res == nil {
		return nil, err
	}
	return res.(*unthrottleOutcome), err
}

func deniedBy(code int16) error {
	text := "no right"
	return kafkaclient.NewRefusal(code, &text)
}

// Topics then brokers are removed; Kafka refusing one broker leaves the others removed and the result partial.
func TestTheUnthrottleSendsTopicsThenBrokersAndSaysWhatKafkaRefused(t *testing.T) {
	r := rigWith(t, openCluster)
	name := throttleSome(t, r)
	b := actionBody{Kind: actUnthrottle, Topics: []string{name}, Brokers: []int32{1, 2}}
	out, err := runUnthrottle(t, r, &flakyThrottle{refuseBroker: map[int32]error{2: deniedBy(kerr.ClusterAuthorizationFailed.Code)}}, b)
	if err != nil || out.Status != "partial" || out.Removed != 2 || len(out.Refused) != 1 || out.Refused[0].Code != "CLUSTER_AUTHORIZATION_FAILED" || out.Refused[0].Objects[0] != "broker:2" {
		t.Fatalf("%v %+v", err, out)
	}
	if e := out.Partial(); e == nil || e.State != "partial" || e.kept() == "" {
		t.Errorf("%+v", e)
	}
	for id, want := range map[int32]string{1: "", 2: "5000000"} {
		e, _ := r.sim.BrokerConfig(r.ctx, id)
		if v, _ := configValueOf(e, source.ThrottleKeys[0]); v != want {
			t.Errorf("broker %d: rate %q, want %q", id, v, want)
		}
	}
}

// Everything refused is an error.
func TestTheUnthrottleEverythingRefusedIsAnError(t *testing.T) {
	r := rigWith(t, openCluster)
	throttleSome(t, r)
	f := &flakyThrottle{refuseBroker: map[int32]error{1: deniedBy(31), 2: deniedBy(31)}}
	if out, err := runUnthrottle(t, r, f, actionBody{Kind: actUnthrottle, Brokers: []int32{1, 2}}); err == nil || out == nil {
		t.Errorf("%v %+v", err, out)
	}
}

// A cut in the topics stops the sending (the brokers are not sent); an answer lost is settled by reading the object again.
func TestTheUnthrottleCutSettlesWhatItCanAndStops(t *testing.T) {
	for applied, wantUnknown := range map[bool]int{true: 0, false: 1} {
		r := rigWith(t, openCluster)
		name := throttleSome(t, r)
		b := actionBody{Kind: actUnthrottle, Topics: []string{name}, Brokers: []int32{1, 2}}
		out, err := runUnthrottle(t, r, &flakyThrottle{cutTopics: true, applied: applied}, b)
		if err != nil || out.Status != "unknown" || out.Unknown != wantUnknown || out.NotSent != 2 || out.Removed != 1-wantUnknown || out.Error != "connection reset" {
			t.Errorf("applied %v: %v %+v", applied, err, out)
		}
	}
	r := rigWith(t, openCluster)
	throttleSome(t, r)
	out, err := runUnthrottle(t, r, &flakyThrottle{cutBrokers: true}, actionBody{Kind: actUnthrottle, Brokers: []int32{1, 2}})
	if err != nil || out.Status != "unknown" || out.Unknown != 2 || out.Removed != 0 {
		t.Errorf("%v %+v", err, out)
	}
}
