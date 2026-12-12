package diag

import (
	"cmp"
	"maps"
	"slices"

	"koncierge/internal/source"
)

// peerOwnKeys are the keys that are each broker's own: they differ by nature, and are never a gap. broker.id and node.id
// are not among the keys the collection follows today; they are listed so that following them later does not turn every
// broker into a gap.
var peerOwnKeys = map[string]bool{
	"broker.rack": true, "log.dirs": true, "listeners": true, "advertised.listeners": true,
	"broker.id": true, "node.id": true,
}

// PeerValue is what one broker holds of a key; Absent when its configuration was read and does not hold the key.
type PeerValue struct {
	Broker int32  `json:"broker"`
	Value  string `json:"value"`
	Absent bool   `json:"absent,omitempty"`
}

// ConfigGap is one key on which the brokers differ. Majority is the value held by most brokers (MajorityAbsent when
// that is the absence of the key). When two values or more tie for the most brokers there is none: Tie is true,
// Majority empty, and Differ lists every broker with its value. Otherwise Differ lists the brokers that hold
// another value than the majority.
type ConfigGap struct {
	Key            string      `json:"key"`
	Majority       string      `json:"majority,omitempty"`
	MajorityAbsent bool        `json:"majority_absent,omitempty"`
	Tie            bool        `json:"tie,omitempty"`
	Differ         []PeerValue `json:"differ"`
}

// ConfigPeers is the comparison of the brokers on the keys of their configuration that the collection follows.
// Tracked counts the keys compared (those of any broker read, less each broker's own keys), Brokers the brokers whose
// configuration was read (a broker without any is left out, not counted as holding nothing), ReadAt when it was read
// (ms: the oldest reading of the brokers compared, else the date given). Compared names those brokers, by id: the broker
// whose configuration was not read is not among them, so that a page can tell « identical to the others » from « not read ».
// Gaps are sorted by key.
type ConfigPeers struct {
	Tracked  int         `json:"tracked"`
	Brokers  int         `json:"brokers"`
	Compared []int32     `json:"compared"`
	ReadAt   int64       `json:"read_at,omitempty"`
	Gaps     []ConfigGap `json:"gaps"`
}

// ComparePeers compares the configuration of the brokers; at dates the answer when no broker says when it was read.
// With fewer than two brokers read there is nothing to compare: no gap.
func ComparePeers(brokers []source.Broker, at int64) ConfigPeers {
	read := make([]source.Broker, 0, len(brokers))
	for _, b := range brokers {
		if len(b.Config) > 0 {
			read = append(read, b)
		}
	}
	slices.SortFunc(read, func(a, b source.Broker) int { return cmp.Compare(a.ID, b.ID) })
	out := ConfigPeers{Brokers: len(read), Compared: make([]int32, 0, len(read)), Gaps: []ConfigGap{}}
	for _, b := range read {
		out.Compared = append(out.Compared, b.ID)
		if b.ConfigAt > 0 && (out.ReadAt == 0 || b.ConfigAt < out.ReadAt) {
			out.ReadAt = b.ConfigAt
		}
	}
	if out.ReadAt == 0 && len(read) > 0 {
		out.ReadAt = at
	}
	keys := map[string]bool{}
	for _, b := range read {
		for k := range b.Config {
			if !peerOwnKeys[k] {
				keys[k] = true
			}
		}
	}
	out.Tracked = len(keys)
	if len(read) < 2 {
		return out
	}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		vals := make([]PeerValue, len(read))
		count := map[PeerValue]int{} // by value, the broker left out of the key
		for i, b := range read {
			v, ok := b.Config[key]
			vals[i] = PeerValue{Broker: b.ID, Value: v, Absent: !ok}
			count[PeerValue{Value: v, Absent: !ok}]++
		}
		if len(count) == 1 {
			continue
		}
		var top PeerValue
		best, tied := 0, false
		for v, n := range count {
			switch {
			case n > best:
				top, best, tied = v, n, false
			case n == best:
				tied = true
			}
		}
		g := ConfigGap{Key: key, Tie: tied}
		if !tied {
			g.Majority, g.MajorityAbsent = top.Value, top.Absent
		}
		for _, v := range vals {
			if tied || v.Value != top.Value || v.Absent != top.Absent {
				g.Differ = append(g.Differ, v)
			}
		}
		out.Gaps = append(out.Gaps, g)
	}
	return out
}

// For keeps the gaps that name a broker (it holds a value other than the majority, or there is no majority).
func (p ConfigPeers) For(broker int32) ConfigPeers {
	out := p
	out.Gaps = []ConfigGap{}
	for _, g := range p.Gaps {
		if slices.ContainsFunc(g.Differ, func(v PeerValue) bool { return v.Broker == broker }) {
			out.Gaps = append(out.Gaps, g)
		}
	}
	return out
}
