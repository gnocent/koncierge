package diag

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// States of the level of an object.
const (
	LevelOK   = "ok"
	LevelWarn = "warn"
	LevelBad  = "bad"
	LevelMute = "mute"
)

// Kinds of object that carry a level.
const (
	ObjBroker  = "broker"
	ObjTopic   = "topic"
	ObjGroup   = "group"
	ObjRack    = "rack"
	ObjMachine = "machine"
)

// Level is the state of one object and the kind of the problem that gave it.
type Level struct {
	State string `json:"state"`
	Cause string `json:"cause,omitempty"`
}

// ObjLevel is the gravity of one object of a problem (State: LevelWarn or LevelBad); Name is a broker's id for ObjBroker.
type ObjLevel struct {
	Kind, Name, State string
}

// Levels is the level of each object, computed once, each on its own facts. An object absent from a map is ok.
type Levels struct {
	Brokers  map[int32]Level
	Topics   map[string]Level
	Groups   map[string]Level
	Racks    map[string]Level
	Machines map[string]Level
	// Cluster is the worst of the objects, and mute for a view not measured. It is not the level served for a cluster, which
	// is the worst of its points of attention.
	Cluster Level
	// Info is the number of problems that only inform; they color nothing.
	Info int
}

func levelRank(s string) int {
	switch s {
	case LevelBad:
		return 3
	case LevelWarn:
		return 2
	case LevelMute:
		return 1
	}
	return 0
}

// worse keeps the worse of two levels; the first one on a tie.
func worse(a, b Level) Level {
	if levelRank(b.State) > levelRank(a.State) {
		return b
	}
	return a
}

// WithAge raises a level to what the age of the oldest message not read says alone: to watch from DelayWarn, to treat from
// DelayBad. An age that is not known changes nothing.
func (l Level) WithAge(b *Behind) Level {
	switch {
	case b == nil:
	case b.Age() >= DelayBad*1000:
		return worse(l, Level{State: LevelBad, Cause: "flow"})
	case b.Age() >= DelayWarn*1000:
		return worse(l, Level{State: LevelWarn, Cause: "flow"})
	}
	return l
}

func put[K comparable](m map[K]Level, k K, l Level) {
	m[k] = worse(m[k], l)
}

// LevelsOf gives the level of every object from the problems and the state of the groups' flow (GroupStates).
// exposed_* problems (exposure to a loss) color nothing; info ones are counted.
func LevelsOf(in Input, issues []Issue, groupStates map[string]string) Levels {
	lv := Levels{Brokers: map[int32]Level{}, Topics: map[string]Level{}, Groups: map[string]Level{}, Racks: map[string]Level{}, Machines: map[string]Level{}}
	rackOf, machineOf := map[int32]string{}, map[int32]string{}
	var ids []int32
	if in.Topology != nil {
		l := newLayout(in)
		ids = l.ids
		for _, id := range l.ids {
			rackOf[id], machineOf[id] = l.brokers[id].rack, l.brokers[id].machine
		}
	}
	var loose Level // problems without an object
	for _, is := range issues {
		if strings.HasPrefix(is.Kind, "exposed_") {
			continue
		}
		state := ""
		switch is.Severity {
		case Severe:
			state = LevelBad
		case Warn:
			state = LevelWarn
		default:
			lv.Info++
			continue
		}
		if is.Kind == KindBrokerMute {
			state = LevelMute // silent: its figures are the last it gave, not a fault of its own
		}
		lvl := Level{State: state, Cause: is.Kind}
		if len(is.Levels) > 0 {
			for _, o := range is.Levels {
				ol := Level{State: o.State, Cause: is.Kind}
				lv.set(o.Kind, o.Name, ol)
			}
			continue
		}
		f := is.Focus
		n := 0
		for _, id := range f.Brokers {
			put(lv.Brokers, id, lvl)
			n++
		}
		for _, t := range f.Topics {
			put(lv.Topics, t, lvl)
			n++
		}
		for _, g := range f.Groups {
			put(lv.Groups, g, lvl)
			n++
		}
		if f.Rack != "" {
			put(lv.Racks, f.Rack, lvl)
			n++
		}
		if f.Machine != "" {
			put(lv.Machines, f.Machine, lvl)
			n++
		}
		if n == 0 {
			loose = worse(loose, lvl)
		}
	}
	for g, st := range groupStates {
		switch st {
		case StateBad:
			put(lv.Groups, g, Level{State: LevelBad, Cause: "flow"})
		case StateWarn:
			put(lv.Groups, g, Level{State: LevelWarn, Cause: "flow"})
		}
	}
	// A replica out of the ISR is a fact of its broker, also where the loss of another broker explains the partition and
	// no problem names this one. A reassignment goes through that state.
	if in.Topology != nil {
		for _, t := range in.Topology.Topics {
			for _, p := range t.Partitions {
				// An ISR not read says nothing of the replicas; a partition really offline has its own problem.
				if len(p.Adding)+len(p.Removing) > 0 || len(p.ISR) == 0 {
					continue
				}
				for _, r := range p.Replicas {
					if !slices.Contains(p.ISR, r) && slices.Contains(ids, r) {
						put(lv.Brokers, r, Level{State: LevelWarn, Cause: KindOutOfISR})
					}
				}
			}
		}
	}
	// A rack or a machine is at least as bad as its worst broker.
	for _, id := range ids {
		b, ok := lv.Brokers[id]
		if !ok {
			continue
		}
		if r := rackOf[id]; r != "" {
			put(lv.Racks, r, rolled(b))
		}
		if m := machineOf[id]; m != "" {
			put(lv.Machines, m, rolled(b))
		}
	}
	// The cause of the cluster does not depend on the order of the maps: the worst level wins; on a tie the first of
	// loose, brokers, topics, groups, racks, machines, then by name (ids in order), as `worse` keeps the first.
	lv.Cluster = loose
	for _, id := range slices.Sorted(maps.Keys(lv.Brokers)) {
		lv.Cluster = worse(lv.Cluster, rolled(lv.Brokers[id]))
	}
	for _, ms := range []map[string]Level{lv.Topics, lv.Groups, lv.Racks, lv.Machines} {
		for _, name := range slices.Sorted(maps.Keys(ms)) {
			lv.Cluster = worse(lv.Cluster, rolled(ms[name]))
		}
	}
	return lv
}

// rolled is the level an object gives to what holds it (its rack, its machine, its cluster): a silent object leaves
// its holder measured by the others, which has then something to watch, not nothing to say.
func rolled(l Level) Level {
	if l.State == LevelMute {
		l.State = LevelWarn
	}
	return l
}

func (lv *Levels) set(kind, name string, l Level) {
	switch kind {
	case ObjBroker:
		if id, ok := parseBrokerID(name); ok {
			put(lv.Brokers, id, l)
		}
	case ObjTopic:
		put(lv.Topics, name, l)
	case ObjGroup:
		put(lv.Groups, name, l)
	case ObjRack:
		put(lv.Racks, name, l)
	case ObjMachine:
		put(lv.Machines, name, l)
	}
}

func parseBrokerID(s string) (int32, bool) {
	n, err := strconv.ParseInt(s, 10, 32)
	return int32(n), err == nil
}

// StateOfSeverity is the level of an object that alone would make a problem of this severity: bad for severe, warn for warn,
// "" for info (an info object is not listed in Issue.Levels).
func StateOfSeverity(severity string) string {
	switch severity {
	case Severe:
		return LevelBad
	case Warn:
		return LevelWarn
	}
	return ""
}

// ObjLevels lists names as objects of a kind, all at the same state (nothing for an empty state). Call it on all the objects
// of a problem, before the cut of its items.
func ObjLevels(kind, state string, names []string) []ObjLevel {
	if state == "" {
		return nil
	}
	out := make([]ObjLevel, len(names))
	for i, n := range names {
		out[i] = ObjLevel{kind, n, state}
	}
	return out
}

func brokerLevels(state string, ids []int32) []ObjLevel {
	out := make([]ObjLevel, len(ids))
	for i, id := range ids {
		out[i] = ObjLevel{ObjBroker, strconvID(id), state}
	}
	return out
}
