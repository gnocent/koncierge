package clusters

import "koncierge/internal/config"

// SetPartitioning gives every cluster alerts.partitioning: the thresholds of the verdicts on the number of partitions.
// Without it the defaults hold.
func (r *Registry) SetPartitioning(p config.Partitioning) {
	for _, c := range r.list {
		c.partCfg.Store(&p)
	}
}

// partitioningCfg is the setting in force.
func (c *Cluster) partitioningCfg() config.Partitioning {
	if p := c.partCfg.Load(); p != nil {
		return *p
	}
	return config.Partitioning{}
}
