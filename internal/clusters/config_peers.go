package clusters

import (
	"net/http"
	"slices"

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
	brokers := v.Topology.Brokers
	var peers diag.ConfigPeers
	if v.Live {
		peers = diag.ComparePeers(brokers, v.Topology.At)
	} else {
		brokers = c.coll.FillDefaults(r.Context(), brokers, v.At)
		peers = diag.ComparePastPeers(brokers, v.Topology.At)
	}
	// the history is read only when a gap can be waiting for a restart
	if slices.ContainsFunc(peers.Gaps, func(g diag.ConfigGap) bool { return !g.Tie && g.Hot != nil && !*g.Hot }) {
		rows, started, err := c.configPast(r.Context(), v.At)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		diag.MarkWaits(&peers, brokers, rows, started)
	}
	api.WriteJSON(w, http.StatusOK, configGapsAnswer{At: v.At, Live: v.Live, ConfigPeers: peers})
}
