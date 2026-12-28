package clusters

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// What depends on a broker (the v31, lot A2): what its loss would do (potential) or what its absence did (real), and, for a broker that
// came back, what is left of its departure. Read from what was kept: the cluster before the departure comes from the history.
const (
	// brokerReturnedFor is how long a broker that came back is told to have: the real mode is offered.
	brokerReturnedFor = 24 * time.Hour
	// beforeDeparture is the instant before a departure, silence or isolation that the cluster of before is read at.
	beforeDeparture = 1
)

func registerBrokerImpact(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}/impact", api.Reader, h.brokerImpact)
}

// The states of a broker as the impact tells them.
const (
	brokerUp       = "up"
	brokerLost     = "lost"
	brokerMute     = "mute"
	brokerIsolated = "isolated"
	brokerReturned = "returned"
)

// impactOut is the answer of the route.
type impactOut struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	// State is where the broker stands (up, lost, mute, isolated, returned); Modes the modes that can be asked, Auto that the mode was
	// chosen by the state of the broker (real for a broker that is lost, mute or isolated).
	State string   `json:"state"`
	Modes []string `json:"modes"`
	Auto  bool     `json:"auto,omitempty"`
	// Since is the date of the departure, of the silence or of the isolation (ms), Before the date of the cluster it is compared with.
	Since  int64 `json:"since,omitempty"`
	Before int64 `json:"before,omitempty"`
	diag.Impact
}

// brokerState is where a broker stands at the date of a view, since when (0 when not found), and its last departure and return.
type brokerState struct {
	state               string
	since, left, joined int64
}

func (c *Cluster) brokerStateOf(ctx context.Context, v *view, id int32, lost, isFenced bool, staleSince int64) (brokerState, error) {
	out := brokerState{state: brokerUp}
	// The departures and the returns of the broker, newest first.
	events, _, err := c.hist.Events(ctx, v.At-lostWindow, v.At, []string{"broker_left", "broker_joined"}, 5000, nil)
	if err != nil {
		return out, err
	}
	subject := strconv.Itoa(int(id))
	for _, e := range events {
		switch {
		case e.Subject != subject || e.TsHi > v.At: // an event that may be after the date asked is not read
		case e.Type == "broker_left" && out.left == 0:
			out.left = e.TsHi
		case e.Type == "broker_joined" && out.joined == 0:
			out.joined = e.TsHi
		}
	}
	var fenced int64
	for _, f := range v.Topology.Fenced {
		if f.ID == id {
			fenced = f.Since
		}
	}
	switch {
	case isFenced && fenced > 0:
		out.state, out.since = brokerIsolated, fenced
	case lost:
		out.state, out.since = brokerLost, out.left
	case staleSince > 0:
		out.state, out.since = brokerMute, staleSince
	case out.joined > out.left && out.left > 0 && v.At-out.joined < brokerReturnedFor.Milliseconds():
		out.state, out.since = brokerReturned, out.left
	}
	return out, nil
}

func (h *handlers) brokerImpact(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	id := int32(n)
	mode := r.URL.Query().Get("mode")
	if mode != "" && mode != diag.ImpactPotential && mode != diag.ImpactReal {
		h.s.Fail(w, r, api.BadRequest("mode must be potential or real"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	detail, found := diag.BrokerDetail(in, id)
	if !found {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	out := impactOut{At: v.At, Live: v.Live}
	st, err := c.brokerStateOf(r.Context(), v, id, detail.Lost, detail.Fenced, detail.StaleSince)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out.State, out.Since = st.state, st.since
	left, joined := st.left, st.joined
	out.Modes = []string{diag.ImpactPotential}
	if out.State != brokerUp {
		out.Modes = append(out.Modes, diag.ImpactReal)
	}
	if mode == "" {
		mode = diag.ImpactPotential
		if out.State == brokerLost || out.State == brokerMute || out.State == brokerIsolated {
			mode, out.Auto = diag.ImpactReal, true
		}
	}
	if mode == diag.ImpactReal && out.State == brokerUp {
		// The broker is back, or the date asked is one where it was there: no absence to read, the potential is told (Modes says so).
		mode = diag.ImpactPotential
	}
	if mode == diag.ImpactPotential {
		var groups []diag.BrokerGroup
		if v.Live {
			snap := v.Snapshot
			groups = diag.BrokerGroups(v.Topology, snap.Offsets, snap.Lag)[id]
		} else {
			groups = diag.BrokerGroups(v.Topology, nil, nil)[id]
		}
		if imp, ok := diag.PotentialImpact(in, id, groups); ok {
			out.Impact = imp
		} else {
			out.Impact = diag.Impact{Mode: diag.ImpactPotential} // the layout no longer holds it: nothing more would be lost
		}
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	var before *source.Topology
	if out.Since > 0 {
		out.Before = out.Since - beforeDeparture
		if before, _, err = c.hist.StateAt(r.Context(), out.Before); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	out.Impact = diag.RealImpact(v.Topology, before, id)
	if out.State == brokerReturned {
		out.Returned = diag.ReturnedBroker(v.Topology, before, id, left, joined)
	}
	api.WriteJSON(w, http.StatusOK, out)
}
