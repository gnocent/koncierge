package kafkaclient

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Share groups (KIP-932, Kafka 4.2) and streams groups (KIP-1071, Kafka 4.2)
// are not classic groups: DescribeGroups answers GROUP_ID_NOT_FOUND for them.
// Each has its own description, asked of the coordinator that ListGroups
// named, one request per coordinator.

// ShareMembers describes share groups (ShareGroupDescribe). groups maps each
// group to its coordinator; the answer is that of Members.
func (c *Client) ShareMembers(ctx context.Context, groups map[string]int32) (map[string]GroupView, map[string]error, error) {
	out := make(map[string]GroupView)
	errs := map[string]error{}
	ids, by := byCoordinator(groups)
	if len(ids) == 0 {
		return out, errs, nil
	}
	shards := c.atBrokers(ctx, ids, func(id int32) kmsg.Request {
		req := kmsg.NewPtrShareGroupDescribeRequest()
		req.GroupIDs = by[id]
		return req
	})
	shards = withoutUnsupported(shards)
	lost, none := lostCoordinators(shards)
	if none {
		return nil, nil, lost
	}
	for _, sh := range shards {
		if sh.Err != nil {
			if req, ok := sh.Req.(*kmsg.ShareGroupDescribeRequest); ok && errors.Is(sh.Err, kerr.GroupAuthorizationFailed) {
				refuseGroups(errs, req.GroupIDs, sh.Err)
			}
			continue
		}
		resp, ok := sh.Resp.(*kmsg.ShareGroupDescribeResponse)
		if !ok {
			continue
		}
		for _, g := range resp.Groups {
			if g.ErrorCode == kerr.UnsupportedVersion.Code || refusedGroup(errs, g.GroupID, g.ErrorCode) {
				continue
			}
			v := GroupView{ProtocolType: "share", Protocol: g.Assignor, State: g.GroupState, Coordinator: sh.Meta.NodeID, Epoch: g.GroupEpoch}
			for _, m := range g.Members {
				mm := Member{ID: m.MemberID, ClientID: m.ClientID, ClientHost: strings.TrimPrefix(m.ClientHost, "/"), Assigned: make(map[string][]int32, len(m.Assignment.TopicPartitions))}
				if m.RackID != nil {
					mm.Rack = *m.RackID
				}
				mm.Epoch = m.MemberEpoch
				for _, tp := range m.Assignment.TopicPartitions {
					mm.Assigned[tp.Topic] = slices.Sorted(slices.Values(tp.Partitions))
				}
				// A member that has just joined subscribes before it is assigned: it reads the topic.
				for _, topic := range m.SubscribedTopicNames {
					if _, ok := mm.Assigned[topic]; !ok {
						mm.Assigned[topic] = []int32{}
					}
				}
				v.Members = append(v.Members, mm)
			}
			out[g.GroupID] = v
		}
	}
	return out, errs, lost
}

// StreamsMembers describes streams groups (StreamsGroupDescribe v1, with the
// topology). A member holds tasks, not partitions: its tasks are given as the
// partitions of the topics their subtopology reads, which is what it reads.
func (c *Client) StreamsMembers(ctx context.Context, groups map[string]int32) (map[string]GroupView, map[string]error, error) {
	out := make(map[string]GroupView)
	errs := map[string]error{}
	ids, by := byCoordinator(groups)
	if len(ids) == 0 {
		return out, errs, nil
	}
	shards := c.atBrokers(ctx, ids, func(id int32) kmsg.Request {
		req := kmsg.NewPtrStreamsGroupDescribeRequest()
		req.Groups = by[id]
		req.IncludeTopologyDescription = true
		return req
	})
	shards = withoutUnsupported(shards)
	lost, none := lostCoordinators(shards)
	if none {
		return nil, nil, lost
	}
	for _, sh := range shards {
		if sh.Err != nil {
			if req, ok := sh.Req.(*kmsg.StreamsGroupDescribeRequest); ok && errors.Is(sh.Err, kerr.GroupAuthorizationFailed) {
				refuseGroups(errs, req.Groups, sh.Err)
			}
			continue
		}
		resp, ok := sh.Resp.(*kmsg.StreamsGroupDescribeResponse)
		if !ok {
			continue
		}
		for _, g := range resp.Groups {
			if g.ErrorCode == kerr.UnsupportedVersion.Code || refusedGroup(errs, g.Group, g.ErrorCode) {
				continue
			}
			read := map[string][]string{} // subtopology -> topics it reads
			if g.Topology != nil {
				for _, st := range g.Topology.Subtopologies {
					topics := slices.Clone(st.SourceTopics)
					for _, r := range st.RepartitionSourceTopics {
						topics = append(topics, r.Topic)
					}
					read[st.SubtopologyID] = topics
				}
			}
			v := GroupView{ProtocolType: "streams", State: g.State, Coordinator: sh.Meta.NodeID}
			for _, m := range g.Members {
				mm := Member{ID: m.MemberID, ClientID: m.ClientID, ClientHost: strings.TrimPrefix(m.ClientHost, "/"), Assigned: map[string][]int32{}}
				if m.InstanceID != nil {
					mm.InstanceID = *m.InstanceID
				}
				if m.RackID != nil {
					mm.Rack = *m.RackID
				}
				for _, task := range m.Assignment.ActiveTasks {
					for _, topic := range read[task.SubtopologyID] {
						mm.Assigned[topic] = append(mm.Assigned[topic], task.Partitions...)
					}
				}
				for topic, parts := range mm.Assigned {
					slices.Sort(parts)
					mm.Assigned[topic] = slices.Compact(parts)
				}
				v.Members = append(v.Members, mm)
			}
			out[g.Group] = v
		}
	}
	return out, errs, lost
}

// byCoordinator turns groups -> coordinator into the coordinators, sorted, and
// the groups of each.
func byCoordinator(groups map[string]int32) ([]int32, map[int32][]string) {
	by := map[int32][]string{}
	for g, id := range groups {
		by[id] = append(by[id], g)
	}
	ids := make([]int32, 0, len(by))
	for id, gs := range by {
		slices.Sort(gs)
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, by
}

// withoutUnsupported leaves out the coordinators that do not know the request (Kafka 4.0 and 4.1 list
// share and streams groups in early access, or the version is refused): their members are not read, as
// before the v15, and that is no error to say.
func withoutUnsupported(shards []kgo.ResponseShard) []kgo.ResponseShard {
	return slices.DeleteFunc(slices.Clone(shards), func(sh kgo.ResponseShard) bool {
		return sh.Err != nil && (tooOld(sh.Err) || errors.Is(sh.Err, kerr.UnsupportedVersion))
	})
}
