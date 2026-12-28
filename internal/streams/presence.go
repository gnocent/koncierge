package streams

import "sort"

// PresenceWindow is the length of the presence series of an application (7 days, in ms).
const PresenceWindow int64 = 7 * 24 * 3600 * 1000

// presenceMargin is the part of the window that may lack history before the series is said too short (12 h): the first
// capture is never exactly at the start of the window.
const presenceMargin int64 = 12 * 3600 * 1000

// GroupInterval is one interval of the group of an application (a row of group_iv): the members it had from From to To
// (ms; To 0 is an interval still open).
type GroupInterval struct {
	From, To int64
	Members  []Member
	// Unknown: the group was listed but not described, so nothing is known of its members: no presence, no rebalance across it.
	Unknown bool
}

// Span is a time during which an instance was in the group.
type Span struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// PresenceInstance is the presence of one instance (its client.id before the thread suffix), oldest span first.
type PresenceInstance struct {
	ID string `json:"id"`
	// Host is the last machine it was seen on in the window, empty when not known.
	Host  string `json:"host"`
	Spans []Span `json:"spans"`
}

// Rebalance is the date at which the group changed its members or what they carry. Kind is "arrival" or
// "departure" when instances only came or only left, "rebalance" otherwise.
type Rebalance struct {
	At   int64  `json:"at"`
	Kind string `json:"kind"`
}

// PresenceSeries is the series of the 7 days that end at Now.
type PresenceSeries struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
	// Since is the date of the oldest interval that the history keeps for the group (0 when there is none).
	Since int64 `json:"since"`
	// TooShort: the history starts after the beginning of the window (past the margin), so what comes before Since
	// is not known and nothing is said about it.
	TooShort   bool               `json:"too_short"`
	Instances  []PresenceInstance `json:"instances"`
	Rebalances []Rebalance        `json:"rebalances"`
	// CountedAt are the dates of the rebalances that the journal of the group counts (store.CountsAsRebalance), oldest first, in
	// the window: the number of rebalances of the group, the same as everywhere. Absent when the journal says nothing of the group,
	// then Rebalances are only changes seen between two readings.
	CountedAt []int64 `json:"counted_at,omitempty"`
}

// PresenceOf builds the presence of the instances of an application from the intervals of its group, oldest first.
// since is the date of the oldest interval kept by the history for this group, 0 when it is not known (the oldest
// interval given is taken). Spans are cut to the window; two spans of one instance that touch are one. A gap between
// two intervals is an absence of everyone. Instances sorted by identifier, then machine.
func PresenceOf(ivs []GroupInterval, now, since int64) PresenceSeries {
	from := now - PresenceWindow
	p := PresenceSeries{From: from, To: now, Since: since, Instances: []PresenceInstance{}, Rebalances: []Rebalance{}}
	if since == 0 && len(ivs) > 0 {
		p.Since = ivs[0].From
	}
	p.TooShort = p.Since == 0 || p.Since > from+presenceMargin
	// an identifier seen on two machines at once names two instances, told apart by their address
	shared := map[string]bool{}
	for _, iv := range ivs {
		if iv.Unknown {
			continue
		}
		host := map[string]string{}
		for _, in := range Instances(iv.Members) {
			if h, ok := host[in.ID]; ok && h != in.Host {
				shared[in.ID] = true
			}
			host[in.ID] = in.Host
		}
	}
	byKey := map[string]*PresenceInstance{}
	var prev map[string]string // instance -> what it carries, in the previous interval
	havePrev := false
	for _, iv := range ivs {
		to := iv.To
		if to == 0 || to > now {
			to = now
		}
		if iv.Unknown {
			havePrev = false
			continue
		}
		cur, seen := map[string]string{}, map[string]Instance{}
		for _, in := range Instances(iv.Members) {
			k := in.ID
			if shared[k] {
				k = Key(in)
			}
			cur[k], seen[k] = assignKey(in.Assigned()), in
		}
		if havePrev && iv.From > from && iv.From <= now {
			if kind := changeKind(prev, cur); kind != "" {
				p.Rebalances = append(p.Rebalances, Rebalance{At: iv.From, Kind: kind})
			}
		}
		prev, havePrev = cur, true
		start := max(iv.From, from)
		if to <= start {
			continue
		}
		for k, in := range seen {
			pi := byKey[k]
			if pi == nil {
				pi = &PresenceInstance{ID: in.ID}
				byKey[k] = pi
			}
			if h := in.Host; h != "" {
				pi.Host = h
			}
			if n := len(pi.Spans); n > 0 && pi.Spans[n-1].To >= start {
				pi.Spans[n-1].To = max(pi.Spans[n-1].To, to)
			} else {
				pi.Spans = append(pi.Spans, Span{start, to})
			}
		}
	}
	for _, pi := range byKey {
		p.Instances = append(p.Instances, *pi)
	}
	sort.Slice(p.Instances, func(i, j int) bool {
		a, b := p.Instances[i], p.Instances[j]
		return a.ID < b.ID || a.ID == b.ID && a.Host < b.Host
	})
	return p
}

// assignKey is a comparable form of what an instance carries.
func assignKey(m map[string][]int32) string {
	topics := make([]string, 0, len(m))
	for t := range m {
		topics = append(topics, t)
	}
	sort.Strings(topics)
	var b []byte
	for _, t := range topics {
		b = append(b, t...)
		for _, p := range m[t] {
			b = append(b, ',', byte(p>>24), byte(p>>16), byte(p>>8), byte(p))
		}
		b = append(b, ';')
	}
	return string(b)
}

// changeKind says how the group moved from one interval to the next, "" when it did not (only its state changed).
func changeKind(prev, cur map[string]string) string {
	came, left, moved := false, false, false
	for id, a := range cur {
		if b, ok := prev[id]; !ok {
			came = true
		} else if a != b {
			moved = true
		}
	}
	for id := range prev {
		if _, ok := cur[id]; !ok {
			left = true
		}
	}
	switch {
	case came && !left:
		return "arrival"
	case left && !came:
		return "departure"
	case came || left || moved:
		return "rebalance"
	}
	return ""
}
