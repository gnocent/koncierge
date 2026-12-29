package clusters

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/remedy"
	"koncierge/internal/source"
)

// objectSays is the pill of a broker, a machine or a rack and what to do about it.
type objectSays struct {
	state  diag.ObjectState
	advice []diag.Advice
}

// cpuSaturates is the part of a processor from which it is taken to saturate, as the lot of the brokers has it.
const cpuSaturates = diag.CPUWarn

// judgeObjects says every broker, machine and rack of the reading once: a page only looks its own up.
func (h *handlers) judgeObjects(ctx context.Context, c *Cluster, v *view, x *adviceIndex) error {
	lv, err := c.levelsOf(ctx, v, x.in, nil)
	if err != nil {
		return err
	}
	quorumLost := diag.QuorumLost(x.in)
	incomplete := false
	// measured are the brokers whose processor an agent gives, their own or, when their agent is silent, that of their machine; agented those that have one.
	hot, measured, agented := map[int32]bool{}, map[int32]bool{}, map[int32]bool{}
	if c.coll != nil {
		quorumLost = quorumLost || c.coll.ClusterChange() != nil
		incomplete = c.coll.Health().ReadingIncomplete != nil
		agents := c.coll.Agents()
		for _, a := range agents.Brokers {
			if id, err := strconv.ParseInt(a.Name, 10, 32); err == nil {
				agented[int32(id)] = true
			}
		}
		for _, a := range agents.Hosts {
			for _, id := range a.Brokers {
				agented[id] = true
			}
		}
		for id, r := range cpuOf(agents, presentAt(c.clk.Now().UnixMilli())) {
			if v, _, _, ok := r.Broker(); ok {
				measured[id] = true
				hot[id] = v >= cpuSaturates
			}
		}
	}

	written := func(id int32) (float64, bool) {
		cell, ok := x.uneven.brokerCells[strconv.Itoa(int(id))]["bytes_in"]
		return cell.Value, ok
	}
	weight := func(topic string, p int32) (float64, bool) {
		led := partitionOf(x.partitions[topic], p)
		if led == nil || !led.known || c.coll == nil {
			return 0, false
		}
		each, ok := c.coll.PerMsg(topic)
		return led.msgs * each, ok
	}
	size := func(topic string, p int32) (int64, bool) {
		led := partitionOf(x.partitions[topic], p)
		if led == nil {
			return 0, false
		}
		return led.size, led.size > 0
	}
	// The gesture offered first for a cause, "" when there is none.
	gesture := func(kind string) string {
		if e := remedy.Order("", remedy.For(kind)); len(e) > 0 {
			return e[0].Code
		}
		return ""
	}

	// The disk of each broker that is over its objective or projected full.
	connectors := map[string]string{}
	for connector, group := range c.connectorGroups() {
		if old, ok := connectors[group]; !ok || connector < old {
			connectors[group] = connector
		}
	}
	declared := c.declaredTopics()
	live := map[string]bool{}
	for _, pairs := range diag.TopicPairs(x.in) {
		for _, p := range pairs {
			live[p.Group] = live[p.Group] || p.Live
		}
	}
	fullAt := map[string]int64{}
	for _, it := range x.disks {
		if it.Scope == "broker" {
			fullAt[it.Name] = it.FullOn
		}
	}
	type disk struct {
		level  string
		advice []diag.Advice
	}
	disks, sizes := map[int32]disk{}, diag.NewDisksReading(x.in)
	for id, b := range x.brokers {
		var stopped []string
		for _, g := range b.groups {
			if g.Lag > 0 && !live[g.Group] {
				stopped = append(stopped, g.Group)
			}
		}
		level, advice := diag.DiskAdvice(x.in, diag.DiskFacts{Broker: id, Stopped: stopped, Connectors: connectors,
			MayCut:     func(tp *source.Topic) bool { return declared.natureOf(tp) == NatureUser },
			Incomplete: incomplete, Disks: sizes,
			FullAt: fullAt[strconv.Itoa(int(id))], QuorumLost: quorumLost})
		disks[id] = disk{level, advice}
	}

	reading := diag.NewReading(x.in)
	x.says, x.racks, x.machines = map[int32]objectSays{}, map[string]objectSays{}, map[string]objectSays{}
	var lost []diag.AwayBroker
	drained := map[int32]int64{}
	for _, rack := range x.m.Racks {
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				if b.Lost {
					lost = append(lost, diag.AwayBroker{ID: b.ID, Rack: rack.Name})
				}
				drained[b.ID] = x.brokers[b.ID].drainedAt

				level := brokerLevel(lv, b.ID, b.Lost)
				if !unmeasured(lv) {
					level = unevenLevel(level, x.uneven.brokers[b.ID])
				}
				cells := x.uneven.brokerCells[strconv.Itoa(int(b.ID))]
				uneven, _ := unevenIn(cells)
				s := objectSays{}
				s.state, s.advice = diag.BrokerAdvice(x.in, diag.BrokerAdviceFacts{
					ID: b.ID, Incomplete: incomplete, QuorumLost: quorumLost, Unmeasured: unmeasured(lv),
					Saturated: hot[b.ID] || len(disks[b.ID].advice) > 0, CPUUnknown: !measured[b.ID], NoAgent: !agented[b.ID], Level: level, Remedy: gesture,
					Times: cells["bytes_in"].Times, Compared: cells["bytes_in"].Times != nil, Uneven: uneven,
					DrainedAt: drained[b.ID], Written: written, Weight: weight, Size: size,
					Disk: disks[b.ID].advice, DiskLevel: disks[b.ID].level, Reading: reading,
				})
				x.says[b.ID] = s
			}
		}
	}

	place := func(scope, name string, brokers []diag.MapBroker, level diag.Level, cells map[string]diag.LotCell, exposures []diag.Exposure, toMachines bool) objectSays {
		uneven, onTraffic := unevenIn(cells)
		// A disk that alone stands out says nothing of a place.
		if level.Cause == causeUneven && !onTraffic {
			level = diag.Level{State: diag.LevelOK}
		}
		f := diag.PlaceAdviceFacts{
			PlaceStopFacts: diag.PlaceStopFacts{Brokers: brokers, Stop: x.exposures.Stops[diag.PlaceKey{Scope: scope, Name: name}],
				Incomplete: incomplete, QuorumLost: quorumLost},
			Unmeasured: unmeasured(lv), Level: level, Remedy: gesture, Times: cells["bytes_in"].Times, Uneven: uneven,
			BrokerUneven: map[int32]map[string]float64{}, ToMachines: toMachines, Drained: drained,
			Written: written, Weight: weight, Size: size, Reading: reading,
		}
		if i := slices.IndexFunc(exposures, func(e diag.Exposure) bool { return e.Name == name }); i >= 0 {
			f.Exposure = &exposures[i]
		}
		if i := slices.IndexFunc(lost, func(a diag.AwayBroker) bool {
			return !slices.ContainsFunc(brokers, func(b diag.MapBroker) bool { return b.ID == a.ID })
		}); i >= 0 {
			f.Away = &lost[i]
		}
		for _, b := range brokers {
			for measure, cell := range x.uneven.brokerCells[strconv.Itoa(int(b.ID))] {
				if cell.Uneven {
					if f.BrokerUneven[b.ID] == nil {
						f.BrokerUneven[b.ID] = map[string]float64{}
					}
					var times float64
					if cell.Times != nil {
						times = *cell.Times
					}
					f.BrokerUneven[b.ID][measure] = times
				}
			}
			f.Saturated = f.Saturated || hot[b.ID] || len(disks[b.ID].advice) > 0
			f.CPUUnknown = f.CPUUnknown || !b.Lost && !measured[b.ID]
		}
		// The disk said is the one of the broker that is the worst off, the lowest number among equals.
		worst := slices.SortedFunc(slices.Values(brokers), func(a, b diag.MapBroker) int {
			return cmp.Or(diskRank(disks[b.ID].level)-diskRank(disks[a.ID].level), cmp.Compare(a.ID, b.ID))
		})
		if len(worst) > 0 {
			f.Disk, f.DiskLevel = disks[worst[0].ID].advice, disks[worst[0].ID].level
		}
		var s objectSays
		s.state, s.advice = diag.PlaceAdvice(x.in, f)
		return s
	}
	levelOfPlace := func(m map[string]diag.Level, name string, uneven bool) diag.Level {
		l := *levelOr(lv, m, name)
		if !unmeasured(lv) {
			l = unevenLevel(l, uneven)
		}
		return l
	}
	for _, rack := range x.m.Racks {
		var all []diag.MapBroker
		for _, machine := range rack.Machines {
			all = append(all, machine.Brokers...)
			x.machines[machine.Name] = place(diag.ScopeMachine, machine.Name, machine.Brokers,
				levelOfPlace(lv.Machines, machine.Name, x.uneven.machines[machine.Name]),
				x.uneven.machineCells[machine.Name], x.exposures.Machines, len(rack.Machines) > 1)
		}
		x.racks[rack.Name] = place(diag.ScopeRack, rack.Name, all, levelOfPlace(lv.Racks, rack.Name, x.uneven.racks[rack.Name]),
			x.uneven.rackCells[rack.Name], x.exposures.Racks, len(rack.Machines) > 1)
	}
	return nil
}

// unevenIn names the measures on which cells stand out above their peers, and says whether one is of the traffic.
func unevenIn(cells map[string]diag.LotCell) (measures []string, onTraffic bool) {
	for _, id := range unevenMeasures {
		if cells[id].Uneven {
			measures = append(measures, id)
			onTraffic = onTraffic || id != "disk"
		}
	}
	return measures, onTraffic
}

func diskRank(level string) int {
	switch level {
	case diag.StateBad:
		return 2
	case diag.StateWarn:
		return 1
	}
	return 0
}

// served drops what an old reading cannot say: the pill stays, without advice, calm nor times. Without recent positions
// of the readers, neither is a retention shortened nor a disk freed: the cut is computed on how late they read.
func (c *Cluster) served(v *view, s objectSays) objectSays {
	now := c.clk.Now().UnixMilli()
	switch o := v.Snapshot.Offsets; {
	case !recent(now, v.Topology.At):
		s.advice, s.state.Calm, s.state.NoAgent, s.state.N, s.state.Times = nil, "", false, nil, nil
	case o == nil || !recent(now, o.At):
		if slices.ContainsFunc(s.advice, erases) {
			// A copy: the index is shared. Nothing left is not "nothing to do".
			if s.advice = slices.DeleteFunc(slices.Clone(s.advice), erases); len(s.advice) == 0 {
				s.advice = nil
			}
		}
	}
	return s
}

func erases(a diag.Advice) bool { return a.Code == "cut_retention" || a.Code == "free_disk" }

// adviseMap puts on each rack and machine of the map its pill and what to do about it. At a past date only the pill is
// said, from the level of the place.
func (h *handlers) adviseMap(ctx context.Context, c *Cluster, v *view, in diag.Input, m *diag.Map) {
	x, err := h.adviceIndex(ctx, c, v)
	if err != nil {
		c.log.Warn("map: the advice could not be computed", "cluster", c.Cfg.ID, "err", err)
		return
	}
	past := func(brokers []diag.MapBroker, level *diag.Level) objectSays {
		f := diag.PlaceAdviceFacts{Past: true, PlaceStopFacts: diag.PlaceStopFacts{Brokers: brokers, QuorumLost: true}}
		if level != nil {
			f.Level, f.Unmeasured = *level, level.State == diag.LevelMute
		}
		state, _ := diag.PlaceAdvice(in, f)
		return objectSays{state: state}
	}
	for i := range m.Racks {
		rack := &m.Racks[i]
		var all []diag.MapBroker
		for j := range rack.Machines {
			mc := &rack.Machines[j]
			all = append(all, mc.Brokers...)
			var s objectSays
			ok := false
			if x == nil {
				s, ok = past(mc.Brokers, mc.Level), true
			} else if s, ok = x.machines[mc.Name]; ok {
				s = c.served(v, s)
			}
			if ok {
				mc.State, mc.Advice = &s.state, s.advice
			}
		}
		var s objectSays
		ok := false
		if x == nil {
			s, ok = past(all, rack.Level), true
		} else if s, ok = x.racks[rack.Name]; ok {
			s = c.served(v, s)
		}
		if ok {
			rack.State, rack.Advice = &s.state, s.advice
		}
	}
}

// adviceOfBroker gives the pill of a broker and what to do about it; nil when it could not be judged.
func (h *handlers) adviceOfBroker(ctx context.Context, c *Cluster, v *view, in diag.Input, id int32, level *diag.Level) (*diag.ObjectState, []diag.Advice) {
	x, err := h.adviceIndex(ctx, c, v)
	if err != nil {
		c.log.Warn("broker: the advice could not be computed", "cluster", c.Cfg.ID, "broker", id, "err", err)
		return nil, nil
	}
	if x == nil {
		f := diag.BrokerAdviceFacts{ID: id, Past: true, QuorumLost: true}
		if level != nil {
			f.Level, f.Unmeasured = *level, level.State == diag.LevelMute
		}
		state, _ := diag.BrokerAdvice(in, f)
		return &state, nil
	}
	s, ok := x.says[id]
	if !ok {
		return nil, nil
	}
	s = c.served(v, s)
	return &s.state, s.advice
}
