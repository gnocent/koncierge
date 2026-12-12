package clusters

import (
	"strings"
	"testing"
)

func streamsOpenRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: streams\n    actions: {enabled: true}\n")
	r.run(40)
	return r
}

// A reset or a jump of a Kafka Streams application is blocked (streams_app, with its internal topics) until the
// request says the warning was read; the journal keeps the agreement. The state changed under the preview: refused.
func TestStreamsApplicationNeedsTheWarningRead(t *testing.T) {
	r := streamsOpenRig(t)
	parts := []topicParts{{Topic: "billing.invoices.v1", Partitions: []int32{0}}}
	for _, body := range []actionBody{
		{Kind: actOffsetsReset, Group: "legacy-billing-sync", To: "shift:-1", Force: true, Parts: parts},
		{Kind: actOffsetsSkip, Group: "legacy-billing-sync", To: "shift:+1", Parts: parts},
	} {
		p := r.plan(body)
		if !p.blockedBy("streams_app") {
			t.Fatalf("%s without the agreement: %+v", body.Kind, p.Blockers)
		}
		if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
			t.Errorf("%s executed blocked: %d %s", body.Kind, status, out)
		}
		body.Streams = true
		p = r.plan(body)
		if len(p.Blockers) != 0 || !p.warns("streams_app") || len(p.Changes) != 1 {
			t.Fatalf("%s with the agreement: %+v", body.Kind, p)
		}
		// The state changed under the preview: the plan is stale.
		if err := r.c.src.OffsetsCommit(r.ctx, "legacy-billing-sync", map[string]map[int32]int64{"billing.invoices.v1": {0: 7}}); err != nil {
			t.Fatal(err)
		}
		if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
			t.Errorf("%s stale: %d %s", body.Kind, status, out)
		}
		p = r.plan(body)
		if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
			t.Fatalf("%s: %d %s", body.Kind, status, out)
		}
		if e := r.lastAudit(); !strings.Contains(string(e.Details), `"streams_acknowledged":true`) {
			t.Errorf("%s: journal without the agreement: %s", body.Kind, e.Details)
		}
	}
	// The field is for a reset and a jump only.
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actOffsetsDelete, Group: "legacy-billing-sync", Topics: []string{"billing.invoices.v1"}, Streams: true}); status != 400 {
		t.Errorf("streams on a deletion: %d %s", status, out)
	}
	// The other actions on offsets only warn.
	if p := r.plan(actionBody{Kind: actOffsetsReset, Group: "legacy-billing-sync", To: "earliest", Force: true, Streams: true}); !p.warns("streams_app") {
		t.Errorf("reset to earliest: %+v", p.Warnings)
	}
	if p := r.plan(actionBody{Kind: actOffsetsDelete, Group: "legacy-billing-sync", Topics: []string{"billing.invoices.v1"}}); !p.warns("streams_app") || len(p.Blockers) != 0 {
		t.Errorf("delete: %+v", p)
	}
	// A group that is no application is not warned.
	if p := r.plan(actionBody{Kind: actOffsetsReset, Group: "orders-enricher-canary", To: "earliest", Force: true}); p.warns("streams_app") {
		t.Errorf("a plain group: %+v", p.Warnings)
	}
}
