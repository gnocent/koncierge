package clusters

import (
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/placement"
	"koncierge/internal/source"
)

// distributionAt computes the distribution of one topic of a view: the load of its partitions from the collection (the
// day's means, the last two readings, kept by capture), or from the capture alone at a past date (placement and size only,
// and no verdict).
func (h *handlers) distributionAt(r *http.Request, c *Cluster, v *view, tp *source.Topic) *distribution {
	if v.Live {
		return c.partMemo.world(r.Context(), c, v).distributionOf(tp)
	}
	in := diag.LoadInputs{Sizes: replicaSizes(v.Topology, map[string]bool{tp.Name: true})}
	loads := diag.PartitionLoads(v.Topology, in, func(name string) bool { return name == tp.Name })
	var broken []placement.Broken
	if pc, err := c.placementOf(r.Context(), v.Topology); err == nil {
		broken = placement.RuleBrokenParts(pc, func(p placement.Partition) bool { return p.Topic == tp.Name })
	}
	return distributionOf(distInput{Topic: tp, Brokers: v.Topology.Brokers, Loads: loads, Broken: broken})
}

// distribution answers GET /clusters/{id}/topics/{name}/distribution: how the partitions of a topic share the load.
func (h *handlers) distribution(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	tp := v.Topology.Topic(r.PathValue("name"))
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	d := h.distributionAt(r, c, v, tp)
	// Added here and not in distributionAt: the page of the topic reads that one and has no use for it.
	if v.Live {
		in, err := c.input(r.Context(), v)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		d.Late = latePartitions(tp, diag.LateReaders(in, tp.Name), v.Snapshot.Lag, c.behindOf(v))
	}
	api.WriteJSON(w, http.StatusOK, d)
}
