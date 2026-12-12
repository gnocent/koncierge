package clusters

import (
	"net/http"
	"slices"
	"sort"

	"koncierge/internal/api"
	"koncierge/internal/source"
)

// registerAssignment adds the route of the last assignment known of a group (v30, lot B2b): what the scope "by machine" of a
// gesture is built on.
func registerAssignment(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/groups/{name}/assignment", api.Reader, h.groupAssignment)
}

// Why the assignment of a group is not known.
const (
	assignmentNeverSeen   = "never_seen_with_members"
	assignmentCaptureGone = "capture_gone"
)

// AssignmentPart is the partitions of one topic that a machine reads.
type AssignmentPart struct {
	Topic      string  `json:"topic"`
	Partitions []int32 `json:"partitions"`
}

// AssignmentHost is a machine (the address a member connects from, the only thing Kafka says of it) and what its members read.
type AssignmentHost struct {
	Host    string           `json:"host"`
	Members int              `json:"members"`
	Parts   []AssignmentPart `json:"parts"`
}

// AssignmentMember is one member of the assignment.
type AssignmentMember struct {
	ID         string           `json:"id"`
	InstanceID string           `json:"instance_id,omitempty"`
	ClientHost string           `json:"client_host"`
	Parts      []AssignmentPart `json:"parts"`
}

// GroupAssignment is the last assignment known of a group, dated. Live: the group has members now, and the date is that of the
// last reading. Otherwise it is the one of the last capture in which the group had members (a group that is empty no longer
// has an assignment: Kafka drops it), and at says when. Known is false, with its reason, when there is none.
type GroupAssignment struct {
	Known   bool               `json:"known"`
	Reason  string             `json:"reason,omitempty"`
	Live    bool               `json:"live"`
	At      int64              `json:"at,omitempty"`
	Members []AssignmentMember `json:"members"`
	Hosts   []AssignmentHost   `json:"hosts"`
}

func (h *handlers) groupAssignment(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	name := r.PathValue("name")
	g := snap.Topology.Group(name)
	if g == nil {
		h.s.Fail(w, r, api.NotFound("unknown group"))
		return
	}
	out := &GroupAssignment{Members: []AssignmentMember{}, Hosts: []AssignmentHost{}}
	if len(g.Members) > 0 {
		out.Known, out.Live, out.At = true, true, snap.Topology.At
		fillAssignment(out, g.Members)
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	last := c.groupActivity(name).LastMember
	if last == nil {
		out.Reason = assignmentNeverSeen
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	// The capture of the last reading in which the group had members; the history may have forgotten it.
	if c.hist != nil {
		topo, capt, err := c.hist.StateAt(r.Context(), *last)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if topo != nil && capt != nil {
			if past := topo.Group(name); past != nil && len(past.Members) > 0 {
				out.Known, out.At = true, capt.TS
				fillAssignment(out, past.Members)
				api.WriteJSON(w, http.StatusOK, out)
				return
			}
		}
	}
	out.Reason = assignmentCaptureGone
	api.WriteJSON(w, http.StatusOK, out)
}

// fillAssignment sorts the members' partitions by topic and gathers them by machine.
func fillAssignment(out *GroupAssignment, members []source.Member) {
	byHost := map[string]*AssignmentHost{}
	for _, m := range members {
		am := AssignmentMember{ID: m.ID, InstanceID: m.InstanceID, ClientHost: m.ClientHost, Parts: partsOf(m.Assigned)}
		out.Members = append(out.Members, am)
		hh := byHost[m.ClientHost]
		if hh == nil {
			hh = &AssignmentHost{Host: m.ClientHost}
			byHost[m.ClientHost] = hh
		}
		hh.Members++
		merged := map[string][]int32{}
		for _, p := range hh.Parts {
			merged[p.Topic] = p.Partitions
		}
		for topic, ids := range m.Assigned {
			merged[topic] = append(merged[topic], ids...)
		}
		hh.Parts = partsOf(merged)
	}
	for _, hh := range byHost {
		out.Hosts = append(out.Hosts, *hh)
	}
	sort.Slice(out.Hosts, func(i, j int) bool { return out.Hosts[i].Host < out.Hosts[j].Host })
}

// partsOf lists the assigned partitions by topic, topics and partitions in order.
func partsOf(assigned map[string][]int32) []AssignmentPart {
	out := make([]AssignmentPart, 0, len(assigned))
	for topic, ids := range assigned {
		ids = slices.Clone(ids)
		slices.Sort(ids)
		out = append(out, AssignmentPart{Topic: topic, Partitions: ids})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Topic < out[j].Topic })
	return out
}
