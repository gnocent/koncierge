package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/diag"
)

// flowTools are the tools of the flow, from the producers to the groups.
func flowTools() []*Tool {
	return []*Tool{
		{
			Name: "flow",
			Description: "The flow of a cluster, from the producers to the consumer groups, as the Flow screen draws it: for each topic (or family) what is produced and, " +
				"for each consumer group (or family of consumer groups) what it reads, its lag, its state (ok, warn, bad) and how many of its pairs of consumer group and topic are in trouble out of how many. " +
				"A consumer group also says group_state (its state in Kafka, in its own word) and catch_up (the slope of its lag, rising, stable or falling, and the time to empty, as on the consumer group page; " +
				"zoomed on a topic or a family it counts what is shown only, and drains_at, the hour it empties at, is given at a past date only). " +
				"Zoomed on a consumer group it also names its coordinator broker (coordinator_broker) and, in the classic protocol, its leader member (leader). " +
				"By default the cluster by families; level=topics for the topics and consumer groups one by one; family, topic, group or group_family zoom in. " +
				"trouble=true keeps only the consumer groups in trouble (warn or bad; an abandoned group is not judged) and the topics they read. " +
				"For a consumer group: its worst topic, and, over the last hour, what its topics produce set against what it reads (a rise of the lag is the production above the reading, " +
				"a fall the reverse; both are means of the slots of 5 minutes). " +
				"A topic says the date of its last write (when last_write_open is true the data start there, so the last write is at that date or before; never_written when nothing was ever written) " +
				"and the mean size of a message, live only. " +
				"upstream is, live only, what upstream of a consumer group differs from its usual of this hour, the mean of the last hour against the median of the same hour of the 7 days before: " +
				"the consumer group reads under 70 % of its usual and the topics it reads that produce at least 1.5 times theirs. It COINCIDES with the lag, it is not its cause: say it so. " +
				"vs compares: the flow of the last finished slice of 5 minutes (or of at) against the flow of the date vs, from the history alone: the topics, families, groups and couples " +
				"that are new or gone, whose rate changed by 25 % or more (one side at 1 msg/s at least; a couple that stopped is -100 %), or that started from zero. " +
				"Reads no message and gives no content of any. Live, the producers are counted by asking the leaders of the partitions (3 seconds at most, kept a minute); a comparison and a past date ask nothing of the cluster.",
			Params: object(nil, map[string]any{
				"cluster":      argCluster,
				"level":        enum("By families (the default) or by topics and consumer groups one by one.", "families", "topics"),
				"family":       prop("string", "Zoom on a family of topics."),
				"topic":        prop("string", "Zoom on a topic; with group, the reading of that topic by that consumer group."),
				"group":        prop("string", "Zoom on a consumer group."),
				"group_family": prop("string", "Zoom on a family of consumer groups."),
				"trouble":      prop("boolean", "Only the consumer groups in trouble (warn or bad) and the topics they read."),
				"replication":  prop("boolean", "Add replication_links: what the followers copy from the leaders, from broker to broker (by rack to rack on the cluster by default). DEDUCED from the placement collected and the rate of the topics, not measured: say so."),
				"broker":       prop("integer", "With replication, only the links that touch this broker, broker to broker."),
				"vs":           prop("string", "A date to compare with, RFC 3339 with its offset, or a duration before now such as -24h: what changed in the flow since then. Before the date of the flow."),
				"at":           argAt,
				"limit":        prop("integer", "How many nodes at most in each column, and changes in each list (30 by default, 100 at most)."),
			}),
			run: flowTool,
		},
	}
}

// flowTopicOut is a topic or a family of the flow.
type flowTopicOut struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Rate          float64  `json:"rate_per_s"`
	Lag           int64    `json:"lag,omitempty"`
	State         string   `json:"state,omitempty"`
	Readers       int      `json:"readers"`
	Trouble       string   `json:"trouble,omitempty"`
	LastWrite     string   `json:"last_write,omitempty"`
	LastWriteOpen bool     `json:"last_write_open,omitempty"`
	NeverWritten  bool     `json:"never_written,omitempty"`
	MeanSize      *int64   `json:"mean_size_bytes,omitempty"`
	Producers     *int     `json:"producers,omitempty"`
	DelayS        *float64 `json:"delay_s,omitempty"`
}

// flowGroupOut is a group or a family of groups of the flow.
type flowGroupOut struct {
	Name  string  `json:"name"`
	Kind  string  `json:"kind"`
	Rate  float64 `json:"read_per_s"`
	Lag   int64   `json:"lag"`
	State string  `json:"state,omitempty"`
	// GroupState is, for a group (not a family), its state in Kafka in its own word (Stable, Reconciling...); a name Koncierge does not list is the screen's "Inconnu".
	GroupState string `json:"group_state,omitempty"`
	// CatchUp is the slope and the time to empty of the node, in the formula of the screen, over what the flow shows (a zoom on a topic or a family narrows it).
	CatchUp    *catchUpOut  `json:"catch_up,omitempty"`
	DelayS     *float64     `json:"delay_s,omitempty"`
	Trouble    string       `json:"trouble,omitempty"`
	WorstTopic string       `json:"worst_topic,omitempty"`
	Produced   *flowVersus  `json:"produced_against_read,omitempty"`
	Upstream   *flowUpgroup `json:"upstream,omitempty"`
	// Coordinator is the broker that coordinates the group and Leader the member that computed its assignment (classic protocol), when the
	// group is zoomed on: the marks the physical flow draws (a star on the broker, a crown on the member).
	Coordinator *int32 `json:"coordinator_broker,omitempty"`
	Leader      string `json:"leader,omitempty"`
}

// flowVersus sets what the topics of a group produce against what it reads over the last hour, in msg/s (the last measure of each curve).
type flowVersus struct {
	Produced *float64 `json:"produced_per_s,omitempty"`
	Read     *float64 `json:"read_per_s,omitempty"`
	Window   string   `json:"window"`
	// Unavailable says why there is no figure of what is produced: the request had no room for it.
	Unavailable string `json:"unavailable,omitempty"`
}

// flowUpgroup is what upstream of a group differs from its usual.
type flowUpgroup struct {
	SlowShare *float64      `json:"reads_share_of_usual,omitempty"`
	Read      *float64      `json:"read_per_s,omitempty"`
	Usual     *float64      `json:"usual_read_per_s,omitempty"`
	Topics    []flowUpTopic `json:"topics_above_usual,omitempty"`
	// Under are the topics read that produce above their usual and under 1.5 times it, the nearest to the threshold first.
	Under  []flowUpUnder `json:"topics_under_threshold,omitempty"`
	Looked int           `json:"topics_looked_at,omitempty"`
	Note   string        `json:"note"`
}

type flowUpTopic struct {
	Name           string  `json:"name"`
	TimesUsual     float64 `json:"times_usual"`
	NowPerS        float64 `json:"now_per_s"`
	UsualPerS      float64 `json:"usual_per_s"`
	InTheFlowShown bool    `json:"in_the_flow_shown"`
	// NotShownWhy says what left the topic out of the flow shown: folded, filter, search or zoom.
	NotShownWhy string `json:"not_shown_why,omitempty"`
}

type flowUpUnder struct {
	Name       string  `json:"name"`
	TimesUsual float64 `json:"times_usual"`
}

// flowCatchUp is the catch-up of a node as the tools of the groups say it (trend, net_pct, drain_s with its base): the same words as the screen.
// The hour it empties at is told only at a past date, whose reading is the date itself: the flow does not carry the date of the offsets.
func flowCatchUp(x *exec, c *diag.CatchUp, at int64) *catchUpOut {
	if c == nil {
		return nil
	}
	in := catchUpIn{State: c.State, ETA: c.ETA, Topic: c.Topic, Read: c.Read, Produced: c.Produced, Trend: c.Trend, NetPct: c.NetPct, NetRate: c.NetRate, Since: c.Since}
	if h := c.Hypothesis; h != nil {
		in.Hypothesis = &struct {
			ETA      int64   `json:"eta_ms"`
			ReadP95  float64 `json:"read_p95"`
			Produced float64 `json:"produced"`
			Days     int     `json:"days"`
		}{h.ETA, h.ReadP95, h.Produced, h.Days}
	}
	return in.outAt(x, at)
}

func flowTool(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	screen := url.Values{}
	for _, k := range []string{"level", "family", "topic", "group", "group_family"} {
		if v := a.str(k); v != "" {
			q.Set(k, v)
			screen.Set(k, v)
		}
	}
	if a.flag("trouble") {
		q.Set("trouble", "1")
		screen.Set("trouble", "1")
	}
	replication := a.flag("replication")
	if replication {
		q.Set("view", "physical")
		q.Set("replication", "1")
		if b, ok := a.num("broker"); ok {
			q.Set("broker", strconv.Itoa(int(b)))
		}
	}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	if q.Has("at") {
		screen.Set("at", q.Get("at"))
	}
	compare := a.str("vs") != ""
	if compare {
		ms, err := x.when(a, "vs")
		if err != nil {
			return nil, err
		}
		q.Set("vs", fmt.Sprint(ms))
		screen.Set("vs", fmt.Sprint(ms))
	}
	limit := a.limit(30, 100)
	// The flow of one group is asked in its physical view with its members, for the marks of its coordinator and of its leader.
	oneGroup := !compare && a.str("group") != ""
	if oneGroup {
		q.Set("view", "physical")
		q.Set("members", "1")
	}
	// A group, or a family of groups, zoomed on: what its topics produce against what it reads, over the last hour (a comparison has none).
	const window = time.Hour
	curves := !compare && (a.str("group") != "" || a.str("group_family") != "")
	if curves {
		to := x.env.Now.UnixMilli()
		if ms, err := x.when(a, "at"); err == nil && ms > 0 {
			to = ms
		}
		q.Set("series", "1")
		q.Set("cols", "12")
		q.Set("to", fmt.Sprint(to))
		q.Set("from", fmt.Sprint(to-window.Milliseconds()))
	}
	var f struct {
		At          int64           `json:"at"`
		Live        bool            `json:"live"`
		Level       string          `json:"level"`
		Topics      []diag.FlowNode `json:"topics"`
		Groups      []diag.FlowNode `json:"groups"`
		Scope       []diag.FlowNode `json:"scope"`
		Producers   []diag.FlowNode `json:"producers"`
		Brokers     []diag.FlowNode `json:"brokers"`
		Members     []diag.FlowNode `json:"members"`
		Links       []diag.FlowLink `json:"links"`
		TopicsTotal int             `json:"topics_total"`
		GroupsTotal int             `json:"groups_total"`
		Upstream    map[string]struct {
			Slow   float64  `json:"slow"`
			IsSlow bool     `json:"is_slow"`
			Read   *float64 `json:"read"`
			Usual  *float64 `json:"usual"`
			Topics []struct {
				Name  string  `json:"name"`
				Burst float64 `json:"burst"`
				Now   float64 `json:"now"`
				Usual float64 `json:"usual"`
				Drawn bool    `json:"drawn"`
				Why   string  `json:"why"`
			} `json:"topics"`
			Below []struct {
				Name  string  `json:"name"`
				Ratio float64 `json:"ratio"`
			} `json:"below"`
			Looked int `json:"looked"`
		} `json:"upstream"`
		Compare *struct {
			Vs          int64             `json:"vs"`
			At          int64             `json:"at"`
			None        string            `json:"none"`
			HistoryFrom int64             `json:"history_from"`
			LastRead    int64             `json:"last_read"`
			Nodes       []diag.FlowChange `json:"nodes"`
			Links       []diag.FlowChange `json:"links"`
			New         int               `json:"new"`
			Gone        int               `json:"gone"`
			Rate        int               `json:"rate"`
			FromZero    int               `json:"from_zero"`
			Truncated   bool              `json:"truncated"`
		} `json:"compare"`
		ReadSeries   map[string]seriesCells `json:"read_series"`
		IntakeSeries map[string]seriesCells `json:"intake_series"`
	}
	if err := x.get("/clusters/"+esc(id)+"/flow", q, &f); err != nil {
		return nil, err
	}
	res := map[string]any{"cluster": id, "at": x.date(f.At), "live": f.Live, "level": f.Level}
	// Producers counted, by topic node, as the screen says them.
	producers := map[string]diag.FlowNode{}
	for _, p := range f.Producers {
		producers[strings.TrimPrefix(p.ID, "p:")] = p
	}
	topics := make([]flowTopicOut, 0, min(limit, len(f.Topics)))
	for _, n := range top(f.Topics, limit) {
		t := flowTopicOut{Name: n.Name, Kind: n.Kind, Rate: round(n.Rate), Lag: n.Lag, State: n.State, Readers: n.Readers, Trouble: ofTotal(n.Trouble, n.Pairs), DelayS: n.Delay,
			LastWriteOpen: n.LastWriteOpen, NeverWritten: n.NeverWritten, MeanSize: n.MeanSize}
		if n.LastWrite != nil {
			t.LastWrite = x.date(*n.LastWrite)
		}
		if p, ok := producers[n.ID]; ok && !p.Uncounted {
			c := p.Count
			t.Producers = &c
		}
		topics = append(topics, t)
	}
	groups := make([]flowGroupOut, 0, min(limit, len(f.Groups)))
	for _, n := range top(f.Groups, limit) {
		g := flowGroupOut{Name: n.Name, Kind: n.Kind, Rate: round(n.Rate), Lag: n.Lag, State: n.State, DelayS: n.Delay, Trouble: ofTotal(n.Trouble, n.Pairs), WorstTopic: n.WorstTopic, GroupState: n.GroupState}
		g.CatchUp = flowCatchUp(x, n.CatchUp, readingAt(f.At, f.Live, 0))
		if oneGroup && n.Kind == diag.NodeGroup {
			for _, b := range f.Brokers {
				if id, err := strconv.ParseInt(b.Name, 10, 32); b.Coordinator && err == nil {
					bid := int32(id)
					g.Coordinator = &bid
				}
			}
			for _, m := range f.Members {
				if m.Leader {
					g.Leader = m.Name
				}
			}
		}
		if curves {
			if read, ok := f.ReadSeries[n.ID]; ok {
				v := &flowVersus{Read: read.last(), Window: "last hour, mean of the slots of 5 minutes"}
				if in, ok := f.IntakeSeries[n.ID]; ok {
					v.Produced = in.last()
					if in.Na != "" {
						v.Unavailable = "produced not read: the request has no room for it (" + in.Na + ")"
					}
				}
				g.Produced = v
			}
		}
		if u, ok := f.Upstream[n.ID]; ok {
			up := &flowUpgroup{Read: u.Read, Usual: u.Usual, Note: "coincides with the lag, does not explain it; means of the last hour against the median of the same hour of the 7 days before"}
			if u.IsSlow {
				s := round2(u.Slow)
				up.SlowShare = &s
			}
			for _, t := range u.Topics {
				up.Topics = append(up.Topics, flowUpTopic{Name: t.Name, TimesUsual: round2(t.Burst), NowPerS: round(t.Now), UsualPerS: round(t.Usual), InTheFlowShown: t.Drawn, NotShownWhy: t.Why})
			}
			for _, b := range u.Below {
				up.Under = append(up.Under, flowUpUnder{Name: b.Name, TimesUsual: round2(b.Ratio)})
			}
			up.Looked = u.Looked
			g.Upstream = up
		}
		groups = append(groups, g)
	}
	res["topics"], res["groups"] = topics, groups
	res["topics_total"], res["groups_total"] = f.TopicsTotal, f.GroupsTotal
	if replication {
		res["replication_links"] = replicaLinksOut(f.Links, limit)
		res["replication_basis"] = "deduced from the placement collected and the rate of the topics (a follower copies at the rate of its partition); not measured"
	}
	if len(f.Topics) > limit || len(f.Groups) > limit {
		res["cut"] = fmt.Sprintf("the first %d of each column; zoom or raise limit", limit)
	}
	if c := f.Compare; c != nil {
		out := map[string]any{"vs": x.date(c.Vs), "at": x.date(c.At), "basis": "the rates of the slice of 5 minutes of each side; nothing live is read"}
		switch {
		case c.None == "collect_silent":
			out["none"] = "the collection has been silent for more than an hour: nothing recent to compare; the flow is the live one"
			out["last_read"] = x.date(c.LastRead)
		case c.None != "":
			out["none"] = "the history holds nothing at that date"
			if c.HistoryFrom > 0 {
				out["history_from"] = x.date(c.HistoryFrom)
			}
		default:
			if c.LastRead > 0 {
				out["at_is"] = "the last reading collected: the collection stopped before the last slice of 5 minutes ended"
			}
			out["new"], out["gone"], out["rate_changed"], out["from_zero"] = c.New, c.Gone, c.Rate, c.FromZero
			out["nodes"], out["couples"] = changesOut(c.Nodes, limit), changesOut(c.Links, limit)
			if c.Truncated || len(c.Nodes) > limit || len(c.Links) > limit {
				out["cut"] = true
			}
		}
		res["compare"] = out
	}
	res["link"] = x.link("/c/"+esc(id)+"/flow", screen)
	return res, nil
}

// seriesCells is a curve of the flow as the answer gives it.
type seriesCells struct {
	Cells []*float64 `json:"cells"`
	Na    string     `json:"na"`
}

// last is the last measure of the curve, nil when it has none.
func (s seriesCells) last() *float64 {
	for i := len(s.Cells) - 1; i >= 0; i-- {
		if s.Cells[i] != nil {
			v := round(*s.Cells[i])
			return &v
		}
	}
	return nil
}

// replicaLinksOut lists the links of replication, the busiest first, as the sources and targets name them (a broker id or a rack).
func replicaLinksOut(links []diag.FlowLink, limit int) []map[string]any {
	var list []diag.FlowLink
	for _, l := range links {
		if l.Kind == diag.LinkReplica && l.Replica != nil {
			list = append(list, l)
		}
	}
	slices.SortStableFunc(list, func(a, b diag.FlowLink) int { return cmp.Compare(b.Rate, a.Rate) })
	out := make([]map[string]any, 0, min(limit, len(list)))
	for _, l := range top(list, limit) {
		m := map[string]any{"from": l.Source[2:], "to": l.Target[2:], "kind": map[bool]string{true: "rack", false: "broker"}[strings.HasPrefix(l.Source, "r:")],
			"rate_per_s": round(l.Rate), "partitions": l.Replica.Partitions}
		if l.Replica.OutOfSync > 0 {
			m["out_of_sync"] = l.Replica.OutOfSync
		}
		if l.Replica.Unmeasured > 0 {
			m["rate_unknown_for"] = l.Replica.Unmeasured
		}
		out = append(out, m)
	}
	return out
}

func ofTotal(trouble, pairs int) string {
	if pairs == 0 {
		return ""
	}
	return fmt.Sprintf("%d of %d pairs", trouble, pairs)
}

func round2(f float64) float64 { return float64(int64(f*100+0.5)) / 100 }

func changesOut(list []diag.FlowChange, limit int) []map[string]any {
	out := make([]map[string]any, 0, min(limit, len(list)))
	for _, c := range top(list, limit) {
		m := map[string]any{"name": c.Name, "kind": c.Kind, "change": c.Change, "before_per_s": round(c.Before), "after_per_s": round(c.After)}
		if c.Pct != nil {
			m["pct"] = *c.Pct
		}
		out = append(out, m)
	}
	return out
}
