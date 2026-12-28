package diag

import (
	"cmp"
	"slices"

	"koncierge/internal/source"
)

// The topology of the consumers: where the members run (a machine is an address of a client, grouped by subnet as the racks of the
// clients) and who coordinates their groups (the brokers). Pure: what the caller knows of a group beyond the reading (its lag, its
// class, its delay) comes in as functions.

// SharedHostMembers is the number of members from which an address is said to be shared (a NAT, a network of pods): one machine does
// not run so many consumers.
const SharedHostMembers = 20

// TopoInput is what the topology of the consumers reads.
type TopoInput struct {
	Topology *source.Topology
	// Groups are those that the filters kept.
	Groups []*source.Group
	// Lag is the lag of a group on a partition (as the home gives it), Rate the messages per second written to a partition.
	Lag  func(group, topic string, p int32) (int64, bool)
	Rate func(topic string, p int32) (float64, bool)
	// Read is the messages per second a group reads of a partition (what it commits).
	Read func(group, topic string, p int32) (float64, bool)
	// Class is the class of the lag of a group ("" when it has none), DelayMs the delay in milliseconds of a group on a partition (0
	// when nothing waits, not ok when it is not dated; nil at a date), Leader the member id of its leader ("" when it is not known).
	Class   func(group string) string
	DelayMs func(group, topic string, p int32) (int64, bool)
	Leader  func(group string) string
	// Stale are the brokers that the collection set aside; Offsets is the reading of the offsets, for the groups that read here.
	Stale   map[int32]source.Stale
	Offsets *source.OffsetsSample
}

// RootCount is a root of client.id and how many members have it.
type RootCount struct {
	Root    string `json:"root"`
	Members int    `json:"members"`
}

// HostRow is a machine: an address that members run on.
type HostRow struct {
	Host    string `json:"host"`
	Net     string `json:"net,omitempty"` // "" when not an IP address
	Members int    `json:"members"`
	Groups  int    `json:"groups"`
	Topics  int    `json:"topics"`
	// Lag is the sum of the lags of the partitions its members hold, LagKnown false when one is not known.
	Lag      int64 `json:"lag"`
	LagKnown bool  `json:"lag_known"`
	// DelayHiMs is the longest delay of the partitions its members hold, DelayKnown false when none is known.
	DelayHiMs  int64 `json:"delay_hi_ms,omitempty"`
	DelayKnown bool  `json:"delay_known,omitempty"`
	// ReadRate is the messages per second its members read of the partitions they hold, ProducedRate the messages per second
	// written to them; RateKnown false when one of either is not known.
	ReadRate     float64 `json:"read_rate"`
	ProducedRate float64 `json:"produced_rate"`
	RateKnown    bool    `json:"rate_known"`
	// Leaders counts the groups whose leader runs here; IdleMembers the members with no partition.
	Leaders     int            `json:"leaders"`
	IdleMembers int            `json:"idle_members"`
	States      map[string]int `json:"states"`
	Classes     map[string]int `json:"classes"`
	ClientRoots []RootCount    `json:"client_roots"`
	// Seen is what the follow of the addresses says of this one; nil when it says nothing.
	Seen *HostSeen `json:"seen,omitempty"`
	// Late is true when a partition its members hold has waited LateDelayMs or more, false when none has; absent when the
	// delays are not known (at a date). A machine that is not late is one where nothing waits.
	Late *bool `json:"late,omitempty"`
}

// LateDelayMs is the age of the oldest unread message from which a partition, and what holds it, is late.
const LateDelayMs = DelayWarn * 1000

// HostSeen: NewSince is the first sight of an address told new in the last 24 h.
type HostSeen struct {
	NewSince int64 `json:"new_since,omitempty"`
}

// NetRow is a subnet.
type NetRow struct {
	Net     string         `json:"net"` // "" for the addresses that are not IP addresses
	Hosts   int            `json:"hosts"`
	Members int            `json:"members"`
	Groups  int            `json:"groups"`
	Classes map[string]int `json:"classes"`
	// Late is true when one of its machines is late (see HostRow), false when none is; absent at a date.
	Late *bool `json:"late,omitempty"`
}

// MachineTopology is the machines side.
type MachineTopology struct {
	Nets  []NetRow  `json:"nets"`
	Hosts []HostRow `json:"hosts"`
	// HostsTotal is the number of machines, before any limit.
	HostsTotal int `json:"hosts_total"`
	// NoMemberGroups are the groups kept that have no member, Undescribed those whose members are unknown (the description failed).
	NoMemberGroups int `json:"no_member_groups"`
	Undescribed    int `json:"undescribed"`
	// SharedHosts counts the addresses with SharedHostMembers members or more.
	SharedHosts int `json:"shared_hosts"`
}

// MachineTopologyOf groups the members of the groups by address, and the addresses by subnet (groupBy: NetBy24, NetBy16, NetNone).
// The hosts are in no order.
func MachineTopologyOf(in TopoInput, groupBy int) MachineTopology {
	type acc struct {
		row    HostRow
		groups map[string]bool
		topics map[string]bool
		roots  map[string]int
		state  map[string]bool // groups counted in States, once each
		leader map[string]bool
		late   map[string]string // the groups counted in Classes, with their class
		waits  bool              // a partition held has waited LateDelayMs or more
	}
	hosts := map[string]*acc{}
	out := MachineTopology{}
	for _, g := range in.Groups {
		if g.Undescribed {
			out.Undescribed++
			continue
		}
		if len(g.Members) == 0 {
			out.NoMemberGroups++
			continue
		}
		leader := ""
		if in.Leader != nil {
			leader = in.Leader(g.Name)
		}
		class := ""
		if in.Class != nil {
			class = in.Class(g.Name)
		}
		// A group is counted late only where it holds a late partition: from the delay that makes a group late, or any partition
		// that waits when its own worst delay is under it (the class then comes from something else than the delay).
		lateFrom := int64(0)
		if class != "" && in.DelayMs != nil && worstDelayMs(g, in.DelayMs) >= DelayWarn*1000 {
			lateFrom = DelayWarn * 1000
		}
		for _, m := range g.Members {
			host := CleanHost(m.ClientHost)
			a := hosts[host]
			if a == nil {
				a = &acc{row: HostRow{Host: host, LagKnown: true, RateKnown: true, States: map[string]int{}, Classes: map[string]int{}},
					groups: map[string]bool{}, topics: map[string]bool{}, roots: map[string]int{}, state: map[string]bool{}, leader: map[string]bool{}, late: map[string]string{}}
				if n, ok := NetOf(host, groupBy); ok {
					a.row.Net = n
				}
				hosts[host] = a
			}
			a.row.Members++
			a.roots[ClientRoot(m.ClientID)]++
			if !a.groups[g.Name] {
				a.groups[g.Name] = true
				a.row.States[g.State]++
			}
			if leader != "" && m.ID == leader && !a.leader[g.Name] {
				a.leader[g.Name] = true
				a.row.Leaders++
			}
			held := 0
			late := in.DelayMs == nil // at a date, nothing says which partitions are late
			for topic, ps := range m.Assigned {
				a.topics[topic] = true
				for _, p := range ps {
					held++
					lag, lagKnown := int64(0), false
					if in.Lag != nil {
						if lag, lagKnown = in.Lag(g.Name, topic, p); lagKnown {
							a.row.Lag += max(lag, 0)
						} else {
							a.row.LagKnown = false
						}
					}
					if in.DelayMs != nil {
						d, dated := in.DelayMs(g.Name, topic, p)
						if dated {
							a.row.DelayHiMs, a.row.DelayKnown = max(a.row.DelayHiMs, d), true
							// A share group is left out, as it is on the board of the groups: several members read one partition.
							a.waits = a.waits || d >= LateDelayMs && g.Type != "share"
						}
						late = late || !lagKnown || lag > 0 && (!dated || d >= lateFrom)
					}
					if in.Read != nil {
						if r, ok := in.Read(g.Name, topic, p); ok {
							a.row.ReadRate += r
						} else {
							a.row.RateKnown = false
						}
					}
					if in.Rate != nil {
						if r, ok := in.Rate(topic, p); ok {
							a.row.ProducedRate += r
						} else {
							a.row.RateKnown = false
						}
					}
				}
			}
			if held == 0 {
				a.row.IdleMembers++
			}
			if late && class != "" && a.late[g.Name] == "" {
				a.late[g.Name] = class
				a.row.Classes[class]++
			}
		}
	}
	nets := map[string]*NetRow{}
	netGroups := map[string]map[string]bool{}
	netClasses := map[string]map[string]map[string]bool{} // net, class, groups
	netWaits := map[string]bool{}
	for _, a := range hosts {
		if in.DelayMs != nil {
			late := a.waits
			a.row.Late = &late
		}
		a.row.Groups, a.row.Topics = len(a.groups), len(a.topics)
		for root, n := range a.roots {
			a.row.ClientRoots = append(a.row.ClientRoots, RootCount{Root: root, Members: n})
		}
		slices.SortFunc(a.row.ClientRoots, func(x, y RootCount) int {
			return cmp.Or(cmp.Compare(y.Members, x.Members), cmp.Compare(x.Root, y.Root))
		})
		a.row.ClientRoots = a.row.ClientRoots[:min(len(a.row.ClientRoots), 3)]
		if a.row.Members >= SharedHostMembers {
			out.SharedHosts++
		}
		out.Hosts = append(out.Hosts, a.row)
		n := nets[a.row.Net]
		if n == nil {
			n = &NetRow{Net: a.row.Net, Classes: map[string]int{}}
			nets[a.row.Net], netGroups[a.row.Net], netClasses[a.row.Net] = n, map[string]bool{}, map[string]map[string]bool{}
		}
		n.Hosts++
		netWaits[a.row.Net] = netWaits[a.row.Net] || a.waits
		n.Members += a.row.Members
		for g := range a.groups {
			netGroups[a.row.Net][g] = true
		}
		for g, c := range a.late {
			if netClasses[a.row.Net][c] == nil {
				netClasses[a.row.Net][c] = map[string]bool{}
			}
			netClasses[a.row.Net][c][g] = true
		}
	}
	for k, n := range nets {
		n.Groups = len(netGroups[k])
		if in.DelayMs != nil {
			late := netWaits[k]
			n.Late = &late
		}
		for c, groups := range netClasses[k] {
			n.Classes[c] = len(groups)
		}
		out.Nets = append(out.Nets, *n)
	}
	out.HostsTotal = len(out.Hosts)
	slices.SortFunc(out.Hosts, func(a, b HostRow) int { return cmp.Compare(a.Host, b.Host) })
	slices.SortFunc(out.Nets, func(a, b NetRow) int { // the addresses that are no IP last
		if (a.Net == "") != (b.Net == "") {
			if a.Net == "" {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.Net, b.Net)
	})
	return out
}

// worstDelayMs is the longest delay of the partitions the members of a group hold.
func worstDelayMs(g *source.Group, delay func(group, topic string, p int32) (int64, bool)) int64 {
	worst := int64(0)
	for _, m := range g.Members {
		for topic, ps := range m.Assigned {
			for _, p := range ps {
				if d, ok := delay(g.Name, topic, p); ok {
					worst = max(worst, d)
				}
			}
		}
	}
	return worst
}

// ExposedRow is what reads through a broker: the groups with a position on a partition it leads.
type ExposedRow struct {
	Groups   int            `json:"groups"`
	Lag      int64          `json:"lag"`
	LagKnown bool           `json:"lag_known"`
	Classes  map[string]int `json:"classes"`
	States   map[string]int `json:"states"`
}

// BrokerRow is a broker seen as a coordinator.
type BrokerRow struct {
	ID   int32  `json:"id"`
	Rack string `json:"rack"`
	Host string `json:"host"`
	// Unreachable: the collection set the broker aside, so what it coordinates is the last it gave.
	Unreachable bool `json:"unreachable,omitempty"`
	Coordinated int  `json:"coordinated"`
	// OffsetsPartitions counts the partitions of __consumer_offsets it leads: the validations of the groups it coordinates reach it.
	OffsetsPartitions  int            `json:"offsets_partitions"`
	CoordinatedStates  map[string]int `json:"coordinated_states"`
	CoordinatedClasses map[string]int `json:"coordinated_classes"`
	// CoordinatedGroups are the names of the groups it coordinates, for the routes that rank them.
	CoordinatedGroups []string   `json:"-"`
	Exposed           ExposedRow `json:"exposed"`
	// ExposedTop are the groups that read the partitions it leads with the most lag, ExposedTopMax at most (the route words them).
	ExposedTop []BrokerGroup `json:"-"`
}

// ExposedTopMax is how many exposed groups a broker names.
const ExposedTopMax = 10

// BrokerTopology is the brokers side.
type BrokerTopology struct {
	Brokers []BrokerRow `json:"brokers"`
	// OffsetsPartitionsTotal is the number of partitions of __consumer_offsets.
	OffsetsPartitionsTotal int `json:"offsets_partitions_total"`
	// NoCoordinator counts the groups kept whose coordinator is not a broker of the reading: they are shown nowhere else.
	NoCoordinator int `json:"no_coordinator"`
}

// BrokerTopologyOf says, for each broker of the reading, the groups it coordinates and the ones that read through it. The brokers are
// in the order of their identifiers.
func BrokerTopologyOf(in TopoInput) BrokerTopology {
	t := in.Topology
	out := BrokerTopology{}
	if t == nil {
		return out
	}
	rows := map[int32]*BrokerRow{}
	for _, b := range t.Brokers {
		_, stale := in.Stale[b.ID]
		rows[b.ID] = &BrokerRow{ID: b.ID, Rack: b.Rack, Host: b.Host, Unreachable: stale,
			CoordinatedStates: map[string]int{}, CoordinatedClasses: map[string]int{},
			Exposed: ExposedRow{LagKnown: true, Classes: map[string]int{}, States: map[string]int{}}}
	}
	for i := range t.Topics {
		if tp := &t.Topics[i]; tp.Name == "__consumer_offsets" {
			out.OffsetsPartitionsTotal = len(tp.Partitions)
			for _, p := range tp.Partitions {
				if r := rows[p.Leader]; r != nil {
					r.OffsetsPartitions++
				}
			}
		}
	}
	kept := map[string]*source.Group{}
	for _, g := range in.Groups {
		kept[g.Name] = g
		r := rows[g.Coordinator]
		if r == nil {
			out.NoCoordinator++
			continue
		}
		r.Coordinated++
		r.CoordinatedGroups = append(r.CoordinatedGroups, g.Name)
		r.CoordinatedStates[g.State]++
		if in.Class != nil {
			if c := in.Class(g.Name); c != "" {
				r.CoordinatedClasses[c]++
			}
		}
	}
	lag := in.Lag
	if lag == nil {
		lag = func(string, string, int32) (int64, bool) { return 0, false }
	}
	for id, list := range BrokerGroups(t, in.Offsets, lag) {
		r := rows[id]
		if r == nil {
			continue
		}
		for _, bg := range list {
			g := kept[bg.Group]
			if g == nil || bg.Partitions == 0 {
				continue
			}
			if len(r.ExposedTop) < ExposedTopMax {
				r.ExposedTop = append(r.ExposedTop, bg)
			}
			r.Exposed.Groups++
			r.Exposed.Lag += bg.Lag
			r.Exposed.LagKnown = r.Exposed.LagKnown && bg.LagKnown
			r.Exposed.States[g.State]++
			if in.Class != nil {
				if c := in.Class(g.Name); c != "" {
					r.Exposed.Classes[c]++
				}
			}
		}
	}
	for _, id := range slices.Sorted(mapKeys(rows)) {
		slices.Sort(rows[id].CoordinatedGroups)
		out.Brokers = append(out.Brokers, *rows[id])
	}
	return out
}

func mapKeys[K cmp.Ordered, V any](m map[K]V) func(yield func(K) bool) {
	return func(yield func(K) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// CoordinatorUnreachable says that the coordinator of a group cannot be reached: its identifier is no broker of the reading, or the
// collection set that broker aside.
func CoordinatorUnreachable(t *source.Topology, stale map[int32]source.Stale, coordinator int32) bool {
	if t == nil || t.Broker(coordinator) == nil {
		return true
	}
	_, aside := stale[coordinator]
	return aside
}
