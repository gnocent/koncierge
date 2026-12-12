package clusters

import (
	"strings"
	"testing"
)

// A reset by partitions writes those partitions and no other, for the topics of its parts; the plan
// names them, and the combinations that are ambiguous are refused.
func TestResetByPartitionsTouchesOnlyThem(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	before := r.commitsOf("analytics")
	body := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "shift:-1", Force: true,
		Parts: []topicParts{{Topic: "orders", Partitions: []int32{1, 2}}}}
	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Changes) != 2 {
		t.Fatalf("plan: %+v", p)
	}
	for _, ch := range p.Changes {
		if ch.Topic != "orders" || (ch.Partition != 1 && ch.Partition != 2) {
			t.Errorf("outside the parts: %+v", ch)
		}
	}
	if got := r.commitsOf("analytics"); !equalCommits(got, before) {
		t.Fatal("the preview wrote")
	}
	r.apply(body)
	after := r.commitsOf("analytics")
	for part, o := range after["orders"] {
		want := before["orders"][part]
		if part == 1 || part == 2 {
			want--
		}
		if o != want {
			t.Errorf("partition %d: %d, want %d", part, o, want)
		}
	}
	// The same by a bound: only the partitions named go to the end.
	latest := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: []topicParts{{Topic: "orders", Partitions: []int32{4}}}})
	if len(latest.Changes) != 1 || latest.Changes[0].Partition != 4 {
		t.Errorf("latest by partitions: %+v", latest.Changes)
	}
}

// The ambiguous combinations are bad requests, and so is a partition or a topic that does not exist; a
// plan that parts made stale when a commit comes from elsewhere is refused at the launch.
func TestResetByPartitionsRefusesWhatIsAmbiguous(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	parts := []topicParts{{Topic: "orders", Partitions: []int32{1}}}
	for name, body := range map[string]actionBody{
		"parts and topics":  {Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: parts, Topics: []string{"orders"}},
		"parts and only":    {Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: parts, Only: []int32{1}},
		"no partition":      {Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: []topicParts{{Topic: "orders"}}},
		"a partition twice": {Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: []topicParts{{Topic: "orders", Partitions: []int32{1, 1}}}},
		"a topic twice":     {Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: append(parts, parts...)},
		"unknown partition": {Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: []topicParts{{Topic: "orders", Partitions: []int32{99}}}},
		"unknown topic":     {Kind: actOffsetsReset, Group: "analytics", To: "latest", Parts: []topicParts{{Topic: "nope", Partitions: []int32{0}}}},
		"parts on a purge":  {Kind: actTopicPurge, Topic: "orders", To: "keep:1", Parts: parts},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	// `parts: []` never means everything (omitempty would drop it from a struct, so the JSON is sent by hand).
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", map[string]any{"kind": actOffsetsReset, "group": "analytics", "to": "latest", "parts": []any{}}); status != 400 {
		t.Errorf("parts empty: %d %s", status, out)
	}
	// State changed: a commit from elsewhere on a partition of the parts.
	body := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "shift:-1", Force: true, Parts: parts}
	p := r.plan(body)
	if err := r.c.src.OffsetsCommit(r.ctx, "analytics", map[string]map[int32]int64{"orders": {1: 1}}); err != nil {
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
