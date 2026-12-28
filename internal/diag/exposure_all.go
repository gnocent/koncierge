package diag

import (
	"maps"
	"slices"

	"koncierge/internal/source"
)

// Exposures is what the loss of each failure domain would do, without the topics.
type Exposures struct {
	Racks    []Exposure `json:"racks"`
	Machines []Exposure `json:"machines"`
	Brokers  []Exposure `json:"brokers"`
	// Stops is, for each rack and machine, what the advice of its stop needs beside the Exposure; not served.
	Stops map[PlaceKey]StopDetail `json:"-"`
}

// PlaceKey names a rack or a machine, by the scope and the name of its Exposure.
type PlaceKey struct{ Scope, Name string }

// StopDetail is what ExposeAll notes in passing of one place.
type StopDetail struct {
	// Topic is the one that the stop takes offline the most partitions of, Partitions their number and Topics how many
	// topics lose some; Alone says that every copy of these partitions of Topic is on the place.
	Topic              string
	Partitions, Topics int
	Alone              bool
	// LateFrom is the one leader of all the copies of the place out of the ISR, adding ones apart; nil when there is
	// none, when they are several or when one of these partitions has none.
	LateFrom *int32
}

// stopped is one failure domain while ExposeAll counts it: what it costs beyond the common lot of every domain.
type stopped struct {
	out    Exposure
	lost   map[int32]bool
	takers map[int32]int
	topic  ExposedTopic // the delta of the topic being read
	seen   int          // the last partition that was counted

	detail StopDetail
	shared bool // a partition of the topic being read, taken offline, has a copy elsewhere
	worst  int  // partitions of detail.Topic taken offline
	from   int32
	late   bool // a copy of the place is out of the ISR, from holds its leader
}

// ExposeAll gives what Expose gives for every rack, machine and broker, in one pass over the partitions: a partition
// costs the same to all the domains that hold none of its replicas, so only those that do are counted one by one.
func ExposeAll(in Input) Exposures {
	l := newLayout(in)
	of := make(map[int32][]*stopped, len(l.ids))
	var all []*stopped
	domains := func(scope string, nameOf func(int32) string) []*stopped {
		byName := map[string]*stopped{}
		for _, id := range l.ids {
			name := nameOf(id)
			d := byName[name]
			if d == nil {
				d = &stopped{out: Exposure{Scope: scope, Name: name}, lost: map[int32]bool{}, takers: map[int32]int{}}
				byName[name] = d
			}
			d.out.Brokers = append(d.out.Brokers, id)
			d.lost[id] = true
			of[id] = append(of[id], d)
		}
		var sorted []*stopped
		for _, name := range slices.Sorted(maps.Keys(byName)) {
			sorted = append(sorted, byName[name])
		}
		all = append(all, sorted...)
		return sorted
	}
	racks := domains(ScopeRack, func(id int32) string { return l.brokers[id].rack })
	machines := domains(ScopeMachine, func(id int32) string { return l.brokers[id].machine })
	brokers := domains(ScopeBroker, strconvID)
	slices.SortFunc(brokers, func(a, b *stopped) int { return int(a.out.Brokers[0] - b.out.Brokers[0]) })

	var common Exposure // what every domain suffers
	var touched, inTopic []*stopped
	n, unread := 0, 0
	bounded := in.Topology.MinBounded()
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if unreadTopic(tp) {
			unread++
		}
		var base ExposedTopic
		inTopic = inTopic[:0]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			n++
			cost, _ := partitionCost(p, p.Need(tp.MinISR, bounded), nil)
			base.add(cost)
			touched = touched[:0]
			for _, ids := range [][]int32{p.Replicas, p.ISR} {
				for _, id := range ids {
					for _, d := range of[id] {
						if d.seen != n {
							d.seen = n
							touched = append(touched, d)
						}
					}
				}
			}
			for _, d := range touched {
				c, taker := partitionCost(p, p.Need(tp.MinISR, bounded), d.lost)
				c.sub(cost)
				if d.out.Scope != ScopeBroker {
					if c.OfflineAdded > 0 && slices.ContainsFunc(p.Replicas, func(r int32) bool { return !d.lost[r] }) {
						d.shared = true
					}
					d.noteLate(l, p)
				}
				if d.topic == (ExposedTopic{}) {
					inTopic = append(inTopic, d)
				}
				// Partitions marks the domain as listed for this topic, whatever the deltas sum to.
				d.topic.Partitions = 1
				d.topic.add(c)
				if taker >= 0 {
					d.takers[taker]++
				}
			}
		}
		common.add(base)
		if base.affected() {
			common.TopicsTotal++
		}
		for _, d := range inTopic {
			d.out.add(d.topic)
			if n := d.topic.OfflineAdded; n > 0 {
				d.detail.Topics++
				if n > d.worst || n == d.worst && tp.Name < d.detail.Topic {
					d.worst, d.detail.Topic, d.detail.Partitions, d.detail.Alone = n, tp.Name, n, !d.shared
				}
			}
			d.shared = false
			if d.topic.falls() {
				d.out.TopicsLost++
			}
			if d.topic.UnderReplicated > 0 {
				d.out.TopicsHit++
				if minUnread(tp) {
					d.out.MinUnknown++
				}
			}
			sum := base
			sum.add(d.topic)
			if !base.affected() && sum.affected() {
				d.out.TopicsTotal++
			}
			d.topic = ExposedTopic{}
		}
	}

	done := func(domains []*stopped) []Exposure {
		out := make([]Exposure, 0, len(domains))
		for _, d := range domains {
			e := d.out
			e.add(ExposedTopic{Offline: common.Offline, UnderMinISR: common.UnderMinISR, OfflineBefore: common.OfflineBefore})
			e.TopicsTotal += common.TopicsTotal
			e.Takers = takersOf(d.takers)
			e.Quorum = l.quorumAfter(in.Topology, d.out.Scope, d.lost)
			e.TopicsUnread = unread
			e.QuorumUnread = QuorumUnread(in.Topology) || QuorumBlind(in.Topology, d.out.Scope, d.lost)
			out = append(out, e)
		}
		return out
	}
	stops := map[PlaceKey]StopDetail{}
	for _, d := range slices.Concat(racks, machines) {
		if d.late && d.from >= 0 {
			d.detail.LateFrom = &d.from
		}
		stops[PlaceKey{d.out.Scope, d.out.Name}] = d.detail
	}
	return Exposures{Racks: done(racks), Machines: done(machines), Brokers: done(brokers), Stops: stops}
}

// noteLate keeps the leader that the copies of the place out of the ISR follow, -1 once there is no single one.
func (d *stopped) noteLate(l *layout, p *source.Partition) {
	for _, r := range p.Replicas {
		if r == p.Leader || !d.lost[r] || l.brokers[r].lost || slices.Contains(p.ISR, r) || slices.Contains(p.Adding, r) {
			continue
		}
		switch {
		case !d.late:
			d.late, d.from = true, max(p.Leader, -1)
		case d.from != p.Leader:
			d.from = -1
		}
	}
}
