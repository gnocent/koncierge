package clusters

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// halfCommit commits one partition of the group "half" and then fails as Kafka does when it refuses the others
// (a *kafkaclient.PartialOffsets); it refuses the group "none" altogether, and lets the others through.
type halfCommit struct{ source.Source }

func (s halfCommit) OffsetsCommit(ctx context.Context, group string, offsets map[string]map[int32]int64) error {
	switch group {
	case "none":
		return errRefused
	case "half":
		for topic, parts := range offsets {
			for id, v := range parts {
				if err := s.Source.OffsetsCommit(ctx, group, map[string]map[int32]int64{topic: {id: v}}); err != nil {
					return err
				}
				return &kafkaclient.PartialOffsets{Written: 1, Total: 6, Err: errors.New("TOPIC_AUTHORIZATION_FAILED")}
			}
		}
	}
	return s.Source.OffsetsCommit(ctx, group, offsets)
}

// T4.19: a write that went through for some partitions only is a write: the group is one of those
// whose history of advances Koncierge forgets.
func TestAPartialCommitCountsAsAWriteOfTheGroup(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	rec := &writeRecorder{Source: halfCommit{r.c.src}}
	err := rec.OffsetsCommit(r.ctx, "half", map[string]map[int32]int64{"orders": {0: 1, 1: 1}})
	if err == nil {
		t.Fatal("the failure did not come back")
	}
	if len(rec.groups) != 1 || rec.groups[0] != "half" {
		t.Errorf("groups written: %v", rec.groups)
	}
}

// T8.27: after the failure of an alignment of several groups, the answer and the audit say which
// groups were written, which in part, and which not at all.
func TestAFailedAlignmentSaysWhichGroupsWereWritten(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	ref := r.commitsOf("analytics")["orders"]
	behind := map[int32]int64{}
	for p, o := range ref {
		behind[p] = o / 2
	}
	for _, g := range []string{"whole", "half", "none"} {
		if err := r.c.src.OffsetsCommit(r.ctx, g, map[string]map[int32]int64{"orders": behind}); err != nil {
			t.Fatal(err)
		}
	}
	r.c.src = halfCommit{r.c.src}
	body := actionBody{Kind: actOffsetsAlign, Groups: []string{"whole", "half", "none"}, Source: "analytics", Topics: []string{"orders"}}
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	want := "groups written: whole; written in part: half; not written: none"
	if status != 502 || !strings.Contains(string(out), "action_failed") || !strings.Contains(string(out), want) {
		t.Errorf("answer: %d %s", status, out)
	}
	a := r.lastAudit()
	if a.Action != "action.failed.offsets.align" || !strings.Contains(string(a.Details), `"written":["whole"]`) ||
		!strings.Contains(string(a.Details), `"partial":["half"]`) || !strings.Contains(string(a.Details), `"not_written":["none"]`) {
		t.Errorf("audit: %s %s", a.Action, a.Details)
	}
}

// lostReply applies the commit of the group and then fails as a write does when its answer is lost (the delay ends, the
// connection is cut): Kafka has the positions, Koncierge does not know it.
type lostReply struct {
	source.Source
	group string
}

func (s lostReply) OffsetsCommit(ctx context.Context, group string, offsets map[string]map[int32]int64) error {
	if group != s.group {
		return s.Source.OffsetsCommit(ctx, group, offsets)
	}
	if err := s.Source.OffsetsCommit(ctx, group, offsets); err != nil {
		return err
	}
	return fmt.Errorf("commit offsets of group %s: %w", group, context.DeadlineExceeded)
}

// A write whose answer is lost may have been applied: only a refusal of the broker says "not written". The group
// is a third class, unknown, in the text of the error and in the audit.
func TestAWriteWhoseAnswerIsLostIsUnknownAndNotUnwritten(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	ref := r.commitsOf("analytics")["orders"]
	behind := map[int32]int64{}
	for p, o := range ref {
		behind[p] = o / 2
	}
	for _, g := range []string{"whole", "lost", "none"} {
		if err := r.c.src.OffsetsCommit(r.ctx, g, map[string]map[int32]int64{"orders": behind}); err != nil {
			t.Fatal(err)
		}
	}
	r.c.src = refusingCommit{lostReply{r.c.src, "lost"}, "none"}
	body := actionBody{Kind: actOffsetsAlign, Groups: []string{"whole", "lost", "none"}, Source: "analytics", Topics: []string{"orders"}}
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), "groups written: whole; written in part: none; not written: none; unknown") ||
		!strings.Contains(string(out), "may have applied the write): lost") {
		t.Errorf("answer: %d %s", status, out)
	}
	a := r.lastAudit()
	if !strings.Contains(string(a.Details), `"unknown":["lost"]`) || !strings.Contains(string(a.Details), `"not_written":["none"]`) ||
		!strings.Contains(string(a.Details), `"written":["whole"]`) {
		t.Errorf("audit: %s %s", a.Action, a.Details)
	}
}

// The advances of a group whose write got no answer are forgotten, as for a write that went through: Kafka may have
// moved it forward, and the jump is no advance of a consumer.
func TestAWriteWhoseAnswerIsLostForgetsTheAdvancesOfTheGroup(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    actions: {enabled: true}\n")
	r.run(50)
	active := func() string {
		var list struct {
			Items []groupOut `json:"items"`
		}
		r.get("/api/v1/clusters/demo/groups", &list)
		for _, g := range list.Items {
			if g.Name == "ledger-sink" {
				return g.Active
			}
		}
		r.t.Fatal("no ledger-sink")
		return ""
	}
	if a := active(); a != diag.ActivityActive {
		t.Fatalf("before: %s", a)
	}
	r.c.src = lostReply{r.c.src, "ledger-sink"}
	body := actionBody{Kind: actOffsetsReset, Group: "ledger-sink", To: "latest"}
	p := r.plan(body)
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 502 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if a := active(); a == diag.ActivityActive {
		t.Errorf("the write may have been applied, its advances are to be forgotten: still %s", a)
	}
}
