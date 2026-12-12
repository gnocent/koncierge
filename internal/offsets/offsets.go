package offsets

import (
	"fmt"
	"sort"
	"strings"
)

// Refusal is a plan that cannot be made, or a point of a plan to check. Error says it in English (the
// logs, the bubble of the interface); Reason and Names let the interface say it in its own language.
type Refusal struct {
	// Reason is the code of the cause (outside_log, no_offsets, same_group...), Names what it names, in
	// the order of the sentence: a group, a topic, partitions.
	Reason string
	Names  []string
	// Parts are the conflicts of a clean that refuses, one by topic, each with its own reason.
	Parts []*Refusal
	msg   string
}

func (r *Refusal) Error() string { return r.msg }

func refusal(reason, msg string, names ...string) *Refusal {
	return &Refusal{Reason: reason, Names: names, msg: msg}
}

// NoOffsets is the refusal of a group that has no committed offset on the topics in scope.
func NoOffsets(group string) *Refusal {
	return refusal("no_offsets", fmt.Sprintf("group %s has no committed offsets on the matched topics", group), group)
}

// SameGroup is the refusal of a source and a destination that are one group.
func SameGroup(group string) *Refusal {
	return refusal("same_group", fmt.Sprintf("source and destination are the same group %s", group), group)
}

// None marks an offset that does not exist: as Old, the group had none; as
// New, the offset is deleted.
const None = none

// Partition is a partition with the bounds of its log.
type Partition struct {
	Topic      string
	Partition  int32
	Start, End int64
}

// Group is a consumer group with its committed offsets by topic and partition.
type Group struct {
	Name    string
	State   string // Kafka state: Empty, Stable...
	Offsets map[string]map[int32]int64
}

// Change is one offset to write.
type Change struct {
	Group     string `json:"group"`
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Old       int64  `json:"old"`
	New       int64  `json:"new"`
}

// Backward says whether a change moves an existing offset back.
func (c Change) Backward() bool { return c.Old != None && c.New != None && c.New < c.Old }

// State is what the plans are computed from.
type State struct{ s *state }

// NewState builds a state from the partitions and the groups in scope.
func NewState(parts []Partition, groups []Group) *State {
	s := &state{start: map[tp]int64{}, end: map[tp]int64{}, groups: map[string]*group{}}
	for _, p := range parts {
		k := tp{p.Topic, p.Partition}
		s.partitions = append(s.partitions, k)
		s.start[k], s.end[k] = p.Start, p.End
	}
	sort.Slice(s.partitions, func(i, j int) bool { return s.partitions[i].less(s.partitions[j]) })
	inScope := make(map[tp]bool, len(s.partitions))
	for _, p := range s.partitions {
		inScope[p] = true
	}
	for _, g := range groups {
		out := s.group(g.Name)
		out.state, out.matched = g.State, true
		for topic, offs := range g.Offsets {
			for partition, o := range offs {
				if k := (tp{topic, partition}); inScope[k] {
					out.offsets[k] = o
				}
			}
		}
	}
	return &State{s}
}

func exported(cs []change) []Change {
	out := make([]Change, len(cs))
	for i, c := range cs {
		out[i] = Change{Group: c.group, Topic: c.p.topic, Partition: c.p.partition, Old: c.old, New: c.new}
	}
	return out
}

// Align writes on the group to (or all) the offsets of from: a group, oldest
// or newest of the groups in scope, earliest or latest of the log, or an
// offset. A partition without a reference is left alone.
func (s *State) Align(from, to string) ([]Change, error) {
	cs, err := alignChanges(s.s, from, to)
	if err != nil {
		return nil, err
	}
	return exported(cs), nil
}

// AlignTo writes on a group the offsets given by partition: a reset to a
// date, each partition having its own.
func (s *State) AlignTo(group string, to map[string]map[int32]int64) []Change {
	g := s.s.group(group)
	var cs []change
	for _, p := range s.s.partitions {
		o, ok := to[p.topic][p.partition]
		if !ok || o == g.offset(p) {
			continue
		}
		cs = append(cs, change{g.name, p, g.offset(p), o})
	}
	sortChanges(cs)
	return exported(cs)
}

// Transfer passes the reading of from to to: the offsets of from are copied
// onto to, a partition where from has none being left alone, and with erase
// those of from are deleted. The copies come first, the deletions after them,
// in the order they must be written.
func (s *State) Transfer(from, to string, erase bool) ([]Change, error) {
	if from == to {
		return nil, SameGroup(to)
	}
	src := s.s.groups[from]
	if src == nil || len(src.offsets) == 0 {
		return nil, NoOffsets(from)
	}
	dst := s.s.group(to)
	var copies, deletions []change
	for _, p := range s.s.partitions {
		o, ok := src.offsets[p]
		if !ok {
			continue
		}
		if o != dst.offset(p) {
			copies = append(copies, change{to, p, dst.offset(p), o})
		}
		if erase {
			deletions = append(deletions, change{from, p, o, none})
		}
	}
	return exported(append(copies, deletions...)), nil
}

// Delete removes the offsets of the groups in scope, on the given partitions
// when there are some.
func (s *State) Delete(partitions []int32) []Change {
	var only map[int32]bool
	if len(partitions) > 0 {
		only = make(map[int32]bool, len(partitions))
		for _, p := range partitions {
			only[p] = true
		}
	}
	return exported(deleteChanges(s.s, only))
}

// Clean keeps one group per topic and removes the offsets of the others;
// keep settles the choice. It refuses when the choice is ambiguous, and warns
// of an active group that is behind.
func (s *State) Clean(keep string) ([]Change, []*Refusal, error) {
	cs, warnings, err := cleanChanges(s.s, keep)
	if err != nil {
		return nil, nil, err
	}
	return exported(cs), warnings, nil
}

// Restore brings back what a list of changes replaced. It refuses when a
// partition is gone: a partial restoration would mislead.
func (s *State) Restore(done []Change) ([]Change, error) {
	es := make([]backupEntry, len(done))
	for i, c := range done {
		es[i] = backupEntry{c.Group, tp{c.Topic, c.Partition}, c.Old}
	}
	cs, err := restoreChanges(s.s, es)
	if err != nil {
		return nil, err
	}
	return exported(cs), nil
}

// Active lists the groups of a plan that have members, in order: Kafka only
// changes the offsets of a group without any.
func (s *State) Active(cs []Change) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range cs {
		if g := s.s.groups[c.Group]; g != nil && g.active() && !seen[c.Group] {
			seen[c.Group] = true
			out = append(out, fmt.Sprintf("%s (%s)", c.Group, g.state))
		}
	}
	return out
}

// Shifted is the result of a relative move of the positions of a group.
type Shifted struct {
	// Changes are the positions that move, in the order of the partitions.
	Changes []Change
	// Bounded are the partitions that a step back brought to the start of the log, the move
	// being larger than what the log keeps before the position ("topic/partition").
	Bounded []string
	// Left are the partitions of the scope on which the group has no position: they are not moved.
	Left []string
}

// Shift moves every position of the group by n offsets, back when n is negative. A step back never
// goes before the start of the log: the partition is brought to its start, and says so (Bounded), whether
// the step is longer than what the log keeps before the position or the position itself has left the log (it
// stands under the start: the retention went past it). A step forward never goes beyond the end: the log
// moves under traffic, and a position past it would not be what the person asked for, so the move is refused
// (reason shift_beyond_end, naming the move then one line a partition). Nor does it start from a position that
// has left the log (reason position_below_start): "n messages skipped" would be false, the group reads from the
// start of the log by its auto.offset.reset whatever it is moved by. A partition with no position is left alone
// and listed (Left).
func (s *State) Shift(group string, n int64) (Shifted, error) {
	g := s.s.group(group)
	var out Shifted
	var beyond, below []string
	for _, p := range s.s.partitions {
		cur := g.offset(p)
		if cur == none {
			out.Left = append(out.Left, fmt.Sprintf("%s/%d", p.topic, p.partition))
			continue
		}
		to := cur + n
		switch {
		case n < 0 && to < s.s.start[p]:
			to = s.s.start[p]
			if to != cur { // already at the start: nothing to bound
				out.Bounded = append(out.Bounded, fmt.Sprintf("%s/%d", p.topic, p.partition))
			}
		case n > 0 && cur < s.s.start[p]:
			below = append(below, fmt.Sprintf("%s/%d %d < %d", p.topic, p.partition, cur, s.s.start[p]))
			continue
		case n > 0 && to > s.s.end[p]:
			beyond = append(beyond, fmt.Sprintf("%s/%d %d > %d", p.topic, p.partition, to, s.s.end[p]))
			continue
		}
		if to != cur {
			out.Changes = append(out.Changes, Change{Group: group, Topic: p.topic, Partition: p.partition, Old: cur, New: to})
		}
	}
	if len(below) > 0 {
		return Shifted{}, belowStart(below)
	}
	if len(beyond) > 0 {
		return Shifted{}, refusal("shift_beyond_end", fmt.Sprintf("a move of %+d is beyond the end of the log of:\n  %s", n, strings.Join(beyond, "\n  ")), append([]string{fmt.Sprintf("%+d", n)}, beyond...)...)
	}
	return out, nil
}

// belowStart is the refusal of a move forward from positions that have left the log, one line a partition ("topic/partition position < start").
func belowStart(lines []string) *Refusal {
	return refusal("position_below_start", "the position has left the log (the retention went past it); the next message that can be read is the start of the log:\n  "+strings.Join(lines, "\n  "), lines...)
}

// CheckAboveStart refuses (reason position_below_start) a move forward from positions of the group that have left the log,
// among the partitions that the positions given by partition name: the messages that such a move would count as skipped
// do not exist any more.
func (s *State) CheckAboveStart(group string, to map[string]map[int32]int64) error {
	g := s.s.group(group)
	var below []string
	for _, p := range s.s.partitions {
		if _, ok := to[p.topic][p.partition]; !ok {
			continue
		}
		if cur := g.offset(p); cur != none && cur < s.s.start[p] {
			below = append(below, fmt.Sprintf("%s/%d %d < %d", p.topic, p.partition, cur, s.s.start[p]))
		}
	}
	if len(below) > 0 {
		return belowStart(below)
	}
	return nil
}

// OutsideLog lists, among the positions given by partition, those that are not within the log of
// their partition (start and end included), as "topic/partition offset [start, end]". A partition
// that is not in scope is not in the log either.
func (s *State) OutsideLog(to map[string]map[int32]int64) []string {
	var out []string
	for _, p := range s.s.partitions {
		o, ok := to[p.topic][p.partition]
		if ok && (o < s.s.start[p] || o > s.s.end[p]) {
			out = append(out, fmt.Sprintf("%s/%d %d [%d, %d]", p.topic, p.partition, o, s.s.start[p], s.s.end[p]))
		}
	}
	return out
}

// Override puts explicit positions in place of what the changes say for those partitions (the lines of a
// plan modified by hand), or adds them: a position equal to the one the group has is no change, and
// takes the line out. A partition that is not in scope is not touched.
func (s *State) Override(group string, changes []Change, to map[string]map[int32]int64) []Change {
	g := s.s.group(group)
	by := make(map[tp]Change, len(changes))
	for _, c := range changes {
		by[tp{c.Topic, c.Partition}] = c
	}
	for _, p := range s.s.partitions {
		o, ok := to[p.topic][p.partition]
		if !ok {
			continue
		}
		if cur := g.offset(p); o == cur {
			delete(by, p)
		} else {
			by[p] = Change{Group: group, Topic: p.topic, Partition: p.partition, Old: cur, New: o}
		}
	}
	out := make([]Change, 0, len(by))
	for _, p := range s.s.partitions {
		if c, ok := by[p]; ok {
			out = append(out, c)
		}
	}
	return out
}

// CheckWithin refuses (reason positions_outside_log, naming the lines) the positions that are not within the log
// of their partition, bounds included: the consumer would start again by its auto.offset.reset.
func (s *State) CheckWithin(to map[string]map[int32]int64) error {
	if out := s.OutsideLog(to); len(out) > 0 {
		return refusal("positions_outside_log", "positions are outside the log of:\n  "+strings.Join(out, "\n  "), out...)
	}
	return nil
}

// Position is where a group stands on a partition of the scope, and whether it has a position there.
func (s *State) Position(group, topic string, partition int32) (int64, bool) {
	if g := s.s.groups[group]; g != nil {
		o, ok := g.offsets[tp{topic, partition}]
		return o, ok
	}
	return none, false
}
