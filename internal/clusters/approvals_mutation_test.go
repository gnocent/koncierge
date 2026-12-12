package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
	"koncierge/internal/store"
)

// mutationApprovals is the approval rig whose cluster "b" answers the tries of its writes as told, with the quotas told,
// and the two requests that a creation and an addition of partitions make there.
func mutationApprovals(t *testing.T) (*approvalRig, *Cluster, *quotaSource, []actionBody) {
	t.Helper()
	r := newApprovalRig(t)
	c := r.mustCluster("b")
	topo, err := c.src.Topology(t.Context())
	if err != nil || len(topo.Topics) == 0 {
		t.Fatalf("topology: %v", err)
	}
	tp := topo.Topics[0]
	qs := &quotaSource{writeRuling: &writeRuling{Source: c.src}}
	c.src = qs
	c.sec.invalidate(c.clk.Now())
	return r, c, qs, []actionBody{
		{Kind: actTopicCreate, Topic: "brand.new", Partitions: 1, Replication: 1},
		{Kind: actTopicPartitions, Topic: tp.Name, Partitions: int32(len(tp.Partitions)) + 2},
	}
}

// The try is made again when the request is approved: a cluster that refuses by then blocks it, with its text, and
// nothing is written; one that accepts lets it run.
func TestApprovalTriesAgainACreationAndAnAdditionAndTheRefusalBlocksTheRequest(t *testing.T) {
	r, _, g, bodies := mutationApprovals(t)
	for _, b := range bodies {
		req := r.accepted(r.alice, "b", b, "")
		fp := r.detail(r.carol, "b", req.ID).PreviewNow.Fingerprint
		g.verdict = kafkaclient.NewRefusal(44, new("a rule of the cluster"))
		before := g.asked
		status, out := r.approveWith(r.carol, "b", req.ID, fp, "")
		if status != 409 || !strings.Contains(out, "plan_blocked") || !strings.Contains(out, "a rule of the cluster") || g.asked != before+1 {
			t.Errorf("%s refused: %d %s, %d tries", b.Kind, status, out, g.asked-before)
		}
		if row := r.state("b", req.ID); row.State != store.ApprovalPending {
			t.Errorf("%s: the request is %s, not pending", b.Kind, row.State)
		}
		if b.Kind == actTopicCreate && r.topicExists("b", b.Topic) {
			t.Error("a refused creation wrote the topic")
		}
		g.verdict = nil
		before = g.asked
		if status, out := r.approveWith(r.carol, "b", req.ID, fp, ""); status != 200 || g.asked != before+1 {
			t.Errorf("%s accepted: %d %s, %d tries", b.Kind, status, out, g.asked-before)
		}
	}
}

// A quota of mutations put between the preview and the approval: no try at the approval (it would spend the quota), the
// reason is told, and the request is not blocked for it.
func TestApprovalDoesNotTryUnderAMutationQuotaPutSinceThePreview(t *testing.T) {
	r, c, g, bodies := mutationApprovals(t)
	for _, b := range bodies {
		req := r.accepted(r.alice, "b", b, "")
		fp := r.detail(r.carol, "b", req.ID).PreviewNow.Fingerprint
		g.quotas = []security.Quota{mutQuota(mutationRate, client("koncierge"))}
		c.sec.invalidate(c.clk.Now())
		before := g.asked
		if status, out := r.approveWith(r.carol, "b", req.ID, fp, ""); status != 200 || g.asked != before {
			t.Errorf("%s: %d %s, %d tries", b.Kind, status, out, g.asked-before)
		}
		if row := r.state("b", req.ID); row.State != store.ApprovalExecuted {
			t.Errorf("%s: the request is %s", b.Kind, row.State)
		}
		g.quotas = nil
		c.sec.invalidate(c.clk.Now())
	}
}
