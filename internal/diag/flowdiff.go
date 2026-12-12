package diag

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
)

// Kinds of change between two flows (FlowChange.Change).
const (
	ChangeNew      = "new"       // absent from the older flow
	ChangeGone     = "gone"      // absent from the newer one
	ChangeRate     = "rate"      // the rate changed by a quarter or more
	ChangeFromZero = "from_zero" // nothing read or produced before, something now: a percentage would say nothing
)

// Thresholds of a change of rate: the rate moves by at least ChangePct, and one of the two sides is at least ChangeFloor msg/s (a
// topic that goes from 0.02 to 0.04 msg/s has not changed).
const (
	ChangePct   = 25.0
	ChangeFloor = 1.0
)

// ChangePair is the kind of the change of a couple of group and topic: what the group reads of the topic.
const ChangePair = "pair"

// FlowChange is one thing that differs between two flows: a node (topic, family, group, family of groups), or a couple of group and
// topic. Before and After are the rates of the older and the newer flow in msg/s (the produced rate of a topic or a family, the read
// rate of a group or of a couple). Pct is the change in percent, absent for from_zero; a couple that stopped is -100, not gone.
type FlowChange struct {
	ID     string   `json:"id"`
	Kind   string   `json:"kind"`
	Name   string   `json:"name"`
	Change string   `json:"change"`
	Before float64  `json:"before"`
	After  float64  `json:"after"`
	Pct    *float64 `json:"pct,omitempty"`
	// Source and Target are, for a couple, the ids of the topic node and of the group node.
	Source string `json:"source,omitempty"`
	Target string `json:"target,omitempty"`
}

// FlowDiff is what the newer flow has changed against the older one.
type FlowDiff struct {
	Nodes []FlowChange `json:"nodes"`
	Links []FlowChange `json:"links"`
	// The totals count every change, nodes and couples together, whether or not a list was cut.
	New      int `json:"new"`
	Gone     int `json:"gone"`
	Rate     int `json:"rate"`
	FromZero int `json:"from_zero"`
	// Truncated says that a list was cut to its first Cap changes.
	Truncated bool `json:"truncated,omitempty"`
}

// Total is the number of changes.
func (d FlowDiff) Total() int { return d.New + d.Gone + d.Rate + d.FromZero }

// capMinPerChange is how many changes of each kind a cut list keeps at least, when it has them: a thousand new topics must not hide
// the three couples that stopped.
const capMinPerChange = 5

// Cap cuts each list to its n greatest gaps, all kinds mixed (the size of a gap is the move of the rate, in msg/s), keeping at least
// capMinPerChange of each kind that has so many; the list keeps its order. The totals stay those of every change.
func (d *FlowDiff) Cap(n int) {
	d.Nodes, d.Truncated = capList(d.Nodes, n, d.Truncated)
	d.Links, d.Truncated = capList(d.Links, n, d.Truncated)
}

func capList(list []FlowChange, n int, truncated bool) ([]FlowChange, bool) {
	if len(list) <= n {
		return list, truncated
	}
	order := make([]int, len(list))
	for i := range order {
		order[i] = i
	}
	size := func(i int) float64 { return math.Abs(list[i].After - list[i].Before) }
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Or(cmp.Compare(size(b), size(a)), cmp.Compare(list[a].ID, list[b].ID)) })
	keep, per, taken := make([]bool, len(list)), map[string]int{}, 0
	for _, i := range order {
		if taken < n && per[list[i].Change] < capMinPerChange {
			keep[i], taken = true, taken+1
			per[list[i].Change]++
		}
	}
	for _, i := range order {
		if taken < n && !keep[i] {
			keep[i], taken = true, taken+1
		}
	}
	out := make([]FlowChange, 0, n)
	for i, c := range list {
		if keep[i] {
			out = append(out, c)
		}
	}
	return out, true
}

// Within keeps the changes that the filtered flows show: a thing that the newer one draws, or that is gone and that the older one drew.
// The comparison is made on the flows without the filter (a group that is no longer in trouble is not gone), and the filter then
// applies to what is shown. The totals are counted again on what is kept.
func (d *FlowDiff) Within(old, now Flow) {
	oldRates, nowRates := rates(old), rates(now)
	shown := func(c FlowChange) bool {
		if c.Kind == ChangePair {
			k := flowLinkKey{c.Source, c.Target}
			_, inNow := now.pairs[k]
			_, inOld := old.pairs[k]
			return inNow || (c.Change == ChangeGone && inOld)
		}
		_, inNow := nowRates[c.ID]
		_, inOld := oldRates[c.ID]
		return inNow || (c.Change == ChangeGone && inOld)
	}
	nodes, links := d.Nodes, d.Links
	*d = FlowDiff{Nodes: []FlowChange{}, Links: []FlowChange{}}
	for _, c := range nodes {
		if shown(c) {
			d.add(&d.Nodes, c)
		}
	}
	for _, c := range links {
		if shown(c) {
			d.add(&d.Links, c)
		}
	}
}

// isCompared says which nodes that two flows are compared on: the topics, the families, the groups and the families of groups, the
// stable ones. The members are not (a member.id is given again at each join, KIP-394, and is stable only with a group.instance.id,
// KIP-345), nor the partitions, the brokers and the racks.
func isCompared(kind string) bool {
	switch kind {
	case NodeTopic, NodeFamily, NodeGroup, NodeGroupFamily:
		return true
	}
	return false
}

// CompareFlows says what differs from the flow old to the flow now, two flows of the same level and zoom: the nodes that are new or
// gone, those whose rate changed by 25 % or more (one side at 1 msg/s at least), the same for the couples of group and topic. A node
// that one of the flows folds into "others" is neither new nor gone, nor is a couple whose end is. Pure: it compares two states and
// knows no date of creation or deletion. A couple that stopped (a rate of 0 now) is -100 %, not gone: the group still has a position
// on the topic; it is gone when the group no longer has one, or the topic or the group is gone.
func CompareFlows(old, now Flow) FlowDiff {
	d := FlowDiff{Nodes: []FlowChange{}, Links: []FlowChange{}}
	oldNodes, nowNodes := rates(old), rates(now)
	for _, id := range union(oldNodes, nowNodes) {
		o, inOld := oldNodes[id]
		n, inNow := nowNodes[id]
		ch := FlowChange{ID: id, Kind: o.kind, Name: o.name}
		if !inOld {
			ch.Kind, ch.Name = n.kind, n.name
		}
		if c, ok := change(ch, o.rate, n.rate, inOld, inNow, old.folded[id], now.folded[id]); ok {
			d.add(&d.Nodes, c)
		}
	}
	oldPairs, nowPairs := old.pairs, now.pairs
	keys := map[flowLinkKey]bool{}
	for k := range oldPairs {
		keys[k] = true
	}
	for k := range nowPairs {
		keys[k] = true
	}
	for _, k := range slices.SortedFunc(maps.Keys(keys), func(a, b flowLinkKey) int {
		return cmp.Or(cmp.Compare(a.source, b.source), cmp.Compare(a.target, b.target))
	}) {
		// The ends of a couple must be nodes that both flows can tell apart: a couple under a folded node is not compared.
		if old.folded[k.source] || old.folded[k.target] || now.folded[k.source] || now.folded[k.target] {
			continue
		}
		o, inOld := oldPairs[k]
		n, inNow := nowPairs[k]
		ch := FlowChange{ID: k.source + ">" + k.target, Kind: ChangePair, Name: strings.TrimPrefix(strings.TrimPrefix(k.source, "t:"), "f:") + " > " + strings.TrimPrefix(strings.TrimPrefix(k.target, "g:"), "gf:"), Source: k.source, Target: k.target}
		if c, ok := change(ch, o, n, inOld, inNow, false, false); ok {
			d.add(&d.Links, c)
		}
	}
	sortChanges(d.Nodes)
	sortChanges(d.Links)
	return d
}

type nodeRate struct {
	kind, name string
	rate       float64
}

// rates is the rate of the nodes of a flow that are compared, by id: what is produced into a topic or a family, what a group reads.
func rates(f Flow) map[string]nodeRate {
	out := map[string]nodeRate{}
	for _, list := range [][]FlowNode{f.Topics, f.Groups} {
		for _, n := range list {
			if isCompared(n.Kind) {
				out[n.ID] = nodeRate{n.Kind, n.Name, n.Rate}
			}
		}
	}
	return out
}

func union(a, b map[string]nodeRate) []string {
	seen := map[string]bool{}
	for id := range a {
		seen[id] = true
	}
	for id := range b {
		seen[id] = true
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// change says how a figure moved from the older flow to the newer, false when it did not enough to be told. A figure absent from a flow
// that folds it is not absent: nothing is said of it.
func change(ch FlowChange, before, after float64, inOld, inNow, foldedOld, foldedNow bool) (FlowChange, bool) {
	ch.Before, ch.After = before, after
	switch {
	case !inOld && !inNow:
		return ch, false
	case !inOld:
		if foldedOld {
			return ch, false
		}
		ch.Change = ChangeNew
		return ch, true
	case !inNow:
		if foldedNow {
			return ch, false
		}
		ch.Change = ChangeGone
		return ch, true
	}
	if math.Max(before, after) < ChangeFloor {
		return ch, false
	}
	if before <= 0 {
		if after <= 0 {
			return ch, false
		}
		ch.Change = ChangeFromZero
		return ch, true
	}
	pct := math.Round((after-before)/before*1000) / 10
	if math.Abs(after-before)/before*100 < ChangePct {
		return ch, false
	}
	ch.Change, ch.Pct = ChangeRate, &pct
	return ch, true
}

func (d *FlowDiff) add(list *[]FlowChange, c FlowChange) {
	*list = append(*list, c)
	switch c.Change {
	case ChangeNew:
		d.New++
	case ChangeGone:
		d.Gone++
	case ChangeRate:
		d.Rate++
	case ChangeFromZero:
		d.FromZero++
	}
}

// sortChanges puts the new and the gone first, then those that started from zero, then the changes of rate by the size of the move.
func sortChanges(list []FlowChange) {
	rank := map[string]int{ChangeNew: 0, ChangeGone: 1, ChangeFromZero: 2, ChangeRate: 3}
	slices.SortStableFunc(list, func(a, b FlowChange) int {
		return cmp.Or(cmp.Compare(rank[a.Change], rank[b.Change]), cmp.Compare(math.Abs(b.After-b.Before), math.Abs(a.After-a.Before)), cmp.Compare(a.ID, b.ID))
	})
}
