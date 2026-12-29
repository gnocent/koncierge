package clusters

import (
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The batching of a cluster: whether the producers send lots too small to be worth their requests, and what to set to regroup
// them (diag.Batching). The rules are written once there; this file gathers what the brokers counted per topic. These counters live
// in memory only: at a date of the past nothing is measured, and that is no error.
type batchingOut struct {
	At       int64 `json:"at"`
	Measured bool  `json:"measured"`
	// WindowS is the span, in seconds, the rates stand on: the longest of the topics.
	WindowS int64 `json:"window_s"`
	diag.BatchResult
}

func (h *handlers) batching(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	api.WriteJSON(w, http.StatusOK, h.batchingOf(c, v, c.coll.TopicLots()))
}

// batchingOf judges the topics whose lots the brokers counted, live only; at a date of the past, nothing was kept.
func (h *handlers) batchingOf(c *Cluster, v *view, lots collector.TopicLotsView) batchingOut {
	out := batchingOut{At: v.At}
	if !v.Live || !lots.Measured || len(lots.Topics) == 0 {
		out.BatchResult = diag.Batching(diag.BatchInput{})
		return out
	}
	byName := map[string]source.Topic{}
	for _, t := range v.Topology.Topics {
		byName[t.Name] = t
	}
	var in diag.BatchInput
	for _, l := range lots.Topics {
		t, ok := byName[l.Topic]
		if !ok { // gone from the topology
			continue
		}
		in.Topics = append(in.Topics, diag.BatchTopic{Topic: l.Topic, Partitions: len(t.Partitions), Messages: l.Messages, Bytes: l.Bytes, Lots: l.Lots, Seconds: l.Covered.Seconds(), MaxMessageBytes: t.MaxMessageBytes})
		out.WindowS = max(out.WindowS, int64(l.Covered.Seconds()))
	}
	if len(in.Topics) == 0 {
		out.WindowS = 0
		out.BatchResult = diag.Batching(diag.BatchInput{})
		return out
	}
	out.Measured = true
	in.ClusterLots, in.ClusterSeconds = lots.Cluster, lots.ClusterCovered.Seconds()
	in.Partial = lots.Partial
	out.BatchResult = diag.Batching(in)
	return out
}
