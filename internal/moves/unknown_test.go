package moves

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// unknownCode writes the throttles of topics through the real client, against a cluster that answers
// UNKNOWN_SERVER_ERROR for each topic, when the write sets a throttle (set) or takes it off (off): the answer
// goes through the way the client sorts the errors of Kafka, which the simulation does not have. The
// request is not applied, but nothing in the answer says so.
type unknownCode struct {
	source.Source
	cl       *kafkaclient.Client
	set, off bool
}

func (u *unknownCode) ThrottleTopics(ctx context.Context, topics map[string]source.TopicThrottle) error {
	taking := true
	list := make(map[string]kafkaclient.ThrottledReplicas, len(topics))
	for name, t := range topics {
		taking = taking && t == source.TopicThrottle{}
		list[name] = kafkaclient.ThrottledReplicas{Leader: t.Leader, Follower: t.Follower}
	}
	if (taking && u.off) || (!taking && u.set) {
		return u.cl.ThrottleTopics(ctx, list)
	}
	return u.Source.ThrottleTopics(ctx, topics)
}

// answeringUnknown gives the client of a cluster that answers every write of config with UNKNOWN_SERVER_ERROR.
func answeringUnknown(t *testing.T) *kafkaclient.Client {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	fc.ControlKey(int16(kmsg.IncrementalAlterConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.IncrementalAlterConfigsResponse)
		for _, res := range req.(*kmsg.IncrementalAlterConfigsRequest).Resources {
			out := kmsg.NewIncrementalAlterConfigsResponseResource()
			out.ResourceName, out.ResourceType = res.ResourceName, res.ResourceType
			out.ErrorCode = kerr.UnknownServerError.Code
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "odd", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

// A throttle that Kafka answers with an error it does not say may have been written: the topics of the lot
// stay noted as throttled, so that the end takes the throttle off them, and the step tries again.
func TestAnUnknownErrorOnTheThrottleOfALotDoesNotForgetWhatMayHaveBeenWritten(t *testing.T) {
	k := newRig(t, small("t"))
	u := &unknownCode{Source: k.c, cl: answeringUnknown(t), set: true}
	k.r.src = u
	items := k.items("t")
	id := k.start(items)
	err := k.r.Step(k.ctx)
	if !errors.Is(err, kerr.UnknownServerError) {
		t.Fatalf("the step does not say why: %v", err)
	}
	all, err := k.st.MoveItems(k.ctx, id, "", 1<<30, 0)
	if err != nil {
		t.Fatal(err)
	}
	noted := 0
	for _, it := range all {
		if it.Reached >= store.ReachThrottled {
			noted++
		}
	}
	if noted == 0 {
		t.Error("nothing is noted as throttled, though the write may have been applied: the end would leave it on")
	}
	if j := k.job(id); j.State != store.MoveRunning || j.Reason == "" {
		t.Errorf("%+v", j)
	}
	u.set = false
	j := k.run(id)
	if j.State != store.MoveDone || j.Counts[store.ItemDone] != len(items) || j.Reason != "" {
		t.Errorf("%+v", j)
	}
	checkClean(t, k.read(), "t")
}

// A throttle that Kafka answers with an error it does not say, when it is taken off, is no refusal for good:
// the job is not closed with the throttle left, it tries again until the answer is a clear one.
func TestAnUnknownErrorOnTakingOffAThrottleDoesNotCloseTheJob(t *testing.T) {
	k := newRig(t, small("t"))
	u := &unknownCode{Source: k.c, cl: answeringUnknown(t), off: true}
	k.r.src = u
	id := k.start(k.items("t"))
	for range 200 {
		k.r.Step(k.ctx)
		k.clk.Advance(Every)
		k.read()
	}
	if j := k.job(id); j.State != store.MoveFinishing || j.Reason == "" || strings.HasPrefix(j.Reason, ReasonThrottleLeft) {
		t.Fatalf("the job is closed, or does not say why it waits: %+v", j)
	}
	if k.audited("move.done") != 0 {
		t.Error("the end of the job is in the journal")
	}
	u.off = false
	k.step()
	if j := k.job(id); j.State != store.MoveDone || j.Reason != "" {
		t.Errorf("%+v", j)
	}
	checkClean(t, k.read(), "t")
}
