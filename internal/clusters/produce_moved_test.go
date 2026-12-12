package clusters

import (
	"encoding/json"
	"fmt"
	"testing"
)

// What an approver, an exempted approver and the author are served of a request to produce is not the same for each of them (the
// ticket, the content, the sizes, the digests), and the preview that the request kept does not have what the preview of now has. The
// server says whether the gesture moved, once, for everyone: an unchanged request is not said changed to anyone, and a gesture
// that changed (the partitions of the topic, the limit of its messages) is said so to everyone.

// moved reads, as who, whether the detail of the request says that its gesture moved ("absent" when it says nothing).
func (r *approvalRig) moved(who *person, id int64) string {
	r.t.Helper()
	status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", id), nil)
	if status != 200 {
		r.t.Fatalf("detail %d: %d %s", id, status, out)
	}
	var d struct {
		PlanMoved *bool `json:"plan_moved"`
	}
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		r.t.Fatal(err)
	}
	switch {
	case d.PlanMoved == nil:
		return "absent"
	case *d.PlanMoved:
		return "moved"
	}
	return "unchanged"
}

func TestAGestureToProduceIsSaidChangedToEveryoneOrToNoOne(t *testing.T) {
	rigs := []struct {
		name string
		rig  func(t *testing.T) *approvalRig
	}{
		{"topic that no rule masks", newApprovalRig},
		{"topic masked, approver and author masked", func(t *testing.T) *approvalRig { return maskedProduceRig(t, "") }},
		{"topic masked, approver exempted", func(t *testing.T) *approvalRig { return maskedProduceRig(t, "carol") }},
		{"topic masked, author exempted", func(t *testing.T) *approvalRig { return maskedProduceRig(t, "alice") }},
	}
	for _, rc := range rigs {
		t.Run(rc.name, func(t *testing.T) {
			r := rc.rig(t)
			readers := map[string]*person{"approver": r.carol, "author": r.alice}
			say := func(id int64, want string) {
				t.Helper()
				for name, who := range readers {
					if got := r.moved(who, id); got != want {
						t.Errorf("the %s is told %q, want %q", name, got, want)
					}
				}
			}
			// The limit of the messages of the topic moves what the plan shows, and not the fingerprint: only the comparison of what the
			// plan shows tells it.
			limit := r.accepted(r.alice, "b", batchOf(3), "")
			say(limit.ID, "unchanged")
			cap := "10000000"
			set := r.accepted(r.alice, "b", actionBody{Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"max.message.bytes": &cap}}, "")
			if status, out := r.approve(r.carol, "b", set.ID, ""); status != 200 {
				t.Fatalf("the limit: %d %s", status, out)
			}
			say(limit.ID, "moved")
			// The partitions move the fingerprint.
			parts := r.accepted(r.alice, "b", batchOf(2), "")
			say(parts.ID, "unchanged")
			if err := r.mustCluster("b").src.TopicPartitions(t.Context(), "orders", 13); err != nil {
				t.Fatal(err)
			}
			say(parts.ID, "moved")
		})
	}
}
