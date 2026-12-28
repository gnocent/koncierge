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
		Description: "The topics, the consumer groups and the ACLs that probably no longer serve, from the collection alone (nothing is asked of the cluster). " +
			"A candidate passes three gates: nobody reads it (no consumer group that still lives), nobody writes it, nothing depends on it (Kafka Connect, a copy of messages that Koncierge has running or in pause, the mark critical). " +
			"Its reason is never_written, empty (emptied by its retention), idle (not written for idle_days or more) or, for a consumer group, no_members. " +
			"An ACL (kind acl, reason topic_deleted) allows something on topics that are all deleted; context.acls says why none is judged. " +
			"held lists the objects that pass one of the first two gates and are stopped by another, 20 at most (held_total counts them all): they are not to be deleted. " +
			"gates says of each object, gate by gate, passed, held or unknown, and why: unknown holds it, as surely as held. " +
			"A held topic of reason no_reader is still written and nobody is known to read it. " +
			"Each object gives the date of its last sign (or since_at_least_days), its partitions and its size on disk when known; the biggest first, with the totals of the candidates by reason and, in context, the totals of the cluster. " +
			"With context.too_short, Koncierge has not watched for idle_days yet and there is no candidate. " +
			"A reader that uses no consumer group (manual assignment, Flink, Spark) is invisible: confirm with the owner before any deletion. " +
			"A candidate is a hint for the owner to check, not an order to delete. Answers \"what can we clean up?\", \"which topics are forgotten?\". Reading only.",
		Params: object(nil, map[string]any{
			"cluster":   argCluster,
			"idle_days": prop("integer", "Days without a write (topic) or without a member (group) to count as idle, 1 to 365; 30 by default."),
			"limit":     argLimit,
		}),
		run: cleanupCandidatesRead,
	}}
}

// maxHeldShown bounds the held objects of an answer; the route lists many more.
const maxHeldShown = 20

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
		"held": rep.Held[:min(len(rep.Held), maxHeldShown)], "held_total": rep.HeldTotal,
	}, nil
}
