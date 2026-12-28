package diag

import (
	"cmp"
	"maps"
	"slices"

	"koncierge/internal/source"
)

// peerOwnKeys are the keys that are each broker's own: they differ by nature, and are never a gap. So are the paths of
// the key stores (source.KindPath).
var peerOwnKeys = map[string]bool{
	"broker.id": true, "node.id": true, "broker.rack": true, "process.roles": true, "listeners": true,
	"advertised.listeners": true, "log.dir": true, "log.dirs": true, "metadata.log.dir": true, "cordoned.log.dirs": true,
	"controller.quorum.voters": true, "controller.quorum.bootstrap.servers": true,
}

func ownKey(key string) bool { return peerOwnKeys[key] || source.Kind(key, false) == source.KindPath }

// PeerValue is what one broker holds of a key; Absent when its configuration was read and does not hold the key.
type PeerValue struct {
	Broker int32  `json:"broker"`
	Value  string `json:"value"`
	Absent bool   `json:"absent,omitempty"`
	// WaitsSince is set when the broker waits for a restart to take the value of the others (see MarkWaits).
	WaitsSince int64 `json:"waits_since,omitempty"`
}

// ConfigGap is one key on which the brokers differ. Majority is the value held by most brokers (MajorityAbsent when
// that is the absence of the key). When two values or more tie for the most brokers there is none: Tie is true,
// Majority empty, and Differ lists every broker with its value. Otherwise Differ lists the brokers that hold
// another value than the majority,
// those of AtDefault aside.
type ConfigGap struct {
	Key    string `json:"key"`
	Domain string `json:"domain"`
	// Hot says whether the key can change without a restart, absent when Kafka did not say. Default is the default of
	// the releases of the brokers compared, absent when unknown, when there is none or when they differ.
	Hot            *bool       `json:"hot,omitempty"`
	Default        *string     `json:"default,omitempty"`
	Majority       string      `json:"majority,omitempty"`
	MajorityAbsent bool        `json:"majority_absent,omitempty"`
	Tie            bool        `json:"tie,omitempty"`
	Differ         []PeerValue `json:"differ"`
	// AtDefault are the brokers that hold another value than the majority, at the default of their release as the
	// majority is: not set apart.
	AtDefault []PeerValue `json:"at_default,omitempty"`
}

// ConfigPeers is the comparison of the brokers on the keys of their configuration that the collection follows.
// Tracked counts the keys compared (those of any broker read, less each broker's own keys), Brokers the brokers whose
// configuration was read (a broker without any is left out, not counted as holding nothing), ReadAt when it was read
// (ms: the oldest reading of the brokers compared, else the date given). Compared names those brokers, by id: the broker
// whose configuration was not read is not among them, so that a page can tell « identical to the others » from « not read ».
// Gaps are sorted by key. Unsure names, for a past date, the keys that cannot be compared: the history does not hold
// them for a broker whose default is not known.
type ConfigPeers struct {
	Tracked  int         `json:"tracked"`
	Brokers  int         `json:"brokers"`
	Compared []int32     `json:"compared"`
	ReadAt   int64       `json:"read_at,omitempty"`
	Gaps     []ConfigGap `json:"gaps"`
	Unsure   []string    `json:"unsure,omitempty"`
}

// held is what one broker holds of a key. std says that it runs the default of its release.
type held struct {
	value       string
	absent, std bool
}

// heldBy gives the ordinary settings of a broker: every setting of the reading when there is one, else the keys kept.
func heldBy(b source.Broker) map[string]held {
	out := map[string]held{}
	if len(b.Settings) > 0 {
		for _, e := range b.Settings {
			if source.Kind(e.Key, e.Sensitive) == source.KindOrdinary {
				out[e.Key] = held{value: e.Value, std: e.Source == source.ConfigDefault}
			}
		}
		return out
	}
	for k, v := range b.Config {
		def := b.Defaults[k].Value
		out[k] = held{value: v, std: def != nil && *def == v}
	}
	return out
}

// ComparePeers compares the configuration of the brokers as last read; at dates the answer when no broker says when it was
// read. With fewer than two brokers read there is nothing to compare: no gap.
func ComparePeers(brokers []source.Broker, at int64) ConfigPeers { return compare(brokers, at, false) }

// ComparePastPeers is the same for a past date, where only the keys kept are known: a key that a broker does not hold is
// the default of its release, and cannot be compared when that default is not known.
func ComparePastPeers(brokers []source.Broker, at int64) ConfigPeers {
	return compare(brokers, at, true)
}

func compare(brokers []source.Broker, at int64, past bool) ConfigPeers {
	read := make([]source.Broker, 0, len(brokers))
	for _, b := range brokers {
		if len(b.Config) > 0 || len(b.Settings) > 0 {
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
	holds := make([]map[string]held, len(read))
	for i, b := range read {
		holds[i] = heldBy(b)
		for k := range holds[i] {
			// the throttle keys are only there for the time of a move: they are not a gap either
			if !ownKey(k) && !slices.Contains(source.ThrottleKeys, k) {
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
		count := map[PeerValue]int{}     // by value, the broker left out of the key
		atStd := make([]bool, len(read)) // at the default of its release, or a release without the key
		standard, unknown := true, false
		for i, b := range read {
			h, ok := holds[i][key]
			if !ok {
				h = held{absent: true}
				if past {
					def, known := b.Defaults[key]
					unknown = unknown || !known
					if h.std = known; def.Value != nil {
						h = held{value: *def.Value, std: true}
					}
				}
			}
			// a release that does not have the key does not set it apart
			atStd[i] = h.std || h.absent
			standard = standard && atStd[i]
			vals[i] = PeerValue{Broker: b.ID, Value: h.value, Absent: h.absent}
			count[PeerValue{Value: h.value, Absent: h.absent}]++
		}
		if unknown {
			out.Unsure = append(out.Unsure, key)
			continue
		}
		// two releases at their own default are no gap, whatever the two values
		if len(count) == 1 || standard {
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
		g := ConfigGap{Key: key, Domain: ConfigDomain(key), Hot: hotOf(read, key), Default: defaultOf(read, key), Tie: tied}
		if !tied {
			g.Majority, g.MajorityAbsent = top.Value, top.Absent
		}
		isTop := func(v PeerValue) bool { return v.Value == top.Value && v.Absent == top.Absent }
		topStd := !tied
		for i, v := range vals {
			topStd = topStd && (!isTop(v) || atStd[i])
		}
		for i, v := range vals {
			switch {
			case !tied && isTop(v):
			case topStd && atStd[i]:
				g.AtDefault = append(g.AtDefault, v)
			default:
				g.Differ = append(g.Differ, v)
			}
		}
		if len(g.Differ) == 0 {
			continue
		}
		out.Gaps = append(out.Gaps, g)
	}
	return out
}

// hotOf says what Kafka says of a key, by the reading of the brokers, else by their releases.
func hotOf(brokers []source.Broker, key string) *bool {
	var out *bool
	say := func(hot bool) {
		if out == nil || hot {
			out = &hot
		}
	}
	for _, b := range brokers {
		if i := slices.IndexFunc(b.Settings, func(e source.ConfigEntry) bool { return e.Key == key }); i >= 0 {
			say(b.Settings[i].Hot())
		} else if def, ok := b.Defaults[key]; ok {
			say(!def.ReadOnly)
		}
	}
	return out
}

func defaultOf(brokers []source.Broker, key string) *string {
	var out *string
	for _, b := range brokers {
		if b.Defaults == nil {
			return nil // not read: the default of the others is not told as that of all
		}
		def, ok := b.Defaults[key]
		if !ok {
			continue // a release without the key
		}
		if def.Value == nil || out != nil && *out != *def.Value {
			return nil
		}
		out = def.Value
	}
	return out
}

// The states of a setting of a broker.
const (
	ConfigApart = "apart" // the other brokers hold another value
	ConfigSame  = "same"  // set, as on the others
	// ConfigUncompared is a setting that could not be compared: a broker's default unknown, or no other broker read.
	ConfigUncompared = "uncompared"
	ConfigOwn        = "own"     // each broker's own
	ConfigAtStd      = "default" // the default of the release
	ConfigMasked     = "masked"  // a secret
	// ConfigWaiting is apart, and for want of a restart.
	ConfigWaiting = "waiting"
)

// ConfigStates gives the state of each setting of the broker b, p being the comparison of the brokers.
func ConfigStates(p ConfigPeers, b source.Broker) map[string]string {
	apart := map[string]string{}
	for _, g := range p.For(b.ID).Gaps {
		apart[g.Key] = ConfigApart
		if slices.ContainsFunc(g.Differ, func(v PeerValue) bool { return v.Broker == b.ID && v.WaitsSince > 0 }) {
			apart[g.Key] = ConfigWaiting
		}
	}
	out := map[string]string{}
	state := func(key string, std bool) {
		switch {
		case ownKey(key):
			out[key] = ConfigOwn
		case apart[key] != "":
			out[key] = apart[key]
		case slices.Contains(p.Unsure, key):
			out[key] = ConfigUncompared
		case std:
			out[key] = ConfigAtStd
		case len(p.Compared) < 2:
			out[key] = ConfigUncompared
		default:
			out[key] = ConfigSame
		}
	}
	for key, h := range heldBy(b) {
		state(key, h.std)
	}
	for _, e := range b.Settings {
		switch source.Kind(e.Key, e.Sensitive) {
		case source.KindSecret:
			out[e.Key] = ConfigMasked
		case source.KindPath:
			state(e.Key, false)
		}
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
