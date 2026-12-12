package clusters

import (
	"strings"
	"testing"
)

// Positions given by partition: with to "positions" only they move; with a target they replace its lines
// for their partitions (a plan modified by hand), and what the plan shows is what is written.
func TestPositionsAreWrittenAsShown(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	before := r.commitsOf("analytics")
	only := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "positions", Force: true, Positions: []positionIn{{"orders", 3, 5}, {"orders", 4, 7}}}
	p := r.plan(only)
	if len(p.Blockers) != 0 || len(p.Changes) != 2 || p.Changes[0].New != 5 || p.Changes[1].New != 7 {
		t.Fatalf("plan: %+v", p)
	}
	if got := r.commitsOf("analytics"); !equalCommits(got, before) {
		t.Fatal("the preview wrote")
	}
	r.apply(only)
	after := r.commitsOf("analytics")
	for part, o := range after["orders"] {
		want := before["orders"][part]
		switch part {
		case 3:
			want = 5
		case 4:
			want = 7
		}
		if o != want {
			t.Errorf("partition %d: %d, want %d", part, o, want)
		}
	}

	// With a target: the line of partition 0 is the one typed, the others those of the target.
	r.run(4)
	body := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest", Force: true, Topics: []string{"orders"}, Positions: []positionIn{{"orders", 0, 11}}}
	p = r.plan(body)
	if len(p.Blockers) != 0 || len(p.Changes) != 6 {
		t.Fatalf("plan: %+v", p)
	}
	for _, ch := range p.Changes {
		if (ch.Partition == 0) != (ch.New == 11) {
			t.Errorf("change: %+v", ch)
		}
	}
	// The state changed under the preview: refused, nothing written.
	if err := r.c.src.OffsetsCommit(r.ctx, "analytics", map[string]map[int32]int64{"orders": {2: 1}}); err != nil {
		t.Fatal(err)
	}
	moved := r.commitsOf("analytics")
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("stale: %d %s", status, out)
	}
	if got := r.commitsOf("analytics"); !equalCommits(got, moved) {
		t.Error("written despite the refusal")
	}
}

// A position outside the log is a blocker that lists the line; a duplicate, an unknown partition, a
// negative offset, too many positions and positions with no target are refused.
func TestPositionsRefusals(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	out := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "positions", Positions: []positionIn{{"orders", 1, 99999999}}})
	if !out.blockedBy("offsets_refused") || out.Blockers[0].Reason != "positions_outside_log" || !strings.HasPrefix(string(out.Blockers[0].Names), "orders/1 99999999") {
		t.Errorf("outside the log: %+v", out.Blockers)
	}
	many := make([]positionIn, maxTypedPositions+1)
	for i := range many {
		many[i] = positionIn{"orders", int32(i), 1}
	}
	for name, body := range map[string]actionBody{
		"twice":         {Kind: actOffsetsReset, Group: "analytics", To: "positions", Positions: []positionIn{{"orders", 1, 5}, {"orders", 1, 6}}},
		"unknown":       {Kind: actOffsetsReset, Group: "analytics", To: "positions", Positions: []positionIn{{"orders", 99, 5}}},
		"unknown topic": {Kind: actOffsetsReset, Group: "analytics", To: "positions", Positions: []positionIn{{"nope", 0, 5}}},
		"negative":      {Kind: actOffsetsReset, Group: "analytics", To: "positions", Positions: []positionIn{{"orders", 1, -5}}},
		"too many":      {Kind: actOffsetsReset, Group: "analytics", To: "positions", Positions: many},
		"no positions":  {Kind: actOffsetsReset, Group: "analytics", To: "positions"},
		"off the parts": {Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: []topicParts{{"orders", []int32{1}}}, Positions: []positionIn{{"orders", 2, 5}}},
		"off the topic": {Kind: actOffsetsReset, Group: "analytics", To: "latest", Topics: []string{"audit-log"}, Positions: []positionIn{{"orders", 2, 5}}},
		"on a purge":    {Kind: actTopicPurge, Topic: "orders", To: "keep:1", Positions: []positionIn{{"orders", 2, 5}}},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
}
