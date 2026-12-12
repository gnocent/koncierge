package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/source"
)

func skipParts(ids ...int32) []topicParts { return []topicParts{{Topic: "orders", Partitions: ids}} }

// A jump of N moves the positions of the partitions named by N offsets, nothing more: the preview writes
// nothing, and what is written is what it showed. The journal holds it, and the positions come back by the restoration.
func TestSkipMovesTheNamedPartitionsOnly(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	before := r.commitsOf("analytics")
	body := actionBody{Kind: actOffsetsSkip, Group: "analytics", To: "shift:+3", Parts: skipParts(2)}
	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Changes) != 1 || p.Changes[0].Partition != 2 || p.Changes[0].New != before["orders"][2]+3 {
		t.Fatalf("plan: %+v", p)
	}
	if got := r.commitsOf("analytics"); !equalCommits(got, before) {
		t.Fatal("the preview wrote")
	}
	r.apply(body)
	after := r.commitsOf("analytics")
	for part, o := range after["orders"] {
		want := before["orders"][part]
		if part == 2 {
			want += 3
		}
		if o != want {
			t.Errorf("partition %d: %d, want %d", part, o, want)
		}
	}
	e := r.lastAudit()
	if e.Action != "action.offsets.skip" || !strings.Contains(string(e.Details), `"changes"`) {
		t.Errorf("journal: %s %s", e.Action, e.Details)
	}
	// Back by the journal.
	r.apply(actionBody{Kind: actOffsetsRestore, AuditID: e.ID})
	if got := r.commitsOf("analytics"); !equalCommits(got, before) {
		t.Errorf("restored: %v, was %v", got, before)
	}
}

// Up to a chosen message, that message included: the group arrives right after it.
func TestSkipUpToAMessage(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	before := r.commitsOf("analytics")
	msg := before["orders"][1] + 4
	body := actionBody{Kind: actOffsetsSkip, Group: "analytics", To: "positions", Parts: skipParts(1), Positions: []positionIn{{"orders", 1, msg}}}
	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Changes) != 1 || p.Changes[0].New != msg+1 {
		t.Fatalf("plan: %+v", p)
	}
	// The message already read, or the one the group stands on the next of, is not a jump forward.
	back := r.plan(actionBody{Kind: actOffsetsSkip, Group: "analytics", To: "positions", Parts: skipParts(1), Positions: []positionIn{{"orders", 1, before["orders"][1] - 1}}})
	if !back.blockedBy("skip_not_forward") {
		t.Errorf("backwards: %+v", back.Blockers)
	}
	// Past the end of the log.
	far := r.plan(actionBody{Kind: actOffsetsSkip, Group: "analytics", To: "positions", Parts: skipParts(1), Positions: []positionIn{{"orders", 1, 99999999}}})
	if !far.blockedBy("offsets_refused") || far.Blockers[0].Reason != "positions_outside_log" {
		t.Errorf("beyond the end: %+v", far.Blockers)
	}
}

// What a jump refuses: beyond the end, backwards, no partitions, a partition with no position, a group
// that reads (the existing blocker), a streams group.
func TestSkipRefusals(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	beyond := r.plan(actionBody{Kind: actOffsetsSkip, Group: "analytics", To: "shift:+100000000", Parts: skipParts(0)})
	if !beyond.blockedBy("offsets_refused") || beyond.Blockers[0].Reason != "shift_beyond_end" {
		t.Errorf("beyond: %+v", beyond.Blockers)
	}
	for name, body := range map[string]actionBody{
		"backwards":      {Kind: actOffsetsSkip, Group: "analytics", To: "shift:-2", Parts: skipParts(0)},
		"no parts":       {Kind: actOffsetsSkip, Group: "analytics", To: "shift:+1"},
		"topics":         {Kind: actOffsetsSkip, Group: "analytics", To: "shift:+1", Parts: skipParts(0), Topics: []string{"orders"}},
		"no target":      {Kind: actOffsetsSkip, Group: "analytics", Parts: skipParts(0)},
		"earliest":       {Kind: actOffsetsSkip, Group: "analytics", To: "earliest", Parts: skipParts(0)},
		"shift and rows": {Kind: actOffsetsSkip, Group: "analytics", To: "shift:+1", Parts: skipParts(0), Positions: []positionIn{{"orders", 0, 9}}},
		"no group":       {Kind: actOffsetsSkip, To: "shift:+1", Parts: skipParts(0)},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	// A group with no position on the partition: the jump has nothing to move.
	none := r.plan(actionBody{Kind: actOffsetsSkip, Group: "a-new-group", To: "shift:+1", Parts: skipParts(0)})
	if !none.blockedBy("skip_no_position") {
		t.Errorf("no position: %+v", none.Blockers)
	}
	// The streams type: refused with its code, as the other gestures.
	r.withShare(source.Group{Name: "kstreams", State: "Empty", Type: "streams", ProtocolType: "streams"})
	r.refusedAs("streams_group", "jump of a streams group", actionBody{Kind: actOffsetsSkip, Group: "kstreams", To: "shift:+1", Parts: skipParts(0)})
	r.refusedAs("share_group", "jump of a share group", actionBody{Kind: actOffsetsSkip, Group: "share-g", To: "shift:+1", Parts: skipParts(0)})
}

// The state changed between the preview and the launch: a commit from elsewhere on the partition of the jump
// makes the plan stale, and nothing is written.
func TestSkipIsStaleAfterACommitFromElsewhere(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	body := actionBody{Kind: actOffsetsSkip, Group: "analytics", To: "shift:+2", Parts: skipParts(3)}
	p := r.plan(body)
	if err := r.c.src.OffsetsCommit(r.ctx, "analytics", map[string]map[int32]int64{"orders": {3: 9}}); err != nil {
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

// A group that reads is blocked as for any reset, at the preview and at the launch.
func TestSkipBlocksAnActiveGroup(t *testing.T) {
	r := streamsOpenRig(t)
	var parts []topicParts
	for topic, byPart := range r.commitsOf("orders-enricher") {
		for part := range byPart {
			parts = []topicParts{{Topic: topic, Partitions: []int32{part}}}
		}
		break
	}
	body := actionBody{Kind: actOffsetsSkip, Group: "orders-enricher", To: "shift:+1", Parts: parts, Streams: true}
	p := r.plan(body)
	if !p.blockedBy("group_active") {
		t.Fatalf("active: %+v", p)
	}
	if status, _ := r.execute(body, p.Fingerprint, ""); status != 409 {
		t.Errorf("execute: %d", status)
	}
}
