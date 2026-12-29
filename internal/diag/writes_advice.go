package diag

import (
	"cmp"
	"math"
	"slices"
)

// Thresholds of the follower that stands out.
const (
	followerLeaderMs  = 5.0  // its time as a leader, at least, in ms...
	followerLeaderX   = 3.0  // ...and this many times the median of the others
	followShare       = 0.10 // a broker follows another from this part of the partitions the other leads
	maxFetchers       = 4
	networkRacksAfter = 4 // fetchers from which the network between racks is looked at
	threadsBusy       = 0.70
)

var stateRank = map[string]int{WriteQuiet: 1, WriteOK: 2, WriteHigh: 3, WriteSlow: 4}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// advised says whether a broker gets an advice: it is slow, or high with no verdict.
func advised(s string) bool { return s == WriteSlow || s == WriteHigh }

func median(v []float64) float64 {
	slices.Sort(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}

// leaderStands says a broker takes 5 ms or more as a leader, and three times the median of the others.
func leaderStands(f WriteBroker, brokers []WriteBroker) bool {
	_, ok := leaderOver(f, brokers)
	return ok
}

// leaderOver is the median of the time of the other leaders, when that of a broker stands out against it.
func leaderOver(f WriteBroker, brokers []WriteBroker) (others float64, ok bool) {
	var leaders []float64
	for _, o := range brokers {
		if o.ID != f.ID && !o.Silent && !o.Empty && !quietWrites(o) && o.Steps.Leader != nil {
			leaders = append(leaders, *o.Steps.Leader)
		}
	}
	if quietWrites(f) || f.Steps.Leader == nil || len(leaders) == 0 {
		return 0, false
	}
	others = median(leaders)
	return others, *f.Steps.Leader >= followerLeaderMs && *f.Steps.Leader >= followerLeaderX*others
}

// standingFollower is the one broker that stands out among the followers of at least half of the brokers that wait for their
// copies, and that has none out of its ISR; ok is false in doubt (none, or several). Its time as a leader says first; failing
// that, the elimination.
func standingFollower(in WriteInput, brokers []WriteBroker, states []string, waiting []int32) (int32, bool) {
	if len(waiting) == 0 {
		return 0, false
	}
	seen := map[int32]map[int32]bool{} // follower -> the waiting leaders whose ISR holds it
	for _, l := range in.Links {
		if l.Partitions > 0 && slices.Contains(waiting, l.Leader) {
			if seen[l.Follower] == nil {
				seen[l.Follower] = map[int32]bool{}
			}
			seen[l.Follower][l.Leader] = true
		}
	}
	var found []WriteBroker
	for _, f := range brokers {
		if 2*len(seen[f.ID]) < len(waiting) || f.Silent || f.Empty {
			continue
		}
		if leaderStands(f, brokers) {
			found = append(found, f)
		}
	}
	switch {
	case len(found) == 1 && !found[0].Unsynced:
		return found[0].ID, true
	case len(found) == 0:
		return eliminated(brokers, states, in.Links, waiting)
	}
	return 0, false
}

// eliminated is the follower that is left when the brokers that wait are explained by a copy they have in common. A broker is
// suspect if it follows all the brokers that wait (itself apart, two at least). It is cleared if it also follows a broker, other than
// itself, that is ok, whose copies take a known time over 0 (in acks=1 it proves nothing) and that is not at three times its habit.
// It is named only if one suspect is left, not empty, not mute, with no copy out of the ISR or in reassignment. states are those of brokers.
func eliminated(brokers []WriteBroker, states []string, links []WriteLink, waiting []int32) (int32, bool) {
	led := map[int32]int{}
	count := map[[2]int32]int{} // leader, follower
	for _, l := range links {
		if l.Partitions > 0 && l.Leader != l.Follower {
			count[[2]int32{l.Leader, l.Follower}] = l.Partitions
			led[l.Leader] = max(led[l.Leader], l.Partitions)
		}
	}
	for _, b := range brokers {
		if b.Led > 0 {
			led[b.ID] = b.Led
		}
	}
	follows := func(f, l int32) bool {
		n := count[[2]int32{l, f}]
		return n > 0 && led[l] > 0 && float64(n) >= followShare*float64(led[l])
	}
	var left []WriteBroker
	for _, f := range brokers {
		if f.Empty {
			continue
		}
		n, all := 0, true
		for _, w := range waiting {
			if w != f.ID {
				n++
				all = all && follows(f.ID, w)
			}
		}
		if n < 2 || !all {
			continue
		}
		cleared := false
		for i, l := range brokers {
			if l.ID == f.ID || states[i] != WriteOK || !follows(f.ID, l.ID) || l.Steps.Copies == nil || *l.Steps.Copies <= 0 {
				continue
			}
			m := l.Mean5
			if m == nil {
				m = l.Mean
			}
			if m != nil && l.Usual != nil && *l.Usual > 0 && *m >= writeFactor**l.Usual {
				continue
			}
			cleared = true
			break
		}
		if !cleared {
			left = append(left, f)
		}
	}
	if len(left) != 1 || left[0].Unsynced || left[0].Silent || left[0].Empty {
		return 0, false
	}
	return left[0].ID, true
}

// keptName is the follower the brokers that wait were waiting for at the last pass, when none stands out now: of those that were
// named, all had the same one, still there, not empty, with no copy out of the ISR, and in the ISR of a partition of each of them.
func keptName(in WriteInput, brokers []WriteBroker, waiting []int32) (int32, bool) {
	var f int32
	var named []int32
	for _, w := range waiting {
		n, ok := in.Named[w]
		if !ok {
			continue
		}
		if len(named) > 0 && n != f {
			return 0, false
		}
		f = n
		named = append(named, w)
	}
	if len(named) == 0 {
		return 0, false
	}
	i := slices.IndexFunc(brokers, func(b WriteBroker) bool { return b.ID == f })
	if i < 0 || brokers[i].Empty || brokers[i].Unsynced {
		return 0, false
	}
	for _, w := range named {
		if !slices.ContainsFunc(in.Links, func(l WriteLink) bool { return l.Leader == w && l.Follower == f && l.Partitions > 0 }) {
			return 0, false
		}
	}
	return f, true
}

// nextFetchers is the value after the current one: doubled, at most 4.
func nextFetchers(cur int) int { return min(2*cur, maxFetchers) }

func cpuFull(b WriteBroker) bool { return b.CPU != nil && *b.CPU >= CPUWarn }

// machineFull says the machine of a broker is at CPUWarn or more while the process of the broker is not: more threads would not help.
func machineFull(b WriteBroker) bool { return b.Machine != nil && *b.Machine >= CPUWarn }

// relieveMachineOf is the advice to lighten the machine of a broker.
func relieveMachineOf(b WriteBroker) *WriteAdvice {
	id := b.ID
	return &WriteAdvice{Code: "relieve", Broker: &id, Machine: true}
}

// threadsMayHelp says that more threads can be advised to a broker: its machine is read (its own processor is the machine's, or the
// agent of the host says it), or it does not share it. Otherwise another broker there may be what takes the processor.
func threadsMayHelp(b WriteBroker) bool {
	return !b.SharesMachine || b.CPUOfMachine || b.Machine != nil
}

// fetchersOf is the lowest and highest num.replica.fetchers of the brokers that hold a partition; ok is false when one of them is not
// read, or none holds one. The command of the advice holds for the whole cluster and wins over server.properties: a figure is quoted
// only when every broker has the same.
func fetchersOf(brokers []WriteBroker) (low, high int, ok bool) {
	for _, b := range brokers {
		if b.Empty {
			continue
		}
		if b.Fetchers == nil {
			return 0, 0, false
		}
		if !ok {
			low, high, ok = *b.Fetchers, *b.Fetchers, true
		}
		low, high = min(low, *b.Fetchers), max(high, *b.Fetchers)
	}
	return low, high, ok
}

// occupied says a pool of threads is busy at 70 % or more; false when it is not read.
func occupied(free *float64) bool { return free != nil && 1-*free >= threadsBusy }

// relieveOf is the advice to lighten a broker: its processor is full, more threads would not help.
func relieveOf(b WriteBroker, brokers []WriteBroker) *WriteAdvice {
	id := b.ID
	return &WriteAdvice{Code: "relieve", Broker: &id, Times: timesOf(b.Lots, othersLots(b.ID, brokers), false), Machine: b.CPUOfMachine}
}

// threadsAdvice is the advice for a broker whose longest step waits on a pool of threads (handlers for the queue, network for the
// response), in this order: its processor or its machine full, lighten it; its processor not read, look at it (check_cpu); threads
// busy, double them, unless another broker may be what takes the processor of the machine (check_cpu on the machine, with the
// setting to try after); threads free or not read, the processor of the broker is no cause: its machine if it is not read
// (check_cpu on the machine), else the pauses (check_gc).
func threadsAdvice(b WriteBroker, brokers []WriteBroker, free *float64, code, key string, threads *int) *WriteAdvice {
	id := b.ID
	switch {
	case cpuFull(b):
		return relieveOf(b, brokers)
	case machineFull(b):
		return relieveMachineOf(b)
	case b.CPU == nil:
		return &WriteAdvice{Code: "check_cpu", Broker: &id}
	case occupied(free):
		if !threadsMayHelp(b) {
			return &WriteAdvice{Code: "check_cpu", Broker: &id, Key: key, Machine: true}
		}
		var v *int
		if threads != nil {
			v = ptr(2 * *threads)
		}
		return &WriteAdvice{Code: code, Broker: &id, Key: key, Value: v}
	case b.Machine == nil && !b.CPUOfMachine:
		return &WriteAdvice{Code: "check_cpu", Broker: &id, Machine: true}
	}
	return &WriteAdvice{Code: "check_gc", Broker: &id}
}

// adviceOf says what to do for a broker whose longest step is step; follower is the one named, if any, which the advice then bears on.
// Threads are doubled only when they are busy (see threadsAdvice).
func adviceOf(b WriteBroker, step string, follower *WriteBroker, brokers []WriteBroker) *WriteAdvice {
	id := b.ID
	switch step {
	case StepQueue:
		return threadsAdvice(b, brokers, b.HandlersFree, "handlers", "num.io.threads", b.Handlers)
	case StepLeader:
		switch {
		case cpuFull(b):
			return relieveOf(b, brokers)
		case machineFull(b):
			return relieveMachineOf(b)
		}
		return &WriteAdvice{Code: "leader_disk", Broker: &id}
	case StepCopies:
		switch {
		case follower != nil && cpuFull(*follower):
			return relieveOf(*follower, brokers)
		case follower != nil && machineFull(*follower):
			return relieveMachineOf(*follower)
		case follower != nil:
			a := &WriteAdvice{Code: "follower", Broker: &follower.ID, Times: followerTimes(follower.ID, brokers)}
			if others, ok := leaderOver(*follower, brokers); ok {
				a.LeaderMs, a.OthersMs = follower.Steps.Leader, &others
			}
			return a
		}
		low, high, known := fetchersOf(brokers)
		if known && low >= networkRacksAfter {
			return &WriteAdvice{Code: "network_racks"}
		}
		a := &WriteAdvice{Code: "fetchers", Key: "num.replica.fetchers"}
		if known && low == high { // unknown or different from a broker to another: no figure, which could lower a setting
			a.Value = ptr(nextFetchers(low))
		}
		return a
	case StepResponse:
		return threadsAdvice(b, brokers, b.NetworksFree, "networks", "num.network.threads", b.Networks)
	}
	return nil
}

// adviseWrites fills the advice, the follower waited for and the cause of the cluster, and its state.
func adviseWrites(in WriteInput, brokers []WriteBroker, outs []WriteBrokerOut, res *WriteResult) {
	// Those that wait for their copies: the slow ones; the ones that are high only when none is slow (brokers that are always long
	// would drown the slow ones).
	var waiting, highWaiting []int32
	for i, o := range outs {
		switch {
		case o.State == WriteSlow && o.Step == StepCopies:
			waiting = append(waiting, brokers[i].ID)
		case o.State == WriteHigh && o.Step == StepCopies:
			highWaiting = append(highWaiting, brokers[i].ID)
		}
	}
	if len(waiting) == 0 {
		waiting = highWaiting
	}
	states := make([]string, len(outs))
	for i, o := range outs {
		states[i] = o.State
	}
	var follower *int32
	var fb *WriteBroker // the broker named, whose advice the others bear
	// kept says that the name is the one of the last pass, not a designation of this one: it holds for the brokers that were named by it only.
	kept := false
	if f, ok := standingFollower(in, brokers, states, waiting); ok {
		follower = &f
		fb = &brokers[slices.IndexFunc(brokers, func(b WriteBroker) bool { return b.ID == f })]
	} else if f, ok := keptName(in, brokers, waiting); ok {
		kept = true
		follower = &f
		fb = &brokers[slices.IndexFunc(brokers, func(b WriteBroker) bool { return b.ID == f })]
	}
	type key struct {
		named  bool
		broker int32
		step   string
	}
	causes := map[key][]int32{}
	// names says the name of the follower holds for a broker.
	names := func(id int32) bool {
		n, ok := in.Named[id]
		return follower != nil && (!kept || ok && n == *follower)
	}
	for i, o := range outs {
		b := brokers[i]
		if advised(o.State) && o.Step != "" {
			var named *int32
			self := false
			if o.Step == StepCopies && names(b.ID) && slices.ContainsFunc(in.Links, func(l WriteLink) bool {
				return l.Leader == b.ID && l.Follower == *follower && l.Partitions > 0
			}) {
				named = follower
				outs[i].WaitsFor = named
			}
			switch {
			case fb != nil && b.ID == fb.ID:
				// the one named carries it: it lightens itself, or its disk is looked at, whatever its longest step; a copy of its own
				// that is slow does not make a second cause without a name
				switch {
				case cpuFull(b):
					outs[i].Advice = relieveOf(b, brokers)
				case machineFull(b):
					outs[i].Advice = relieveMachineOf(b)
				case leaderStands(b, brokers):
					outs[i].Advice = &WriteAdvice{Code: "leader_disk", Broker: &b.ID}
				default:
					outs[i].Advice = adviceOf(b, o.Step, nil, brokers)
				}
				self = true
			case named != nil:
				outs[i].Advice = adviceOf(b, o.Step, fb, brokers)
			default:
				outs[i].Advice = adviceOf(b, o.Step, nil, brokers)
			}
			if o.State == WriteSlow && !self {
				k := key{step: o.Step}
				if o.Step != StepCopies {
					k = key{true, b.ID, o.Step}
				}
				if named != nil {
					k = key{true, *named, o.Step}
				}
				causes[k] = append(causes[k], b.ID)
			}
		} else if names(b.ID) && o.State == WriteOK && o.Step == StepCopies && waitsAlready(b, o, in, *follower) {
			outs[i].WaitsFor = follower
			k := key{true, *follower, StepCopies}
			causes[k] = append(causes[k], b.ID)
		} else if o.ThrottleMs != nil && *o.ThrottleMs >= in.throttleMs() && o.State == WriteOK {
			outs[i].Advice = &WriteAdvice{Code: "quota", Broker: &b.ID}
		}
		if stateRank[o.State] > stateRank[res.State] {
			res.State = o.State
		}
	}
	var best key
	for k, w := range causes {
		bk := causes[best]
		if len(w) > len(bk) || len(w) == len(bk) && (len(bk) == 0 || cmp.Or(cmp.Compare(b2i(!k.named), b2i(!best.named)), cmp.Compare(k.broker, best.broker), cmp.Compare(k.step, best.step)) < 0) {
			best = k
		}
	}
	if w := causes[best]; len(w) > 0 {
		slices.Sort(w)
		c := &WriteCause{Step: best.step, Waiting: w}
		if best.named {
			c.Broker = &best.broker
		}
		res.Cause = c
	}
}

// waitsAlready says a broker under the limit but at three times its habit or more, whose longest step is the copies, and that shares
// a partition with the follower: it waits for it too, with no advice.
func waitsAlready(b WriteBroker, o WriteBrokerOut, in WriteInput, follower int32) bool {
	m := b.Mean5
	if m == nil {
		m = b.Mean
	}
	if m == nil || b.Usual == nil || *b.Usual <= 0 || *m < writeFactor**b.Usual {
		return false
	}
	return slices.ContainsFunc(in.Links, func(l WriteLink) bool { return l.Leader == b.ID && l.Follower == follower && l.Partitions > 0 })
}

// timesFrom is the number of times a broker carries more than the others from which it is said.
const timesFrom = 1.5

// timesOf is value over the reference (the median of the others, or their mean), to one decimal; nil under timesFrom or when either is unknown.
func timesOf(value *float64, others []float64, byMedian bool) *float64 {
	if value == nil || len(others) == 0 {
		return nil
	}
	ref := 0.0
	if byMedian {
		ref = median(slices.Clone(others))
	} else {
		for _, v := range others {
			ref += v
		}
		ref /= float64(len(others))
	}
	if ref <= 0 || *value/ref < timesFrom {
		return nil
	}
	return ptr(math.Round(*value/ref*10) / 10)
}

// othersLots are the lots a second of the brokers that speak, but id.
func othersLots(id int32, brokers []WriteBroker) []float64 {
	var out []float64
	for _, o := range brokers {
		if o.ID != id && !o.Silent && !o.Empty && o.Lots != nil {
			out = append(out, *o.Lots)
		}
	}
	return out
}

// followerTimes is how many times more replicas the follower carries than the median of the other brokers.
func followerTimes(id int32, brokers []WriteBroker) *float64 {
	var others []float64
	var mine *float64
	for _, o := range brokers {
		if o.ID == id {
			mine = ptr(float64(o.Replicas))
		} else {
			others = append(others, float64(o.Replicas))
		}
	}
	return timesOf(mine, others, true)
}
