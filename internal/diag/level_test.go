package diag

import (
	"fmt"
	"testing"

	"koncierge/internal/source"
)

func levelInput() Input {
	return Input{Topology: &source.Topology{Brokers: []source.Broker{
		{ID: 1, Host: "h1", Rack: "r1"}, {ID: 2, Host: "h2", Rack: "r1"}, {ID: 3, Host: "h3", Rack: "r2"},
	}}}
}

func TestLevelsOf(t *testing.T) {
	disk := Issue{Kind: "disk_full", Severity: Severe, Focus: Focus{Brokers: []int32{1, 2}},
		Levels: []ObjLevel{{ObjBroker, "1", LevelWarn}, {ObjBroker, "2", LevelBad}}}
	var topics []string
	var many []ObjLevel
	for i := range 60 {
		n := fmt.Sprintf("t%d", i)
		topics = append(topics, n)
		many = append(many, ObjLevel{ObjTopic, n, LevelWarn})
	}
	cut := Issue{Kind: "late", Severity: Warn, Focus: Focus{Topics: topics[:50]}, Items: make([]Item, 50), Total: 60, Levels: many}
	tests := []struct {
		name   string
		issues []Issue
		groups map[string]string
		check  func(t *testing.T, lv Levels)
	}{
		{"two disks in one problem", []Issue{disk}, nil, func(t *testing.T, lv Levels) {
			if lv.Brokers[1].State != LevelWarn || lv.Brokers[2].State != LevelBad {
				t.Fatalf("brokers: %+v", lv.Brokers)
			}
			if lv.Brokers[2].Cause != "disk_full" {
				t.Fatalf("cause: %+v", lv.Brokers[2])
			}
		}},
		{"exposed colors nothing", []Issue{{Kind: KindExposedBroker, Severity: Severe, Focus: Focus{Topics: []string{"a"}, Brokers: []int32{1}}}}, nil, func(t *testing.T, lv Levels) {
			if len(lv.Topics)+len(lv.Brokers) != 0 || lv.Cluster.State != "" {
				t.Fatalf("%+v", lv)
			}
		}},
		{"info counts, colors nothing", []Issue{{Kind: "x", Severity: Info, Focus: Focus{Topics: []string{"a"}}}}, nil, func(t *testing.T, lv Levels) {
			if lv.Info != 1 || len(lv.Topics) != 0 {
				t.Fatalf("%+v", lv)
			}
		}},
		{"group without problem, flow warn", nil, map[string]string{"g": StateWarn, "h": StateOK}, func(t *testing.T, lv Levels) {
			if lv.Groups["g"] != (Level{LevelWarn, "flow"}) || lv.Groups["h"].State != "" {
				t.Fatalf("%+v", lv.Groups)
			}
			if lv.Cluster.State != LevelWarn {
				t.Fatalf("cluster %+v", lv.Cluster)
			}
		}},
		{"rack is its worst broker", []Issue{disk}, nil, func(t *testing.T, lv Levels) {
			if lv.Racks["r1"].State != LevelBad || lv.Racks["r2"].State != "" {
				t.Fatalf("%+v", lv.Racks)
			}
			if lv.Machines["h1"].State != LevelWarn || lv.Machines["h2"].State != LevelBad {
				t.Fatalf("%+v", lv.Machines)
			}
		}},
		{"60 topics past the cut", []Issue{cut}, nil, func(t *testing.T, lv Levels) {
			if len(lv.Topics) != 60 {
				t.Fatalf("%d topics", len(lv.Topics))
			}
		}},
		{"focus fallback", []Issue{{Kind: "k", Severity: Severe, Focus: Focus{Topics: []string{"a"}, Groups: []string{"g"}}}}, nil, func(t *testing.T, lv Levels) {
			if lv.Topics["a"].State != LevelBad || lv.Groups["g"].State != LevelBad {
				t.Fatalf("%+v", lv)
			}
		}},
		{"cluster is the worst", []Issue{disk, {Kind: "k", Severity: Warn}}, nil, func(t *testing.T, lv Levels) {
			if lv.Cluster != (Level{LevelBad, "disk_full"}) {
				t.Fatalf("%+v", lv.Cluster)
			}
		}},
		{"issue without object colors the cluster only", []Issue{{Kind: "k", Severity: Warn}}, nil, func(t *testing.T, lv Levels) {
			if lv.Cluster.State != LevelWarn || len(lv.Brokers) != 0 {
				t.Fatalf("%+v", lv)
			}
		}},
		{"muted broker: silent itself, to watch for its rack and its cluster", []Issue{{Kind: KindBrokerMute, Severity: Warn, Focus: Focus{Brokers: []int32{3}}}}, nil, func(t *testing.T, lv Levels) {
			if lv.Brokers[3].State != LevelMute || lv.Racks["r2"].State != LevelWarn || lv.Cluster.State != LevelWarn {
				t.Fatalf("%+v", lv)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) { tc.check(t, LevelsOf(levelInput(), tc.issues, tc.groups)) })
	}
}

// Two objects of the same gravity: the cause of the cluster is the same on every call (brokers before topics, then
// the name in order), whatever the order of the maps.
func TestLevelsOfClusterCauseIsStable(t *testing.T) {
	issues := []Issue{
		{Kind: "late_b", Severity: Warn, Focus: Focus{Topics: []string{"b"}}},
		{Kind: "late_a", Severity: Warn, Focus: Focus{Topics: []string{"a"}}},
		{Kind: "late_g", Severity: Warn, Focus: Focus{Groups: []string{"g"}}},
		{Kind: "late_m", Severity: Warn, Focus: Focus{Machine: "m1"}},
	}
	for i := range 50 {
		lv := LevelsOf(levelInput(), issues, nil)
		if lv.Cluster.Cause != "late_a" {
			t.Fatalf("call %d: cause %q, want late_a", i, lv.Cluster.Cause)
		}
	}
}

// A partition left without a leader by a lost broker is explained by that loss, yet the other replicas out of its ISR
// are still behind: their broker is not "nothing to report".
func TestLevelsOfReplicaOutOfISRExplainedElsewhere(t *testing.T) {
	in := levelInput()
	in.Topology.Topics = []source.Topic{
		{Name: "a", Partitions: []source.Partition{{ID: 0, Leader: -1, Replicas: []int32{1, 2}, ISR: []int32{1}}}},
		{Name: "moving", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 3}, ISR: []int32{1}, Adding: []int32{3}}}},
	}
	lv := LevelsOf(in, []Issue{{Kind: KindBrokerLost, Severity: Severe, Focus: Focus{Brokers: []int32{1}}}}, nil)
	if got := lv.Brokers[2]; got != (Level{State: LevelWarn, Cause: KindOutOfISR}) {
		t.Fatalf("broker 2: %+v", got)
	}
	if got := lv.Brokers[1]; got.Cause != KindBrokerLost {
		t.Fatalf("broker 1: %+v", got)
	}
	if got, ok := lv.Brokers[3]; ok {
		t.Fatalf("broker 3 is being added: %+v", got)
	}
}

// An ISR that is not read says nothing of the replicas: no broker, rack or machine is at fault.
func TestLevelsOfUnreadISRBlamesNobody(t *testing.T) {
	in := levelInput()
	in.Topology.Topics = []source.Topic{{Name: "a", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}}}}}
	if lv := LevelsOf(in, nil, nil); len(lv.Brokers)+len(lv.Racks) != 0 || lv.Cluster.State != "" {
		t.Fatalf("%+v", lv)
	}
}
