package diag

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

// Measured gives a copy of the items of a problem, each with its figure in plain terms (Item.Measure): the items hold
// it in a unit that depends on the kind. in is the input the problem was drawn from and now its date (Unix ms). An item
// whose kind has no figure, or whose figure is not known, has none: not known is not zero.
func Measured(iss Issue, in Input, now int64) []Item {
	items := slices.Clone(iss.Items)
	var exposed, late map[string]int
	switch iss.Kind {
	case KindOutOfISR:
		late = latePartitions(in, iss.Focus.Brokers, items)
	case KindExposedBroker, KindExposedMachine, KindExposedRack:
		exposed = exposedPartitions(in, iss.Kind, items)
	}
	for i := range items {
		it := &items[i]
		switch iss.Kind {
		case KindGrowingLag, KindGroupLate:
			if age, ok := oldestUnread(in, it.Name); ok {
				it.Measure = &Measure{What: "age", Value: float64(age) / 1000, Unit: "s"}
			} else {
				it.Measure = &Measure{What: "unread", Value: float64(it.Value), Unit: "messages"}
			}
		case KindStoppedWithLag, KindGroupStuck:
			it.Measure = &Measure{What: "unread", Value: float64(it.Value), Unit: "messages"}
		case KindRetentionRisk:
			it.Measure = retentionMeasure(in, *it, now)
		case KindDiskFull, KindHostDiskFull, KindDiskImbalance:
			it.Measure = &Measure{What: "used", Value: float64(it.Value) / 100, Unit: "ratio"}
		case KindDiskSaturation, KindHostDiskSaturation:
			it.Measure = &Measure{What: "full_in", Value: float64(it.Value) * 3600, Unit: "s"}
		case KindThreadsSaturated, KindNetworkThreadsSaturated:
			it.Measure = &Measure{What: "idle", Value: float64(it.Value) / 100, Unit: "ratio"}
		case KindOutOfISR:
			// The value of the item adds up the late copies; the figure is in partitions.
			if n := min(late[it.Name], int(it.Value)); n > 0 {
				it.Measure = &Measure{What: "partitions", Value: float64(n), Unit: "partitions"}
			}
		case KindOffline, KindUnderMinISR, KindLeadersNotPreferred:
			it.Measure = &Measure{What: "partitions", Value: float64(it.Value), Unit: "partitions"}
		case KindExposedBroker, KindExposedMachine, KindExposedRack:
			if n := exposed[it.Name]; n > 0 {
				it.Measure = &Measure{What: "partitions", Value: float64(n), Unit: "partitions"}
			}
		case KindProducerSilent:
			it.Measure = &Measure{What: "silent_for", Value: float64(it.Value) / 1000, Unit: "s"}
		case KindFutureTimestamp:
			if it.Latest > 0 {
				it.Measure = &Measure{What: "ahead", Value: float64(max(it.Latest-now, 0)) / 1000, Unit: "s"}
			}
		case KindCertExpiring:
			if it.NotAfter > 0 {
				it.Measure = &Measure{What: "until", Value: float64(it.NotAfter), Unit: "ms"}
			}
		case KindRebalancing:
			// The restarts are the number the threshold is read on; when the length of a rebalance raised the problem
			// and the restarts did not reach it, the figure is that length.
			if it.Value < RebalancesMany && it.LongestMs > 0 {
				it.Measure = &Measure{What: "duration", Value: float64(it.LongestMs) / 1000, Unit: "s"}
			} else {
				it.Measure = &Measure{What: "restarts", Value: float64(it.Value), Unit: "restarts"}
			}
		case KindMemberLagging:
			it.Measure = &Measure{What: "members", Value: float64(it.Value), Unit: "members"}
		case KindGroupNoPosition:
			it.Measure = &Measure{What: "topics", Value: float64(it.Value), Unit: "topics"}
		case KindMembersUnbalanced:
			if it.Reading != nil {
				it.Measure = &Measure{What: "factor", Value: *it.Reading, Unit: "ratio"}
			}
		case KindRuleCrossed:
			if it.Reading != nil && iss.Rule != nil {
				it.Measure = &Measure{What: "metric", Value: *it.Reading, Unit: iss.Rule.Unit, Metric: iss.Rule.Metric, Ref: it.Ref, Change: it.Change, Silent: it.Unmeasured, At: it.MeasuredAt}
			}
		}
		if m := it.Measure; m != nil && m.What == "metric" {
			m.Low = strings.HasPrefix(iss.Rule.Op, "<")
		}
	}
	return items
}

// lower says whether the lower of two figures of this kind is the worse.
func (m Measure) lower() bool {
	switch m.What {
	case "margin", "idle", "full_in", "until":
		return true
	}
	return m.Low // a rule in "<"
}

// measureRank puts first, when the objects of a problem are not all measured alike, the figure that says the most:
// an age before a count of unread messages, what is already erased before the time that is left.
var measureRank = map[string]int{"unread": 1, "margin": 1}

// CompareMeasures orders two figures of a problem, the worse first.
func CompareMeasures(a, b Measure) int {
	if r := cmp.Compare(measureRank[a.What], measureRank[b.What]); r != 0 {
		return r
	}
	if a.lower() {
		return cmp.Compare(a.Value, b.Value)
	}
	return cmp.Compare(b.Value, a.Value)
}

// WorstMeasures gives the worse of two lists of figures, as JSON, each with its worst first: the one whose first
// figure is the worse, whole. old stays when the two do not measure the same thing, or when now says nothing.
func WorstMeasures(old, now []byte) []byte {
	var a, b []Measure
	if json.Unmarshal(now, &b) != nil || len(b) == 0 {
		return old
	}
	if json.Unmarshal(old, &a) != nil || len(a) == 0 {
		return now
	}
	was, is := a[0], b[0]
	low := is.lower()
	if was.What == is.What && (low && is.Value < was.Value || !low && is.Value > was.Value) {
		return now
	}
	return old
}

// oldestUnread is the age (ms) of the oldest unread message of a group, over its topics that lag.
func oldestUnread(in Input, group string) (age int64, ok bool) {
	for _, g := range in.Lags {
		if g.Group == group && g.Lag > 0 && g.Behind != nil {
			age, ok = max(age, g.Behind.Age()), true
		}
	}
	return age, ok
}

// retentionMeasure says how many partitions of a group the retention has already caught, else what RetentionLeft says
// of the group: the topics it has caught, else how long is left before it catches one (the date projected for a
// partition when there is one), else nothing.
func retentionMeasure(in Input, it Item, now int64) *Measure {
	if it.Overrun > 0 {
		return &Measure{What: "erased", Value: float64(it.Overrun), Unit: "partitions"}
	}
	var rows []GroupLag
	lost := 0
	for _, g := range in.Lags {
		if g.Group != it.Name {
			continue
		}
		rows = append(rows, g)
		if g.Lag > 0 && g.Lost && g.Unreadable == "" && !g.Abandoned {
			lost++
		}
	}
	left := RetentionLeft(rows)
	if left != nil && left.Lost {
		return &Measure{What: "erased", Value: float64(lost), Unit: "topics"}
	}
	margin := func(ms int64) *Measure {
		return &Measure{What: "margin", Value: float64(max(ms, 0)) / 1000, Unit: "s"}
	}
	switch {
	case left != nil && left.Ms == nil:
		return nil
	case it.Next != nil:
		return margin(it.Next.At - now)
	case left != nil:
		return margin(*left.Ms)
	}
	return nil
}

// latePartitions counts, for each topic of the items, the partitions that have a copy out of the ISR on one of the
// late brokers: those that move or have no leader are told by other problems.
func latePartitions(in Input, brokers []int32, items []Item) map[string]int {
	if in.Topology == nil {
		return nil
	}
	wanted := make(map[string]bool, len(items))
	for _, it := range items {
		wanted[it.Name] = true
	}
	out := map[string]int{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if !wanted[tp.Name] {
			continue
		}
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			late := func(r int32) bool { return slices.Contains(p.Replicas, r) && !slices.Contains(p.ISR, r) }
			if len(p.Adding)+len(p.Removing) == 0 && p.Leader >= 0 && slices.ContainsFunc(brokers, late) {
				out[tp.Name]++
			}
		}
	}
	return out
}

// exposedPartitions counts, for each topic of the items, the partitions that the loss of one domain of the kind would
// take under min.insync.replicas.
func exposedPartitions(in Input, kind string, items []Item) map[string]int {
	if in.Topology == nil {
		return nil
	}
	wanted := make(map[string]bool, len(items))
	for _, it := range items {
		wanted[it.Name] = true
	}
	l := newLayout(in)
	domain := func(int32) string { return "" }
	switch kind {
	case KindExposedMachine:
		domain = func(r int32) string { return l.brokers[r].machine }
	case KindExposedRack:
		domain = func(r int32) string { return l.brokers[r].rack }
	}
	out := map[string]int{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if !wanted[tp.Name] {
			continue
		}
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if len(p.Adding)+len(p.Removing) == 0 && exposedTo(p.Replicas, p.Need(tp.MinISR, in.Topology.MinBounded()), domain, kind == KindExposedBroker) {
				out[tp.Name]++
			}
		}
	}
	return out
}
