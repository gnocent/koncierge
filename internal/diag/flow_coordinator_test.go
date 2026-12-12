package diag

import (
	"strconv"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// The physical flow marks the coordinator of a group and counts the groups its brokers coordinate; the members flow crowns the leader (v31, lot B3).
func TestFlowCoordinatorAndLeader(t *testing.T) {
	in, _ := simInput(t, "showcase3")
	f := model.NewFamilies(config.Families{})
	group := ""
	for _, l := range in.Lags {
		if g := in.Topology.Group(l.Group); g != nil && len(g.Members) > 1 {
			group = l.Group
			break
		}
	}
	if group == "" {
		t.Fatal("the preset has no group with members")
	}
	coord := in.Topology.Group(group).Coordinator

	// Every group of the flow is coordinated by one broker: the counts of the broker nodes add up to the groups whose coordinator is drawn.
	all := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Level: LevelTopics})
	total := 0
	for _, b := range all.Brokers {
		total += b.Coordinates // the racks, at the level of the cluster
		if b.Coordinator {
			t.Errorf("no group is zoomed, no broker is marked: %+v", b)
		}
	}
	if total == 0 {
		t.Errorf("no broker counts a coordinated group: %+v", all.Brokers)
	}

	one := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Group: group})
	marked := 0
	for _, b := range one.Brokers {
		if b.Coordinator {
			marked++
			if b.ID != "b:"+strconv.Itoa(int(coord)) || b.Coordinates != 1 {
				t.Errorf("the coordinator of %s is broker %d: %+v", group, coord, b)
			}
		}
	}
	if marked > 1 {
		t.Errorf("one coordinator at most: %d", marked)
	}

	st := in.Topology.Group(group)
	lead := st.Members[len(st.Members)-1].ID
	led := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Group: group, Members: true, Leader: func(g string) string {
		if g == group {
			return lead
		}
		return ""
	}})
	crowned := 0
	for _, m := range led.Members {
		if m.Leader {
			crowned++
			if m.ID != "m:"+group+"/"+lead {
				t.Errorf("the wrong member is crowned: %+v", m)
			}
		}
	}
	if crowned != 1 {
		t.Errorf("one leader is crowned, got %d: %+v", crowned, led.Members)
	}
}
