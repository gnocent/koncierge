package source

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// The sample of groups that the brokers are asked the operations of leaves out the groups that a broker refused less than an hour ago (the
// memory of the refusals): asking would be one more refusal each in its log. The reading says how many groups it asked about.
func TestTheSampleOfGroupsLeavesOutTheRefusedOnes(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "events"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	var mu sync.Mutex
	var asked []string
	fc.ControlKey(int16(kmsg.DescribeGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeGroupsRequest)
		resp := req.ResponseKind().(*kmsg.DescribeGroupsResponse)
		for _, name := range r.Groups {
			if r.IncludeAuthorizedOperations {
				mu.Lock()
				asked = append(asked, name)
				mu.Unlock()
			}
			g := kmsg.NewDescribeGroupsResponseGroup()
			g.Group, g.State, g.ProtocolType = name, "Empty", "consumer"
			g.AuthorizedOperations = 1 << 3 // Describe
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC))
	k := NewKafka(cl, KafkaOptions{Clock: clk})
	t.Cleanup(k.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	k.refused.note(kindGroup, map[string]error{"closed": kerr.GroupAuthorizationFailed}, clk.Now())
	got, err := k.AuthorizedOperations(ctx, []string{"open", "closed", "other"})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	names := append([]string(nil), asked...)
	mu.Unlock()
	for _, n := range names {
		if n == "closed" {
			t.Errorf("a group refused less than an hour ago was asked about: %v", names)
		}
	}
	if got.GroupsTotal != 2 || got.GroupsAsked != 2 || len(got.Groups) != 2 || !got.GroupsKnown {
		t.Errorf("the reading counts the groups it could ask about: %+v", got)
	}
	// An hour later the memory lets go of it: it is asked about again.
	clk.Advance(time.Hour)
	got, err = k.AuthorizedOperations(ctx, []string{"open", "closed", "other"})
	if err != nil || got.GroupsTotal != 3 {
		t.Errorf("%v %+v", err, got)
	}
}
