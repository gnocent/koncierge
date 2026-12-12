package clusters

import (
	"cmp"
	"slices"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/model"
)

// UpstreamTopic is a topic that a group reads and that produces at least diag.LagBurstRatio times its usual of this hour: Burst is the
// ratio, Now what it produces (the mean of the last hour, in msg/s) and Usual what it usually does at this hour. Drawn says whether
// the topic is a node of the flow shown: a topic that is folded, or that the filter or the search leaves out, is not.
type UpstreamTopic struct {
	Name  string  `json:"name"`
	Burst float64 `json:"burst"`
	Now   float64 `json:"now"`
	Usual float64 `json:"usual"`
	Drawn bool    `json:"drawn"`
	// Why says, for a topic that is not drawn, what left it out: folded (into the others of its column), filter (the filter "in
	// trouble"), search, or zoom (outside the scope zoomed).
	Why string `json:"why,omitempty"`
}

// UpstreamBelow is a topic that a group reads and that produces more than usual, but under diag.LagBurstRatio: it was looked at, and
// is under the threshold. Ratio is what it produces over its usual of this hour.
type UpstreamBelow struct {
	Name  string  `json:"name"`
	Ratio float64 `json:"ratio"`
}

// maxBelow bounds the topics said to be under the threshold: the ones nearest to it.
const maxBelow = 3

// Upstream is what, upstream of a group, differs from its usual at the same hour: the group reads under diag.LagSlowRatio of its usual
// (Slow is the share, Read what it reads and Usual what it usually reads, in msg/s; IsSlow says it, for a share of 0 is a reader that
// has stopped, not one that reads as usual), and the topics it reads that produce at least diag.LagBurstRatio times theirs. It coincides with the lag, nothing says that it causes it.
type Upstream struct {
	Slow   float64         `json:"slow,omitempty"`
	IsSlow bool            `json:"is_slow,omitempty"`
	Read   *float64        `json:"read,omitempty"`
	Usual  *float64        `json:"usual,omitempty"`
	Topics []UpstreamTopic `json:"topics,omitempty"`
	// Below are the topics read that produce above their usual and under the threshold, the nearest to it first (at most maxBelow).
	Below []UpstreamBelow `json:"below,omitempty"`
	// Looked is how many topics the group reads were looked at, whether the flow draws them or not.
	Looked int `json:"looked,omitempty"`
}

// upstreamGaps gives, for each group node of the flow, what upstream of it differs from its usual (Upstream), by node id. The usual
// values are read by name from the last pass, for every topic the group reads, whether the flow draws it or not (a topic folded or
// left out by the filter is listed, with Drawn false). Live only, and none while the pass is not read; a group with nothing unusual
// has no entry, and nil when no group has. The rule is diag.LagContext's, the one of the lag of a group: no threshold of its own.
func (c *Cluster) upstreamGaps(v *view, in diag.Input, f diag.Flow, q diag.FlowQuery) map[string]Upstream {
	p := c.usualFor(v)
	if p == nil {
		return nil
	}
	drawn := map[string]bool{}
	for _, n := range f.Topics {
		if n.Kind == diag.NodeTopic {
			drawn[n.Name] = true
		}
	}
	fam := model.NewFamilies(c.Cfg.Families)
	needle := strings.ToLower(strings.TrimSpace(q.Search))
	// why says what left a topic out of the flow shown: the fold first, then the search, the filter, and the zoom.
	why := func(name string) string {
		switch {
		case f.Folded("t:" + name):
			return "folded"
		case needle != "" && !strings.Contains(strings.ToLower(name), needle) && !strings.Contains(strings.ToLower(fam.Topic(name)), needle):
			return "search"
		case q.Trouble:
			return "filter"
		}
		return "zoom"
	}
	topicsOf := map[string][]string{}
	for _, l := range in.Lags {
		topicsOf[l.Group] = append(topicsOf[l.Group], l.Topic)
	}
	out := map[string]Upstream{}
	for _, n := range f.Groups {
		if n.Kind != diag.NodeGroup {
			continue
		}
		var up Upstream
		if g := p.group(n.Name); g != nil && g.Read != nil {
			if ctx := diag.LagContext(diag.UsualFigure{}, usualFigure(g.Read)); ctx.IsSlow {
				up.Slow, up.IsSlow, up.Read, up.Usual = *ctx.Slow, ctx.IsSlow, g.Read.Now, g.Read.Value
			}
		}
		seen, looked := map[string]bool{}, map[string]bool{}
		for _, name := range topicsOf[n.Name] {
			looked[name] = true
			t := p.topic(name)
			if seen[name] || t == nil || t.Rate == nil {
				continue
			}
			seen[name] = true
			if ctx := diag.LagContext(usualFigure(t.Rate), diag.UsualFigure{}); ctx.Burst != nil {
				// The rule says it is a burst; the ratio is given unrounded, as the flow sorts and words it itself.
				burst, _ := usualFigure(t.Rate).Ratio()
				x := UpstreamTopic{Name: name, Burst: burst, Now: *t.Rate.Now, Usual: *t.Rate.Value, Drawn: drawn[name]}
				if !x.Drawn {
					x.Why = why(name)
				}
				up.Topics = append(up.Topics, x)
			} else if r, ok := usualFigure(t.Rate).Ratio(); ok && r > 1 {
				up.Below = append(up.Below, UpstreamBelow{Name: name, Ratio: r})
			}
		}
		if !up.IsSlow && len(up.Topics) == 0 {
			continue
		}
		up.Looked = len(looked)
		slices.SortFunc(up.Below, func(a, b UpstreamBelow) int {
			return cmp.Or(cmp.Compare(b.Ratio, a.Ratio), cmp.Compare(a.Name, b.Name))
		})
		up.Below = up.Below[:min(len(up.Below), maxBelow)]
		slices.SortFunc(up.Topics, func(a, b UpstreamTopic) int {
			return cmp.Or(cmp.Compare(b.Burst, a.Burst), cmp.Compare(a.Name, b.Name))
		})
		out[n.ID] = up
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
