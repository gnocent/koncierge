package clusters

import (
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/operations"
)

func registerRestartReady(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/restart-ready", api.Reader, h.restartReady)
}

// RestartReadyOut is the answer of GET /restart-ready: the unit asked, its brokers and the verdict.
type RestartReadyOut struct {
	Unit    string           `json:"unit"`
	Kind    string           `json:"kind"`
	Brokers []int32          `json:"brokers"`
	At      int64            `json:"at"`
	Ready   operations.Ready `json:"ready"`
}

// restartReady answers "can I restart this broker, machine or rack?" from the last capture alone: nothing is read from the cluster.
// Exactly one of broker, machine and rack is given. The brokers of the other units that are down (known before, absent from the
// capture) are counted.
func (h *handlers) restartReady(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind, id := "", ""
	for _, k := range []string{diag.ScopeBroker, diag.ScopeMachine, diag.ScopeRack} {
		if v := q.Get(k); v != "" {
			if kind != "" {
				h.s.Fail(w, r, api.BadRequest("give one of broker, machine or rack"))
				return
			}
			kind, id = k, v
		}
	}
	if kind == "" {
		h.s.Fail(w, r, api.BadRequest("give one of broker, machine or rack"))
		return
	}
	in, ok := c.operationInput(r.Context())
	if !ok {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	all := map[int32]bool{}
	for _, b := range in.Topology.Brokers {
		all[b.ID] = true
	}
	for b := range in.Known {
		all[b] = true
	}
	ids := make([]int32, 0, len(all))
	for b := range all {
		ids = append(ids, b)
	}
	slices.Sort(ids)
	var unit *operations.UnitDef
	for _, u := range operations.Units(in, kind, ids) {
		if u.ID == id {
			unit = &u
			break
		}
	}
	if unit == nil {
		h.s.Fail(w, r, api.NotFound("no such "+kind+" in this cluster"))
		return
	}
	state, _ := fleetStateOf(c.healthNow(), in.Topology, true)
	present := map[int32]bool{}
	for _, b := range in.Topology.Brokers {
		present[b.ID] = true
	}
	stopped := []int32{}
	for _, b := range ids {
		if !present[b] && !slices.Contains(unit.Brokers, b) {
			stopped = append(stopped, b)
		}
	}
	api.WriteJSON(w, http.StatusOK, RestartReadyOut{Unit: unit.ID, Kind: kind, Brokers: unit.Brokers, At: in.Topology.At,
		Ready: operations.Judge(operations.ReadyInput{Topology: in.Topology, Now: c.clk.Now().UnixMilli(), Rhythm: captureInterval(c.Cfg.Collect).Milliseconds(),
			Unreachable: state == StateUnreachable, Scope: unit.Brokers, Stopped: stopped})})
}
