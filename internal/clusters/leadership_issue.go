package clusters

import (
	"context"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// leadershipIssue is the problem leadership_away: demotions of leaders still open at the last capture that an away broker still
// leads (Held), whatever its failures. A demotion that is done and holds no leader any more is the state one
// wants before a restart: it is not a problem. The objects are the demotions (the number of the job, with the leaders still held),
// the focus the brokers set aside, the count the leaders still held. Read from the journal of the jobs and the capture, never from
// the cluster.
func (c *Cluster) leadershipIssue(ctx context.Context, topo *source.Topology) []diag.Issue {
	if c.moves == nil || topo == nil {
		return nil
	}
	open, partial, err := c.openDemotionsPartial(ctx, topo)
	detail := ""
	if partial {
		detail = "partial"
	}
	if c.awayUnknown(topo, err) != "" {
		// A cluster whose last known state had no demotion has nothing to follow: an old capture alone (the collection
		// problem says it) is no problem here. Neither "none" nor 0 otherwise: the problem says that the state is not known.
		if err == nil && len(open) == 0 {
			return nil
		}
		return []diag.Issue{{ID: diag.KindLeadershipAway, Kind: diag.KindLeadershipAway, Severity: diag.Info, Subject: "unknown", Since: topo.At, Detail: detail}}
	}
	var items []diag.Item
	var away []int32
	held := 0
	var since int64
	var first openDemotion
	for _, d := range open {
		if d.Held == 0 {
			continue
		}
		if len(items) == 0 {
			first = d
		}
		items = append(items, diag.Item{Name: strconv.FormatInt(d.Job, 10), Value: int64(d.Held)})
		held += d.Held
		away = append(away, d.Away...)
		if since == 0 || d.Created < since {
			since = d.Created
		}
	}
	if len(items) == 0 {
		return nil
	}
	return []diag.Issue{{ID: diag.KindLeadershipAway, Kind: diag.KindLeadershipAway, Severity: diag.Info, Focus: diag.Focus{Brokers: heldBrokers([]openDemotion{{Away: away}})},
		Counts: diag.Counts{Partitions: held}, Items: items, Total: len(items), Subject: first.State, Since: since, Detail: detail}}
}
