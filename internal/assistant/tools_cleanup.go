package assistant

import (
	"net/url"
	"strconv"

	"koncierge/internal/cleanup"
)

// cleanupTools reads the topics and the consumer groups that no longer serve, as the cleanup screen does. Reading only:
// nothing is deleted, and Koncierge proposes no deletion.
func cleanupTools() []*Tool {
	return []*Tool{{
		Name: "cleanup_candidates",
		Description: "The topics and the consumer groups that probably no longer serve, from the collection alone (nothing is asked of the cluster): " +
			"a topic never written (never_written), emptied by its retention (empty), not written for idle_days or more (idle), written but read by no group (no_reader); " +
			"a group with no member for idle_days or more (no_members). Each candidate gives its reason, the date of its last sign (or since_at_least_days when Koncierge has not watched long enough to date it), " +
			"its partitions and its size on disk when known; the biggest first, with the totals by reason and, in context, the totals of the cluster (cluster_bytes, topics_total, topics_partitions, groups_total, groups_incomplete). A topic whose write date is unknown is never listed; one whose size is unknown is listed without bytes. " +
			"A reader that uses no consumer group (manual assignment, Flink, Spark) is invisible: a no_reader topic is to be confirmed before any deletion. " +
			"A candidate is a hint for the owner to check, not an order to delete. Answers \"what can we clean up?\", \"which topics are forgotten?\". Reading only.",
		Params: object(nil, map[string]any{
			"cluster":   argCluster,
			"idle_days": prop("integer", "Days without a write (topic) or without a member (group) to count as idle, 1 to 365; 30 by default."),
			"limit":     argLimit,
		}),
		run: cleanupCandidatesRead,
	}}
}

func cleanupCandidatesRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if n, ok := a.num("idle_days"); ok {
		q.Set("idle_days", strconv.Itoa(int(n)))
	}
	var rep cleanup.Report
	if err := x.get("/clusters/"+esc(id)+"/cleanup", q, &rep); err != nil {
		return nil, err
	}
	limit := a.limit(20, 50)
	shown := rep.Candidates[:min(len(rep.Candidates), limit)]
	return map[string]any{
		"cluster": id, "candidates": shown, "listed": len(shown), "totals": rep.Totals, "context": rep.Context,
	}, nil
}
