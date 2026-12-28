package clusters

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/sim"
)

// A share group has no position to draw: it takes no place among the groups that the log keeps.
func TestTopicLogCutsOnlyTheGroupsThatHaveAPosition(t *testing.T) {
	spec := sim.Spec{Seed: 1, Topics: []sim.TopicSpec{{Name: "orders", Partitions: 2, RF: 3, Messages: 5000}}}
	for i := range maxLogGroups {
		spec.Groups = append(spec.Groups, sim.GroupSpec{Name: fmt.Sprintf("g%02d", i), Topics: []string{"orders"}, Behaviour: sim.Stopped, Lag: int64(10 * (i + 1))})
	}
	for i := range 3 {
		spec.Groups = append(spec.Groups, sim.GroupSpec{Name: fmt.Sprintf("share%d", i), Type: "share", Topics: []string{"orders"}, Behaviour: sim.Stopped, Lag: 2000})
	}
	r := simRig(t, spec)
	r.run(4)
	var log logOut
	if status := r.get("/api/v1/clusters/demo/topics/orders/log", &log); status != 200 {
		t.Fatalf("log: %d", status)
	}
	got := log.Partitions[0].Groups
	if log.GroupsTotal != maxLogGroups || len(got) != maxLogGroups {
		t.Errorf("%d groups of %d: %+v", len(got), log.GroupsTotal, got)
	}
	for _, g := range got {
		if strings.HasPrefix(g.Group, "share") {
			t.Errorf("a share group on the log: %+v", g)
		}
	}
}
