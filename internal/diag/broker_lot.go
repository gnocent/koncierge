package diag

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
)

// The states of a broker among its neighbours; when several hold, the first in this order is said.
const (
	LotFenced = "fenced"
	LotLost   = "lost"
	LotStale  = "stale"
	LotEmpty  = "empty"
	LotOK     = "ok"
)

// LotState is the state of a broker from what is true of it.
func LotState(fenced, lost, stale, empty bool) string {
	switch {
	case fenced:
		return LotFenced
	case lost:
		return LotLost
	case stale:
		return LotStale
	case empty:
		return LotEmpty
	}
	return LotOK
}

// lotMeasures are the measures of a broker against its neighbours, in the order of the answer: counts, bytes per second,
// or parts from 0 to 1. floor is what nothing stands out under; warn and bad are the inclusive thresholds of a part, 0 for
// another measure.
var lotMeasures = []struct {
	id               string
	floor, warn, bad float64
	// machine says the measure is that of the machine: the brokers of one machine give one value, so a rack takes the
	// mean of its machines, not of its brokers.
	machine bool
}{
	{id: "replicas", floor: 1},
	{id: "leaders", floor: 1},
	{id: "disk", floor: 0.10, warn: DiskFullWarn, bad: diskFullSevere},
	{id: "bytes_in", floor: 10 << 10},
	{id: "bytes_out", floor: 10 << 10},
	{id: "copied_in", floor: 10 << 10},
	{id: "cpu", floor: 0.10, warn: CPUWarn, bad: 0.85, machine: true},
	{id: "ram", floor: 0.10, warn: 0.70, bad: 0.85, machine: true},
}

// LotCell is one measure of one broker. The caller gives Value and Estimated; BrokerLots judges. A measure that is not
// read has no cell: never 0.
type LotCell struct {
	Value     float64  `json:"value"`
	Estimated bool     `json:"estimated"`
	Times     *float64 `json:"times,omitempty"`
	// Partial says that messages of unknown size are left out of the value: it is a floor, not a total.
	Partial bool `json:"partial,omitempty"`
	// OfMachine says, for the processor, that the agent of the broker is not read and Value is the busy share of its
	// machine.
	OfMachine bool `json:"of_machine,omitempty"`
	// Machine is, for the processor of a broker, what its machine is busy with, when the agent of the machine is read. A rack or
	// a machine is judged on it alone.
	Machine *float64 `json:"machine,omitempty"`
	// Out is LotOver, LotUnder or "": by the lot, or over because a part reaches its threshold.
	Out string `json:"out,omitempty"`
	// Uneven says over by the lot alone, a threshold apart.
	Uneven bool `json:"uneven"`
	// Level is "warn" for a cell that is over, "bad" for a part that reaches its second threshold, "" otherwise.
	Level string `json:"level,omitempty"`
	// Habit is what is usual at this hour, given by the caller and not judged.
	Habit *LotHabit `json:"habit,omitempty"`
}

// LotHabit is the usual value of a cell and the days it rests on.
type LotHabit struct {
	Value float64 `json:"value"`
	Days  int     `json:"days"`
}

// LotBroker is a broker and its cells, by measure.
type LotBroker struct {
	ID        int32  `json:"id"`
	Rack      string `json:"rack"`
	Machine   string `json:"machine"`
	State     string `json:"state"`
	LostSince int64  `json:"lost_since,omitempty"`
	// DrainedAt is the end of the job that emptied the broker on purpose, while it has stayed empty; given by the caller.
	DrainedAt int64              `json:"drained_at,omitempty"`
	ValuesAt  int64              `json:"values_at,omitempty"`
	Cells     map[string]LotCell `json:"cells"`
}

// LotMeasure is what the lot says on one measure. Median, Lo and Hi are absent under LotMin counted values, Lo and Hi
// with a median of 0 too; Max is the largest value given, absent without any.
type LotMeasure struct {
	ID      string   `json:"id"`
	Counted int      `json:"counted"`
	Median  *float64 `json:"median,omitempty"`
	Lo      *float64 `json:"lo,omitempty"`
	Hi      *float64 `json:"hi,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Warn    float64  `json:"warn,omitempty"`
	Bad     float64  `json:"bad,omitempty"`
	// Why says why cells are missing, a silent agent apart; given by the caller, "" when none is.
	Why string `json:"why,omitempty"`
}

// LotWorst is the cell that stands out the most.
type LotWorst struct {
	ID      int32  `json:"id"`
	Measure string `json:"measure"`
}

// LotResult is the brokers of a cluster against one another. Odd are those over or under on a measure, empty, lost or
// isolated.
type LotResult struct {
	Measures []LotMeasure `json:"measures"`
	Brokers  []LotBroker  `json:"brokers"`
	Worst    *LotWorst    `json:"worst,omitempty"`
	Odd      []int32      `json:"odd"`
}

// inLot says whether a broker weighs on the median and may stand out: present, read now, one replica at least. An empty or
// a stale broker keeps its values, which are not compared; a lost or an isolated one has none.
func inLot(state string) bool { return state == LotOK }

// BrokerLots judges the brokers against one another, measure by measure. diskWarn is the disk target of the cluster in
// percent, 0 for DiskFullWarn. The brokers given are not changed. A cell that kept has is compared as kept says.
func BrokerLots(brokers []LotBroker, diskWarn int, kept ...LotKept) LotResult {
	res := LotResult{Brokers: slices.Clone(brokers), Odd: []int32{}}
	for i := range res.Brokers {
		b := &res.Brokers[i]
		cells := map[string]LotCell{}
		if b.State != LotLost && b.State != LotFenced {
			for id, c := range b.Cells {
				cells[id] = LotCell{Value: c.Value, Estimated: c.Estimated, Partial: c.Partial, OfMachine: c.OfMachine, Machine: c.Machine}
			}
		}
		b.Cells = cells
	}
	var overs []lotOver
	for _, m := range lotMeasures {
		warn := m.warn
		if m.id == "disk" && diskWarn > 0 {
			warn = float64(diskWarn) / 100
		}
		var counted, given []float64
		for _, b := range res.Brokers {
			c, ok := b.Cells[m.id]
			if !ok {
				continue
			}
			given = append(given, c.Value)
			if inLot(b.State) {
				counted = append(counted, c.Value)
			}
		}
		lot, out := measureLot(m.id, m.floor, counted, given)
		out.Warn, out.Bad = warn, m.bad
		res.Measures = append(res.Measures, out)
		for _, b := range res.Brokers {
			c, ok := b.Cells[m.id]
			if !ok || !inLot(b.State) {
				continue
			}
			judgeCell(&c, lot, kept, strconv.Itoa(int(b.ID)), m.id)
			if warn > 0 && c.Value >= warn {
				c.Out = LotOver
			}
			if c.Out == LotOver {
				c.Level = LevelWarn
				o := lotOver{id: b.ID, measure: m.id, by: c.Value / m.floor}
				if m.bad > 0 && c.Value >= m.bad {
					c.Level, o.bad = LevelBad, true
				}
				if c.Times != nil {
					o.timed, o.by = true, *c.Times
				}
				overs = append(overs, o)
			}
			b.Cells[m.id] = c
		}
	}
	if len(overs) > 0 {
		w := slices.MinFunc(overs, worstFirst)
		res.Worst = &LotWorst{w.id, w.measure}
	}
	for _, b := range res.Brokers {
		odd := b.State == LotEmpty || b.State == LotLost || b.State == LotFenced
		for _, c := range b.Cells {
			odd = odd || c.Out != ""
		}
		if odd {
			res.Odd = append(res.Odd, b.ID)
		}
	}
	slices.Sort(res.Odd)
	return res
}

// LotKept are comparisons already made, by object (the id of a broker, the name of a group) and by measure: how many
// times the median it stands at and whether it is uneven are taken from there, so that two screens say the same.
type LotKept map[string]map[string]LotCell

// judgeCell compares a value to its lot, or takes what was kept of the comparison.
func judgeCell(c *LotCell, lot Lot, kept []LotKept, object, measure string) {
	c.Times, c.Out = lot.Judge(c.Value)
	c.Uneven = c.Out == LotOver
	for _, k := range kept {
		was, ok := k[object][measure]
		if !ok {
			continue
		}
		c.Times, c.Uneven = was.Times, was.Uneven
		if was.Uneven {
			c.Out = LotOver
		} else if c.Out == LotOver {
			c.Out = ""
		}
	}
}

// measureLot makes the lot of the counted values of a measure, and what is said of it; given are all the values served.
func measureLot(id string, floor float64, counted, given []float64) (Lot, LotMeasure) {
	lot := LotOf(counted, floor)
	out := LotMeasure{ID: id, Counted: lot.Counted}
	if len(given) > 0 {
		m := slices.Max(given)
		out.Max = &m
	}
	if lot.Known {
		median, lo, hi := lot.Median, lot.Lo, lot.Hi
		out.Median = &median
		if median > 0 {
			out.Lo, out.Hi = &lo, &hi
		}
	}
	return lot, out
}

// lotOver is a cell that is over, of a broker (id) or of a group (name).
type lotOver struct {
	id            int32
	name, measure string
	bad, timed    bool
	by            float64
}

// worstFirst orders the cells that are over: the bad ones first, then by times; without a median, after those, by floors.
func worstFirst(x, y lotOver) int {
	first := func(a, b bool) int {
		switch {
		case a == b:
			return 0
		case a:
			return -1
		}
		return 1
	}
	return cmp.Or(first(x.bad, y.bad), first(x.timed, y.timed), cmp.Compare(y.by, x.by), cmp.Compare(x.id, y.id), cmp.Compare(x.name, y.name))
}

// LotGroup is the brokers of a rack or of a machine taken as one.
type LotGroup struct {
	Name    string  `json:"name"`
	Rack    string  `json:"rack"`
	Brokers []int32 `json:"brokers"`
	// Cells are the sum of the counts and rates and the mean of the parts of the brokers that have a value of now.
	Cells map[string]LotCell `json:"cells"`
	// Partial counts, by measure, the brokers that have no value of now (lost, isolated, stale, not read; an empty
	// broker is not one): the group keeps its cell, out of the median and not judged.
	Partial map[string]int `json:"partial,omitempty"`
}

// GroupWorst is the cell of a group that stands out the most.
type GroupWorst struct {
	Name    string `json:"name"`
	Measure string `json:"measure"`
}

// GroupResult is the racks or the machines of a cluster against one another. Odd are those over or under on a measure,
// or holding a lost or isolated broker, or empty.
type GroupResult struct {
	Measures []LotMeasure
	Groups   []LotGroup
	Worst    *GroupWorst
	Odd      []string
}

// GroupLots takes the brokers together by the name that key gives, and judges the groups against one another as
// BrokerLots does the brokers, without the thresholds of the parts. A group whose brokers are all empty is out of the
// median and not judged, as an empty broker is.
func GroupLots(brokers []LotBroker, key func(LotBroker) string, kept ...LotKept) GroupResult {
	res := GroupResult{Groups: []LotGroup{}, Odd: []string{}}
	members := map[string][]LotBroker{}
	for _, b := range brokers {
		name := key(b)
		if members[name] == nil {
			res.Groups = append(res.Groups, LotGroup{Name: name, Rack: b.Rack, Cells: map[string]LotCell{}, Partial: map[string]int{}})
		}
		members[name] = append(members[name], b)
	}
	slices.SortFunc(res.Groups, func(x, y LotGroup) int { return cmp.Or(cmp.Compare(x.Rack, y.Rack), cmp.Compare(x.Name, y.Name)) })
	empty := map[string]bool{}
	for i := range res.Groups {
		g := &res.Groups[i]
		empty[g.Name] = !slices.ContainsFunc(members[g.Name], func(b LotBroker) bool { return b.State != LotEmpty })
		for _, b := range members[g.Name] {
			g.Brokers = append(g.Brokers, b.ID)
		}
		slices.Sort(g.Brokers)
	}

	var overs []lotOver
	for _, m := range lotMeasures {
		var counted, given []float64
		for i := range res.Groups {
			g := &res.Groups[i]
			var cell LotCell
			n, missing := 0, 0
			// A measure of the machine is one value for the brokers that share it: a rack takes the mean of its machines.
			byMachine := map[string][]float64{}
			for _, b := range members[g.Name] {
				c, ok := b.Cells[m.id]
				switch {
				case b.State == LotOK && ok, b.State == LotEmpty && ok:
					cell.Estimated = cell.Estimated || c.Estimated
					cell.Partial = cell.Partial || c.Partial
					if m.machine && m.warn > 0 {
						// The processor of a machine is the one its machine is busy with: that of a broker says nothing of it.
						if m.id == "cpu" && c.Machine == nil {
							missing++
							continue
						}
						v := c.Value
						if c.Machine != nil {
							v = *c.Machine
						}
						byMachine[b.Machine] = append(byMachine[b.Machine], v)
						continue
					}
					cell.Value += c.Value
					n++
				case b.State != LotEmpty:
					missing++
				}
			}
			if missing > 0 {
				g.Partial[m.id] = missing
			}
			for _, name := range slices.Sorted(maps.Keys(byMachine)) {
				cell.Value += mean(byMachine[name])
				n++
			}
			if n == 0 {
				continue
			}
			if m.warn > 0 {
				cell.Value /= float64(n)
			}
			g.Cells[m.id] = cell
			given = append(given, cell.Value)
			if missing == 0 && !empty[g.Name] {
				counted = append(counted, cell.Value)
			}
		}
		lot, out := measureLot(m.id, m.floor, counted, given)
		res.Measures = append(res.Measures, out)
		for i := range res.Groups {
			g := &res.Groups[i]
			c, ok := g.Cells[m.id]
			if !ok || g.Partial[m.id] > 0 || empty[g.Name] {
				continue
			}
			judgeCell(&c, lot, kept, g.Name, m.id)
			if c.Out == LotOver {
				c.Level = LevelWarn
				o := lotOver{name: g.Name, measure: m.id, by: c.Value / m.floor}
				if c.Times != nil {
					o.timed, o.by = true, *c.Times
				}
				overs = append(overs, o)
			}
			g.Cells[m.id] = c
		}
	}
	if len(overs) > 0 {
		w := slices.MinFunc(overs, worstFirst)
		res.Worst = &GroupWorst{w.name, w.measure}
	}
	for _, g := range res.Groups {
		odd := empty[g.Name]
		for _, b := range members[g.Name] {
			odd = odd || b.State == LotLost || b.State == LotFenced
		}
		for _, c := range g.Cells {
			odd = odd || c.Out != ""
		}
		if odd {
			res.Odd = append(res.Odd, g.Name)
		}
	}
	return res
}

// LotFloor is what nothing stands out under on a measure of the lot, 0 for a measure that is not one.
func LotFloor(measure string) float64 {
	for _, m := range lotMeasures {
		if m.id == measure {
			return m.floor
		}
	}
	return 0
}

func mean(v []float64) float64 {
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	return sum / float64(len(v))
}
