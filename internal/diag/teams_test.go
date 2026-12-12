package diag

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// The items of an issue are cut at maxItems, the biggest first: a team that owns
// only an object that was cut still has to be named, or its alert never reaches it.
func TestTeamsAreNamedBeforeTheCut(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Host: "h1", Port: 9092}, {ID: 2, Host: "h2", Port: 9092}}}
	var lags []GroupLag
	add := func(topic, group string) {
		topo.Topics = append(topo.Topics, source.Topic{Name: topic, Partitions: []source.Partition{{ID: 0, Leader: -1, Replicas: []int32{1, 2}, ISR: []int32{1}}}})
		lags = append(lags, GroupLag{Group: group, Topic: topic, Lag: 10})
	}
	for i := range maxItems + 10 {
		add(fmt.Sprintf("t%03d", i), fmt.Sprintf("g%03d", i))
	}
	add("z-payments", "z-payments-batch") // sorted last: past the cut
	teams := model.NewTeams([]config.Team{{Name: "payments", Topics: []string{`z-.*`}, Groups: []string{`z-.*`}}, {Name: "nobody", Topics: []string{`none.*`}}})

	issues := Issues(Input{Topology: topo, Known: known(topo), Lags: lags, Teams: teams})
	for _, kind := range []string{KindOffline, KindStoppedWithLag} {
		iss := byKind(issues, kind)
		if iss == nil {
			t.Fatalf("no %s in %d issues", kind, len(issues))
		}
		if len(iss.Items) != maxItems || iss.Total != maxItems+11 {
			t.Fatalf("%s: %d items of %d", kind, len(iss.Items), iss.Total)
		}
		if names := itemNames(iss); names["z-payments"] || names["z-payments-batch"] {
			t.Fatalf("%s: the object of the team is not past the cut: the test says nothing", kind)
		}
		if !slices.Equal(iss.Teams, []string{"payments"}) {
			t.Errorf("%s: teams %v", kind, iss.Teams)
		}
	}
	// No team given, none named; and what no team claims names none.
	if iss := byKind(Issues(Input{Topology: topo, Known: known(topo), Lags: lags}), KindOffline); iss == nil || iss.Teams != nil {
		t.Errorf("without teams: %+v", iss)
	}
	if iss := byKind(Issues(Input{Topology: topo, Known: known(topo), Lags: lags, Teams: model.NewTeams(nil)}), KindOffline); iss == nil || iss.Teams != nil {
		t.Errorf("a team of nobody: %+v", iss)
	}
}
