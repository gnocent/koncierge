package clusters

import (
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// withProduced gives each position the rate at which its partition is written (live, measured); a view at a date has none.
func withProduced(positions []positionOut, rate func(topic string, p int32) (float64, bool)) {
	for i := range positions {
		if r, ok := rate(positions[i].Topic, positions[i].Partition); ok {
			positions[i].Produced = &r
		}
	}
}

// concentrationOf says where the lag of a group sits, on all its positions (never the page served). The positions already carry
// their leader (withLeaders) and, live, the rate written (withProduced); the machine and the rack of a position are those of the
// member that holds the partition, the rack of the leader is the one of the topology.
func concentrationOf(g *source.Group, t *source.Topology, positions []positionOut) *diag.Concentration {
	// A share group has no commit, hence no lag per partition to place: no axes.
	if len(positions) == 0 || g.Type == "share" {
		return nil
	}
	members := map[string]source.Member{}
	clientIDs := map[string]int{}
	for _, m := range g.Members {
		members[m.ID] = m
		clientIDs[m.ClientID]++
	}
	racks := map[int32]string{}
	if t != nil {
		for _, b := range t.Brokers {
			racks[b.ID] = b.Rack
		}
	}
	parts := make([]diag.ConcentrationPart, len(positions))
	known := false
	for i, po := range positions {
		// The member of the axis is named by its client_id, or by the id of the member when it has none or shares it with another
		// member (instances of one application often share a client.id): two members never merge into one value. "" when the
		// partition has none.
		p := diag.ConcentrationPart{Topic: po.Topic, Partition: int(po.Partition), Member: po.Member, Broker: -1, Behind: po.Behind}
		if m, ok := members[po.Member]; ok && po.Member != "" {
			p.Host, p.ClientRack = m.ClientHost, m.Rack
			if m.ClientID != "" && clientIDs[m.ClientID] == 1 {
				p.Member = m.ClientID
			}
		}
		if po.Leader != nil {
			p.Broker, p.BrokerRack = int(*po.Leader), racks[*po.Leader]
		}
		if po.Lag != nil {
			p.Lag = *po.Lag
		}
		if po.Produced != nil {
			p.Produced, known = *po.Produced, true
		}
		// At a date, a speed that is missing was not measured: the axes leave it out rather than say 0.
		p.NoProduced, p.NoRead = po.past && po.Produced == nil, po.past && po.Rate == nil
		if po.Rate != nil {
			p.Read = *po.Rate
		}
		parts[i] = p
	}
	c := diag.Concentrate(parts, known)
	return &c
}
