package clusters

import (
	"testing"

	"koncierge/internal/sim"
)

const gestesCluster = "clusters:\n  - id: demo\n    name: Demo\n    sim: gestes\n    actions: {enabled: true}\n"

// The last assignment of a group, dated: in force for a group that has members, the one of the last capture with members for
// a group that has none now, unknown with its reason for a group never seen with members.
func TestTheAssignmentOfAGroupIsDated(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(8)
	var live GroupAssignment
	if status := r.get("/api/v1/clusters/demo/groups/invoices-static/assignment", &live); status != 200 {
		t.Fatalf("a group that has members: %d", status)
	}
	if !live.Known || !live.Live || live.At == 0 || len(live.Members) != 2 || len(live.Hosts) != 2 {
		t.Fatalf("live assignment: %+v", live)
	}
	if live.Members[1].InstanceID != "invoices-pod-2" {
		t.Errorf("the instance of the static member: %+v", live.Members)
	}
	var parts int
	for _, h := range live.Hosts {
		for _, p := range h.Parts {
			parts += len(p.Partitions)
		}
	}
	if parts != 6 { // orders.retry has six partitions, dealt over the two machines
		t.Errorf("the machines read %d partitions, want 6: %+v", parts, live.Hosts)
	}

	// Never seen with members: unknown, and says why.
	var never GroupAssignment
	if status := r.get("/api/v1/clusters/demo/groups/legacy-reporting/assignment", &never); status != 200 || never.Known || never.Reason != assignmentNeverSeen || len(never.Members) != 0 {
		t.Errorf("a group never seen with members: %d %+v", status, never)
	}

	// Empty since a moment: the assignment is that of the last capture with members, dated.
	if err := r.sim.SetGroupBehaviour("invoices-static", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.run(6)
	var past GroupAssignment
	if status := r.get("/api/v1/clusters/demo/groups/invoices-static/assignment", &past); status != 200 {
		t.Fatalf("an empty group: %d", status)
	}
	if !past.Known || past.Live || past.At == 0 || past.At >= r.clk.Now().UnixMilli() || len(past.Members) != 2 {
		t.Fatalf("assignment of a group that left: %+v", past)
	}
	if past.At > live.At+int64(8*15_000) {
		t.Errorf("the date of the assignment is the last capture with members, not the last reading: %d", past.At)
	}

	if status := r.get("/api/v1/clusters/demo/groups/nope/assignment", nil); status != 404 {
		t.Errorf("an unknown group: %d", status)
	}
}
