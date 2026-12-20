package diag

import (
	"reflect"
	"sort"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

func TestFlowTopicsKeepsTheListedTopicsAndTheirReaders(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(flowInput(), f, FlowQuery{Topics: []string{"orders.eu.events", "clicks.web.raw"}})
	if fl.Level != LevelTopics {
		t.Errorf("level: %q", fl.Level)
	}
	topics, groups := nodeIDs(fl.Topics), nodeIDs(fl.Groups)
	sort.Strings(topics)
	sort.Strings(groups)
	if want := []string{"t:clicks.web.raw", "t:orders.eu.events"}; !reflect.DeepEqual(topics, want) {
		t.Errorf("topics: %v", topics)
	}
	// billing and analytics read orders.eu.events, agg-clicks reads clicks.web.raw; audit-log reads none of them.
	if node(fl.Groups, "g:audit-log") != nil || node(fl.Groups, "g:billing") == nil || node(fl.Groups, "g:agg-clicks") == nil {
		t.Errorf("groups: %v", groups)
	}
}

func TestFlowTopicsEmptyListChangesNothing(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	base := BuildFlow(flowInput(), f, FlowQuery{Level: LevelTopics})
	for _, l := range [][]string{nil, {}} {
		got := BuildFlow(flowInput(), f, FlowQuery{Level: LevelTopics, Topics: l})
		if !reflect.DeepEqual(nodeIDs(got.Topics), nodeIDs(base.Topics)) || !reflect.DeepEqual(nodeIDs(got.Groups), nodeIDs(base.Groups)) ||
			got.TopicsTotal != base.TopicsTotal || got.GroupsTotal != base.GroupsTotal {
			t.Errorf("an empty list changed the flow")
		}
	}
	fam, fam2 := BuildFlow(flowInput(), f, FlowQuery{}), BuildFlow(flowInput(), f, FlowQuery{Topics: []string{}})
	if fam.Level != LevelFamilies || fam2.Level != LevelFamilies {
		t.Errorf("levels: %q %q", fam.Level, fam2.Level)
	}
}

func TestFlowTopicsIgnoresAnUnknownTopic(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(flowInput(), f, FlowQuery{Topics: []string{"audit-log", "nope"}})
	if got := nodeIDs(fl.Topics); !reflect.DeepEqual(got, []string{"t:audit-log"}) {
		t.Errorf("topics: %v", got)
	}
}
