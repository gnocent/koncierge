package clusters

import (
	"maps"

	"koncierge/internal/diag"
)

// unmeasuredLevels are the levels of a live view whose cycle has given none: no object is named (nil maps), the cluster
// level carries the cause. Its objects are mute, not ok: nothing was measured.
func unmeasuredLevels(cause string) diag.Levels {
	return diag.Levels{Cluster: diag.Level{State: diag.LevelMute, Cause: cause}}
}

// unmeasured says that lv comes from unmeasuredLevels (a measured one always has its maps).
func unmeasured(lv diag.Levels) bool { return lv.Topics == nil }

// levelOfTopic and levelOfGroup are the level of an object of a list or a detail: ok for one that the levels do not name,
// mute when nothing was measured.
func levelOfTopic(lv diag.Levels, name string) *diag.Level { return levelOr(lv, lv.Topics, name) }

func levelOfGroup(lv diag.Levels, name string) *diag.Level { return levelOr(lv, lv.Groups, name) }

func levelOr(lv diag.Levels, m map[string]diag.Level, name string) *diag.Level {
	l, ok := m[name]
	switch {
	case unmeasured(lv):
		l = lv.Cluster
	case !ok:
		l = diag.Level{State: diag.LevelOK}
	}
	return &l
}

// brokerLevel is the level of a broker; lost is a broker that the reading just lost: live, it is bad before the next cycle
// says it (cause of the problem of a lost broker).
func brokerLevel(lv diag.Levels, id int32, lost bool) diag.Level {
	l, ok := lv.Brokers[id]
	switch {
	case unmeasured(lv):
		l = lv.Cluster
	case !ok:
		l = diag.Level{State: diag.LevelOK}
	}
	if lost && !unmeasured(lv) && l.State != diag.LevelBad {
		l = diag.Level{State: diag.LevelBad, Cause: diag.KindBrokerLost}
	}
	return l
}

// applyLevels sets the level of every broker, machine and rack of the map: those of lv, mute when nothing was measured; live,
// a broker lost by the reading is bad (brokerLevel) even if the last cycle did not know it yet.
func applyLevels(m *diag.Map, lv diag.Levels, live bool) {
	if unmeasured(lv) {
		for i := range m.Racks {
			r := &m.Racks[i]
			l := lv.Cluster
			r.Level = &l
			for j := range r.Machines {
				mc := &r.Machines[j]
				l := lv.Cluster
				mc.Level = &l
				for k := range mc.Brokers {
					l := lv.Cluster
					mc.Brokers[k].Level = &l
				}
			}
		}
		return
	}
	m.ApplyLevels(lv)
	if !live {
		return
	}
	for i := range m.Racks {
		for j := range m.Racks[i].Machines {
			bs := m.Racks[i].Machines[j].Brokers
			for k := range bs {
				if bs[k].Lost && bs[k].Level != nil && bs[k].Level.State != diag.LevelBad {
					bs[k].Level = &diag.Level{State: diag.LevelBad, Cause: diag.KindBrokerLost}
				}
			}
		}
	}
}

// causeUneven is the cause of the level of an object that stands out over its peers: no problem and no alert say it.
const causeUneven = "uneven"

// unevenObjects are those that stand out over their peers, each judged among its own kind.
type unevenObjects struct {
	brokers         map[int32]bool
	machines, racks map[string]bool
	// The comparisons behind them, which the lot takes up so that it says the same as the level.
	brokerCells, machineCells, rackCells diag.LotKept
}

// unevenLevel makes an ok object that stands out one to watch; any other level says more and stays.
func unevenLevel(l diag.Level, uneven bool) diag.Level {
	if uneven && l.State == diag.LevelOK {
		return diag.Level{State: diag.LevelWarn, Cause: causeUneven}
	}
	return l
}

// withUneven sets it on the levels of the map, after applyLevels. It gives new levels: those of the map may be the
// ones of the shared memo.
func withUneven(m *diag.Map, u unevenObjects) {
	set := func(p **diag.Level, uneven bool) {
		if *p != nil {
			l := unevenLevel(**p, uneven)
			*p = &l
		}
	}
	for i := range m.Racks {
		r := &m.Racks[i]
		set(&r.Level, u.racks[r.Name])
		for j := range r.Machines {
			mc := &r.Machines[j]
			set(&mc.Level, u.machines[mc.Name])
			for k := range mc.Brokers {
				set(&mc.Brokers[k].Level, u.brokers[mc.Brokers[k].ID])
			}
		}
	}
}

// unevenLevels are lv with those of the brokers that stand out, on a copy: lv is shared.
func unevenLevels(lv diag.Levels, u unevenObjects) diag.Levels {
	if unmeasured(lv) {
		return lv
	}
	brokers := maps.Clone(lv.Brokers)
	if brokers == nil {
		brokers = map[int32]diag.Level{}
	}
	for id, uneven := range u.brokers {
		l, ok := brokers[id]
		if !ok {
			l = diag.Level{State: diag.LevelOK}
		}
		if uneven {
			brokers[id] = unevenLevel(l, true)
		}
	}
	lv.Brokers = brokers
	return lv
}
