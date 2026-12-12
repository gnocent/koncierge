package diag

import (
	"cmp"
	"maps"
	"slices"

	"koncierge/internal/source"
)

// Roles of a replica on a broker.
const (
	RoleLeader   = "leader"
	RoleFollower = "follower"
	RoleOutOfISR = "out_of_isr"
	// RoleAdding is a replica on its way: a reassignment brings it, it has not
	// joined the ISR yet. It is not late, it has not arrived.
	RoleAdding = "adding"
)

// Replica is one replica held by a broker.
type Replica struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Role      string `json:"role"`
	// Moving marks a replica being added or removed by a reassignment.
	Moving bool  `json:"moving,omitempty"`
	Size   int64 `json:"size,omitempty"`
	// Family is the family of its topic, by which a full broker is drawn.
	Family string `json:"family,omitempty"`
	// Rate is the messages per second written to the partition (live only; absent before two readings of the offsets).
	Rate *float64 `json:"rate,omitempty"`
}

// muteIssues gives one warning for each broker that the collection set aside and that is still
// in the metadata, since the date its silence began: its figures are the last it gave, and the
// alert ends when it answers again. A broker gone from the metadata is broker_lost, whose
// meaning this does not change.
func muteIssues(in Input, l *layout) []Issue {
	var out []Issue
	for _, id := range slices.Sorted(maps.Keys(in.Stale)) {
		if p := l.brokers[id]; p == nil || p.lost {
			continue
		}
		subject := strconvID(id)
		out = append(out, Issue{ID: KindBrokerMute + ":" + subject, Kind: KindBrokerMute, Severity: Warn, Subject: subject,
			Focus: Focus{Brokers: []int32{id}}, Counts: Counts{Brokers: 1}, Items: []Item{{Name: subject}}, Total: 1, Since: in.Stale[id].Since, ValuesAt: in.Stale[id].ValuesAt})
	}
	return out
}

// BrokerView is one broker with what it holds, for the zoom.
type BrokerView struct {
	MapBroker
	Rack    string            `json:"rack"`
	Machine string            `json:"machine"`
	Config  map[string]string `json:"config,omitempty"`
	LogDirs []BrokerLogDir    `json:"log_dirs"`
	// Identity is who the broker is on the network: its announced addresses and what sets it apart from its peers.
	Identity *Identity `json:"identity,omitempty"`
	// Items lists the replicas; Replicas is their number.
	Items []Replica `json:"items"`
}

// BrokerLogDir is a log directory of a broker with what it holds (live only: the sizes name their directory only in the last reading).
// Replicas, Led and Bytes are nil when the sizes of the replicas were not read, never 0.
type BrokerLogDir struct {
	source.LogDir
	Replicas *int   `json:"replicas,omitempty"`
	Led      *int   `json:"led,omitempty"`
	Bytes    *int64 `json:"bytes,omitempty"`
	// SameDisk: another directory of the broker is, by its figures, on the same disk (SameDisk).
	SameDisk bool `json:"same_disk,omitempty"`
}

// BrokerLogDirs gives the directories of a broker with their content. A directory that holds nothing says 0 when the sizes are read.
func BrokerLogDirs(t *source.Topology, id int32) []BrokerLogDir {
	var out []BrokerLogDir
	for _, d := range t.LogDirs {
		if d.Broker == id {
			out = append(out, BrokerLogDir{LogDir: d})
		}
	}
	// With several directories the content needs the directory of the replicas, which the history does not keep: none named, none told.
	named := false
	for _, s := range t.ReplicaSizes {
		named = named || (s.Broker == id && s.Dir != "")
	}
	if len(t.ReplicaSizes) == 0 || (len(out) > 1 && !named) {
		return out
	}
	for _, c := range LogDirContent(t, id) {
		for i := range out {
			// A directory whose reading was refused, or that is offline with no size kept, says nothing: nil, never 0.
			if out[i].Dir == c.Dir && out[i].Err == "" && !(out[i].Offline && c.Replicas == 0) {
				n, led, bytes := c.Replicas, c.Led, c.Bytes
				out[i].Replicas, out[i].Led, out[i].Bytes, out[i].SameDisk = &n, &led, &bytes, c.SameDisk
			}
		}
	}
	return out
}

// BrokerDetail lists the replicas of a broker, sorted by topic then
// partition. The bool is false when the broker does not exist.
func BrokerDetail(in Input, id int32) (BrokerView, bool) {
	m := BuildMap(in)
	var out BrokerView
	found := false
	for _, rack := range m.Racks {
		for _, mach := range rack.Machines {
			for _, b := range mach.Brokers {
				if b.ID == id {
					out.MapBroker, out.Rack, out.Machine, found = b, rack.Name, mach.Name, true
				}
			}
		}
	}
	if !found {
		return out, false
	}
	t := in.Topology
	if b := t.Broker(id); b != nil {
		out.Config = b.Config
		if ident, ok := Identities(t)[id]; ok {
			out.Identity = &ident
		}
	}
	out.LogDirs = BrokerLogDirs(t, id)
	sizes := map[string]int64{}
	for _, s := range t.ReplicaSizes {
		if s.Broker == id {
			sizes[source.PartitionKey(s.Topic, s.Partition)] = s.Size
		}
	}
	out.Items = make([]Replica, 0, out.Replicas)
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if !slices.Contains(p.Replicas, id) {
				continue
			}
			r := Replica{Topic: tp.Name, Partition: p.ID, Role: RoleOutOfISR, Size: sizes[source.PartitionKey(tp.Name, p.ID)]}
			switch {
			case p.Leader == id:
				r.Role = RoleLeader
			case slices.Contains(p.ISR, id):
				r.Role = RoleFollower
			case slices.Contains(p.Adding, id):
				r.Role = RoleAdding
			}
			r.Moving = slices.Contains(p.Adding, id) || slices.Contains(p.Removing, id)
			out.Items = append(out.Items, r)
		}
	}
	slices.SortFunc(out.Items, func(a, b Replica) int {
		return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	return out, true
}
