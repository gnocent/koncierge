package diag

// What a rack or a machine says: what its stop would lose, what is already wrong, and how to relieve it.

import (
	"cmp"
	"math"
	"slices"
)

// Calm of a rack or of a machine in the state ok.
const (
	CalmCanStop     = "can_stop"
	CalmNoMore      = "no_more"      // nothing more would be lost than what is offline already
	CalmUnknownStop = "unknown_stop" // the effect of the stop is not known in full
)

// The ranks of these codes in the table of the codes of a broker and of a place.
const (
	placeRestart  = 0
	placeLate     = 2
	placeOnlyCopy = 3
	placeReadOnly = 4
	placeQuorum   = 5
	placeCheck    = 6
	placeDisk     = 7
	placeIssue    = 8
	placeLeaders  = 9
	placeMove     = 10
	placeReplicas = 11
	placeAway     = 12
)

// AwayBroker is a broker lost outside the place.
type AwayBroker struct {
	ID   int32
	Rack string
}

// PlaceStopFacts is what the advice of the stop of one rack or machine rests on.
type PlaceStopFacts struct {
	// Brokers are those of the place, as on the map.
	Brokers []MapBroker
	// Away is a broker lost elsewhere, nil when there is none.
	Away *AwayBroker
	// Exposure is what the stop of the place would do, nil when not read; Stop what ExposeAll noted beside it.
	Exposure *Exposure
	Stop     StopDetail
	// Incomplete is a reading that did not see everything; QuorumLost, that nothing can be moved or elected.
	Incomplete, QuorumLost bool
}

// placeStop gives the codes of the stop and the answer to "can it stop?", "" when it cannot or when a code already
// says why not; n counts the brokers not read or the partitions offline already. The answer is only served in the
// state ok, and "it can" takes every condition read and met.
func placeStop(f PlaceStopFacts) (all []judged, calm string, n *int) {
	add := func(level string, rank int, a Advice) { all = append(all, judged{a, level, rank}) }
	var lost []int32
	var host string
	var unread, late int
	var stale *MapBroker
	for i := range f.Brokers {
		b := &f.Brokers[i]
		if b.Lost {
			if len(lost) == 0 {
				host = b.Host
			}
			lost = append(lost, b.ID)
			continue
		}
		late += b.OutOfISR
		if b.StaleSince > 0 {
			unread++
			if stale == nil || b.ID < stale.ID {
				stale = b
			}
		}
	}
	if len(lost) > 0 {
		add(StateBad, placeRestart, Advice{Code: "restart", Host: host, Brokers: ascending(lost), All: len(lost) == len(f.Brokers)})
	}
	if late > 0 {
		add(StateBad, placeLate, Advice{Code: "late_copies", Replicas: late, From: f.Stop.LateFrom})
	}
	e := f.Exposure
	quorum := ""
	if e != nil && e.Quorum != nil {
		// Lost only when even the voters whose place is not known would not make it.
		switch q := e.Quorum; {
		case q.Kept >= q.Need:
		case q.Kept+q.Unknown >= q.Need:
			quorum = "unknown"
		default:
			quorum = "lost"
		}
	}
	if e != nil {
		held := func(a Advice) Advice {
			if f.Away != nil {
				a.Wait, a.Rack = &f.Away.ID, f.Away.Rack
			}
			return a
		}
		if e.OfflineAdded > 0 {
			add(StateBad, placeOnlyCopy, held(Advice{Code: "only_copy", Topic: f.Stop.Topic, N: f.Stop.Partitions,
				Topics: f.Stop.Topics, Alone: f.Stop.Alone}))
		}
		if e.UnderMinISRAdded > 0 {
			add(StateBad, placeReadOnly, held(Advice{Code: "read_only", N: e.UnderMinISRAdded}))
		}
		if quorum == "lost" {
			add(StateBad, placeQuorum, Advice{Code: "quorum"})
		}
	}
	if stale != nil {
		add(StateWarn, placeCheck, Advice{Code: "check_host", Host: stale.Host, Port: stale.Port, Broker: &stale.ID,
			Since: stale.StaleSince, OutOfISR: stale.OutOfISR})
	}

	switch {
	case f.QuorumLost, e != nil && (e.OfflineAdded > 0 || e.UnderMinISRAdded > 0 || quorum == "lost"):
	case e == nil || f.Incomplete || unread > 0 || quorum == "unknown" || e.QuorumUnread || e.MinUnknown > 0 || e.TopicsUnread > 0:
		calm = CalmUnknownStop
		if unread > 0 {
			n = &unread
		}
	case len(all) > 0:
	case e.OfflineBefore > 0:
		calm, n = CalmNoMore, &e.OfflineBefore
	default:
		calm = CalmCanStop
	}
	return all, calm, n
}

// PlaceAdviceFacts is what the advice of one rack or machine rests on, beside the Input.
type PlaceAdviceFacts struct {
	PlaceStopFacts
	// Past is a date in the past; Stale a reading too old to advise on.
	Past, Stale bool
	// Unmeasured says that nothing was read of it; Saturated that a threshold of disk or processor is crossed;
	// CPUUnknown that the processor of one of its brokers is not measured.
	Unmeasured, Saturated, CPUUnknown bool
	// Level is the one LevelsOf gives the place, and Remedy the first gesture offered for its cause, "" without any.
	Level  Level
	Remedy func(kind string) string
	// Times is what it is written over the median of its peers; Uneven the measures on which it stands out above them.
	Times  *float64
	Uneven []string
	// BrokerUneven gives, for each broker of the place above its neighbours, how many times on each measure.
	BrokerUneven map[int32]map[string]float64
	// ToMachines says that its rack has several machines: leaders are given to the other machines.
	ToMachines bool
	// Drained is the end of the job that emptied a broker on purpose.
	Drained map[int32]int64
	// Written, Weight and Size are those of BrokerAdviceFacts.
	Written func(broker int32) (float64, bool)
	Weight  func(topic string, partition int32) (float64, bool)
	Size    func(topic string, partition int32) (int64, bool)
	// Disk is the advice about the disks of its brokers, in the order it must be followed, and DiskLevel its gravity.
	Disk      []Advice
	DiskLevel string
	// Reading is that of BrokerAdviceFacts.
	Reading *Reading
}

// traffic are the measures that a move of a leader relieves: a disk that alone stands out says nothing of a place.
var traffic = []string{"bytes_in", "bytes_out", "leaders"}

// PlaceAdvice gives the pill of a rack or of a machine and what to do about it, the gravest first; nil when it is not
// judged, which never means that there is nothing to do.
func PlaceAdvice(in Input, f PlaceAdviceFacts) (ObjectState, []Advice) {
	if in.Topology == nil || len(f.Brokers) == 0 {
		return ObjectState{Level: StateMute, Code: BrokerUnmeasured}, nil
	}
	// A disk imbalance crosses no threshold.
	if f.Level.Cause == KindDiskImbalance {
		f.Level = Level{State: LevelOK}
	}
	all, calm, n := placeStop(f.PlaceStopFacts)
	r := f.Reading
	if r == nil {
		r = NewReading(in)
	}
	add := func(level string, rank int, a Advice) { all = append(all, judged{a, level, rank}) }
	for _, a := range f.Disk {
		// Nothing can be configured without a quorum.
		if f.QuorumLost && a.Code == "cut_retention" {
			continue
		}
		add(f.DiskLevel, placeDisk, a)
	}
	replicas, silent := 0, false
	for _, b := range f.Brokers {
		replicas += b.Replicas
		silent = silent || !b.Lost && b.StaleSince > 0
	}
	// A reading that did not see everything may show leaders that are stale: no gesture rests on them.
	if !f.QuorumLost && !f.Incomplete {
		if a := giveLeaders(in, r, f); a != nil {
			add(StateWarn, placeLeaders, *a)
		} else if a := relieve(in, r, f); a != nil {
			add(StateWarn, placeMove, *a)
		}
		if a := fill(in, r, f); a != nil {
			add("", placeReplicas, *a)
		}
		if away := leadersAway(r, f); away > 0 {
			add("", placeAway, Advice{Code: "leaders_away", N: away})
		}
	}
	if (f.Level.State == LevelWarn || f.Level.State == LevelBad) && !covered(f.Level.Cause, all) {
		a := Advice{Code: "issue", Kind: f.Level.Cause}
		if f.Remedy != nil {
			a.Remedy = f.Remedy(f.Level.Cause)
		}
		add(f.Level.State, placeIssue, a)
	}
	// Nothing urgent is said of the only thing to do, when nothing saturates.
	if len(all) == 1 && all[0].rank >= placeLeaders && all[0].rank <= placeReplicas && !f.Saturated && !f.CPUUnknown {
		all[0].Quiet = true
	}
	worst, said := keep(all)

	var state ObjectState
	switch {
	case f.Level.State == LevelBad || worst == StateBad:
		state = ObjectState{Level: StateBad, Code: BrokerTreat}
	// A silent broker and a reading that did not see everything are to watch: nothing says the place is sound.
	case f.Level.State == LevelWarn || worst == StateWarn || silent || f.Incomplete:
		state = ObjectState{Level: StateWarn, Code: BrokerWatch}
	case f.Unmeasured || f.Level.State == LevelMute:
		state = ObjectState{Level: StateMute, Code: BrokerUnmeasured}
	case replicas == 0:
		state = ObjectState{Level: StateMute, Code: BrokerEmpty}
	default:
		state = ObjectState{Level: StateOK, Code: StateOK}
	}
	if f.Past || f.Stale {
		return state, nil
	}
	if f.Times != nil && *f.Times >= UnevenFrom && slices.ContainsFunc(f.Brokers, func(b MapBroker) bool { return !b.Lost }) {
		times := int(math.Floor(*f.Times))
		state.Times = &times
	}
	if state.Code == StateOK || state.Code == BrokerEmpty || calm == CalmUnknownStop && f.Incomplete {
		state.Calm, state.N = calm, n
	}
	// An empty list reads "nothing to do": it is only given when that is established.
	if state.Code == BrokerUnmeasured || len(all) == 0 && state.Calm == "" {
		return state, nil
	}
	return state, said
}

// giveLeaders takes leadership away from a place that stands out: the broker and the topic of which it leads the most,
// in bytes written, or in partitions when only the leaders stand out. One of them must have a copy to hand over to.
func giveLeaders(in Input, r *Reading, f PlaceAdviceFacts) *Advice {
	l := r.l
	if !slices.ContainsFunc(f.Uneven, func(m string) bool { return slices.Contains(traffic, m) }) {
		return nil
	}
	here := map[int32]bool{}
	for _, b := range f.Brokers {
		here[b.ID] = true
	}
	byBytes := slices.Contains(f.Uneven, "bytes_in") || slices.Contains(f.Uneven, "bytes_out")
	var out *Advice
	best := 0.0
	for _, b := range f.Brokers {
		if b.Lost || b.StaleSince > 0 {
			continue
		}
		// The partitions it leads follow one another by topic.
		for led := r.of(b.ID).led; len(led) > 0; {
			tp := led[0].tp
			count, weight, movable := 0, 0.0, false
			for ; len(led) > 0 && led[0].tp == tp; led = led[1:] {
				p := led[0].p
				if len(p.Adding)+len(p.Removing) > 0 {
					continue
				}
				count++
				if byBytes && f.Weight != nil {
					w, _ := f.Weight(tp.Name, p.ID)
					weight += w
				} else {
					weight++
				}
				movable = movable || slices.ContainsFunc(p.ISR, func(rid int32) bool {
					return !here[rid] && l.brokers[rid] != nil && in.Topology.Broker(rid) != nil && in.Stale[rid].Since == 0
				})
			}
			if movable && weight > best {
				id := b.ID
				best, out = weight, &Advice{Code: "give_leaders", Broker: &id, Topic: tp.Name, Leaders: count, To: "rack"}
				if f.ToMachines {
					out.To = "machine"
				}
			}
		}
	}
	return out
}

// relieve moves one partition away from the broker of the place that stands out the most on its traffic, to one decimal,
// then the lowest number.
func relieve(in Input, r *Reading, f PlaceAdviceFacts) *Advice {
	var chosen *MapBroker
	var measures []string
	most := 0.0
	for i := range f.Brokers {
		b := &f.Brokers[i]
		if b.Lost || b.StaleSince > 0 {
			continue
		}
		var odd []string
		far := 0.0
		for _, m := range traffic {
			if times, ok := f.BrokerUneven[b.ID][m]; ok {
				odd, far = append(odd, m), max(far, math.Round(times*10))
			}
		}
		if len(odd) > 0 && (chosen == nil || cmp.Or(cmp.Compare(far, most), cmp.Compare(chosen.ID, b.ID)) > 0) {
			chosen, measures, most = b, odd, far
		}
	}
	if chosen == nil {
		return nil
	}
	return moveFrom(in, r, BrokerAdviceFacts{ID: chosen.ID, Uneven: measures, Written: f.Written, Weight: f.Weight, Size: f.Size})
}

// fill gives replicas to the first broker of the place that holds none and was not emptied on purpose.
func fill(in Input, r *Reading, f PlaceAdviceFacts) *Advice {
	var empty []int32
	for _, b := range f.Brokers {
		if !b.Lost && b.Replicas == 0 && f.Drained[b.ID] == 0 && r.of(b.ID).replicas == 0 {
			empty = append(empty, b.ID)
		}
	}
	for _, id := range ascending(empty) {
		if a := giveReplicas(in, r, id); a != nil {
			return a
		}
	}
	return nil
}

// leadersAway counts the partitions that a broker of the place should lead and does not.
func leadersAway(r *Reading, f PlaceAdviceFacts) int {
	away := 0
	for _, b := range f.Brokers {
		if !b.Lost && b.StaleSince == 0 {
			away += r.of(b.ID).away
		}
	}
	return away
}
