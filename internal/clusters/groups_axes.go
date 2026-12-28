package clusters

import (
	"cmp"
	"maps"
	"slices"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The axes of the board of the consumer groups: on how many machines, subnets, brokers and topics the late partitions sit.
// A share group counts on the topics alone: several of its members read one partition.

// lateHostsMax bounds the machines that a late row names.
const lateHostsMax = 3

type axisCount struct {
	Late  int `json:"late"`
	Total int `json:"total"`
	// ByTopic: at a date the age is kept by topic only, so the late values are those that carry a partition of a late pair.
	ByTopic bool `json:"by_topic,omitempty"`
}

type boardAxes struct {
	Host   axisCount `json:"host"`
	Subnet axisCount `json:"subnet"`
	Broker axisCount `json:"broker"`
	Topic  axisCount `json:"topic"`
}

// lateHost is a machine that holds late partitions of a group, with what it reads of them all and what is written to them, msg/s.
type lateHost struct {
	Host     string   `json:"host"`
	Read     *float64 `json:"read,omitempty"`
	Produced *float64 `json:"produced,omitempty"`
}

// addSpeeds adds the speeds of a partition: what is written to it counts only where what is read of it is known, so that
// the two compare.
func addSpeeds(read, produced **float64, r, p *float64) {
	if r != nil {
		*read, *produced = addKnown(*read, r), addKnown(*produced, p)
	}
}

// axisPosition is one partition of a late group, live: its holder, the age of its oldest unread message (ms, 0 when it is
// not known or nothing waits) and its speeds, msg/s.
type axisPosition struct {
	Topic          string
	Partition      int32
	Member         string
	Age            int64
	Lag            int64
	LagUnknown     bool
	Read, Produced *float64
}

// axisValues are the values of an axis, and those of them that are late.
type axisValues[T comparable] struct{ all, late map[T]bool }

func newAxisValues[T comparable]() axisValues[T] {
	return axisValues[T]{map[T]bool{}, map[T]bool{}}
}

func (a axisValues[T]) add(v T, late bool) {
	a.all[v] = true
	if late {
		a.late[v] = true
	}
}

func (a axisValues[T]) count(byTopic bool) axisCount {
	return axisCount{Late: len(a.late), Total: len(a.all), ByTopic: byTopic}
}

// groupAxes counts the axes over the groups of kept (nil: the whole cluster), and names the machines of each late one. late are the late groups,
// lines the pairs group-topic. Live, positions are those of the late groups; at a date there is none, and the pairs say
// what is late.
func groupAxes(topo *source.Topology, lines []diag.GroupLag, late map[string]bool, live bool, positions map[string][]axisPosition, kept map[string]bool) (boardAxes, map[string][]lateHost) {
	hosts, subnets, brokers, topics := newAxisValues[string](), newAxisValues[string](), newAxisValues[int32](), newAxisValues[string]()
	out := func(group string) bool { return kept != nil && !kept[group] }
	machine := func(host string, isLate bool) {
		if host = diag.CleanHost(host); host == "" {
			return
		}
		hosts.add(host, isLate)
		if net, ok := diag.NetOf(host, 24); ok {
			subnets.add(net, isLate)
		}
	}
	leader := func(p source.Partition, isLate bool) {
		if p.Leader >= 0 {
			brokers.add(p.Leader, isLate)
		}
	}
	for i := range topo.Groups {
		if g := &topo.Groups[i]; g.Type != "share" && !out(g.Name) {
			for _, m := range g.Members {
				if len(m.Assigned) > 0 {
					machine(m.ClientHost, false)
				}
			}
		}
	}
	for _, l := range lines {
		if out(l.Group) {
			continue
		}
		isLate := late[l.Group] && l.Behind != nil && l.Behind.Age() >= lateAgeMs
		topics.add(l.Topic, isLate)
		g, tp := topo.Group(l.Group), topo.Topic(l.Topic)
		if tp == nil || (g != nil && g.Type == "share") {
			continue
		}
		byTopic := isLate && !live
		for _, p := range tp.Partitions {
			leader(p, byTopic)
		}
		if byTopic && g != nil {
			for _, m := range g.Members {
				if len(m.Assigned[l.Topic]) > 0 {
					machine(m.ClientHost, true)
				}
			}
		}
	}
	named := map[string][]lateHost{}
	for name, list := range positions {
		g := topo.Group(name)
		if g == nil || g.Type == "share" || out(name) {
			continue
		}
		hostOf := map[string]string{}
		for _, m := range g.Members {
			hostOf[m.ID] = diag.CleanHost(m.ClientHost)
		}
		type held struct {
			lateHost
			age, lag int64
		}
		on := map[string]*held{}
		for _, po := range list {
			isLate := po.Age >= lateAgeMs
			if tp := topo.Topic(po.Topic); isLate && tp != nil {
				if i := slices.IndexFunc(tp.Partitions, func(p source.Partition) bool { return p.ID == po.Partition }); i >= 0 {
					leader(tp.Partitions[i], true)
				}
			}
			host := hostOf[po.Member]
			if host == "" {
				continue
			}
			h := on[host]
			if h == nil {
				h = &held{lateHost: lateHost{Host: host}}
				on[host] = h
			}
			addSpeeds(&h.Read, &h.Produced, po.Read, po.Produced)
			if isLate {
				machine(host, true)
				h.age, h.lag = max(h.age, po.Age), h.lag+po.Lag
			}
		}
		var worst []*held
		for _, h := range on {
			if h.age > 0 {
				worst = append(worst, h)
			}
		}
		slices.SortFunc(worst, func(a, b *held) int {
			return cmp.Or(cmp.Compare(b.age, a.age), cmp.Compare(b.lag, a.lag), cmp.Compare(a.Host, b.Host))
		})
		for _, h := range worst[:min(len(worst), lateHostsMax)] {
			named[name] = append(named[name], h.lateHost)
		}
	}
	return boardAxes{hosts.count(!live), subnets.count(!live), brokers.count(!live), topics.count(false)}, named
}

// boardValuesMax bounds the late values of an axis that the board gives, restNamesMax the names of the others.
const (
	boardValuesMax = 60
	restNamesMax   = 3
)

// valueFigures are what some partitions of an axis say, each left out when it is not known: those late, what is not read, and
// the speeds in msg/s.
type valueFigures struct {
	Late     *int     `json:"late,omitempty"`
	Lag      *int64   `json:"lag,omitempty"`
	Produced *float64 `json:"produced,omitempty"`
	Read     *float64 `json:"read,omitempty"`
}

// valueGroup is a late group on a value: Of counts the values of the axis it has, LateOf those where it is late, the empty
// value in neither.
type valueGroup struct {
	Name string `json:"name"`
	valueFigures
	Of     int `json:"of"`
	LateOf int `json:"late_of"`
}

// boardValue is a late value of an axis, the sum of the groups late on it. An empty value holds the partitions that no member
// holds, Manual those of the groups that assign theirs themselves.
type boardValue struct {
	Value      string `json:"value"`
	Manual     bool   `json:"manual,omitempty"`
	Partitions int    `json:"partitions"`
	valueFigures
	Groups []valueGroup `json:"groups"`
}

// boardRest are the values of the kept groups where none of them is late.
type boardRest struct {
	Count int      `json:"count"`
	Names []string `json:"names,omitempty"`
}

// BoardValues is exported for its embedding in the answer to be read back.
type BoardValues struct {
	Values []boardValue `json:"values"`
	More   int          `json:"more,omitempty"`
	Rest   boardRest    `json:"rest"`
}

// axisInput is what the values of an axis are read from: kept are the groups of the filters in the order of the board, late
// the late groups; rates and rateUnknown are those of the topics, positions those of the late groups, live only.
type axisInput struct {
	topo         *source.Topology
	lines        []diag.GroupLag
	rates        map[string]float64
	rateUnknown  map[string]bool
	live         bool
	positions    map[string][]axisPosition
	kept         []string
	late, manual map[string]bool
}

type valueKey struct {
	value  string
	manual bool
}

type partitionID struct {
	topic string
	id    int32
}

// groupValue is what one group has on one value: its figures, and its partitions there, true when late.
type groupValue struct {
	valueFigures
	partitions map[partitionID]bool
	late       bool
}

// valuesOfGroup gives the values of an axis that a group has.
func (in *axisInput) valuesOfGroup(by string, g *source.Group, lines []diag.GroupLag) map[valueKey]*groupValue {
	out := map[valueKey]*groupValue{}
	on := func(value string, manual bool) *groupValue {
		k := valueKey{value, manual}
		if out[k] == nil {
			out[k] = &groupValue{partitions: map[partitionID]bool{}}
		}
		return out[k]
	}
	// keyed gives the value of a partition on the axis, not ok when it has none.
	leaders := map[partitionID]int32{}
	for _, l := range lines {
		if tp := in.topo.Topic(l.Topic); tp != nil {
			for _, p := range tp.Partitions {
				leaders[partitionID{tp.Name, p.ID}] = p.Leader
			}
		}
	}
	hostOf := map[string]string{}
	for _, m := range g.Members {
		hostOf[m.ID] = diag.CleanHost(m.ClientHost)
	}
	keyed := func(id partitionID, member string) (*groupValue, bool) {
		if by == "broker" {
			leader, ok := leaders[id]
			if !ok || leader < 0 {
				return nil, false
			}
			return on(strconv.Itoa(int(leader)), false), true
		}
		host := hostOf[member]
		if host == "" {
			if membersUnknown(g, in.live) { // not "no member": nothing is known of them
				return nil, false
			}
			return on("", in.manual[g.Name]), true
		}
		if by == "host" {
			return on(host, false), true
		}
		net, ok := diag.NetOf(host, 24)
		if !ok {
			return nil, false
		}
		return on(net, false), true
	}
	switch {
	case by == "topic":
		for _, l := range lines {
			v := on(l.Topic, false)
			v.late = l.Behind != nil && l.Behind.Age() >= lateAgeMs
			if l.Unreadable == "" {
				v.Lag = &l.Lag
			}
			if !l.RateUnknown {
				v.Read = &l.Rate
				if rate, ok := in.rates[l.Topic]; ok && !in.rateUnknown[l.Topic] {
					v.Produced = &rate
				}
			}
			if tp := in.topo.Topic(l.Topic); tp != nil {
				for _, p := range tp.Partitions {
					v.partitions[partitionID{tp.Name, p.ID}] = false
				}
			}
		}
		// The late partitions are those of the positions, which a share group and a view at a date have not.
		if list, ok := in.positions[g.Name]; ok {
			for _, v := range out {
				v.Late = new(int)
			}
			for _, po := range list {
				if v := out[valueKey{value: po.Topic}]; v != nil && po.Age >= lateAgeMs {
					v.partitions[partitionID{po.Topic, po.Partition}] = true
					*v.Late++
				}
			}
		}
	case g.Type == "share":
	case in.live:
		for _, po := range in.positions[g.Name] {
			id := partitionID{po.Topic, po.Partition}
			v, ok := keyed(id, po.Member)
			if !ok {
				continue
			}
			isLate := po.Age >= lateAgeMs
			v.partitions[id] = isLate
			if v.Late == nil {
				v.Late = new(int)
			}
			if isLate {
				v.late = true
				*v.Late++
			}
			if !po.LagUnknown {
				v.Lag = addKnown(v.Lag, &po.Lag)
			}
			addSpeeds(&v.Read, &v.Produced, po.Read, po.Produced)
		}
	default: // at a date: the values that carry a partition of a late pair
		owner := ownerOf(g)
		for _, l := range lines {
			tp := in.topo.Topic(l.Topic)
			isLate := l.Behind != nil && l.Behind.Age() >= lateAgeMs
			if tp == nil {
				continue
			}
			for _, p := range tp.Partitions {
				id := partitionID{tp.Name, p.ID}
				if v, ok := keyed(id, owner[source.PartitionKey(tp.Name, p.ID)]); ok {
					v.partitions[id] = isLate
					v.late = v.late || isLate
				}
			}
		}
	}
	return out
}

// axisValuesOf gives the late values of an axis for the kept groups, in the order of their first late group, and the others.
func axisValuesOf(by string, in axisInput) *BoardValues {
	lines := map[string][]diag.GroupLag{}
	for _, l := range in.lines {
		lines[l.Group] = append(lines[l.Group], l)
	}
	type sum struct {
		boardValue
		first      int
		partitions map[partitionID]bool
	}
	sums := map[valueKey]*sum{}
	others := map[string]bool{}
	for rank, name := range in.kept {
		g := in.topo.Group(name)
		if g == nil {
			continue
		}
		// Every value the group has, late or not: what the rest is taken from.
		switch {
		case by == "topic":
			for _, l := range lines[name] {
				others[l.Topic] = true
			}
		case g.Type == "share":
		case by == "broker":
			for _, l := range lines[name] {
				if tp := in.topo.Topic(l.Topic); tp != nil {
					for _, p := range tp.Partitions {
						if p.Leader >= 0 {
							others[strconv.Itoa(int(p.Leader))] = true
						}
					}
				}
			}
		default:
			for _, m := range g.Members {
				host := diag.CleanHost(m.ClientHost)
				if by == "subnet" {
					host, _ = diag.NetOf(host, 24)
				}
				if len(m.Assigned) > 0 && host != "" {
					others[host] = true
				}
			}
		}
		if !in.late[name] {
			continue
		}
		values := in.valuesOfGroup(by, g, lines[name])
		of, lateOf := 0, 0 // the empty value is none of the axis
		for k, v := range values {
			if k.value == "" {
				continue
			}
			of++
			if v.late {
				lateOf++
			}
		}
		for k, v := range values {
			if !v.late {
				continue
			}
			s := sums[k]
			if s == nil {
				s = &sum{boardValue: boardValue{Value: k.value, Manual: k.manual}, first: rank, partitions: map[partitionID]bool{}}
				sums[k] = s
			}
			s.Lag, s.Read, s.Produced = addKnown(s.Lag, v.Lag), addKnown(s.Read, v.Read), addKnown(s.Produced, v.Produced)
			for id, isLate := range v.partitions {
				s.partitions[id] = s.partitions[id] || isLate
			}
			if v.Late != nil && s.Late == nil {
				s.Late = new(int)
			}
			s.Groups = append(s.Groups, valueGroup{Name: name, valueFigures: v.valueFigures, Of: of, LateOf: lateOf})
		}
	}
	list := slices.SortedFunc(maps.Values(sums), func(a, b *sum) int {
		return cmp.Or(cmp.Compare(a.first, b.first), cmp.Compare(orZero(b.Lag), orZero(a.Lag)), cmp.Compare(a.Value, b.Value),
			cmp.Compare(strconv.FormatBool(a.Manual), strconv.FormatBool(b.Manual)))
	})
	for _, s := range list {
		delete(others, s.Value)
	}
	out := &BoardValues{Values: []boardValue{}, More: max(0, len(list)-boardValuesMax), Rest: boardRest{Count: len(others)}}
	if len(others) > 0 {
		names := slices.Sorted(maps.Keys(others))
		out.Rest.Names = names[:min(len(names), restNamesMax)]
	}
	for _, s := range list[:min(len(list), boardValuesMax)] {
		s.boardValue.Partitions = len(s.partitions)
		if s.Late != nil {
			for _, isLate := range s.partitions {
				if isLate {
					*s.Late++
				}
			}
		}
		out.Values = append(out.Values, s.boardValue)
	}
	return out
}
