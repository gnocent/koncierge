package diag

import (
	"fmt"
	"testing"

	"koncierge/internal/source"
)

// levelOfObj finds the state an issue gives to one object ("" when absent).
func levelOfObj(iss *Issue, kind, name string) string {
	for _, o := range iss.Levels {
		if o.Kind == kind && o.Name == name {
			return o.State
		}
	}
	return ""
}

func TestLevelsKeepEveryTopicPastTheCut(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}}
	for i := range 60 {
		topo.Topics = append(topo.Topics, source.Topic{Name: fmt.Sprintf("t%02d", i), MinISR: 1,
			Partitions: []source.Partition{{ID: 0, Leader: -1, Replicas: []int32{1, 2}}}})
	}
	iss := byKind(Issues(Input{Topology: topo}), KindOffline)
	if iss == nil || len(iss.Items) != maxItems || len(iss.Levels) != 60 {
		t.Fatalf("offline: %+v", iss)
	}
	if levelOfObj(iss, ObjTopic, "t59") != LevelBad {
		t.Errorf("a topic past the cut: %+v", iss.Levels[len(iss.Levels)-1])
	}
}

func TestLevelsKeepEveryGroupWithItsOwnState(t *testing.T) {
	var lost []CoordLost
	for i := range 60 {
		c := CoordLost{Group: fmt.Sprintf("g%02d", i), Broker: 1, Cause: "other", Since: 10}
		if i == 59 {
			c.Cause, c.Broker = CoordNoLeader, -1
		}
		lost = append(lost, c)
	}
	iss, ok := coordinatorLostIssue(Input{Topology: &source.Topology{}, CoordLost: lost})
	if !ok || len(iss.Items) != maxItems || iss.Severity != Severe {
		t.Fatalf("coordinator lost: %+v", iss)
	}
	if levelOfObj(&iss, ObjGroup, "g59") != LevelBad || levelOfObj(&iss, ObjGroup, "g58") != LevelWarn || levelOfObj(&iss, ObjBroker, "1") != LevelWarn {
		t.Errorf("levels: %+v", iss.Levels[len(iss.Levels)-3:])
	}
	n := 0
	for _, o := range iss.Levels {
		if o.Kind == ObjGroup {
			n++
		}
	}
	if n != 60 {
		t.Errorf("groups in Levels: %d", n)
	}
}

func TestLevelsOfTwoDisks(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}}
	topo.LogDirs = []source.LogDir{{Broker: 1, Dir: "/d", Total: 100, Usable: 8}, {Broker: 2, Dir: "/d", Total: 100, Usable: 3}, {Broker: 3, Dir: "/d", Total: 100, Usable: 60}}
	in := Input{Topology: topo}
	iss := byKind(Issues(in), KindDiskFull)
	if iss == nil || iss.Severity != Severe || levelOfObj(iss, ObjBroker, "1") != LevelWarn || levelOfObj(iss, ObjBroker, "2") != LevelBad {
		t.Fatalf("disk levels: %+v", iss)
	}
	lv := LevelsOf(in, Issues(in), nil)
	if lv.Brokers[1].State != LevelWarn || lv.Brokers[2].State != LevelBad {
		t.Errorf("92 %% and 97 %%: %+v", lv.Brokers)
	}
}

func TestLevelsKeepEveryMachine(t *testing.T) {
	var hosts []SilentAgent
	for i := range 60 {
		hosts = append(hosts, SilentAgent{Name: fmt.Sprintf("h%02d", i), Brokers: []int32{int32(i + 1)}, Since: 1})
	}
	issues := AgentIssues(AgentInput{SilentHosts: hosts, Filesystems: []HostFS{
		{Host: "a", Mount: "/", Used: 0.99, Brokers: []int32{1}}, {Host: "b", Mount: "/", Used: 0.9, Brokers: []int32{2}}}})
	silent := byKind(issues, KindHostAgentSilent)
	if silent == nil || len(silent.Items) != maxItems || levelOfObj(silent, ObjMachine, "h59") != LevelWarn {
		t.Errorf("silent hosts: %+v", silent)
	}
	full := byKind(issues, KindHostDiskFull)
	if full == nil || levelOfObj(full, ObjMachine, "a") != LevelBad || levelOfObj(full, ObjMachine, "b") != LevelWarn || levelOfObj(full, ObjBroker, "2") != LevelWarn {
		t.Errorf("host disks: %+v", full)
	}
}

// lostTopology: brokers 1 and 2 alive, broker 3 lost. 60 topics have a replica on 3; t00 is under min.insync (2),
// the others keep an ISR of 2 and only lost a follower.
func lostTopology() *source.Topology {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}}
	for i := range 60 {
		minISR := int32(1)
		if i == 0 {
			minISR = 3
		}
		topo.Topics = append(topo.Topics, source.Topic{Name: fmt.Sprintf("t%02d", i), MinISR: minISR,
			Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1, 2)}}})
	}
	topo.Sort()
	return topo
}

func TestLevelsOfALostBrokerKeepEveryTopic(t *testing.T) {
	iss := byKind(Issues(Input{Topology: lostTopology()}), KindBrokerLost)
	if iss == nil || len(iss.Items) != maxItems {
		t.Fatalf("broker_lost: %+v", iss)
	}
	n := 0
	for _, o := range iss.Levels {
		if o.Kind == ObjTopic {
			n++
		}
	}
	if n != 60 {
		t.Errorf("topics in Levels: %d", n)
	}
	if levelOfObj(iss, ObjBroker, "3") != LevelBad {
		t.Errorf("the lost broker: %+v", iss.Levels)
	}
	if levelOfObj(iss, ObjTopic, "t00") != LevelBad || levelOfObj(iss, ObjTopic, "t59") != LevelWarn {
		t.Errorf("under min.insync is bad, a follower out of the ISR is warn: %q %q", levelOfObj(iss, ObjTopic, "t00"), levelOfObj(iss, ObjTopic, "t59"))
	}
}

func TestLevelsOfAFencedBrokerAreItsOwn(t *testing.T) {
	// Only a follower out of the ISR: no partition offline or under min.insync, so no topic is colored.
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Rack: "a"}, {ID: 2, Rack: "b"}}, Fenced: []source.Fenced{isolated(3)}}
	topo.Topics = []source.Topic{{Name: "t", MinISR: 2, Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: brk(1, 2, 3), ISR: brk(1, 2)}}}}
	topo.Sort()
	in := Input{Topology: topo}
	iss := byKind(Issues(in), KindBrokerFenced)
	if iss == nil || iss.Severity != Warn || levelOfObj(iss, ObjBroker, "3") != LevelBad {
		t.Fatalf("fenced: %+v", iss)
	}
	for _, o := range iss.Levels {
		if o.Kind == ObjTopic {
			t.Errorf("a fenced broker does not color its topics: %+v", o)
		}
	}
	if lv := LevelsOf(in, Issues(in), nil); lv.Brokers[3].State != LevelBad || len(lv.Topics) != 0 {
		t.Errorf("levels: %+v %+v", lv.Brokers, lv.Topics)
	}
}

func TestStoppedGroupAtRiskIsBadInTheProblemToo(t *testing.T) {
	in := Input{Topology: &source.Topology{}, Lags: []GroupLag{{Group: "g", Topic: "t", Lag: 10, Lost: true}}}
	iss, ok := retentionRisk(in)
	if !ok || iss.Severity != Warn || levelOfObj(&iss, ObjGroup, "g") != LevelBad {
		t.Errorf("a stopped group caught by the retention is bad as in the live flow; severity stays warn: %+v", iss)
	}
}

func TestDiskImbalanceNamesOnlyTheFullestBroker(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}}
	topo.LogDirs = []source.LogDir{{Broker: 1, Dir: "/d", Total: 100, Usable: 50}, {Broker: 2, Dir: "/d", Total: 100, Usable: 90}, {Broker: 3, Dir: "/d", Total: 100, Usable: 70}}
	iss := byKind(Issues(Input{Topology: topo}), KindDiskImbalance)
	if iss == nil || levelOfObj(iss, ObjBroker, "1") != LevelWarn || len(iss.Levels) != 1 {
		t.Fatalf("imbalance: %+v", iss)
	}
}

func TestJudgeGroupThatReadsNothingPastFiveMinutes(t *testing.T) {
	g := GroupLag{Lag: 5, Rate: 0, Behind: &Behind{Lo: 301_000, Open: true}}
	if _, st := judge(g, true); st != StateBad {
		t.Errorf("active, blocked 5 min: %q", st)
	}
	g.Behind = &Behind{Lo: 100_000, Hi: 200_000}
	if _, st := judge(g, true); st != StateWarn {
		t.Errorf("active, blocked under 5 min: %q", st)
	}
	g.Behind = &Behind{Lo: 301_000, Open: true}
	if _, st := judge(g, false); st != StateBad {
		t.Errorf("stopped, late by 5 min: %q", st)
	}
	g.Behind = &Behind{Lo: 100_000, Hi: 200_000}
	if _, st := judge(g, false); st != StateWarn {
		t.Errorf("stopped, late by less than 5 min: %q", st)
	}
	g.Behind = nil
	if _, st := judge(g, false); st != StateWarn {
		t.Errorf("stopped, lag of unknown age: %q", st)
	}
}
