// Package diag turns a reading of a cluster into what the home screen
// shows: where the replicas are (the map), what is wrong, grouped by cause
// (the issues), and what the loss of a rack, a machine or a broker
// would do (the exposure). It is pure: the same reading gives the same
// answer, live or at a date.
package diag

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// Scopes of a failure domain.
const (
	ScopeBroker  = "broker"
	ScopeMachine = "machine"
	ScopeRack    = "rack"
)

// Input is one reading with what the diagnosis needs around it.
type Input struct {
	Topology *source.Topology
	// Known is every broker ever seen, the gone ones included.
	Known map[int32]source.Broker
	Hosts config.Hosts
	// KeepObjects asks the problems to keep the names of all their objects (Issue.Objects), not the first maxItems:
	// Issues sets it when a root problem is there, for the correlation of the alerts; it is not read from outside.
	KeepObjects bool
	// Lags is the position of the groups by topic; nil when unknown.
	Lags []GroupLag
	// Rates is what each topic produces, in msg/s; nil when unknown.
	Rates map[string]float64
	// RateUnknown names the topics whose Rates entry is a 0 that means "not measured yet" (fewer than two readings, or
	// the topic was created again inside the window), not a topic that nothing is written to. Their bytes per second
	// are not known.
	RateUnknown map[string]bool
	// Means is the mean size of a message of each topic, in bytes; a topic whose size is not known or does not
	// follow its messages (a compacted one) is left out. nil when no reading of the offsets gives it (a date in
	// the past): no bytes per second is then given.
	Means map[string]int64
	// Ends gives the end offset of each topic; nil when unknown (a date in
	// the past): a topic is then not judged on being empty.
	Ends map[string]int64
	// Teams, when given, has each issue name the teams that own one of its objects
	// (Issue.Teams), before the cut of its list: for the alerts.
	Teams *model.Teams
	// DiskFills are the disks of the brokers that the trend of the last days fills, with their
	// date (saturation.go), and SaturationDays the delay under which one is a problem; 0: none
	// is. Live only: a date in the past has no projection.
	DiskFills      []DiskFill
	SaturationDays int
	// DiskWarn is the share of its fullest log directory, in percent, from which a broker's disk is a problem
	// (alerts.disk_target); 0 is 85.
	DiskWarn int
	// Silent are the topics usually written to, with their last write, and SilentAt the date of
	// the reading of the offsets that dated it (Unix ms); the silence is counted at that date, so
	// that a collection that stops does not age it. Live only, nil when unknown, or when the
	// detector is off (silent.go).
	Silent   []SilentTopic
	SilentAt int64
	// Future are the largest timestamps that the collector read, and FutureAhead the threshold in force (alerts.future_timestamp.ahead);
	// live only, nil otherwise (future.go).
	Future      []FutureStamp
	FutureAhead time.Duration
	// Stale are the brokers that the collection set aside (broker_mute, and the marks of the
	// map and of the page of a broker): those of the latest cycles live, those that the capture
	// noted for a date in the past.
	Stale map[int32]source.Stale
	// Manual is what the commits say of each group that assigns its partitions itself
	// (CoordinationOf), by group; absent for the others, and nil when unknown (a date in the past).
	// A group active here counts as read, as one with members does.
	Manual map[string]Activity
	// Rebalancing is what the stream and the captures say of how each group rebalances over the last
	// hour (RebalanceWindow), by group; nil when unknown (a date in the past).
	Rebalancing map[string]GroupRebalancing
	// Activity is what the commits say of every group that has a position, the manual ones too, with
	// the partitions that it reads and that do not move (Activity.Stalled); live only, nil otherwise.
	Activity map[string]Activity
	// ShareUnreadable gives, for each share group whose lag the broker did not give at all at the
	// last sample, why (a group that was never read has no GroupLag to say it); live only, nil
	// when there is none.
	ShareUnreadable map[string]string
	// ShareNotRead lists the share groups of the topology that the lag is not known of at all: no row
	// of lag for them (none in the last sample, no series at the date of the view) and no cause given
	// by the broker. Such a group is not idle (nothing says it has nothing to read), and does not tell
	// a topic that nobody reads it.
	ShareNotRead map[string]bool
	// NoPosition are the pairs group-topic that the collection has followed, without a position, for longer than its
	// grace (noposition.go); live only, nil otherwise.
	NoPosition []NoPosition
	// CoordLost are the groups that were read and whose coordinator is not reached any more, for two readings in a row
	// (coordlost.go); live only, nil otherwise.
	CoordLost []CoordLost
	// ActiveControllers are the nodes whose agent says, in a fresh reading, that they are the active
	// controller (active_controller at 1), sorted; live only, nil otherwise and without agents.
	ActiveControllers []int32
	// Seen is, for each group that has no member now, the last member and the last commit that the collection
	// saw (ms, 0: none since it watches), and SeenAt the date of the reading (ms); live only, nil otherwise
	// (emptied.go).
	Seen   map[string]GroupSeen
	SeenAt int64
}

// GroupLag is the lag of a group on a topic.
type GroupLag struct {
	Group string `json:"group"`
	Topic string `json:"topic"`
	Lag   int64  `json:"lag"`
	// Rate is the speed of consumption, in msg/s. RateUnknown says it could
	// not be measured yet, which is not the same as a consumer at a standstill.
	RateUnknown bool    `json:"-"`
	Rate        float64 `json:"rate"`
	Growing     bool    `json:"growing"`
	// Since is when the lag started growing, Unix ms; 0 when unknown.
	Since int64 `json:"since,omitempty"`
	// Behind bounds its delay on its worst partition; nil at a date in the past.
	Behind *Behind `json:"behind,omitempty"`
	// Lost says that a commit stands before the start of the log: messages
	// went unread. Retention is what deletes the messages, in ms; 0 is never.
	Lost      bool  `json:"lost,omitempty"`
	Retention int64 `json:"-"`
	// Compacted says that the topic is cleaned by compaction alone, and BytesToo that it also has a retention in
	// bytes (retention.bytes positive), which can delete before Retention does. Live only (RetentionLeft).
	Compacted bool `json:"-"`
	BytesToo  bool `json:"-"`
	// Unreadable says why the lag of a share group was not read at the last sample ("" when it
	// was). Lag then means nothing: it is unknown, not 0.
	Unreadable string `json:"unreadable,omitempty"`
	// Abandoned says that nobody reads the group and its position has not moved for longer than
	// alerts.abandoned_days: it is no longer judged, and no longer counted in the color of its family.
	// Live only, set where the delay is known (clusters), never stored.
	Abandoned bool `json:"-"`
	// Projected says that the corridor of retention of the group projects a catch of this pair although no age says
	// it (the delay is not known: Koncierge began to watch the group recently). Live only, set where the corridor is
	// read (clusters), never stored. See AtRisk.
	Projected bool `json:"-"`
}

// Behind bounds a delay, in ms: the true one is between Lo and Hi, and
// beyond Lo with no known end when Open.
type Behind struct {
	Lo   int64 `json:"lo"`
	Hi   int64 `json:"hi"`
	Open bool  `json:"open,omitempty"`
}

// MarshalJSON leaves out hi when the bound is open: Hi is then the highest of the partitions that are closed,
// which bounds nothing, and a reader that does not look at open would take it for the end of the delay.
func (b Behind) MarshalJSON() ([]byte, error) {
	if b.Open {
		return json.Marshal(struct {
			Lo   int64 `json:"lo"`
			Open bool  `json:"open"`
		}{b.Lo, true})
	}
	return json.Marshal(struct {
		Lo int64 `json:"lo"`
		Hi int64 `json:"hi"`
	}{b.Lo, b.Hi})
}

// Age is the most the delay can be known to reach.
func (b Behind) Age() int64 { return max(b.Lo, b.Hi) }

// place is one broker, alive or lost, with its failure domains.
type place struct {
	host    string
	port    int32
	rack    string
	machine string
	lost    bool
	// fenced: the broker is lost to the listing, and still answers (broker_fenced); lost stays true
	// so that everything that reads a broker out of the cluster (the map, the placement, the exposure)
	// treats it as one.
	fenced bool
}

// layout arranges the brokers of a reading.
type layout struct {
	brokers map[int32]*place
	ids     []int32 // sorted
}

// newLayout gathers the listed brokers and the lost ones: a broker absent
// from the listing is lost when a replica still names it, or when the quorum
// does and the history has seen it as a broker (a controller of the combined
// mode), or the quorum shows it out of reach (30 s behind the others). A voter that
// fetches and was never seen among the brokers is a dedicated controller: it
// answers no metadata request, so its absence from the listing is no loss; one that is out of
// reach is no lost broker either, it is controller_lost (controller.go). A
// broker that left with nothing on it has been removed, not lost.
func newLayout(in Input) *layout {
	l := &layout{brokers: make(map[int32]*place, len(in.Topology.Brokers))}
	var pattern *regexp.Regexp
	if in.Hosts.Pattern != "" {
		pattern, _ = regexp.Compile(in.Hosts.Pattern)
	}
	add := func(b source.Broker, lost bool) {
		p := &place{host: b.Host, port: b.Port, rack: b.Rack, lost: lost}
		p.machine = model.MachineOf(model.Broker{ID: b.ID, Host: b.Host, Port: b.Port, Rack: b.Rack}, in.Hosts, pattern)
		l.brokers[b.ID] = p
		l.ids = append(l.ids, b.ID)
	}
	for _, b := range in.Topology.Brokers {
		add(b, false)
	}
	name := func(id int32) {
		if _, ok := l.brokers[id]; ok {
			return
		}
		b, ok := in.Known[id]
		if !ok {
			b = source.Broker{ID: id}
		}
		add(b, true)
	}
	// An isolated broker is told by the reading itself, at the address of its last listing; it is lost to the
	// listing all the same (place.fenced).
	for _, f := range in.Topology.Fenced {
		if _, listed := l.brokers[f.ID]; !listed {
			add(source.Broker{ID: f.ID, Host: f.Host, Port: f.Port, Rack: f.Rack}, true)
			l.brokers[f.ID].fenced = true
		}
	}
	for i := range in.Topology.Topics {
		for j := range in.Topology.Topics[i].Partitions {
			for _, r := range in.Topology.Topics[i].Partitions[j].Replicas {
				name(r)
			}
		}
	}
	if q := in.Topology.Quorum; q != nil {
		// A dedicated controller that is out of reach is controller_lost, no broker.
		ctl := SilentControllers(q, in.Known, func(id int32) bool { _, ok := l.brokers[id]; return ok })
		for _, v := range q.Voters {
			if _, seen := in.Known[v]; (seen || q.Silent(v)) && !slices.Contains(ctl, v) {
				name(v)
			}
		}
	}
	slices.Sort(l.ids)
	return l
}

// members lists the brokers of a failure domain, sorted.
func (l *layout) members(scope, name string) []int32 {
	var out []int32
	for _, id := range l.ids {
		p := l.brokers[id]
		switch scope {
		case ScopeBroker:
			if strconvID(id) == name {
				out = append(out, id)
			}
		case ScopeMachine:
			if p.machine == name {
				out = append(out, id)
			}
		case ScopeRack:
			if p.rack == name {
				out = append(out, id)
			}
		}
	}
	return out
}

// spansMachines says whether brokers run on more than one machine.
func (l *layout) spansMachines(ids []int32) bool {
	for _, id := range ids {
		if l.brokers[id].machine != l.brokers[ids[0]].machine {
			return true
		}
	}
	return false
}

// domains lists the distinct racks and machines.
func (l *layout) domains() (racks, machines []string) {
	seenRack, seenM := map[string]bool{}, map[string]bool{}
	for _, id := range l.ids {
		p := l.brokers[id]
		if !seenRack[p.rack] {
			seenRack[p.rack] = true
			racks = append(racks, p.rack)
		}
		if !seenM[p.machine] {
			seenM[p.machine] = true
			machines = append(machines, p.machine)
		}
	}
	slices.Sort(racks)
	slices.Sort(machines)
	return racks, machines
}

// MapBroker is one broker on the map.
type MapBroker struct {
	ID      int32  `json:"id"`
	Host    string `json:"host"`
	Port    int32  `json:"port"`
	Lost    bool   `json:"lost"`
	Voter   bool   `json:"voter"`
	Quorum  bool   `json:"quorum_leader"`
	Leaders int    `json:"leaders"`
	// Followers are the replicas in the ISR that do not lead.
	Followers int `json:"followers"`
	// OutOfISR are the replicas of this broker outside the ISR.
	OutOfISR int `json:"out_of_isr"`
	// Adding are the replicas on their way to this broker.
	Adding   int   `json:"adding"`
	Replicas int   `json:"replicas"`
	Bytes    int64 `json:"bytes"`
	// DiskTotal and DiskUsable are those of the fullest of its log directories, the one
	// that disk_full reads: a sum would hide a full disk behind an empty one. -1 when unknown.
	DiskTotal  int64 `json:"disk_total"`
	DiskUsable int64 `json:"disk_usable"`
	// StaleSince and ValuesAt are those of model.Broker: set while the collection sets the
	// broker aside, live only; what is shown of it is what it last said.
	StaleSince int64 `json:"stale_since,omitempty"`
	ValuesAt   int64 `json:"values_at,omitempty"`
	// Fenced says that the broker, not listed by the metadata, still answers when it is reached
	// directly: it is isolated from its controller, not stopped. Lost is true all the same, for
	// everything that reads a broker as out of the cluster (placement, exposure).
	Fenced bool `json:"fenced,omitempty"`
	// Odd says in what the broker differs from its peers on the network (Identity.Odd): not a problem, a sign on the page and on the tile.
	Odd []string `json:"odd,omitempty"`
	// Level is the level of the broker (LevelsOf); absent until ApplyLevels.
	Level *Level `json:"level,omitempty"`
}

// MapMachine is one physical host; Lost when all its brokers are.
type MapMachine struct {
	Name    string      `json:"name"`
	Lost    bool        `json:"lost"`
	Brokers []MapBroker `json:"brokers"`
	Level   *Level      `json:"level,omitempty"`
}

// MapRack is one rack; Lost when all its machines are.
type MapRack struct {
	Name     string       `json:"name"`
	Lost     bool         `json:"lost"`
	Machines []MapMachine `json:"machines"`
	Level    *Level       `json:"level,omitempty"`
}

// Map is the physical arrangement of a cluster with what each broker holds.
type Map struct {
	Racks  []MapRack     `json:"racks"`
	Counts source.Counts `json:"counts"`
	// MaxReplicas is the fullest broker, to scale the bars.
	MaxReplicas int `json:"max_replicas"`
}

// ApplyLevels sets the level of every broker, machine and rack of the map (ok for an object that lv does not name).
func (m *Map) ApplyLevels(lv Levels) {
	lvl := func(l Level, ok bool) *Level {
		if !ok {
			l = Level{State: LevelOK}
		}
		return &l
	}
	for i := range m.Racks {
		r := &m.Racks[i]
		l, ok := lv.Racks[r.Name]
		r.Level = lvl(l, ok)
		for j := range r.Machines {
			mc := &r.Machines[j]
			l, ok := lv.Machines[mc.Name]
			mc.Level = lvl(l, ok)
			for k := range mc.Brokers {
				b := &mc.Brokers[k]
				l, ok := lv.Brokers[b.ID]
				b.Level = lvl(l, ok)
			}
		}
	}
}

// BuildMap counts what each broker holds and arranges them.
func BuildMap(in Input) Map {
	l := newLayout(in)
	byID := make(map[int32]*MapBroker, len(l.ids))
	for _, id := range l.ids {
		p := l.brokers[id]
		byID[id] = &MapBroker{ID: id, Host: p.host, Port: p.port, Lost: p.lost, Fenced: p.fenced, DiskTotal: -1, DiskUsable: -1}
		if s, ok := in.Stale[id]; ok && !p.lost {
			byID[id].StaleSince, byID[id].ValuesAt = s.Since, s.ValuesAt
		}
	}
	t := in.Topology
	if len(t.Brokers) >= minIdentityPeer {
		for id, ident := range Identities(t) {
			if byID[id] != nil {
				byID[id].Odd = ident.Odd
			}
		}
	}
	if q := t.Quorum; q != nil {
		for _, v := range q.Voters {
			if b := byID[v]; b != nil {
				b.Voter = true
			}
		}
		if b := byID[q.LeaderID]; b != nil {
			b.Quorum = true
		}
	}
	for i := range t.Topics {
		for j := range t.Topics[i].Partitions {
			p := &t.Topics[i].Partitions[j]
			for _, r := range p.Replicas {
				b := byID[r]
				if b == nil {
					continue
				}
				b.Replicas++
				switch {
				case r == p.Leader:
					b.Leaders++
				case slices.Contains(p.ISR, r):
					b.Followers++
				case slices.Contains(p.Adding, r):
					b.Adding++
				default:
					b.OutOfISR++
				}
			}
		}
	}
	for _, s := range t.ReplicaSizes {
		if b := byID[s.Broker]; b != nil {
			b.Bytes += s.Size
		}
	}
	for _, d := range t.LogDirs {
		b := byID[d.Broker]
		if b == nil || d.Total <= 0 || d.Usable < 0 { // not read: not an empty disk
			continue
		}
		if b.DiskTotal <= 0 || float64(d.Usable)/float64(d.Total) < float64(b.DiskUsable)/float64(b.DiskTotal) {
			b.DiskTotal, b.DiskUsable = d.Total, d.Usable
		}
	}
	racks := map[string]map[string][]MapBroker{}
	out := Map{Counts: t.Counts()}
	for _, id := range l.ids {
		p := l.brokers[id]
		if racks[p.rack] == nil {
			racks[p.rack] = map[string][]MapBroker{}
		}
		racks[p.rack][p.machine] = append(racks[p.rack][p.machine], *byID[id])
		out.MaxReplicas = max(out.MaxReplicas, byID[id].Replicas)
	}
	for name, machines := range racks {
		rack := MapRack{Name: name, Lost: true}
		for mname, brokers := range machines {
			m := MapMachine{Name: mname, Lost: true, Brokers: brokers}
			for _, b := range brokers {
				m.Lost = m.Lost && b.Lost
			}
			rack.Machines = append(rack.Machines, m)
			rack.Lost = rack.Lost && m.Lost
		}
		slices.SortFunc(rack.Machines, func(a, b MapMachine) int { return cmp.Compare(a.Name, b.Name) })
		out.Racks = append(out.Racks, rack)
	}
	slices.SortFunc(out.Racks, func(a, b MapRack) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// Exposure is what the loss of a failure domain would do.
type Exposure struct {
	Scope string `json:"scope"`
	Name  string `json:"name"`
	// Brokers are the brokers lost, Machines their distinct machines.
	Brokers []int32 `json:"brokers"`
	// Offline: partitions left without any ISR replica.
	Offline int `json:"offline"`
	// UnderMinISR: partitions left with fewer ISR replicas than the topic's
	// min.insync.replicas: writes with acks=all fail.
	UnderMinISR int `json:"under_min_isr"`
	// UnderReplicated: partitions losing at least one replica.
	UnderReplicated int `json:"under_replicated"`
	// LeadersMoved: partitions whose leader is lost and that elect another.
	LeadersMoved int `json:"leaders_moved"`
	// Topics are the most affected topics, the total in TopicsTotal.
	Topics      []ExposedTopic `json:"topics"`
	TopicsTotal int            `json:"topics_total"`
}

// ExposedTopic is what a topic would suffer.
type ExposedTopic struct {
	Name            string `json:"name"`
	Partitions      int    `json:"partitions"`
	Offline         int    `json:"offline"`
	UnderMinISR     int    `json:"under_min_isr"`
	UnderReplicated int    `json:"under_replicated"`
}

const maxExposedTopics = 100

// Expose simulates the loss of a failure domain: for each partition, the ISR
// replicas left outside it are compared to the topic's min.insync.replicas.
// The bool is false when the domain does not exist.
func Expose(in Input, scope, name string) (Exposure, bool) {
	l := newLayout(in)
	lost := l.members(scope, name)
	if len(lost) == 0 {
		return Exposure{}, false
	}
	set := make(map[int32]bool, len(lost))
	for _, id := range lost {
		set[id] = true
	}
	out := Exposure{Scope: scope, Name: name, Brokers: lost}
	var topics []ExposedTopic
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		et := ExposedTopic{Name: tp.Name, Partitions: len(tp.Partitions)}
		minISR := max(tp.MinISR, 1)
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			left := int32(0)
			for _, r := range p.ISR {
				if !set[r] {
					left++
				}
			}
			switch {
			case left == 0:
				et.Offline++
			case left < minISR:
				et.UnderMinISR++
			}
			for _, r := range p.Replicas {
				if set[r] {
					et.UnderReplicated++
					break
				}
			}
			if set[p.Leader] && left > 0 {
				out.LeadersMoved++
			}
		}
		out.Offline += et.Offline
		out.UnderMinISR += et.UnderMinISR
		out.UnderReplicated += et.UnderReplicated
		if et.Offline+et.UnderMinISR+et.UnderReplicated > 0 {
			topics = append(topics, et)
		}
	}
	slices.SortFunc(topics, func(a, b ExposedTopic) int {
		return cmp.Or(cmp.Compare(b.Offline, a.Offline), cmp.Compare(b.UnderMinISR, a.UnderMinISR),
			cmp.Compare(b.UnderReplicated, a.UnderReplicated), cmp.Compare(a.Name, b.Name))
	})
	out.TopicsTotal = len(topics)
	out.Topics = topics[:min(len(topics), maxExposedTopics)]
	return out, true
}
