package clusters

import (
	"fmt"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/placement"
)

// DiskPercent is the share used of the fullest log directory of a broker, at the date of the reading.
type DiskPercent struct {
	Broker  int32 `json:"broker"`
	Percent int   `json:"percent"`
	At      int64 `json:"at"`
}

// diskPercents reads the last topology that the collection holds: nothing is asked of the cluster. nil before a first
// reading.
func (c *Cluster) diskPercents() []DiskPercent {
	if c.coll == nil {
		return nil
	}
	topo := c.coll.Latest().Topology
	if topo == nil {
		return nil
	}
	by := map[int32]float64{}
	for _, d := range topo.LogDirs {
		if d.Total <= 0 || d.Usable < 0 {
			continue
		}
		by[d.Broker] = max(by[d.Broker], float64(d.Total-d.Usable)/float64(d.Total))
	}
	out := make([]DiskPercent, 0, len(by))
	warn := diag.DiskFullWarn
	if t := c.DiskTarget(); t > 0 {
		warn = float64(t) / 100
	}
	for id, p := range by {
		out = append(out, DiskPercent{Broker: id, Percent: diag.Percent(p, warn, diag.DiskFullSevere), At: topo.At})
	}
	slices.SortFunc(out, func(a, b DiskPercent) int { return int(a.Broker) - int(b.Broker) })
	return out
}

// diskOverTarget warns of the brokers that a plan leaves over the objective of filling of the cluster, below the limit
// that blocks it (placement.DiskLimit, disk_would_fill): a broker that receives copies and ends at or over target percent.
func diskOverTarget(view placementView, target int) []note {
	var out []note
	for _, b := range view.Brokers {
		if b.In > 0 && b.DiskPercent >= target && b.DiskPercent <= placement.DiskLimit {
			out = append(out, note{Code: "disk_over_target", Detail: fmt.Sprintf("%d:%d:%d", b.ID, b.DiskPercent, target)})
		}
	}
	return out
}

// readAt is the date (ms) of the last reading of the cluster: that of its last topology, 0 before a first one.
func (c *Cluster) readAt() int64 {
	if c.coll == nil {
		return 0
	}
	if topo := c.coll.Latest().Topology; topo != nil {
		return topo.At
	}
	return 0
}
