package kafkaclient

import (
	"context"
	"reflect"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
)

func assignment(topic string, parts ...int32) kmsg.Assignment {
	a := kmsg.NewAssignment()
	if topic != "" {
		tp := kmsg.NewAssignmentTopicPartition()
		tp.Topic, tp.Partitions = topic, parts
		a.TopicPartitions = append(a.TopicPartitions, tp)
	}
	return a
}

func consumerMember(id string, epoch int32, assigned, target kmsg.Assignment) kmsg.ConsumerGroupDescribeResponseGroupMember {
	m := kmsg.NewConsumerGroupDescribeResponseGroupMember()
	m.MemberID, m.ClientID, m.MemberEpoch, m.Assignment, m.TargetAssignment = id, id, epoch, assigned, target
	return m
}

// A member of the consumer protocol says its epoch and the assignment the group has decided for it:
// equal to its own when the group is stable, different while it reconciles, empty when it must
// give everything up (and then the target is there, empty, not missing).
func TestConsumerMembersKeepTheEpochAndTheTarget(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.ConsumerGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ConsumerGroupDescribeResponse)
		for _, name := range req.(*kmsg.ConsumerGroupDescribeRequest).Groups {
			g := kmsg.NewConsumerGroupDescribeResponseGroup()
			g.Group, g.State, g.Epoch = name, "Stable", 9
			switch name {
			case "calm":
				g.Members = append(g.Members, consumerMember("m1", 9, assignment("a", 1, 0), assignment("a", 0, 1)))
			case "late":
				g.State = "Reconciling"
				g.Members = append(g.Members,
					consumerMember("m1", 7, assignment("a", 0, 1), assignment("a", 0)),
					consumerMember("m2", 9, assignment("a"), assignment("a", 1)))
			case "empty":
				g.Members = append(g.Members, consumerMember("m1", 9, assignment("a", 0), assignment("")))
			}
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	got, errs, err := cl.ConsumerMembers(context.Background(), []string{"calm", "late", "empty"})
	if err != nil || len(errs) != 0 {
		t.Fatalf("err %v, refused %v", err, errs)
	}
	m := got["calm"].Members[0]
	if m.Epoch != 9 || !m.HasTarget || !reflect.DeepEqual(m.Target, m.Assigned) || !reflect.DeepEqual(m.Target, map[string][]int32{"a": {0, 1}}) {
		t.Errorf("calm: %+v, want epoch 9 and a target equal to its assignment", m)
	}
	late := got["late"].Members
	if late[0].Epoch != 7 || late[0].Epoch >= got["late"].Epoch || !reflect.DeepEqual(late[0].Target, map[string][]int32{"a": {0}}) || reflect.DeepEqual(late[0].Target, late[0].Assigned) {
		t.Errorf("late: %+v, want epoch 7 below 9 and a target other than its assignment", late[0])
	}
	if late[1].Epoch != 9 || !reflect.DeepEqual(late[1].Target, map[string][]int32{"a": {1}}) {
		t.Errorf("late joiner: %+v", late[1])
	}
	e := got["empty"].Members[0]
	if !e.HasTarget || e.Target == nil || len(e.Target) != 0 {
		t.Errorf("empty: HasTarget %v, Target %#v, want a target present and empty", e.HasTarget, e.Target)
	}
}

// A share group has the epoch of its members and of itself, but no target.
func TestShareMembersKeepTheEpoch(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.ShareGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ShareGroupDescribeResponse)
		for _, name := range req.(*kmsg.ShareGroupDescribeRequest).GroupIDs {
			g := kmsg.NewShareGroupDescribeResponseGroup()
			g.GroupID, g.GroupState, g.GroupEpoch = name, "Stable", 12
			m := kmsg.NewShareGroupDescribeResponseGroupMember()
			m.MemberID, m.MemberEpoch = "s1", 11
			g.Members = append(g.Members, m)
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	got, errs, err := cl.ShareMembers(context.Background(), map[string]int32{"sg": 0})
	if err != nil || len(errs) != 0 {
		t.Fatalf("err %v, refused %v", err, errs)
	}
	v := got["sg"]
	if v.Epoch != 12 || len(v.Members) != 1 || v.Members[0].Epoch != 11 || v.Members[0].HasTarget {
		t.Errorf("share group: %+v, want group epoch 12, member epoch 11, no target", v)
	}
}
