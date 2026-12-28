package clusters

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
)

// maxSuggested is the number of existing names a refusal proposes for an unknown one.
const maxSuggested = 5

// resolveBlock resolves the selection of a block against the last topology collected for the cluster of the block (its
// first, whatever the scope of the dashboard). known is false, without an error, when there is nothing to resolve
// against yet: the cluster is gone or not started, or has no reading. A selection that matches nothing, or names
// objects that do not exist, is refused. The names come back as the objects are named: topics, groups, rack names, broker
// ids in decimal, the clusters of the block. A top is ranked by its measure (topOf).
func (h *handlers) resolveBlock(ctx context.Context, b dashboard.Block) (names []string, known bool, err error) {
	names, _, known, err = h.resolveFor(ctx, b, false)
	return names, known, err
}

// resolveRender is resolveBlock for the drawing of a block: a name that is listed and has left the topology is not
// refused, it stays in names and in gone, and a selection that matches nothing now gives no name, without an error.
func (h *handlers) resolveRender(ctx context.Context, b dashboard.Block) (names []string, gone map[string]bool, known bool, err error) {
	names, gone, known, err = h.resolveFor(ctx, b, true)
	if err != nil || !known || b.Object != dashboard.ObjGroup || b.Measure != groupTopicDelay || !pairForm(b.Form) || len(names) == 0 {
		return names, gone, known, err
	}
	c, ok := h.reg.Get(b.Clusters[0])
	m, mok := dashboard.MeasureByName(b.Measure)
	if !ok || !mok || c.coll == nil {
		return names, gone, known, nil
	}
	pairs, err := h.worstPairs(ctx, c, m, names)
	if err != nil {
		return nil, nil, true, fmt.Errorf("%w (cluster %s)", err, c.Cfg.ID)
	}
	return pairs, nil, true, nil
}

// maxPairs is the number of group|topic pairs a drawing of the delay in time keeps.
const maxPairs = 10

// pairForm says if a form draws one series per name, so a group is unfolded into its group|topic pairs; the matrix and
// the other forms keep the groups.
func pairForm(f string) bool {
	switch f {
	case "line", "heat", "peaks", "multiples", "ranking", "beforeafter", "deviation", "horizon":
		return true
	}
	return false
}

// worstPairs unfolds the groups into their group|topic pairs and keeps the maxPairs with the largest last value, a pair
// with no value left out, ties broken by name.
func (h *handlers) worstPairs(ctx context.Context, c *Cluster, m dashboard.Measure, groups []string) ([]string, error) {
	var keys []string
	for g, topics := range groupTopics(c, groups) {
		for _, t := range topics {
			keys = append(keys, g+"|"+t)
		}
	}
	vals, err := h.latestOf(ctx, c, m, keys)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(vals))
	for k := range vals {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if vals[out[i]] != vals[out[j]] {
			return vals[out[i]] > vals[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > maxPairs {
		out = out[:maxPairs]
	}
	return out, nil
}

func (h *handlers) resolveFor(ctx context.Context, b dashboard.Block, render bool) (names []string, gone map[string]bool, known bool, err error) {
	if b.Object == dashboard.ObjCluster {
		return b.Clusters, nil, true, nil
	}
	if len(b.Clusters) == 0 {
		return nil, nil, false, nil
	}
	c, ok := h.reg.Get(b.Clusters[0])
	if !ok || c.coll == nil {
		return nil, nil, false, nil
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return nil, nil, false, nil
	}
	if b.Select.Mode == "top" {
		names, err = h.topOf(ctx, c, snap, b)
		if err != nil {
			return nil, nil, true, fmt.Errorf("%w (cluster %s)", err, c.Cfg.ID)
		}
		return names, nil, true, nil
	}
	names, gone, err = resolveSelection(ctx, c, snap, b.Object, b.Select, render)
	if err != nil {
		return nil, nil, true, fmt.Errorf("%w (cluster %s)", err, c.Cfg.ID)
	}
	return names, gone, true, nil
}

// resolveSelection resolves a selection of names, a pattern or readers. With render, the names that no longer exist come
// back as such (second result) and an empty result is not an error.
func resolveSelection(ctx context.Context, c *Cluster, snap collector.Snapshot, object string, sel dashboard.Selection, render bool) ([]string, map[string]bool, error) {
	if sel.Mode == "readers" {
		out, err := resolveReaders(ctx, c, snap, sel, render)
		return out, nil, err
	}
	existing := existingNames(c, snap, object)
	var out []string
	var gone map[string]bool
	switch sel.Mode {
	case "names":
		var unknown []string
		for _, n := range sel.Names {
			if !inNames(existing, n) {
				unknown = append(unknown, n)
			}
		}
		if render {
			gone = map[string]bool{}
			for _, n := range unknown {
				gone[n] = true
			}
		} else if len(unknown) > 0 {
			return nil, nil, unknownNames(object, unknown, existing)
		}
		out = sel.Names
	case "pattern":
		prefix := strings.TrimSuffix(sel.Pattern, "*")
		for _, n := range existing {
			if strings.HasPrefix(n, prefix) {
				out = append(out, n)
			}
		}
		sort.Strings(out)
	case "all":
		// every broker (by id) or every rack (by name) of the topology, the same source as rackMembers
		out = append(out, existing...)
		if object == dashboard.ObjBroker {
			sort.Slice(out, func(i, j int) bool {
				a, _ := strconv.Atoi(out[i])
				b, _ := strconv.Atoi(out[j])
				return a < b
			})
		} else {
			sort.Strings(out)
		}
	default:
		return nil, nil, nil
	}
	if len(out) == 0 && !render {
		return nil, nil, noMatch(object, sel)
	}
	return out, gone, nil
}

// resolveReaders is the union, sorted, of the groups that read the topics that sel.Of designates.
func resolveReaders(ctx context.Context, c *Cluster, snap collector.Snapshot, sel dashboard.Selection, render bool) ([]string, error) {
	if sel.Of == nil {
		return nil, fmt.Errorf("a readers selection needs the topics whose readers are wanted")
	}
	topics, _, err := resolveSelection(ctx, c, snap, dashboard.ObjTopic, *sel.Of, render)
	if err != nil {
		return nil, err
	}
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, t := range topics {
		for _, r := range diag.TopicReaders(in, t) {
			if !seen[r.Group] {
				seen[r.Group] = true
				out = append(out, r.Group)
			}
		}
	}
	sort.Strings(out)
	if len(out) == 0 && !render {
		return nil, fmt.Errorf("no group reads the topics %s", describe(*sel.Of))
	}
	return out, nil
}

// existingNames lists the objects of that kind in the reading.
func existingNames(c *Cluster, snap collector.Snapshot, object string) []string {
	topo := snap.Topology
	switch object {
	case dashboard.ObjTopic:
		return topo.TopicNames()
	case dashboard.ObjGroup:
		return topo.GroupNames()
	case dashboard.ObjBroker:
		out := make([]string, len(topo.Brokers))
		for i, b := range topo.Brokers {
			out[i] = strconv.Itoa(int(b.ID))
		}
		return out
	case dashboard.ObjHost:
		// the machines that the agents give, by name
		hosts := c.coll.Agents().Hosts
		out := make([]string, len(hosts))
		for i, h := range hosts {
			out[i] = h.Name
		}
		sort.Strings(out)
		return out
	case dashboard.ObjRack:
		racks := layoutWith(topo, c.Cfg.Hosts, snap.Stale).Racks
		out := make([]string, len(racks))
		for i, r := range racks {
			out[i] = r.Name
		}
		return out
	}
	return nil
}

func inNames(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func describe(sel dashboard.Selection) string {
	switch sel.Mode {
	case "pattern":
		return sel.Pattern
	case "all":
		return "all"
	}
	return strings.Join(sel.Names, ", ")
}

func noMatch(object string, sel dashboard.Selection) error {
	return fmt.Errorf("no object matches: no %s is selected by %s", object, describe(sel))
}

// unknownNames refuses names that do not exist, and proposes for each the existing names that share the longest prefix.
func unknownNames(object string, unknown, existing []string) error {
	var parts []string
	for _, u := range unknown {
		s := fmt.Sprintf("%q", u)
		if near := nearest(u, existing); len(near) > 0 {
			s += " (did you mean " + strings.Join(near, ", ") + "?)"
		}
		parts = append(parts, s)
	}
	return fmt.Errorf("unknown %s: %s", object, strings.Join(parts, "; "))
}

// nearest returns up to maxSuggested names sharing the longest common prefix with name (at least one character), in
// the order of the list for equal prefixes.
func nearest(name string, existing []string) []string {
	type cand struct {
		name string
		n    int
	}
	var cs []cand
	for _, e := range existing {
		n := 0
		for n < len(name) && n < len(e) && name[n] == e[n] {
			n++
		}
		if n > 0 {
			cs = append(cs, cand{e, n})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].n > cs[j].n })
	out := []string{}
	for i := 0; i < len(cs) && i < maxSuggested; i++ {
		out = append(out, cs[i].name)
	}
	return out
}
