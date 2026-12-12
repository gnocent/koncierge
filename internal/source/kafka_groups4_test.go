package source

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// A share group and a streams group (Kafka 4.2) are not classic groups: their
// members come from their own description, and DescribeGroups is not asked of them.
func TestShareAndStreamsGroupsAreDescribedByTheirOwnRequest(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "events", "words", "words-repartition"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	// kfake does not know StreamsGroupDescribe: another cluster says which requests it knows, and
	// this one is told it knows that one too.
	advertiseStreams(t, fc)

	fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
		for name, kind := range map[string]string{"classic-grp": "classic", "s-grp": "share", "app-streams": "streams", "joining-share": "share"} {
			g := kmsg.NewListGroupsResponseGroup()
			g.Group, g.GroupState, g.GroupType = name, "Stable", kind
			if kind == "classic" {
				g.ProtocolType = "consumer"
			}
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	var classicAsked []string
	fc.ControlKey(int16(kmsg.DescribeGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeGroupsResponse)
		for _, name := range req.(*kmsg.DescribeGroupsRequest).Groups {
			classicAsked = append(classicAsked, name)
			g := kmsg.NewDescribeGroupsResponseGroup()
			g.Group, g.State, g.ProtocolType, g.Protocol = name, "Stable", "consumer", "range"
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.ShareGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ShareGroupDescribeResponse)
		for _, name := range req.(*kmsg.ShareGroupDescribeRequest).GroupIDs {
			g := kmsg.NewShareGroupDescribeResponseGroup()
			g.GroupID, g.GroupState, g.Assignor = name, "Stable", "simple"
			if name == "joining-share" {
				// Joined, subscribed, not assigned yet.
				m := kmsg.NewShareGroupDescribeResponseGroupMember()
				m.MemberID, m.ClientID, m.ClientHost = "sm-2", "console-share", "/10.0.0.5"
				m.SubscribedTopicNames = []string{"events"}
				g.Members = append(g.Members, m)
			}
			if name == "s-grp" {
				m := kmsg.NewShareGroupDescribeResponseGroupMember()
				m.MemberID, m.ClientID, m.ClientHost = "sm-1", "console-share", "/10.0.0.3"
				tp := kmsg.NewShareGroupDescribeResponseGroupMemberAssignmentTopicPartition()
				tp.Topic, tp.Partitions = "events", []int32{2, 0, 1}
				m.Assignment.TopicPartitions = append(m.Assignment.TopicPartitions, tp)
				g.Members = append(g.Members, m)
			}
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.StreamsGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.StreamsGroupDescribeRequest)
		if !r.IncludeTopologyDescription {
			t.Errorf("the topology is what gives the topics of the tasks")
		}
		resp := req.ResponseKind().(*kmsg.StreamsGroupDescribeResponse)
		for _, name := range r.Groups {
			g := kmsg.NewStreamsGroupDescribeResponseGroup()
			g.Group, g.State = name, "Stable"
			topo := kmsg.NewStreamsGroupDescribeResponseGroupTopology()
			s0 := kmsg.NewStreamsGroupDescribeResponseGroupTopologySubtopology()
			s0.SubtopologyID, s0.SourceTopics = "0", []string{"words"}
			s1 := kmsg.NewStreamsGroupDescribeResponseGroupTopologySubtopology()
			s1.SubtopologyID = "1"
			ri := kmsg.NewTopicInfo()
			ri.Topic = "words-repartition"
			s1.RepartitionSourceTopics = []kmsg.TopicInfo{ri}
			topo.Subtopologies = []kmsg.StreamsGroupDescribeResponseGroupTopologySubtopology{s0, s1}
			g.Topology = &topo
			m := kmsg.NewStreamsGroupDescribeResponseGroupMember()
			m.MemberID, m.ClientID, m.ClientHost = "st-1", "app-StreamThread-1", "/10.0.0.4"
			t0, t1 := kmsg.NewTaskIDs(), kmsg.NewTaskIDs()
			t0.SubtopologyID, t0.Partitions = "0", []int32{1, 0}
			t1.SubtopologyID, t1.Partitions = "1", []int32{2}
			m.Assignment.ActiveTasks = []kmsg.TaskIDs{t0, t1}
			g.Members = append(g.Members, m)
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
	if topo.GroupsIncomplete {
		t.Errorf("incomplete: %v", topo.Errors)
	}
	if !slices.Equal(classicAsked, []string{"classic-grp"}) {
		t.Errorf("DescribeGroups was asked of %v: only the classic group is its", classicAsked)
	}
	by := map[string]Group{}
	for _, g := range topo.Groups {
		by[g.Name] = g
	}
	share := by["s-grp"]
	if share.Type != "share" || len(share.Members) != 1 || share.Members[0].ClientID != "console-share" || share.Members[0].ClientHost != "10.0.0.3" {
		t.Fatalf("share group: %+v", share)
	}
	if got := share.Members[0].Assigned["events"]; !slices.Equal(got, []int32{0, 1, 2}) {
		t.Errorf("share assignment: %v", share.Members[0].Assigned)
	}
	// A member subscribed and not assigned yet reads its topic all the same, with no partition to show.
	if idle := by["joining-share"]; len(idle.Members) != 1 || idle.Members[0].Assigned["events"] == nil || len(idle.Members[0].Assigned["events"]) != 0 {
		t.Errorf("a share member that is not assigned yet: %+v", idle)
	}
	st := by["app-streams"]
	if st.Type != "streams" || len(st.Members) != 1 || st.Members[0].ClientID != "app-StreamThread-1" {
		t.Fatalf("streams group: %+v", st)
	}
	if got := st.Members[0].Assigned; !slices.Equal(got["words"], []int32{0, 1}) || !slices.Equal(got["words-repartition"], []int32{2}) || len(got) != 2 {
		t.Errorf("streams tasks as topics: %v", got)
	}
	if by["classic-grp"].ProtocolType != "consumer" {
		t.Errorf("the classic group is as before: %+v", by["classic-grp"])
	}
}

// advertiseStreams makes fc say in ApiVersions that it handles StreamsGroupDescribe (key 89), as
// a Kafka 4.2 does and kfake does not.
func advertiseStreams(t *testing.T, fc *kfake.Cluster) {
	t.Helper()
	plain, err := kfake.NewCluster(kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(plain.Close)
	cl, err := kgo.NewClient(kgo.SeedBrokers(plain.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	fc.ControlKey(int16(kmsg.ApiVersions), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		asked := kmsg.NewPtrApiVersionsRequest()
		asked.Version = req.GetVersion()
		asked.ClientSoftwareName, asked.ClientSoftwareVersion = "t", "1"
		got, err := cl.Request(ctx, asked)
		if err != nil {
			return nil, err, true
		}
		resp := req.ResponseKind().(*kmsg.ApiVersionsResponse)
		resp.ApiKeys = got.(*kmsg.ApiVersionsResponse).ApiKeys
		if !slices.ContainsFunc(resp.ApiKeys, func(k kmsg.ApiVersionsResponseApiKey) bool { return k.ApiKey == int16(kmsg.StreamsGroupDescribe) }) {
			k := kmsg.NewApiVersionsResponseApiKey()
			k.ApiKey, k.MinVersion, k.MaxVersion = int16(kmsg.StreamsGroupDescribe), 0, 1
			resp.ApiKeys = append(resp.ApiKeys, k)
		}
		return resp, nil, true
	})
}

// A broker that lists share and streams groups but does not know their description (Kafka 4.0 and 4.1 in
// early access, or a version refused) says no error: their members are not read, as before the v15.
func TestShareAndStreamsGroupsOfABrokerThatCannotDescribeThemSayNoError(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "events"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
		for name, kind := range map[string]string{"s-grp": "share", "app-streams": "streams"} {
			g := kmsg.NewListGroupsResponseGroup()
			g.Group, g.GroupState, g.GroupType = name, "Stable", kind
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	// kfake knows ShareGroupDescribe and refuses the version here; it does not know
	// StreamsGroupDescribe, which the client then sees the broker does not have.
	fc.ControlKey(int16(kmsg.ShareGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ShareGroupDescribeResponse)
		for _, name := range req.(*kmsg.ShareGroupDescribeRequest).GroupIDs {
			g := kmsg.NewShareGroupDescribeResponseGroup()
			g.GroupID, g.ErrorCode = name, kerr.UnsupportedVersion.Code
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
	for _, e := range topo.Errors {
		if strings.Contains(e, "members") {
			t.Errorf("an error about the members: %q", e)
		}
	}
	if topo.GroupsIncomplete {
		t.Errorf("incomplete: %v", topo.Errors)
	}
	if len(topo.Groups) != 2 || len(topo.Groups[0].Members)+len(topo.Groups[1].Members) != 0 {
		t.Errorf("the groups are listed, without members: %+v", topo.Groups)
	}
}
