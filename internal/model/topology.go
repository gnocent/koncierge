// Package model holds the types shared by the collector, the store, the
// diagnostics and the API: brokers grouped by rack and host, topics,
// partitions and consumer groups.
package model

import (
	"regexp"
	"sort"
	"strconv"

	"koncierge/internal/config"
)

// Broker is one Kafka node. Host and Port are the advertised listener;
// Machine is the physical host the broker runs on (several brokers may share
// one), derived by GroupBrokers; Rack is its broker.rack, the failure domain
// above the machine, whatever it stands for: an availability zone, a
// datacenter or a physical rack. The KRaft quorum (voters, leader) is not
// here: Metadata only names a forwarding broker as "controller", the real
// quorum comes with the topology collection.
type Broker struct {
	ID      int32  `json:"id"`
	Host    string `json:"host"`
	Port    int32  `json:"port"`
	Rack    string `json:"rack"`
	Machine string `json:"machine"`
	// StaleSince and ValuesAt are set while the collection sets the broker aside because it said
	// nothing within the delay of a step (ms): the cycle that began its silence, and the last
	// topology cycle that did not set it aside, which is the date of the values shown for it. Both are
	// absent for a broker that answers, and for a past date.
	StaleSince int64 `json:"stale_since,omitempty"`
	ValuesAt   int64 `json:"values_at,omitempty"`
}

// Machine is a physical host and its brokers.
type Machine struct {
	Name    string   `json:"name"`
	Brokers []Broker `json:"brokers"`
}

// Rack is a broker.rack and its machines.
type Rack struct {
	Name     string    `json:"name"`
	Machines []Machine `json:"machines"`
}

// Layout is the physical arrangement of a cluster's brokers.
type Layout struct {
	ClusterID string   `json:"cluster_id"`
	Brokers   []Broker `json:"brokers"`
	Racks     []Rack   `json:"racks"`
}

// MachineOf derives the physical host of a broker: the configured map wins,
// then the pattern applied to the advertised host (named group host, or the
// first group), else the advertised host itself. An empty result falls back
// to the broker ID so that a broker never vanishes from the map.
func MachineOf(b Broker, hosts config.Hosts, pattern *regexp.Regexp) string {
	if m, ok := hosts.Map[b.ID]; ok && m != "" {
		return m
	}
	name := b.Host
	if pattern != nil {
		if sub := pattern.FindStringSubmatch(b.Host); sub != nil {
			if i := pattern.SubexpIndex("host"); i > 0 && sub[i] != "" {
				name = sub[i]
			} else if len(sub) > 1 && sub[1] != "" {
				name = sub[1]
			}
		}
	}
	if name == "" {
		name = "broker-" + strconv.Itoa(int(b.ID))
	}
	return name
}

// GroupBrokers fills Machine on every broker and arranges them by
// rack then machine, each level sorted by name and brokers by ID. Brokers
// without a rack share the rack named "".
func GroupBrokers(brokers []Broker, hosts config.Hosts) ([]Broker, []Rack) {
	var pattern *regexp.Regexp
	if hosts.Pattern != "" {
		pattern, _ = regexp.Compile(hosts.Pattern)
	}
	out := make([]Broker, len(brokers))
	copy(out, brokers)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	racks := map[string]map[string][]Broker{}
	for i := range out {
		out[i].Machine = MachineOf(out[i], hosts, pattern)
		m := racks[out[i].Rack]
		if m == nil {
			m = map[string][]Broker{}
			racks[out[i].Rack] = m
		}
		m[out[i].Machine] = append(m[out[i].Machine], out[i])
	}
	var result []Rack
	for name, machines := range racks {
		rack := Rack{Name: name}
		for mname, bs := range machines {
			rack.Machines = append(rack.Machines, Machine{Name: mname, Brokers: bs})
		}
		sort.Slice(rack.Machines, func(i, j int) bool { return rack.Machines[i].Name < rack.Machines[j].Name })
		result = append(result, rack)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return out, result
}
