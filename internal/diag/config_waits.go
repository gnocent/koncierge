package diag

import (
	"slices"

	"koncierge/internal/source"
)

// What the history of the brokers proves of a setting: when a broker took its value, and whether it still waits for a
// restart to take the value of the others. Kafka does not show the file of a broker: the wait is deduced.

// ConfigRow is what the history keeps of the configuration of a broker from a date (ms) on.
type ConfigRow struct {
	Broker int32
	From   int64
	Config map[string]string
}

// pastValue is what a broker held of a key in a row.
type pastValue struct {
	from   int64
	value  string
	absent bool
}

func (v pastValue) is(value string, absent bool) bool { return v.value == value && v.absent == absent }

// pastOf gives what the broker b held of key, oldest first. A row without the id of the broker was written when only a few
// keys were kept, and says nothing of a missing one; a missing key is the default of the release, and nothing is said when
// that default is not known.
func pastOf(rows []ConfigRow, b source.Broker, key string) []pastValue {
	var out []pastValue
	for _, r := range rows {
		_, broker := r.Config["broker.id"]
		_, node := r.Config["node.id"]
		if r.Broker != b.ID || (!broker && !node) {
			continue
		}
		v := pastValue{from: r.From}
		if set, ok := r.Config[key]; ok {
			v.value = set
		} else if def, known := b.Defaults[key]; !known {
			continue
		} else if def.Value != nil {
			v.value = *def.Value
		} else {
			v.absent = true
		}
		out = append(out, v)
	}
	return out
}

// runStart is the index of the first of the latest values of past that are all the one given; len(past) when the last is
// another.
func runStart(past []pastValue, value string, absent bool) int {
	i := len(past)
	for i > 0 && past[i-1].is(value, absent) {
		i--
	}
	return i
}

// SetAt is when the broker b took the value it holds of key (ms): 0 when the history has not seen it hold another one.
func SetAt(rows []ConfigRow, b source.Broker, key, value string) int64 {
	past := pastOf(rows, b, key)
	if i := runStart(past, value, false); i > 0 && i < len(past) {
		return past[i].from
	}
	return 0
}

// MarkWaits dates, in the gaps of p, the brokers that wait for a restart: the key does not change without one, and most of
// the brokers that hold the majority value held that of this broker when it started (started, ms by broker), and took the
// new one since. A broker whose start is not known never waits.
func MarkWaits(p *ConfigPeers, brokers []source.Broker, rows []ConfigRow, started map[int32]int64) {
	by := map[int32]source.Broker{}
	for _, b := range brokers {
		by[b.ID] = b
	}
	for i := range p.Gaps {
		g := &p.Gaps[i]
		if g.Tie || g.Hot == nil || *g.Hot {
			continue
		}
		var holders []int32
		for _, id := range p.Compared {
			of := func(v PeerValue) bool { return v.Broker == id }
			if !slices.ContainsFunc(g.Differ, of) && !slices.ContainsFunc(g.AtDefault, of) {
				holders = append(holders, id)
			}
		}
		for j := range g.Differ {
			g.Differ[j].WaitsSince = waitsSince(g, g.Differ[j], holders, by, rows, started[g.Differ[j].Broker])
		}
	}
}

// waitsSince is when the first of the others took the value the broker of v waits for, 0 when it does not wait.
func waitsSince(g *ConfigGap, v PeerValue, holders []int32, by map[int32]source.Broker, rows []ConfigRow, start int64) int64 {
	if start == 0 {
		return 0
	}
	// it has kept its value since it started
	for _, own := range pastOf(rows, by[v.Broker], g.Key) {
		if own.from > start && !own.is(v.Value, v.Absent) {
			return 0
		}
	}
	changed, first := 0, int64(0)
	for _, id := range holders {
		past := pastOf(rows, by[id], g.Key)
		before := -1
		for k := range past {
			if past[k].from <= start {
				before = k
			}
		}
		i := runStart(past, g.Majority, g.MajorityAbsent)
		if before < 0 || !past[before].is(v.Value, v.Absent) || i == len(past) || i <= before {
			continue
		}
		changed++
		if first == 0 || past[i].from < first {
			first = past[i].from
		}
	}
	if changed*2 <= len(holders) {
		return 0
	}
	return first
}
