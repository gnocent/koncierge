package operations

import (
	"slices"
	"strconv"
	"strings"
)

// Verdict of one point of a check, or of the whole: no score, a word.
type Verdict string

// The verdicts, from the best to the worst.
const (
	VerdictSame     Verdict = "same"
	VerdictNotWorse Verdict = "not_worse"
	VerdictWait     Verdict = "wait" // not yet: the ISR is not whole, the configuration is not read again, the leaders are on their way
	VerdictWorse    Verdict = "worse"
)

// Names of the points of a check.
const (
	PointISR     = "isr"
	PointLeaders = "leaders"
	PointConfig  = "config"
	PointPeers   = "peers"
	PointAgents  = "agents"
	PointCluster = "cluster"
)

// Point is one comparison of a unit with its state before. Detail is a code the screen words: not_expected (the leaders do not
// come back by themselves), not_reread (the configuration was not read again since the return), or the keys that differ.
type Point struct {
	Name    string  `json:"name"`
	Verdict Verdict `json:"verdict"`
	Detail  string  `json:"detail,omitempty"`
	Before  int     `json:"before,omitempty"`
	Now     int     `json:"now,omitempty"`
}

// Checks is the check of a unit that came back: "not worse than before, as good if possible".
type Checks struct {
	At      int64   `json:"at"`
	Verdict Verdict `json:"verdict"`
	Points  []Point `json:"points"`
}

func rank(v Verdict) int {
	switch v {
	case VerdictSame:
		return 0
	case VerdictNotWorse:
		return 1
	case VerdictWait:
		return 2
	}
	return 3
}

func sum(m map[int32]int, ids []int32) int {
	n := 0
	for _, id := range ids {
		n += m[id]
	}
	return n
}

// Check compares the unit with its state before. back is when the unit came back (ms): a configuration read before is not
// the one of the restarted broker. synced is when its replicas were all back in the ISR (0: not yet): the leaders are awaited
// for one check of the rebalance and a margin after it, then no more.
func Check(before, now Snapshot, u UnitDef, back, synced int64) Checks {
	c := Checks{At: now.At, Verdict: VerdictSame}
	// Long after the full ISR nothing is awaited any more: what still cannot be read is to review.
	overdue := synced > 0 && now.At-synced > seenLeadersFor && sum(now.OutOfISR, u.Brokers) == 0
	add := func(p Point) {
		if overdue && (p.Detail == "not_reread" || p.Detail == "agent_silent") {
			p.Verdict = VerdictWorse
		}
		c.Points = append(c.Points, p)
		v := p.Verdict
		if p.Detail == "not_expected" || p.Detail == "not_back" { // waiting for the leaders would never end
			v = VerdictNotWorse
		}
		if rank(v) > rank(c.Verdict) {
			c.Verdict = v
		}
	}
	// ISR: every replica of the unit is back in it.
	b, n := sum(before.OutOfISR, u.Brokers), sum(now.OutOfISR, u.Brokers)
	switch {
	case n > 0:
		add(Point{Name: PointISR, Verdict: VerdictWait, Before: b, Now: n})
	case b > 0:
		add(Point{Name: PointISR, Verdict: VerdictNotWorse, Before: b, Now: n})
	default:
		add(Point{Name: PointISR, Verdict: VerdictSame, Before: b, Now: n})
	}
	// Leaders: they come back by themselves only with the automatic rebalance (true by default, when the key is not read).
	bl, nl := sum(before.Leaders, u.Brokers), sum(now.Leaders, u.Brokers)
	switch {
	case nl < bl:
		p := Point{Name: PointLeaders, Verdict: VerdictWait, Before: bl, Now: nl}
		switch {
		case !autoRebalance(now, u.Brokers):
			p.Detail = "not_expected"
		case synced > 0 && now.At-synced > rebalanceEvery(now, u.Brokers)+rebalanceMargin:
			p.Detail = "not_back"
		}
		add(p)
	case nl > bl:
		add(Point{Name: PointLeaders, Verdict: VerdictNotWorse, Before: bl, Now: nl})
	default:
		add(Point{Name: PointLeaders, Verdict: VerdictSame, Before: bl, Now: nl})
	}
	// Configuration, face to its own before, then face to its peers.
	var reread, changed, peers []string
	shared := sharedKeys(before)
	for _, id := range u.Brokers {
		old := before.Config[id]
		if len(old) == 0 {
			continue // nothing to compare with
		}
		cur := now.Config[id]
		if len(cur) == 0 || (now.ConfigAt[id] > 0 && now.ConfigAt[id] < back) { // 0: the source does not date its readings
			reread = append(reread, "")
			continue
		}
		for k, v := range old {
			// A key without a value now, or without one before, is not a change (the list of the kept keys grows).
			if w, ok := cur[k]; ok && w != v {
				changed = append(changed, k)
			}
		}
		for k, v := range shared {
			if w, ok := cur[k]; ok && w != v && !slices.Contains(changed, k) {
				peers = append(peers, k)
			}
		}
	}
	slices.Sort(changed)
	changed = slices.Compact(changed)
	slices.Sort(peers)
	peers = slices.Compact(peers)
	switch {
	case len(changed) > 0:
		add(Point{Name: PointConfig, Verdict: VerdictWorse, Detail: strings.Join(changed, ",")})
	case len(reread) > 0:
		add(Point{Name: PointConfig, Verdict: VerdictWait, Detail: "not_reread"})
	default:
		add(Point{Name: PointConfig, Verdict: VerdictSame})
	}
	if len(peers) > 0 {
		add(Point{Name: PointPeers, Verdict: VerdictWorse, Detail: strings.Join(peers, ",")})
	} else {
		add(Point{Name: PointPeers, Verdict: VerdictSame})
	}
	// Agents: one that answered before and is silent now.
	silent := false
	for _, id := range u.Brokers {
		if before.Agents[id] && !now.Agents[id] {
			silent = true
		}
	}
	if silent {
		add(Point{Name: PointAgents, Verdict: VerdictWait, Detail: "agent_silent"})
	} else {
		add(Point{Name: PointAgents, Verdict: VerdictSame})
	}
	// The cluster as a whole.
	bc, nc := before.Cluster, now.Cluster
	switch {
	case nc.Offline > bc.Offline || nc.UnderMinISR > bc.UnderMinISR:
		add(Point{Name: PointCluster, Verdict: VerdictWorse, Before: bc.Offline + bc.UnderMinISR, Now: nc.Offline + nc.UnderMinISR})
	case nc.Offline < bc.Offline || nc.UnderMinISR < bc.UnderMinISR:
		add(Point{Name: PointCluster, Verdict: VerdictNotWorse, Before: bc.Offline + bc.UnderMinISR, Now: nc.Offline + nc.UnderMinISR})
	default:
		add(Point{Name: PointCluster, Verdict: VerdictSame, Before: bc.Offline + bc.UnderMinISR, Now: nc.Offline + nc.UnderMinISR})
	}
	return c
}

// autoRebalance says whether the automatic rebalance is on for these brokers (a key not read is the default of Kafka: true).
func autoRebalance(s Snapshot, ids []int32) bool {
	for _, id := range ids {
		if s.Config[id][KeyAutoRebalance] == "false" {
			return false
		}
	}
	return true
}

// sharedKeys gives the keys that all the brokers read had with one value at the start (at least two brokers).
func sharedKeys(s Snapshot) map[string]string {
	if len(s.Config) < 2 {
		return nil
	}
	var out map[string]string
	for _, cfg := range s.Config {
		if out == nil {
			out = cloneConfig(cfg)
			continue
		}
		for k, v := range out {
			if w, ok := cfg[k]; !ok || w != v {
				delete(out, k)
			}
		}
	}
	return out
}

// rebalanceMargin is the margin after the interval of the automatic rebalance, for a capture and the election itself.
const rebalanceMargin = 90_000

// rebalanceEvery is the interval of the automatic rebalance of these brokers in ms: the largest one read, 300 s by default.
func rebalanceEvery(s Snapshot, ids []int32) int64 {
	var every int64
	for _, id := range ids {
		if v, err := strconv.ParseInt(s.Config[id][KeyRebalanceCheck], 10, 64); err == nil && v > every {
			every = v
		}
	}
	if every == 0 {
		every = 300
	}
	return every * 1000
}
