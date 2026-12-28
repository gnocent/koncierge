package clusters

import (
	"testing"
	"time"

	"koncierge/internal/cleanup"
	"koncierge/internal/sim"
)

// The preset cleanup-acl deletes a topic on the second day: its ACLs stay, and are proposed once the delay is past.
func TestCleanupACLsOfThePreset(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: cleanup-acl\n")
	for _, after := range []time.Duration{0, 49 * time.Hour, 31 * 24 * time.Hour} {
		r.clk.Advance(after)
		r.run(4)
	}
	r.c.coll.CollectACLs(r.ctx)

	rep, _, err := r.c.cleanupReport(r.ctx, r.server.Store(), 30)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range rep.Candidates {
		if c.Kind != cleanup.KindACL {
			continue
		}
		n++
		if c.ACL == nil || c.ACL.Name != sim.CleanupDeletedTopic || c.Reason != cleanup.ReasonTopicDeleted {
			t.Errorf("an ACL of another topic: %+v", c)
		}
	}
	// Write, describe and create of its producer, read and describe of its consumer, at least.
	if n < 5 {
		t.Errorf("%d ACLs proposed (%q), want at least 5: %+v", n, rep.Context.ACLs, rep.Candidates)
	}
}
