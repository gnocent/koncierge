package diag

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"koncierge/internal/source"
)

// The after states of a replica; a partition that stays open has none.
const (
	AfterClosed  = "closed" // read only: fewer copies than min.insync.replicas
	AfterOffline = "offline"
)

// ReplicaRow is one replica that the broker holds. A field that is not measured is absent.
type ReplicaRow struct {
	ID   int32  `json:"id"`
	Role string `json:"role,omitempty"`
	// Leader is the leader today, absent when the partition has none.
	Leader *int32 `json:"leader,omitempty"`
	// Others are the other brokers that hold the partition, in assignment order.
	Others []int32 `json:"others"`
	// Left and After are what remains once the broker is stopped (StopEffect).
	Left  int32  `json:"left"`
	After string `json:"after,omitempty"`
	// Was is the same state today, before any stop: what After repeats from it is not the stop's doing.
	Was string `json:"was,omitempty"`
	// Next leads once the broker is stopped, for the replica that leads today.
	Next   *int32   `json:"next,omitempty"`
	Size   *int64   `json:"size,omitempty"`
	Rate   *float64 `json:"rate,omitempty"`
	Moving bool     `json:"moving,omitempty"`
	// OutSince is when the copy left the ISR (Unix ms), absent when no event dates it.
	OutSince int64 `json:"out_since,omitempty"`
	// Keep are the brokers whose stop would close or cut the partition of a copy that is out of the ISR.
	Keep []int32 `json:"keep,omitempty"`
	// Apart are the measures (By* constants) on which the replica stands out among those of its topic on the broker.
	Apart []string `json:"apart,omitempty"`
	// Dir is the log directory that holds the replica, from the last reading of the sizes.
	Dir string `json:"dir,omitempty"`
	// Growth is the change in bytes of the size of the replica since the date compared to.
	Growth *int64 `json:"growth,omitempty"`
	// Change is one of the Change* constants since that date, empty otherwise.
	Change string `json:"change,omitempty"`
}

const (
	ChangeArrived = "arrived" // not held then
	ChangeLed     = "led"     // held then, led only now
)

// ReplicaTopic is what the broker holds of a topic.
type ReplicaTopic struct {
	Topic       string `json:"topic"`
	Family      string `json:"family"`
	MinISR      int32  `json:"min_isr,omitempty"`
	RetentionMs int64  `json:"retention_ms,omitempty"`
	// Gone are the partitions held at the date compared to and no longer.
	Gone     []int32      `json:"gone,omitempty"`
	Replicas []ReplicaRow `json:"replicas"`
	// BytesBefore and BytesNow are what the broker held of it at the date compared to and holds now, both deduced alike.
	BytesBefore *int64 `json:"bytes_before,omitempty"`
	BytesNow    *int64 `json:"bytes_now,omitempty"`
}

// ReplicaShare is what one broker exchanges with the one asked for. Sends are the partitions that the latter copies from it, Late
// those of them it is out of the ISR of; Gets are the partitions that it copies from the latter (for a broker that is gone: those
// it led and that this one leads today).
type ReplicaShare struct {
	Sends int `json:"sends"`
	Gets  int `json:"gets"`
	Late  int `json:"late"`
}

// ReplicaRoles counts the replicas by role.
type ReplicaRoles struct {
	Leaders int `json:"leaders"`
	Copies  int `json:"copies"`
	Late    int `json:"late"`
}

// ReplicaPeer is a broker of the cluster as the one asked for sees it.
type ReplicaPeer struct {
	ID      int32  `json:"id"`
	Rack    string `json:"rack"`
	Machine string `json:"machine"`
	Lost    bool   `json:"lost,omitempty"`
	// Nil when the roles of the broker asked for are not known.
	*ReplicaShare
	Replicas int `json:"replicas"`
}

// ReplicaSummary adds up the replicas of the broker. Bytes counts those of a known size, Rate the partitions it leads.
type ReplicaSummary struct {
	Replicas int `json:"replicas"`
	Topics   int `json:"topics"`
	// Nil when the roles are not known: a broker that is gone, and what it held before is not.
	*ReplicaRoles
	// LateSince is the oldest OutSince; LateSource leads every copy out of the ISR, absent when several do.
	LateSince  int64  `json:"late_since,omitempty"`
	LateSource *int32 `json:"late_source,omitempty"`
	// LateUndated are the copies out of the ISR that no event dates: LateSince does not speak of them.
	LateUndated int `json:"late_undated,omitempty"`
	// Keep are those of the replicas, the broker that holds up the most of them first.
	Keep         []int32  `json:"keep,omitempty"`
	Moving       int      `json:"moving"`
	Bytes        *int64   `json:"bytes,omitempty"`
	BytesUnknown int      `json:"bytes_unknown"`
	Rate         *float64 `json:"rate,omitempty"`
	// Growth adds up that of the replicas held then and still; ArrivedBytes and GoneBytes are what came and left since.
	Growth       *int64 `json:"growth,omitempty"`
	ArrivedBytes *int64 `json:"arrived_bytes,omitempty"`
	GoneBytes    *int64 `json:"gone_bytes,omitempty"`
	// MinUnread are the replicas that would stay led in topics whose min.insync.replicas is not read: not counted in Stays.
	MinUnread int `json:"min_unread,omitempty"`
	Stays     int `json:"stays"`
	Closed    int `json:"closed"`
	Offline   int `json:"offline"`
	// ClosedNow and OfflineNow are those of Closed and Offline that are so already.
	ClosedNow  int           `json:"closed_now"`
	OfflineNow int           `json:"offline_now"`
	Heavy      *ReplicaHeavy `json:"heavy,omitempty"`
	// Top are the first partitions of each measure.
	Top []ReplicaTop `json:"top,omitzero"`
}

// The measures of ReplicaTop.
const (
	ByDisk     = "size"
	ByProduced = "produced"
	ByGrowth   = "growth"
)

const replicaTopMax = 3

// ReplicaTop is one of the heaviest partitions of the broker by a measure: bytes (size, growth), messages per second (produced,
// led only).
type ReplicaTop struct {
	By        string  `json:"by"`
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	Value     float64 `json:"value"`
}

// ReplicaHeavy is the partition apart by its size in the topic that weighs the most on the broker. The shares are of the bytes of
// the broker.
type ReplicaHeavy struct {
	Topic          string  `json:"topic"`
	Share          float64 `json:"share"`
	Partition      int32   `json:"partition"`
	PartitionShare float64 `json:"partition_share"`
}

const (
	// Past this many topics, none is named for weighing on the broker.
	replicaHeavyTopics = 24
	// A topic needs more replicas than this on the broker for one of them to stand out.
	replicaApartOver = 3
	// Under these, a replica is not named for standing out: 100 MB kept or grown, one message a second.
	replicaSizeFloor = 100e6
	replicaRateFloor = 1.0
)

// ReplicaDisk is the fullest log directory of the broker.
type ReplicaDisk struct {
	Total     int64   `json:"total"`
	UsedRatio float64 `json:"used_ratio"`
}

// DiskOf is nil when no directory of the broker gives its size and free space.
func DiskOf(t *source.Topology, id int32) *ReplicaDisk {
	var out *ReplicaDisk
	for _, d := range t.LogDirs {
		if d.Broker != id || d.Total <= 0 || d.Usable < 0 {
			continue
		}
		if used := 1 - float64(d.Usable)/float64(d.Total); out == nil || used > out.UsedRatio {
			out = &ReplicaDisk{Total: d.Total, UsedRatio: used}
		}
	}
	return out
}

// DisksOf is what a part of "its disk" is measured against: the size of all the distinct disks of the broker, and the used
// ratio of the fullest. Nil when a directory does not give its size.
func DisksOf(t *source.Topology, id int32) *ReplicaDisk {
	out := DiskOf(t, id)
	if out == nil {
		return nil
	}
	out.Total = 0
	var seen []source.LogDir
	for _, d := range t.LogDirs {
		if d.Broker != id {
			continue
		}
		if d.Offline || d.Err != "" || d.Total <= 0 || d.Usable < 0 {
			return nil
		}
		if slices.ContainsFunc(seen, func(x source.LogDir) bool { return t.SameDisk(x, d) }) {
			continue
		}
		seen = append(seen, d)
		out.Total += d.Total
	}
	return out
}

// ReplicaSet is what a broker holds, with whom it shares it and what a stop would cost.
type ReplicaSet struct {
	Summary ReplicaSummary `json:"summary"`
	Brokers []ReplicaPeer  `json:"brokers,omitzero"`
	Topics  []ReplicaTopic `json:"topics,omitzero"`
}

// ReplicaSources says where the measures come from; a nil function measures nothing.
type ReplicaSources struct {
	Size SizeFunc
	// Rate is the production of a partition, messages per second.
	Rate   func(topic string, p int32) (float64, bool)
	Family func(topic string) string
	// RateFloor is one message a second of the topic in the unit of Rate; nil when Rate counts messages.
	RateFloor func(topic string) float64
	// Dir is the log directory of a replica; Only, when not nil, keeps the replicas it holds (keys of source.PartitionKey).
	Dir  func(topic string, p int32) string
	Only map[string]bool
	// Growth is the change in size of a replica; Before are the partitions held at the date compared to (true: led then), nil when
	// that date is not known.
	Growth func(topic string, p int32) (int64, bool)
	Before map[source.PartitionRef]bool
	// GoneSize is the size then of a replica held then and no longer.
	GoneSize func(topic string, p int32) (int64, bool)
	// Absent says that the broker is no longer listed. Prior is then the cluster before it left: the replicas and their roles are
	// the ones of then, leaders and ISR those of today. Without Prior the roles are not known.
	Absent bool
	Prior  *source.Topology
	// Top bounds the partitions of each measure in the summary (3 when 0); TopBy keeps one measure only (By* constants).
	Top   int
	TopBy string
}

// RoleOn is the role of broker id on p (Role* constants), empty when it does not hold it.
func RoleOn(p *source.Partition, id int32) string { return roleOn(p, id) }

// BrokerPresence says whether the cluster has broker id, and whether it is no longer listed.
func BrokerPresence(in Input, id int32) (absent, found bool) {
	p := newLayout(in).brokers[id]
	return p != nil && p.lost, p != nil
}

// BrokerReplicas says what broker id holds. The bool is false when the cluster has no such broker.
func BrokerReplicas(in Input, id int32, src ReplicaSources) (ReplicaSet, bool) {
	l := newLayout(in)
	if l.brokers[id] == nil {
		return ReplicaSet{}, false
	}
	rolesKnown := !src.Absent || src.Prior != nil
	peers := make(map[int32]*ReplicaPeer, len(l.ids))
	for _, b := range l.ids {
		p := l.brokers[b]
		peers[b] = &ReplicaPeer{ID: b, Rack: p.rack, Machine: p.machine, Lost: p.lost}
		if rolesKnown {
			peers[b].ReplicaShare = &ReplicaShare{}
		}
	}
	today := map[string]*source.Topic{}
	current := map[source.PartitionRef]*source.Partition{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		today[tp.Name] = tp
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			current[source.PartitionRef{Topic: tp.Name, Partition: p.ID}] = p
			for _, b := range p.Replicas {
				if peers[b] != nil {
					peers[b].Replicas++
				}
			}
		}
	}
	held := in.Topology
	if src.Prior != nil && src.Absent {
		held = src.Prior
	}
	out := ReplicaSet{Topics: []ReplicaTopic{}}
	s := &out.Summary
	if rolesKnown {
		s.ReplicaRoles = &ReplicaRoles{}
	}
	var tops []ReplicaTop
	keep := map[int32]int{}
	sources := map[int32]bool{}
	lost := map[int32]bool{id: true}
	for i := range held.Topics {
		tp := today[held.Topics[i].Name]
		if tp == nil {
			continue // deleted since the broker left
		}
		rt := ReplicaTopic{Topic: tp.Name, MinISR: minRead(tp), RetentionMs: tp.RetentionMs}
		for _, was := range held.Topics[i].Partitions {
			ref := source.PartitionRef{Topic: tp.Name, Partition: was.ID}
			p := current[ref]
			role := roleOn(&was, id)
			if p == nil || role == "" || (src.Only != nil && !src.Only[source.PartitionKey(tp.Name, p.ID)]) {
				continue
			}
			if !rolesKnown {
				role = ""
			}
			r := replicaRow(tp, p, id, role, lost, src, in.Topology.MinBounded())
			if src.Before != nil {
				switch led, then := src.Before[ref]; {
				case !then:
					r.Change = ChangeArrived
				case !led && role == RoleLeader:
					r.Change = ChangeLed
				}
			}
			if role == RoleOutOfISR {
				r.Keep = keepOf(p, p.Need(tp.MinISR, in.Topology.MinBounded()), r.Others, l)
				for _, b := range r.Keep {
					keep[b]++
				}
				sources[p.Leader] = true
			}
			rt.Replicas = append(rt.Replicas, r)
			s.add(role, r, !src.Absent)
			if rt.MinISR == 0 && r.After == "" {
				s.MinUnread++
			}
			if r.Size != nil {
				tops = append(tops, ReplicaTop{ByDisk, tp.Name, p.ID, float64(*r.Size)})
			}
			if r.Growth != nil {
				tops = append(tops, ReplicaTop{ByGrowth, tp.Name, p.ID, float64(*r.Growth)})
			}
			if role == RoleLeader && !src.Absent && r.Rate != nil {
				tops = append(tops, ReplicaTop{ByProduced, tp.Name, p.ID, *r.Rate})
			}
			switch {
			case !rolesKnown:
			case role == RoleLeader && src.Absent:
				if p.Leader != id && peers[p.Leader] != nil {
					peers[p.Leader].Gets++
				}
			case role == RoleLeader:
				for _, b := range r.Others {
					if peers[b] != nil {
						peers[b].Gets++
					}
				}
			default:
				if from := peers[p.Leader]; from != nil {
					from.Sends++
					if role == RoleOutOfISR {
						from.Late++
					}
				}
			}
		}
		if len(rt.Replicas) == 0 {
			continue
		}
		if src.Family != nil {
			rt.Family = src.Family(tp.Name)
		}
		slices.SortFunc(rt.Replicas, func(a, b ReplicaRow) int { return int(a.ID - b.ID) })
		floor := replicaRateFloor
		if src.RateFloor != nil {
			floor = src.RateFloor(tp.Name)
		}
		setApart(rt.Replicas, floor)
		s.Topics++
		out.Topics = append(out.Topics, rt)
	}
	// With one directory asked for, what left the broker cannot be placed in it.
	if src.Only == nil {
		out.Topics = withGone(out.Topics, in.Topology, id, src)
		for _, rt := range out.Topics {
			for _, p := range rt.Gone {
				if src.GoneSize == nil {
					break
				}
				if n, known := src.GoneSize(rt.Topic, p); known {
					addTo(&s.GoneBytes, n)
				}
			}
		}
	}
	if s.ReplicaRoles != nil {
		s.Copies = s.Replicas - s.Leaders
	}
	s.Stays = s.Replicas - s.Closed - s.Offline - s.MinUnread
	s.Keep = slices.SortedFunc(maps.Keys(keep), func(a, b int32) int { return cmp.Or(keep[b]-keep[a], int(a-b)) })
	// A copy of a partition without a leader is taken from nobody: there is then no single source.
	if len(sources) == 1 {
		for b := range sources {
			if b >= 0 {
				s.LateSource = &b
			}
		}
	}
	s.Top = topReplicas(tops, cmp.Or(src.Top, replicaTopMax), src.TopBy)
	for _, b := range l.ids {
		out.Brokers = append(out.Brokers, *peers[b])
	}
	s.Heavy = heavyOf(out.Topics, s)
	return out, true
}

// setApart names, on the replicas of a topic, the measures on which each stands out of them.
func setApart(rows []ReplicaRow, rateFloor float64) {
	for _, m := range []struct {
		by    string
		floor float64
		of    func(*ReplicaRow) (float64, bool)
	}{
		{ByDisk, replicaSizeFloor, func(r *ReplicaRow) (float64, bool) { return measured(r.Size) }},
		{ByProduced, rateFloor, func(r *ReplicaRow) (float64, bool) { return measured(r.Rate) }},
		{ByGrowth, replicaSizeFloor, func(r *ReplicaRow) (float64, bool) {
			v, ok := measured(r.Growth)
			return math.Abs(v), ok
		}},
	} {
		var values []float64
		for i := range rows {
			if v, ok := m.of(&rows[i]); ok {
				values = append(values, v)
			}
		}
		if len(values) <= replicaApartOver {
			continue
		}
		median := Median(values)
		for i := range rows {
			if v, ok := m.of(&rows[i]); ok && Uneven(v, median, m.floor) {
				rows[i].Apart = append(rows[i].Apart, m.by)
			}
		}
	}
}

func measured[T int64 | float64](v *T) (float64, bool) {
	if v == nil {
		return 0, false
	}
	return float64(*v), true
}

func heavyOf(topics []ReplicaTopic, s *ReplicaSummary) *ReplicaHeavy {
	// A share of a part of the broker only would be read as a share of the broker.
	if s.Topics > replicaHeavyTopics || s.BytesUnknown > 0 || s.Bytes == nil || *s.Bytes <= 0 {
		return nil
	}
	var top *ReplicaTopic
	var most int64
	for i := range topics {
		var sum int64
		for _, r := range topics[i].Replicas {
			if r.Size != nil {
				sum += *r.Size
			}
		}
		if sum > most {
			top, most = &topics[i], sum
		}
	}
	if top == nil {
		return nil
	}
	var big *ReplicaRow
	for i := range top.Replicas {
		if r := &top.Replicas[i]; slices.Contains(r.Apart, ByDisk) && (big == nil || *r.Size > *big.Size) {
			big = r
		}
	}
	if big == nil {
		return nil
	}
	return &ReplicaHeavy{Topic: top.Topic, Share: float64(most) / float64(*s.Bytes), Partition: big.ID, PartitionShare: float64(*big.Size) / float64(*s.Bytes)}
}

// minRead is the min.insync.replicas of the topic, 0 when not read: the one of the cluster stands in for it elsewhere.
func minRead(tp *source.Topic) int32 {
	if tp.ConfigUnread {
		return 0
	}
	return max(tp.MinISR, 0)
}

// dirsUnread says that a log directory of the broker is failed or not read: nothing says which one a replica would go to.
func dirsUnread(t *source.Topology, id int32) bool {
	return slices.ContainsFunc(t.LogDirs, func(d source.LogDir) bool {
		return d.Broker == id && (d.Offline || d.Err != "" || d.Total <= 0 || d.Usable < 0)
	})
}

// withGone adds to the topics the partitions of src.Before that the broker no longer holds, deleted topics included.
func withGone(topics []ReplicaTopic, t *source.Topology, id int32, src ReplicaSources) []ReplicaTopic {
	left := maps.Clone(src.Before)
	now := map[string]*source.Topic{}
	for i := range t.Topics {
		tp := &t.Topics[i]
		now[tp.Name] = tp
		for j := range tp.Partitions {
			if slices.Contains(tp.Partitions[j].Replicas, id) {
				delete(left, source.PartitionRef{Topic: tp.Name, Partition: tp.Partitions[j].ID})
			}
		}
	}
	at := map[string]int{}
	for i := range topics {
		at[topics[i].Topic] = i
	}
	for ref := range left {
		i, ok := at[ref.Topic]
		if !ok {
			rt := ReplicaTopic{Topic: ref.Topic, Replicas: []ReplicaRow{}}
			if tp := now[ref.Topic]; tp != nil {
				rt.MinISR, rt.RetentionMs = minRead(tp), tp.RetentionMs
			}
			if src.Family != nil {
				rt.Family = src.Family(ref.Topic)
			}
			i = len(topics)
			at[ref.Topic], topics = i, append(topics, rt)
		}
		topics[i].Gone = append(topics[i].Gone, ref.Partition)
	}
	for i := range topics {
		slices.Sort(topics[i].Gone)
	}
	slices.SortFunc(topics, func(a, b ReplicaTopic) int { return cmp.Compare(a.Topic, b.Topic) })
	return topics
}

// topReplicas keeps the first of each measure; a partition that measures 0 is not named.
func topReplicas(all []ReplicaTop, most int, by string) []ReplicaTop {
	slices.SortFunc(all, func(a, b ReplicaTop) int {
		return cmp.Or(cmp.Compare(a.By, b.By), cmp.Compare(b.Value, a.Value), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	out := []ReplicaTop{}
	n := map[string]int{}
	for _, t := range all {
		if t.Value > 0 && n[t.By] < most && (by == "" || t.By == by) {
			n[t.By]++
			out = append(out, t)
		}
	}
	return out
}

// keepOf are the brokers among others whose stop would take p from open to closed or offline, or from closed to offline.
func keepOf(p *source.Partition, minISR int32, others []int32, l *layout) []int32 {
	var out []int32
	for _, b := range others {
		if pl := l.brokers[b]; pl == nil || pl.lost {
			continue
		}
		if before, after := StopEffect(p, minISR, map[int32]bool{b: true}); stateOf(before) != stateOf(after) {
			out = append(out, b)
		}
	}
	return out
}

func replicaRow(tp *source.Topic, p *source.Partition, id int32, role string, lost map[int32]bool, src ReplicaSources, bounded bool) ReplicaRow {
	r := ReplicaRow{ID: p.ID, Role: role, Others: []int32{}, Moving: slices.Contains(p.Adding, id) || slices.Contains(p.Removing, id)}
	if p.Leader >= 0 {
		leader := p.Leader
		r.Leader = &leader
	}
	for _, b := range p.Replicas {
		if b != id {
			r.Others = append(r.Others, b)
		}
	}
	before, after := StopEffect(p, p.Need(tp.MinISR, bounded), lost)
	// A broker that is gone costs nothing more: what there is is today's.
	if src.Absent {
		after = before
	}
	r.Left, r.Was, r.After = after.Copies, stateOf(before), stateOf(after)
	if role == RoleLeader && !src.Absent {
		if next, ok := NextLeader(p, lost); ok {
			r.Next = &next
		}
	}
	if src.Dir != nil {
		r.Dir = src.Dir(tp.Name, p.ID)
	}
	if src.Size != nil {
		if size, known, _ := src.Size(tp.Name, p.ID); known {
			r.Size = &size
		}
	}
	if src.Growth != nil {
		if growth, known := src.Growth(tp.Name, p.ID); known {
			r.Growth = &growth
		}
	}
	if src.Rate != nil {
		if rate, known := src.Rate(tp.Name, p.ID); known {
			r.Rate = &rate
		}
	}
	return r
}

func stateOf(l Loss) string {
	switch {
	case l.Offline:
		return AfterOffline
	case l.Closed:
		return AfterClosed
	}
	return ""
}

// add counts a replica; produces says that the broker receives what is produced to the partitions it leads.
func (s *ReplicaSummary) add(role string, r ReplicaRow, produces bool) {
	s.Replicas++
	switch role {
	case RoleLeader:
		s.Leaders++
		if produces && r.Rate != nil {
			if s.Rate == nil {
				s.Rate = new(float64)
			}
			*s.Rate += *r.Rate
		}
	case RoleOutOfISR:
		s.Late++
	}
	switch {
	case r.Change == ChangeArrived:
		if r.Size != nil {
			addTo(&s.ArrivedBytes, *r.Size)
		}
	case r.Growth != nil:
		addTo(&s.Growth, *r.Growth)
	}
	if r.Moving {
		s.Moving++
	}
	if r.Size == nil {
		s.BytesUnknown++
	} else {
		addTo(&s.Bytes, *r.Size)
	}
	switch r.After {
	case AfterClosed:
		s.Closed++
		if r.Was == r.After {
			s.ClosedNow++
		}
	case AfterOffline:
		s.Offline++
		if r.Was == r.After {
			s.OfflineNow++
		}
	}
}

// addTo adds n to a sum that is absent until something is known.
func addTo(sum **int64, n int64) {
	if *sum == nil {
		*sum = new(int64)
	}
	**sum += n
}
