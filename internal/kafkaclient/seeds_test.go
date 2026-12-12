package kafkaclient

import (
	"context"
	"fmt"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// ids gives the IDs of the brokers of a metadata answer.
func ids(md Metadata) []int32 {
	var out []int32
	for _, b := range md.Brokers {
		out = append(out, b.ID)
	}
	return out
}

// A cycle that knows only brokers its client no longer knows (every one of them stopped, one came
// back, the others are no longer in the metadata that client reads) asks the seeds as it does when it
// starts: it reads the cluster again, the list of the brokers it knows is the one of that reading, and
// no broker is silent.
func TestACycleReadsAgainBySeedsWhenItsKnownBrokersAreGone(t *testing.T) {
	t.Parallel()
	_, cl := fake(t)
	cl.known.set([]BrokerMeta{{ID: 7, Host: "gone", Port: 9092}, {ID: 8, Host: "gone", Port: 9092}, {ID: 9, Host: "gone", Port: 9092}})
	ctx := Cycle(context.Background())
	md, err := cl.Metadata(ctx)
	if err != nil {
		t.Fatalf("metadata: %v", err)
	}
	if !slices.Equal(ids(md), []int32{0, 1, 2}) || !slices.Equal(cl.known.get(), []int32{0, 1, 2}) {
		t.Errorf("brokers %v, known %v", ids(md), cl.known.get())
	}
	if mute := Mute(ctx); len(mute) != 0 {
		t.Errorf("silent brokers: %v", mute)
	}
	// The next cycle goes back to the brokers it knows, none set aside.
	ctx = Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil || len(Mute(ctx)) != 0 {
		t.Errorf("next cycle: %v, silent %v", err, Mute(ctx))
	}
}

// Brokers that are all set aside in a cycle do not keep it from the cluster: the seeds are asked.
func TestACycleWithEveryKnownBrokerSetAsideAsksTheSeeds(t *testing.T) {
	t.Parallel()
	_, cl := fake(t)
	if _, err := cl.Metadata(Cycle(context.Background())); err != nil {
		t.Fatal(err)
	}
	ctx := Cycle(context.Background())
	for _, id := range cl.known.get() {
		setAside(ctx, id, context.DeadlineExceeded)
	}
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatalf("metadata: %v", err)
	}
}

// A seed that says nothing is left out of the rest of the cycle; the one that answers is still asked.
func TestASeedThatSaysNothingIsLeftOutOfTheCycle(t *testing.T) {
	t.Parallel()
	fc, _ := fake(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := l.Addr().String()
	l.Close() // nothing listens there: the connection is refused
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: append([]string{dead}, fc.ListenAddrs()...)})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	cl.known.set([]BrokerMeta{{ID: 7, Host: "gone", Port: 9092}})
	ctx := Cycle(context.Background())
	for range 2 {
		if _, err := cl.Metadata(ctx); err != nil {
			t.Fatalf("metadata: %v", err)
		}
	}
	if !muteOf(ctx).seedMuted(0) || muteOf(ctx).seedMuted(1) {
		t.Errorf("seeds set aside: %v", muteOf(ctx).seeds)
	}
}

// holdQuorum leaves the requests for the quorum unanswered for a second, far more than the delay of
// the tests: the brokers hold them, as those of a Kafka whose controllers have lost their majority do.
func holdQuorum(fc *kfake.Cluster) {
	fc.ControlKey(int16(kmsg.DescribeQuorum), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		fc.SleepControl(func() { time.Sleep(time.Second) })
		return nil, fmt.Errorf("held"), true
	})
}

// A quorum that does not answer is not a broker that is silent: the brokers answer the other
// requests of the cycle, and the delay of the quorum, which they hold, sets none of them aside.
func TestAQuorumThatDoesNotAnswerSetsNoBrokerAside(t *testing.T) {
	t.Parallel()
	fc, cl := fake(t)
	cl.quorumWait = 200 * time.Millisecond
	quorumKnown(fc)
	holdQuorum(fc)
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := cl.Quorum(ctx)
	if err == nil {
		t.Fatal("the quorum answered")
	}
	t.Logf("quorum: %v", err)
	if mute := Mute(ctx); len(mute) != 0 {
		t.Errorf("silent brokers: %v", mute)
	}
	// The steps that follow still ask every broker.
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
}

// quorumKnown makes the brokers of fc say, in ApiVersions, that they know the request for the quorum,
// which kfake does not serve: a test then holds it with holdQuorum.
func quorumKnown(fc *kfake.Cluster) {
	fc.ControlKey(int16(kmsg.ApiVersions), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ApiVersionsResponse)
		for _, k := range []kmsg.Key{kmsg.ApiVersions, kmsg.Metadata, kmsg.DescribeQuorum} {
			ak := kmsg.NewApiVersionsResponseApiKey()
			ak.ApiKey = int16(k)
			ak.MaxVersion = 2
			if k == kmsg.ApiVersions {
				ak.MaxVersion = 3
			}
			resp.ApiKeys = append(resp.ApiKeys, ak)
		}
		return resp, nil, true
	})
}
