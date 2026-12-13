package clusters

import (
	"context"

	"koncierge/internal/model"
)

// FleetBroker is a broker of the miniature of the home screen. Disk is the share used (0-100) of its fullest log
// directory when the last reading gives it, as DiskPercents does; absent otherwise.
type FleetBroker struct {
	ID     int32 `json:"id"`
	Online bool  `json:"online"`
	Disk   *int  `json:"disk,omitempty"`
}

// FleetHost is a machine (as the physical view groups them) and the brokers that run on it.
type FleetHost struct {
	Name    string        `json:"name"`
	Brokers []FleetBroker `json:"brokers"`
}

// FleetRack is a rack, or the one nameless rack of a cluster that declares none.
type FleetRack struct {
	Name  string      `json:"name"`
	Hosts []FleetHost `json:"hosts"`
}

// FleetTopology is the racks, hosts and brokers of a cluster, from the last reading in memory.
type FleetTopology struct {
	Racks []FleetRack `json:"racks"`
}

// topologyOf draws the miniature from the snapshot of the collection: nothing is asked of the cluster but the memory
// of the brokers seen (the ones that Kafka stopped listing come back offline, in their rack and on their machine, as
// the physical view draws them). A broker is online unless the collection set it aside (it is silent) or it is gone.
// The hosts are the machines (hosts of the configuration), not the advertised addresses. nil before a first reading.
func (c *Cluster) topologyOf() *FleetTopology { return c.topologyWith(context.Background()) }

func (c *Cluster) topologyWith(ctx context.Context) *FleetTopology {
	if c.coll == nil {
		return nil
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return nil
	}
	disk := map[int32]int{}
	for _, d := range c.diskPercents() {
		disk[d.Broker] = d.Percent
	}
	brokers := make([]model.Broker, 0, len(snap.Topology.Brokers))
	present, offline := map[int32]bool{}, map[int32]bool{}
	for _, b := range snap.Topology.Brokers {
		present[b.ID] = true
		if _, silent := snap.Stale[b.ID]; silent {
			offline[b.ID] = true
		}
		brokers = append(brokers, model.Broker{ID: b.ID, Host: b.Host, Port: b.Port, Rack: b.Rack})
	}
	if c.hist != nil {
		if known, err := c.hist.KnownBrokers(ctx, snap.Topology.At); err == nil {
			for id, b := range known {
				if !present[id] {
					offline[id] = true
					brokers = append(brokers, model.Broker{ID: id, Host: b.Host, Port: b.Port, Rack: b.Rack})
				}
			}
		}
	}
	_, racks := model.GroupBrokers(brokers, c.Cfg.Hosts)
	out := &FleetTopology{Racks: []FleetRack{}}
	for _, r := range racks {
		fr := FleetRack{Name: r.Name, Hosts: []FleetHost{}}
		for _, m := range r.Machines {
			fh := FleetHost{Name: m.Name}
			for _, b := range m.Brokers {
				fb := FleetBroker{ID: b.ID, Online: !offline[b.ID]}
				if p, ok := disk[b.ID]; ok {
					fb.Disk = &p
				}
				fh.Brokers = append(fh.Brokers, fb)
			}
			fr.Hosts = append(fr.Hosts, fh)
		}
		out.Racks = append(out.Racks, fr)
	}
	return out
}
