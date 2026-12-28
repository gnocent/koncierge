package clusters

import (
	"context"
	"encoding/json"
	"fmt"

	"koncierge/internal/auth"
	"koncierge/internal/dashboard"
)

// ClusterValue is the present value of a measure of a cluster (the measures of the object cluster of the dashboards).
type ClusterValue struct {
	Value float64 `json:"value"`
	// Parts is the detail of the value (by level, by kind of partition).
	Parts map[string]float64 `json:"parts,omitempty"`
	// State is the state of the cluster (StateOK...): out of ok, the value of the problems and of the partitions is 0
	// and the state says why, no figure is made up.
	State string `json:"state"`
	// At is the date of the last reading, Unix ms; 0 when there is none.
	At int64 `json:"at"`
}

// clusterMeasure reads cluster_issues, cluster_partitions, cluster_alerts or cluster_lag in the memo of the fleet and in the
// alerts of the store. It never asks the cluster.
func (h *handlers) clusterMeasure(ctx context.Context, c *Cluster, measure string) (ClusterValue, error) {
	v := ClusterValue{State: c.FleetState()}
	m := c.fleetNow()
	if m != nil {
		v.At = m.At
	}
	read := v.State == StateOK && m != nil
	switch measure {
	case "cluster_issues":
		if read {
			v.Parts = map[string]float64{"severe": float64(m.Counts.Severe), "warn": float64(m.Counts.Warn), "info": float64(m.Counts.Info),
				"upcoming": float64(m.Counts.Upcoming)}
			v.Value = float64(m.Counts.Attention())
		}
	case "cluster_partitions":
		if read {
			t := m.Totals
			v.Parts = map[string]float64{"offline": float64(t.Offline), "under_replicated": float64(t.UnderReplicated),
				"under_min_isr": float64(t.UnderMinISR), "total": float64(t.Partitions)}
			v.Value = float64(t.Offline + t.UnderReplicated)
		}
	case "cluster_alerts":
		items, err := h.s.Store().Alerts(ctx, c.Cfg.ID)
		if err != nil {
			return v, err
		}
		// An alert is open when it has lasted: its episode is open (summarizeNow reads the same).
		eps, err := h.s.Store().OpenEpisodes(ctx, []string{c.Cfg.ID})
		if err != nil {
			return v, err
		}
		lasted := make(map[string]bool, len(eps))
		for _, e := range eps {
			lasted[e.Alert] = true
		}
		v.Parts = map[string]float64{}
		for _, a := range items {
			if a.Gone == 0 && lasted[a.ID] {
				v.Parts[a.Severity]++
				v.Value++
			}
		}
		if len(v.Parts) == 0 {
			v.Parts = nil
		}
	case "cluster_lag":
		if read && c.coll != nil {
			if snap := c.coll.Latest(); snap.Topology != nil {
				lag, _ := dashboard.MeasureByName("group_lag")
				vals, err := h.currentValues(ctx, c, lag, snap.Topology.GroupNames())
				if err != nil {
					return v, err
				}
				for _, x := range vals {
					v.Value += x
				}
			}
		}
	default:
		return v, fmt.Errorf("clusters: %q is not a measure of a cluster", measure)
	}
	return v, nil
}

// clusterRow is the line of a cluster in a block cluster_state: the list item of the home screen, and the problems and
// the topology of its block. Inaccessible says, alone, that the caller may not see the cluster (or that it is gone):
// then no other field is set, no id, no name, no value.
type clusterRow struct {
	Inaccessible bool           `json:"inaccessible,omitempty"`
	Item         *fleetItem     `json:"item,omitempty"`
	Lines        []FleetIssue   `json:"lines,omitempty"`
	Topology     *FleetTopology `json:"topology,omitempty"`
	// DiskTarget is the objective of filling of the disks of the cluster, in percent (as in the list of the clusters).
	DiskTarget int `json:"disk_target,omitempty"`
}

// inaccessibleRow is the line of a cluster that the caller does not see.
var inaccessibleRow = clusterRow{Inaccessible: true}

// MarshalJSON keeps lines an array (never null) on a visible cluster.
func (r clusterRow) MarshalJSON() ([]byte, error) {
	if r.Inaccessible {
		return []byte(`{"inaccessible":true}`), nil
	}
	lines := r.Lines
	if lines == nil {
		lines = []FleetIssue{}
	}
	return json.Marshal(struct {
		Item       *fleetItem     `json:"item"`
		Lines      []FleetIssue   `json:"lines"`
		Topology   *FleetTopology `json:"topology,omitempty"`
		DiskTarget int            `json:"disk_target,omitempty"`
	}{r.Item, lines, r.Topology, r.DiskTarget})
}

// stateRow is the line of a visible cluster: what the home screen knows of it, read in the collection only.
func stateRow(ctx context.Context, c *Cluster, role auth.Role) clusterRow {
	it := entryOf(c, role).item
	b := c.blockOf(ctx, role == auth.RoleOperator)
	return clusterRow{Item: &it, Lines: b.Lines, Topology: b.Topology, DiskTarget: c.DiskTarget()}
}
