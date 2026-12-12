package diag

import (
	"testing"

	"koncierge/internal/source"
)

// A share group (here a member joined and subscribed, not assigned yet) and a streams group are judged by their members, which the
// source reads by their own request: the topic a share group reads is read, and
// a streams group with members is not stopped.
func TestShareAndStreamsGroupsWithMembersRaiseNothing(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{
			{Name: "events", Partitions: make([]source.Partition, 3)},
			{Name: "words", Partitions: make([]source.Partition, 3)},
		},
		Groups: []source.Group{ // by name, as the source gives them
			{Name: "app", Type: "streams", ProtocolType: "streams", State: "Stable", Members: []source.Member{{ID: "t", Assigned: map[string][]int32{"words": {0, 1, 2}}}}},
			{Name: "s-grp", Type: "share", ProtocolType: "share", State: "Stable", Members: []source.Member{{ID: "m", Assigned: map[string][]int32{"events": {}}}}},
		},
	}
	in := Input{Topology: topo, Lags: []GroupLag{{Group: "app", Topic: "words", Lag: 40}}, Ends: map[string]int64{"events": 100, "words": 100}}
	issues := Issues(in)
	for _, kind := range []string{KindNoReader, KindStoppedWithLag} {
		if iss := byKind(issues, kind); iss != nil {
			t.Errorf("%s raised: %+v", kind, iss)
		}
	}
	// Without its members the streams group is stopped again, and the topic of the share group unread.
	topo.Groups[1].Members, topo.Groups[0].Members = nil, nil
	issues = Issues(in)
	if iss := byKind(issues, KindStoppedWithLag); !itemNames(iss)["app"] {
		t.Errorf("a streams group without member is stopped: %+v", iss)
	}
	if iss := byKind(issues, KindNoReader); !itemNames(iss)["events"] {
		t.Errorf("a share group without member reads nothing: %+v", iss)
	}
}

// A group whose description failed this cycle is not known to have no reader: it is not judged
// stopped, and when it is a share or streams group, whose members say what the topics read, no topic
// is said unread meanwhile. Described again, everything is as before.
func TestAGroupNotDescribedIsNotJudged(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "events", Partitions: make([]source.Partition, 3)}},
		Groups: []source.Group{
			{Name: "classic-app", Type: "classic", ProtocolType: "consumer", State: "Empty"},
			{Name: "s-grp", Type: "share", State: "Stable"},
		},
	}
	in := Input{Topology: topo, Lags: []GroupLag{{Group: "classic-app", Topic: "t", Lag: 40}}, Ends: map[string]int64{"events": 100}}
	issues := Issues(in)
	if iss := byKind(issues, KindStoppedWithLag); !itemNames(iss)["classic-app"] {
		t.Fatalf("described, empty: stopped: %+v", iss)
	}
	if iss := byKind(issues, KindNoReader); !itemNames(iss)["events"] {
		t.Fatalf("described, empty: unread: %+v", iss)
	}
	topo.Groups[0].Undescribed = true
	if iss := byKind(Issues(in), KindStoppedWithLag); iss != nil {
		t.Errorf("a classic group not described is not judged: %+v", iss)
	}
	if iss := byKind(Issues(in), KindNoReader); !itemNames(iss)["events"] {
		t.Errorf("a classic group not described says nothing of what a share group reads: %+v", iss)
	}
	topo.Groups[1].Undescribed = true
	if iss := byKind(Issues(in), KindNoReader); iss != nil {
		t.Errorf("a share group not described: no topic is said unread: %+v", iss)
	}
}
