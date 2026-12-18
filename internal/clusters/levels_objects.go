package clusters

import "koncierge/internal/diag"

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
