package clusters

import (
	"maps"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/source"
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
	// Quorum is absent when not read; Last, then absent too, says that the active controller is in the unit.
	Quorum  *ReadyQuorum   `json:"quorum,omitempty"`
	Last    *bool          `json:"last,omitempty"`
	Stopped []ReadyStopped `json:"stopped"`
	Late    []ReadyLate    `json:"late"`
	Margin  *ReadyMargin   `json:"margin,omitempty"`
	// Groups are the consumer groups the stop touches, Unread what they have not read there: absent without offsets.
	Groups *int   `json:"groups,omitempty"`
	Unread *int64 `json:"unread,omitempty"`
	// Machine and Rack are given with wider=true only.
	Machine *ReadyWider `json:"machine,omitempty"`
	Rack    *ReadyWider `json:"rack,omitempty"`
	// Others is given with others=true only.
	Others []operations.ReadyOther `json:"others,omitzero"`
	// Topics is given with topics=true only; TopicsMore counts those past the bound.
	Topics     []ReadyTopic `json:"topics,omitzero"`
	TopicsMore int          `json:"topics_more,omitempty"`
}

// restartReady answers "can I restart this broker, machine or rack?" from the last capture alone: nothing is read from the cluster.
// Exactly one of broker, machine and rack is given. The brokers of the other units that are down (lost, as the map says it) are
// counted.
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
	var unit *operations.UnitDef
	for _, u := range operations.Units(in, kind, known(in)) {
		if u.ID == id {
			unit = &u
			break
		}
	}
	if unit == nil {
		h.s.Fail(w, r, api.NotFound("no such "+kind+" in this cluster"))
		return
	}
	out := RestartReadyOut{Unit: unit.ID, Kind: kind, Brokers: unit.Brokers, At: in.Topology.At, Ready: c.readyOf(in, kind, unit.Brokers)}
	stopped := stoppedOutside(in, unit.Brokers)
	late, margin := sharedLate(in.Topology, unit.Brokers, stopped)
	out.Margin = margin
	var err error
	if out.Stopped, err = c.stoppedSince(r.Context(), out.At, stopped); err == nil {
		out.Late, err = c.lateBrokers(r.Context(), in.Topology, late)
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if qr := in.Topology.Quorum; qr != nil && len(qr.Voters) > 0 {
		out.Quorum = readyQuorum(in.Topology, kind, unit.Brokers, stopped, known(in))
		last := slices.Contains(unit.Brokers, qr.LeaderID)
		out.Last = &last
	}
	snap := c.coll.Latest()
	out.Groups, out.Unread = readyGroups(in.Topology, snap.Offsets, snap.Lag, unit.Brokers)
	if q.Get("wider") == "true" {
		out.Machine, out.Rack = c.wider(in, diag.ScopeMachine, unit.Brokers), c.wider(in, diag.ScopeRack, unit.Brokers)
	}
	if q.Get("others") == "true" {
		out.Others = operations.Others(in.Topology, unit.Brokers, stopped)
	}
	if q.Get("topics") == "true" {
		out.Topics, out.TopicsMore = readyTopics(in.Topology, snap.Offsets, snap.Lag, unit.Brokers, stopped)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// readyOf judges whether the brokers of ids can be restarted together, as a unit of kind, from the capture of in.
func (c *Cluster) readyOf(in diag.Input, kind string, ids []int32) operations.Ready {
	state, _ := fleetStateOf(c.healthNow(), in.Topology, true)
	stopped := stoppedOutside(in, ids)
	return operations.Judge(operations.ReadyInput{Topology: in.Topology, Now: c.clk.Now().UnixMilli(), Rhythm: captureInterval(c.Cfg.Collect).Milliseconds(),
		Unreachable: state == StateUnreachable, Scope: ids, Stopped: stopped, Kind: kind, Known: known(in)})
}

// stoppedOutside are the brokers lost that are not of the unit.
func stoppedOutside(in diag.Input, ids []int32) []int32 {
	return slices.DeleteFunc(diag.LostBrokers(in), func(b int32) bool { return slices.Contains(ids, b) })
}

// ReadyQuorum is the metadata quorum once the unit is stopped.
type ReadyQuorum struct {
	Voters []int32 `json:"voters"`
	// Left are the voters neither in the unit, stopped nor silent.
	Left []int32 `json:"left"`
	// Unknown are voters that run nobody knows where, for the stop of a machine or of a rack: they are not in Left.
	Unknown []int32 `json:"unknown,omitempty"`
	Need    int     `json:"need"`
	// Kept is absent when the unknown voters decide.
	Kept   *bool  `json:"kept,omitempty"`
	Leader *int32 `json:"leader,omitempty"`
}

// readyQuorum tells the voters left, voter by voter with diag.QuorumAfter's rule; the quorum must have been read.
func readyQuorum(t *source.Topology, kind string, unit, stopped, brokers []int32) *ReadyQuorum {
	q := t.Quorum
	out := &ReadyQuorum{Voters: slices.Clone(q.Voters), Left: []int32{}, Need: len(q.Voters)/2 + 1}
	for _, v := range q.Voters {
		switch {
		case slices.Contains(unit, v) || slices.Contains(stopped, v) || q.Silent(v):
		case operations.Unplaced(kind, brokers, v):
			out.Unknown = append(out.Unknown, v)
		default:
			out.Left = append(out.Left, v)
		}
	}
	if kept := len(out.Left) >= out.Need; kept || len(out.Left)+len(out.Unknown) < out.Need {
		out.Kept = &kept
	}
	if q.LeaderID >= 0 {
		out.Leader = &q.LeaderID
	}
	return out
}

// known are the brokers of the capture and those seen before, by id.
func known(in diag.Input) []int32 {
	all := map[int32]bool{}
	for _, b := range in.Topology.Brokers {
		all[b.ID] = true
	}
	for b := range in.Known {
		all[b] = true
	}
	return slices.Sorted(maps.Keys(all))
}
