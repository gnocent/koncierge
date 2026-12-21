package clusters

import (
	"context"

	"koncierge/internal/dashboard"
)

// dashProposal is a block offered on an empty board, with the data its preview draws.
type dashProposal struct {
	Block dashboard.Block `json:"block"`
	Data  blockData       `json:"data"`
}

// proposalBlocks are the three blocks offered on the empty board of a cluster, without a title: the page names them from
// their description.
func proposalBlocks(cluster string) []dashboard.Block {
	mk := func(id, form, object, by, window string, n int) dashboard.Block {
		return dashboard.Block{ID: id, Form: form, Clusters: []string{cluster}, Object: object, Measure: by, Reduce: "each", Window: window,
			Select: dashboard.Selection{Mode: "top", N: n, By: by}}
	}
	return []dashboard.Block{
		mk("proposal-lag", "bars", dashboard.ObjGroup, "group_lag", "now", 3),
		mk("proposal-disk", "indicator", dashboard.ObjBroker, "broker_disk", "now", 1),
		mk("proposal-growth", "bars", dashboard.ObjTopic, dashboard.TopicGrowth, "24h", 3),
	}
}

// proposalFor reads the collection only, and writes nothing. A block that the catalogue refuses, whose data fail or that
// would draw fewer objects than its form takes (one consumer group for bars) is not proposed.
func (h *handlers) proposalFor(ctx context.Context, cluster string) []dashProposal {
	var out []dashProposal
	for _, b := range proposalBlocks(cluster) {
		nb, err := h.prepareBlock(ctx, cluster, b)
		if err != nil {
			continue
		}
		d, err := h.blockData(ctx, nb, false)
		if err != nil || dashboard.CheckObjects(nb.Form, len(d.Objects)) != nil {
			continue
		}
		out = append(out, dashProposal{Block: nb, Data: d})
	}
	return out
}
