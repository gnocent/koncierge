package clusters

import (
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/diag"
)

// configGapsAnswer is the answer of the route of the gaps between brokers: the comparison of the configuration the
// collection holds, dated as the view is.
type configGapsAnswer struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	diag.ConfigPeers
}

// configGaps tells where the brokers differ on the configuration keys the collection follows. It reads the view
// (the latest reading, or the state at `at`) and never asks the cluster.
func (h *handlers) configGaps(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	api.WriteJSON(w, http.StatusOK, configGapsAnswer{At: v.At, Live: v.Live, ConfigPeers: diag.ComparePeers(v.Topology.Brokers, v.Topology.At)})
}
