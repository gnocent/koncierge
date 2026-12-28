package diag

import (
	"cmp"
	"math"
	"slices"

	"koncierge/internal/source"
)

// Codes of the state of a broker, a machine or a rack, beside StateOK and StateMute.
const (
	BrokerIsLost     = "lost"
	BrokerIsFenced   = "fenced"
	BrokerSilent     = "silent"
	BrokerTreat      = "treat"
	BrokerWatch      = "watch"
	BrokerUnmeasured = "unmeasured"
	BrokerEmpty      = "empty"
)

// Calm of a broker: what is said when there is nothing to do.
const (
	CalmCPUUnknown = "cpu_unknown" // nothing to do from what is measured, the processor not being
	CalmDrained    = "drained"     // emptied on purpose
	CalmAlike      = "alike"       // written like its neighbours
	CalmIdle       = "idle"        // nothing saturates
)

// BrokerAdviceFacts is what the advice of one broker rests on, beside the Input.
type BrokerAdviceFacts struct {
	ID int32
	// Past is a date in the past; Stale a reading too old to advise on; Incomplete one that did not see everything.
	Past, Stale, Incomplete bool
	QuorumLost              bool
	// Unmeasured says that nothing was read of it; Saturated that a threshold of disk or processor is crossed;
	// CPUUnknown that no agent gives its processor, which then cannot be said not to saturate.
	Unmeasured, Saturated, CPUUnknown bool
	// NoAgent says that the processor is unknown because no agent reads this broker nor its machine.
	NoAgent bool
	// Level is the one LevelsOf gives, and Remedy the first gesture offered for its cause, "" without any.
	Level  Level
	Remedy func(kind string) string
	// Times is what it is written over the median of its neighbours; Compared says that they are enough to judge that.
	Times    *float64
	Compared bool
	// Uneven are the measures (ids of the lot) on which it stands out above its neighbours.
	Uneven []string
	// DrainedAt is the end of the job that emptied it on purpose, 0 without one.
	DrainedAt int64
	// Written is what a broker is written and Weight what one partition is, in bytes per second; Size is of one replica.
	Written func(broker int32) (float64, bool)
	Weight  func(topic string, partition int32) (float64, bool)
	Size    func(topic string, partition int32) (int64, bool)
	// Disk is the advice about its disk, in the order it must be followed, and DiskLevel its gravity.
	Disk      []Advice
	DiskLevel string
	// Reading is that of the Input, shared by those who judge many objects; nil and it is read for this one.
	Reading *Reading
}

// The ranks of the codes of a broker, in the order of their table.
const (
	brokerRankRestart = iota
	brokerRankNetwork
	brokerRankLateCopies
	brokerRankCheckHost
	brokerRankDisk
	brokerRankIssue
	brokerRankMove
	brokerRankGiveReplicas
	brokerRankLeadersAway
)

// moveRoom is the used ratio that the disk of the target of an advised move stays under.
const moveRoom = 0.70

// BrokerAdvice gives the pill of a broker and what to do about it, the gravest first; nil when it is not judged, which
// never means that there is nothing to do.
func BrokerAdvice(in Input, f BrokerAdviceFacts) (ObjectState, []Advice) {
	mute := ObjectState{Level: StateMute, Code: BrokerUnmeasured}
	if in.Topology == nil {
		return mute, nil
	}
	r := f.Reading
	if r == nil {
		r = NewReading(in)
	}
	l := r.l
	b := l.brokers[f.ID]
	if b == nil {
		return mute, nil
	}
	silent := !b.lost && in.Stale[f.ID].Since > 0
	h := r.of(f.ID)
	replicas, late, away := h.replicas, h.late, h.away

	var all []judged
	add := func(level string, rank int, a Advice) { all = append(all, judged{a, level, rank}) }
	switch {
	case b.fenced:
		add(StateBad, brokerRankNetwork, Advice{Code: "network"})
	case b.lost:
		add(StateBad, brokerRankRestart, Advice{Code: "restart", Host: b.host, Brokers: []int32{f.ID}})
	case late > 0:
		a := Advice{Code: "late_copies", Replicas: late}
		// A partition without a leader is copied from nobody: there is then no single source.
		if !h.severalFrom && h.from >= 0 {
			from := h.from
			a.From = &from
		}
		add(StateWarn, brokerRankLateCopies, a)
	}
	// The sentence says that the others answer: one of them must.
	if silent && slices.ContainsFunc(in.Topology.Brokers, func(o source.Broker) bool { return o.ID != f.ID && in.Stale[o.ID].Since == 0 }) {
		id := f.ID
		add(StateWarn, brokerRankCheckHost, Advice{Code: "check_host", Host: b.host, Port: b.port, Broker: &id,
			Since: in.Stale[f.ID].Since, OutOfISR: late})
	}
	for _, a := range f.Disk {
		// Nothing can be configured without a quorum.
		if f.QuorumLost && a.Code == "cut_retention" {
			continue
		}
		add(f.DiskLevel, brokerRankDisk, a)
	}
	present := !b.lost && !silent
	// A reading that did not see everything may show leaders that are stale: no gesture rests on them.
	sure := !f.QuorumLost && !f.Incomplete
	if present && away > 0 && sure {
		add("", brokerRankLeadersAway, Advice{Code: "leaders_away", N: away})
	}
	if present && sure {
		if a := moveFrom(in, r, f); a != nil {
			add(StateWarn, brokerRankMove, *a)
		}
		if replicas == 0 && f.DrainedAt == 0 {
			if a := giveReplicas(in, r, f.ID); a != nil {
				add("", brokerRankGiveReplicas, *a)
			}
		}
	}
	if (f.Level.State == LevelWarn || f.Level.State == LevelBad) && !covered(f.Level.Cause, all) {
		a := Advice{Code: "issue", Kind: f.Level.Cause}
		if f.Remedy != nil {
			a.Remedy = f.Remedy(f.Level.Cause)
		}
		add(f.Level.State, brokerRankIssue, a)
	}
	// Nothing urgent is said of the only thing to do, when nothing saturates.
	if len(all) == 1 && all[0].rank == brokerRankMove && !f.Saturated && !f.CPUUnknown {
		all[0].Quiet = true
	}
	rest := slices.ContainsFunc(all, func(j judged) bool { return j.rank != brokerRankLeadersAway })
	worst, said := keep(all)

	var state ObjectState
	switch {
	case b.fenced:
		state = ObjectState{Level: StateBad, Code: BrokerIsFenced}
	case b.lost:
		state = ObjectState{Level: StateBad, Code: BrokerIsLost}
	case silent:
		state = ObjectState{Level: StateMute, Code: BrokerSilent}
	case f.Level.State == LevelBad || worst == StateBad:
		state = ObjectState{Level: StateBad, Code: BrokerTreat}
	// A reading that did not see everything is to watch: nothing says the broker is sound.
	case f.Level.State == LevelWarn || worst == StateWarn || f.Incomplete:
		state = ObjectState{Level: StateWarn, Code: BrokerWatch}
	case f.Unmeasured:
		state = mute
	case replicas == 0:
		state = ObjectState{Level: StateMute, Code: BrokerEmpty}
	default:
		state = ObjectState{Level: StateOK, Code: StateOK}
	}
	if f.Past || f.Stale {
		return state, nil
	}
	if present && f.Times != nil && *f.Times >= UnevenFrom {
		n := int(math.Floor(*f.Times))
		state.Times = &n
	}
	quiet := state.Code == StateOK || state.Code == BrokerEmpty
	if quiet && !rest {
		switch {
		case replicas == 0:
			if f.DrainedAt > 0 {
				state.Calm = CalmDrained
			}
		case f.Saturated:
		case f.CPUUnknown:
			// Its sentence stands for the whole advice: not beside the leaders to bring back.
			if len(all) == 0 {
				state.Calm, state.NoAgent = CalmCPUUnknown, f.NoAgent
			}
		case f.Compared && !slices.Contains(f.Uneven, "bytes_in"):
			state.Calm = CalmAlike
		default:
			state.Calm = CalmIdle
		}
	}
	// An empty list reads "nothing to do": it is only given when that is established.
	if len(all) == 0 && (!quiet || (replicas > 0 && f.Saturated) || (replicas == 0 && state.Calm == "")) {
		return state, nil
	}
	return state, said
}

// covered says that one of the codes already answers the problem of this kind.
func covered(cause string, all []judged) bool {
	copies := []string{KindOffline, KindUnderMinISR, KindOutOfISR}
	disk := []string{KindDiskFull, KindDiskSaturation, KindDiskImbalance, KindHostDiskFull}
	return slices.ContainsFunc(all, func(j judged) bool {
		switch j.Code {
		case "restart":
			return cause == KindBrokerLost || cause == KindMachineLost || cause == KindRackLost || slices.Contains(copies, cause)
		case "network":
			return cause == KindBrokerFenced || slices.Contains(copies, cause)
		case "late_copies":
			return slices.Contains(copies, cause)
		case "move", "give_leaders":
			// "uneven" is the level of an object that only stands out over its peers.
			return cause == KindDiskImbalance || cause == "uneven"
		case "restart_group", "repair_connector", "cut_retention", "free_disk":
			return slices.Contains(disk, cause)
		}
		return false
	})
}

// moveFrom is the partition led by the broker to move to another of its rack: the one that leaves the lower the most loaded
// of the two, in bytes written, or in bytes kept when only its disk stands out. The target is the least written.
func moveFrom(in Input, r *Reading, f BrokerAdviceFacts) *Advice {
	traffic := slices.ContainsFunc(f.Uneven, func(m string) bool { return m == "bytes_in" || m == "bytes_out" || m == "leaders" })
	if (!traffic && !slices.Contains(f.Uneven, "disk")) || f.Written == nil || f.Size == nil || (traffic && f.Weight == nil) {
		return nil
	}
	from := DiskOf(in.Topology, f.ID)
	written, known := f.Written(f.ID)
	if (traffic && !known) || (!traffic && from == nil) {
		return nil
	}
	var out *Advice
	// The advised move must leave the most loaded of the two under what the broker carries today.
	best := written
	if !traffic {
		best = from.UsedRatio
	}
	// The targets, the least written first and then the lowest number.
	type target struct {
		id      int32
		written float64
		disk    *ReplicaDisk
	}
	var targets []target
	for _, b := range r.l.ids {
		if b == f.ID || !receives(in, r.l, f.ID, b) {
			continue
		}
		w, ok := f.Written(b)
		if disk := DiskOf(in.Topology, b); ok && disk != nil {
			targets = append(targets, target{b, w, disk})
		}
	}
	slices.SortStableFunc(targets, func(a, b target) int { return cmp.Compare(a.written, b.written) })
	if len(targets) == 0 {
		return nil
	}
	for _, led := range r.of(f.ID).led {
		tp, p := led.tp, led.p
		// A move in progress would be replaced, and a partition short of a copy is left alone.
		if len(p.Adding)+len(p.Removing) > 0 || len(p.ISR) < len(p.Replicas) {
			continue
		}
		size, ok := f.Size(tp.Name, p.ID)
		if !ok {
			continue
		}
		i := slices.IndexFunc(targets, func(t target) bool {
			return !slices.Contains(p.Replicas, t.id) && t.disk.UsedRatio+float64(size)/float64(t.disk.Total) < moveRoom
		})
		if i < 0 {
			continue
		}
		to, toWritten, toDisk := targets[i].id, targets[i].written, targets[i].disk
		var after float64
		if traffic {
			w, ok := f.Weight(tp.Name, p.ID)
			if !ok || w <= 0 {
				continue
			}
			after = max(written-w, toWritten+w)
		} else {
			after = max(from.UsedRatio-float64(size)/float64(from.Total), toDisk.UsedRatio+float64(size)/float64(toDisk.Total))
		}
		if after < best {
			id, partition := f.ID, p.ID
			best, out = after, &Advice{Code: "move", Topic: tp.Name, Partition: &partition, From: &id, To: to}
		}
	}
	return out
}

// receives says that replicas may be sent to broker b from a neighbour of its rack: present, read, all its directories too.
func receives(in Input, l *layout, neighbour, b int32) bool {
	return l.brokers[b].rack == l.brokers[neighbour].rack && in.Topology.Broker(b) != nil && in.Stale[b].Since == 0 &&
		!dirsUnread(in.Topology, b)
}

// giveReplicas takes replicas for an empty broker from the neighbour of its rack that holds the most.
func giveReplicas(in Input, r *Reading, id int32) *Advice {
	l := r.l
	if !receives(in, l, id, id) {
		return nil
	}
	donor := int32(-1)
	for _, b := range l.ids {
		if b != id && l.brokers[b].rack == l.brokers[id].rack && in.Topology.Broker(b) != nil && in.Stale[b].Since == 0 &&
			r.of(b).replicas > 0 && (donor < 0 || r.of(b).replicas > r.of(donor).replicas) {
			donor = b
		}
	}
	if donor < 0 {
		return nil
	}
	return &Advice{Code: "give_replicas", Broker: &id, From: &donor, Replicas: r.of(donor).replicas}
}
