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

// groupsOf reads the topology of a fake broker that lists the groups given (name -> type) and
// answers the descriptions as the tests set them: the code of the error of each group, or none.
func groupsOf(t *testing.T, kinds map[string]string, classic, share, streams map[string]kerr.Error) *Topology {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "events"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	advertiseStreams(t, fc)
	code := func(m map[string]kerr.Error, name string) int16 {
		if e, ok := m[name]; ok && e != (kerr.Error{}) {
			return e.Code
		}
		return 0
	}
	fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
		for name, kind := range kinds {
			g := kmsg.NewListGroupsResponseGroup()
			g.Group, g.GroupState, g.GroupType = name, "Empty", kind
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.DescribeGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeGroupsResponse)
		for _, name := range req.(*kmsg.DescribeGroupsRequest).Groups {
			g := kmsg.NewDescribeGroupsResponseGroup()
			g.Group, g.State, g.ErrorCode = name, "Empty", code(classic, name) // no protocol type, no member
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.ShareGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ShareGroupDescribeResponse)
		for _, name := range req.(*kmsg.ShareGroupDescribeRequest).GroupIDs {
			g := kmsg.NewShareGroupDescribeResponseGroup()
			g.GroupID, g.GroupState, g.ErrorCode = name, "Empty", code(share, name)
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.StreamsGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.StreamsGroupDescribeResponse)
		for _, name := range req.(*kmsg.StreamsGroupDescribeRequest).Groups {
			g := kmsg.NewStreamsGroupDescribeResponseGroup()
			g.Group, g.State, g.ErrorCode = name, "Empty", code(streams, name)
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return topo
}

func groupNamed(topo *Topology, name string) Group {
	if g := topo.Group(name); g != nil {
		return *g
	}
	return Group{}
}

// A share or streams group whose description fails for itself (its coordinator moved, is loading)
// is a group not read, as a classic group on a coordinator that does not answer: the topology says
// it is incomplete. A refusal by the ACLs is permanent and is no reading to wait for.
func TestAShareOrStreamsGroupWhoseDescriptionFailsMakesTheGroupsIncomplete(t *testing.T) {
	kinds := map[string]string{"s-ok": "share", "a-ok": "streams"}
	if topo := groupsOf(t, kinds, nil, nil, nil); topo.GroupsIncomplete {
		t.Errorf("all described: %v", topo.Errors)
	}
	for _, c := range []struct {
		name  string
		kinds map[string]string
		share map[string]kerr.Error
		strms map[string]kerr.Error
		want  bool
	}{
		{"share moved", map[string]string{"s": "share"}, map[string]kerr.Error{"s": *kerr.NotCoordinator}, nil, true},
		{"streams loading", map[string]string{"a": "streams"}, nil, map[string]kerr.Error{"a": *kerr.CoordinatorLoadInProgress}, true},
		{"share refused", map[string]string{"s": "share"}, map[string]kerr.Error{"s": *kerr.GroupAuthorizationFailed}, nil, false},
	} {
		if topo := groupsOf(t, c.kinds, nil, c.share, c.strms); topo.GroupsIncomplete != c.want {
			t.Errorf("%s: incomplete %v, want %v (%v)", c.name, topo.GroupsIncomplete, c.want, topo.Errors)
		}
	}
}

// A classic group whose description failed or was refused is not described: the source says so, which
// keeps it from passing for a group that assigns its partitions itself (a described group with no
// protocol type and no member).
func TestAClassicGroupWhoseDescriptionFailedIsNotDescribed(t *testing.T) {
	topo := groupsOf(t, map[string]string{"manual": "classic", "failed": "classic", "refused": "classic"},
		map[string]kerr.Error{"failed": *kerr.UnknownServerError, "refused": *kerr.GroupAuthorizationFailed}, nil, nil)
	if g := groupNamed(topo, "manual"); g.Name == "" || g.Undescribed || g.ProtocolType != "" || len(g.Members) != 0 {
		t.Errorf("a described group with no protocol type: %+v", g)
	}
	for _, name := range []string{"failed", "refused"} {
		if g := groupNamed(topo, name); g.Name == "" || !g.Undescribed {
			t.Errorf("%s: %+v", name, g)
		}
	}
}
