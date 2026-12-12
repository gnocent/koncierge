package clusters

import (
	"time"

	"koncierge/internal/diag"
)

// versionsIssue is the problem brokers_versions_mixed, worked out at each call from the versions that the collection last read; nothing
// when they agree or none is read. It waits for no reading of the cluster.
func (c *Cluster) versionsIssue() []diag.Issue {
	if c.coll == nil {
		return nil
	}
	now := time.Now()
	if c.clk != nil {
		now = c.clk.Now()
	}
	rels := c.coll.Releases()
	list := make([]diag.BrokerRelease, 0, len(rels))
	for _, r := range rels {
		list = append(list, diag.BrokerRelease{Broker: r.Broker, Line: r.Line, Patch: r.Patch, From: r.From})
	}
	if iss, ok := diag.MixedIssue(list, now); ok {
		return []diag.Issue{iss}
	}
	return nil
}
