package source

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// A classic group whose coordinator moved, loads or is not available between the listing and the description, in a
// cycle, comes back in error with no member: the reading of the groups is incomplete, as for a share group, and the
// history does not write the group with no member as if it had none. A refusal by the ACLs is permanent and says nothing
// of the reading.
func TestAClassicGroupWhoseCoordinatorChangedMakesTheGroupsIncomplete(t *testing.T) {
	for _, c := range []struct {
		name string
		err  *kerr.Error
		want bool
	}{
		{"not coordinator", kerr.NotCoordinator, true},
		{"load in progress", kerr.CoordinatorLoadInProgress, true},
		{"not available", kerr.CoordinatorNotAvailable, true},
		{"refused", kerr.GroupAuthorizationFailed, false},
	} {
		fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "events"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(fc.Close)
		fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
			fc.KeepControl()
			resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
			g := kmsg.NewListGroupsResponseGroup()
			g.Group, g.GroupState, g.GroupType = "g", "Stable", "classic"
			resp.Groups = append(resp.Groups, g)
			return resp, nil, true
		})
		fc.ControlKey(int16(kmsg.DescribeGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
			fc.KeepControl()
			resp := req.ResponseKind().(*kmsg.DescribeGroupsResponse)
			for _, name := range req.(*kmsg.DescribeGroupsRequest).Groups {
				g := kmsg.NewDescribeGroupsResponseGroup()
				g.Group, g.ErrorCode = name, c.err.Code
				resp.Groups = append(resp.Groups, g)
			}
			return resp, nil, true
		})
		cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
		if err != nil {
			t.Fatal(err)
		}
		k := NewKafka(cl, KafkaOptions{})
		t.Cleanup(k.Close)
		ctx, cancel := context.WithTimeout(kafkaclient.Cycle(context.Background()), 30*time.Second)
		topo, err := k.Topology(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if topo.GroupsIncomplete != c.want {
			t.Errorf("%s: incomplete %v, want %v (%v)", c.name, topo.GroupsIncomplete, c.want, topo.Errors)
		}
		if g := groupNamed(topo, "g"); !g.Undescribed || len(g.Members) != 0 {
			t.Errorf("%s: the group is %+v, want it undescribed", c.name, g)
		}
	}
}
