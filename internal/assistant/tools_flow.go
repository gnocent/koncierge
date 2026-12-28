package assistant

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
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
				"upstream is, live only, what upstream of a consumer group differs from its usual of this hour, the mean of the last hour against the median of the same hour of the days of the same kind (working or weekend) of the 14 days before, of the 7 days before when they are too few: " +
				"the consumer group reads under 70 % of its usual and the topics it reads that produce at least 1.5 times theirs. It COINCIDES with the lag, it is not its cause: say it so. " +
				"vs compares: the flow of the last finished slice of 5 minutes (or of at) against the flow of the date vs, from the history alone: the topics, families, groups and couples " +
				"that are new or gone, whose rate changed by 25 % or more (one side at 1 msg/s at least; a couple that stopped is -100 %), or that started from zero. " +
				"reads counts the readings (consumer group by topic) judged: total, late, and very_late among the late (the same ones, never to be added); stopped_groups the consumer groups with messages left that nobody reads; whole the families, topics and brokers of the cluster. " +
				"behind is, zoomed on a consumer group or a family of them, the age of its oldest unread message over the last hour (max_s; last_s is the highest of the last slot measured, the one that starts at last_at: an old last_at is not the age now). brokers=true adds broker_load, what each broker carries (limit brokers at most: those gone or uneven first, then the busiest; broker_load_total counts them all), and broker_median; uneven stands out of that median, down is a broker that the listing does not give. " +
				"paths=true adds couples (what each topic is read by each consumer group: rate, lag, delay (delay_s in words), state, stopped, as the Flow screen says each couple) and chains, the 20 that carry the most: topic, rack (or broker), consumer group, rate and lag (the lag of what the chain reads), from what the Flow screen counts. " +
				"A key in bytes_per_s is the same rate in bytes, live only, an estimate from the mean size of the messages of each topic (with bytes_partial, a floor). " +
				"What is not measured is absent, never 0: a rate with rate_partial is a floor; members_unknown means the members are not known, not that there is none; no_reader_unknown means the topics nobody reads are not known. " +
				"producers_total counts the distinct producers of the whole answer, a minimum when producers_partial is true: never add up the producers of the topics, one of them may write to several. " +
				"Reads no message and gives no content of any. Live, the producers are counted by asking the leaders of the partitions (3 seconds at most, kept a minute); a comparison and a past date ask nothing of the cluster.",
			Params: object(nil, map[string]any{
				"cluster":      argCluster,
				"level":        enum("By families (the default), by topics and consumer groups one by one, or auto: topics for 14 or fewer, families beyond.", "families", "topics", "auto"),
				"family":       prop("string", "Zoom on a family of topics."),
				"topic":        prop("string", "Zoom on a topic; with group, the reading of that topic by that consumer group."),
				"group":        prop("string", "Zoom on a consumer group."),
				"group_family": prop("string", "Zoom on a family of consumer groups."),
				"trouble":      prop("boolean", "Only the consumer groups in trouble (warn or bad) and the topics they read."),
				"paths":        prop("boolean", "Add chains: the 20 paths from a topic through a rack (or broker) to a consumer group that carry the most."),
				"brokers":      prop("boolean", "Add broker_load and broker_median: what each broker produces, serves and copies, in messages per second, deduced from the placement and from what is measured of each partition (live; equal shares of a topic otherwise)."),
				"replication":  prop("boolean", "Add replication_links: what the followers copy from the leaders, from broker to broker (by rack to rack on the cluster by default). DEDUCED from the placement collected and the rate of the topics, not measured: say so."),
				"q":            prop("string", "Free text, words separated by spaces, all of which must answer: in the name or family of a topic or consumer group; with paths, also a broker (\"broker 3\"), a rack or a machine, the client.id or machine of a consumer, or the name of a source connector, which reduce the flow to them. The answer's search says how the text was read."),
				"member":       prop("string", "Only what the member of a consumer group holds, as \"consumer group/member id\" (physical view): its partitions and their reads."),
				"broker":       prop("string", "Only what has to do with this broker, or these, several separated by commas (the brokers of a rack or a machine): the topics they lead or serve, the consumer groups that read from them, their links (with replication, broker to broker)."),
				"vs":           prop("string", "A date to compare with, RFC 3339 with its offset, or a duration before now such as -24h: what changed in the flow since then. Before the date of the flow."),
				"at":           argAt,
				"limit":        prop("integer", "How many nodes at most in each column, brokers in broker_load, and changes in each list (30 by default, 100 at most)."),
			}),
			run: flowTool,
		},
	}
}

// flowTopicOut is a topic or a family of the flow.
type flowTopicOut struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Rate is absent when a rate is not measured and nothing else adds up: with RatePartial it is a floor.
	Rate        *float64 `json:"rate_per_s,omitempty"`
	RatePartial bool     `json:"rate_partial,omitempty"`
	// BytesRate is Rate in bytes; with BytesPartial it is a floor.
	BytesRate     *float64 `json:"rate_bytes_per_s,omitempty"`
	BytesPartial  bool     `json:"bytes_partial,omitempty"`
	Bad           int      `json:"bad,omitempty"`
	NoReader      int      `json:"no_reader,omitempty"`
	NoReaderRate  *float64 `json:"no_reader_rate,omitempty"`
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
	// Delay is DelayS in words, to quote as it is.
	Delay string `json:"delay,omitempty"`
}

// flowGroupOut is a group or a family of groups of the flow.
type flowGroupOut struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Rate        *float64 `json:"read_per_s,omitempty"`
	RatePartial bool     `json:"rate_partial,omitempty"`
	// BytesRate is Rate in bytes; with BytesPartial it is a floor.
	BytesRate    *float64 `json:"read_bytes_per_s,omitempty"`
	BytesPartial bool     `json:"bytes_partial,omitempty"`
	Lag          int64    `json:"lag"`
	State        string   `json:"state,omitempty"`
	Bad          int      `json:"bad,omitempty"`
	Stopped      bool     `json:"stopped,omitempty"`
	// Members counts the members of a group node that was described; MembersUnknown says it was not.
	Members        *int              `json:"members,omitempty"`
	MembersUnknown bool              `json:"members_unknown,omitempty"`
	People         []diag.FlowPerson `json:"people,omitempty"`
	Behind         *flowBehind       `json:"behind,omitempty"`
	// GroupState is, for a group (not a family), its state in Kafka in its own word (Stable, Reconciling...); a name Koncierge does not list is the screen's "Inconnu".
	GroupState string `json:"group_state,omitempty"`
	// CatchUp is the slope and the time to empty of the node, in the formula of the screen, over what the flow shows (a zoom on a topic or a family narrows it).
	CatchUp *catchUpOut `json:"catch_up,omitempty"`
	DelayS  *float64    `json:"delay_s,omitempty"`
	// Delay is DelayS in words, to quote as it is.
	Delay      string       `json:"delay,omitempty"`
	Trouble    string       `json:"trouble,omitempty"`
	WorstTopic string       `json:"worst_topic,omitempty"`
	Produced   *flowVersus  `json:"produced_against_read,omitempty"`
	Upstream   *flowUpgroup `json:"upstream,omitempty"`
	// Coordinator is the broker that coordinates the group and Leader the member that computed its assignment (classic protocol), when the
	// group is zoomed on: the marks the physical flow draws (a star on the broker, a crown on the member).
	Coordinator *int32 `json:"coordinator_broker,omitempty"`
	Leader      string `json:"leader,omitempty"`
}

// flowBehind is the age of the oldest unread message of a group over the last hour: its curve, as two figures.
type flowBehind struct {
	MaxS  float64 `json:"max_s"`
	LastS float64 `json:"last_s"`
	// LastAt is the start of the slot of LastS: after a reading that stopped, it is not the last slot of the window.
	LastAt string `json:"last_at"`
	cell   int
	Topic  string `json:"topic,omitempty"`
	Window string `json:"window"`
}

// behindOfCurve reads the highest and the last measure of a curve, nil when nothing was measured.
func behindOfCurve(s seriesCells, window string) *flowBehind {
	var b *flowBehind
	for i, c := range s.Cells {
		if c == nil {
			continue
		}
		if b == nil {
			b = &flowBehind{Topic: s.Topic, Window: window}
		}
		b.MaxS, b.LastS, b.cell = max(b.MaxS, round(*c)), round(*c), i
	}
	return b
}

// maxChains is how many chains the flow tool says.
const maxChains = 20

// wholeBytes is a rate in bytes, to the byte: nil when no mean size is known, or when nothing is added up yet of a sum that lacks a part.
func wholeBytes(r *float64, partial bool) *float64 {
	if r == nil || partial && *r == 0 {
		return nil
	}
	v := math.Round(*r)
	return &v
}

// chainsOut is the chains of the paths (a path of each member gathered), the maxChains that carry the most, in the names of the
// nodes: topic, rack or broker, consumer group, rate and lag.
func chainsOut(paths []diag.FlowPath, topics, places, groups []diag.FlowNode) []map[string]any {
	type key struct{ topic, place, group string }
	sum := map[key]*diag.FlowPath{}
	for _, p := range paths {
		k := key{p.Topic, p.Place, p.Group}
		if sum[k] == nil {
			sum[k] = &diag.FlowPath{}
		}
		s := sum[k]
		s.Rate, s.Lag, s.Approx, s.Even = s.Rate+p.Rate, s.Lag+p.Lag, s.Approx || p.Approx, s.Even || p.Even
		s.BytesPartial = s.BytesPartial || p.BytesPartial || p.BytesRate == nil && p.Rate > 0
		if p.BytesRate != nil {
			b := *p.BytesRate
			if s.BytesRate != nil {
				b += *s.BytesRate
			}
			s.BytesRate = &b
		}
	}
	nodes := map[string]diag.FlowNode{}
	for _, list := range [][]diag.FlowNode{topics, places, groups} {
		for _, n := range list {
			nodes[n.ID] = n
		}
	}
	keys := slices.SortedFunc(maps.Keys(sum), func(a, b key) int {
		return cmp.Or(cmp.Compare(sum[b].Rate, sum[a].Rate), cmp.Compare(a.topic, b.topic), cmp.Compare(a.place, b.place), cmp.Compare(a.group, b.group))
	})
	out := []map[string]any{}
	for _, k := range top(keys, maxChains) {
		s, place := sum[k], nodes[k.place]
		c := map[string]any{"topic": nodes[k.topic].Name, place.Kind: place.Name, "consumer_group": nodes[k.group].Name, "rate": round2(s.Rate), "lag": s.Lag}
		if s.Approx {
			c["estimate"] = true
		}
		if b := wholeBytes(s.BytesRate, s.BytesPartial); b != nil {
			c["bytes_per_s"] = *b
			if s.BytesPartial {
				c["bytes_partial"] = true
			}
		}
		out = append(out, c)
	}
	return out
}

// couplesOut is what each topic is read by each consumer group (the pairs of the flow with paths), the busiest first, with the state
// of the couple as the Flow screen says it.
func couplesOut(x *exec, pairs []diag.FlowPair, topics, groups []diag.FlowNode, limit int) []map[string]any {
	nodes := map[string]diag.FlowNode{}
	for _, list := range [][]diag.FlowNode{topics, groups} {
		for _, n := range list {
			nodes[n.ID] = n
		}
	}
	sorted := slices.SortedFunc(slices.Values(pairs), func(a, b diag.FlowPair) int {
		return cmp.Or(cmp.Compare(b.Rate, a.Rate), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Group, b.Group))
	})
	out := []map[string]any{}
	for _, p := range top(sorted, limit) {
		c := map[string]any{"topic": nodes[p.Topic].Name, "consumer_group": nodes[p.Group].Name, "rate": round2(p.Rate), "lag": p.Lag}
		if p.Delay != nil {
			c["delay_s"], c["delay"] = round(*p.Delay), x.inWords(p.Delay)
		}
		if p.State != "" {
			c["state"] = p.State
		}
		for key, on := range map[string]bool{"stopped": p.Stopped, "estimate": p.Approx, "rate_partial": p.RatePartial} {
			if on {
				c[key] = true
			}
		}
		out = append(out, c)
	}
	return out
}

// floorRate is a rate that may miss what is not measured: nothing added up is then not known, not 0.
func floorRate(r float64, partial bool) *float64 {
	if partial && r == 0 {
		return nil
	}
	v := round(r)
	return &v
}

// brokerLoadOut tells what each broker carries.
func brokerLoadOut(loads []diag.BrokerLoad) []map[string]any {
	out := make([]map[string]any, 0, len(loads))
	for _, b := range loads {
		m := map[string]any{"id": b.ID, "rack": b.Rack, "partitions": b.Partitions, "replicas": b.Replicas, "coordinates": b.Coordinates}
		for key, r := range map[string]float64{"rate_per_s": b.Rate, "read_per_s": b.Read, "replication_per_s": b.Replication} {
			if v := floorRate(r, b.RatePartial); v != nil {
				m[key] = *v
			}
		}
		for _, r := range []struct {
			key     string
			bytes   *float64
			partial bool
		}{{"rate_bytes_per_s", b.BytesRate, b.BytesPartial}, {"read_bytes_per_s", b.ReadBytesRate, b.ReadBytesPartial}, {"replication_bytes_per_s", b.ReplicationBytesRate, b.ReplicationBytesPartial}} {
			if v := wholeBytes(r.bytes, r.partial); v != nil {
				m[r.key] = *v
				if r.partial {
					m["bytes_partial"] = true
				}
			}
		}
		for key, on := range map[string]bool{"rate_partial": b.RatePartial, "down": b.Down, "uneven": b.Uneven} {
			if on {
				m[key] = true
			}
		}
		out = append(out, m)
	}
	return out
}

// brokerLoadInto puts under broker_load the limit brokers that matter most (gone, uneven, then the busiest), fewer when the answer
// has no room for them: it must never be refused for its brokers.
func brokerLoadInto(res map[string]any, loads []diag.BrokerLoad, limit int) {
	rank := func(b diag.BrokerLoad) int {
		switch {
		case b.Down:
			return 0
		case b.Uneven:
			return 1
		}
		return 2
	}
	sorted := slices.Clone(loads)
	slices.SortStableFunc(sorted, func(a, b diag.BrokerLoad) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.Rate+b.Read+b.Replication, a.Rate+a.Read+a.Replication))
	})
	list := brokerLoadOut(top(sorted, limit))
	res["broker_load_total"] = len(loads)
	for n := len(list); ; n = n * 3 / 4 {
		res["broker_load"] = list[:n]
		if n < len(loads) {
			res["broker_load_cut"] = fmt.Sprintf("%d of %d brokers: those gone or uneven first, then the busiest", n, len(loads))
		}
		if b, err := json.Marshal(res); err != nil || len(b) <= MaxResult-256 || n == 0 {
			return
		}
	}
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
	in := catchUpIn{State: c.State, ETA: c.ETA, Topic: c.Topic, Read: c.Read, Produced: c.Produced, Trend: c.Trend, NetPct: c.NetPct, NetRate: c.NetRate, Since: c.Since,
		TopicRead: c.TopicRead, TopicProduced: c.TopicProduced, TopicNetRate: c.TopicNetRate, Partial: c.Partial}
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
	for _, k := range []string{"level", "family", "topic", "group", "group_family", "q"} {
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
	}
	broker := strings.ReplaceAll(a.str("broker"), " ", "")
	if b, ok := a["broker"].(float64); ok {
		broker = strconv.Itoa(int(b))
	}
	if broker != "" {
		if !brokerList.MatchString(broker) {
			return nil, fmt.Errorf("broker must be a broker number, or several separated by commas")
		}
		q.Set("view", "physical")
		q.Set("broker", broker)
		screen.Set("view", "physical")
		screen.Set("broker", broker)
	}
	brokers := a.flag("brokers")
	if brokers {
		q.Set("view", "physical")
		screen.Set("view", "physical")
	}
	if m := a.str("member"); m != "" {
		q.Set("view", "physical")
		q.Set("member", m)
		screen.Set("view", "physical")
		screen.Set("member", m)
	}
	paths := a.flag("paths")
	if paths {
		q.Set("view", "physical")
		q.Set("paths", "1")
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
		q.Set("people", "1")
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
		At         int64           `json:"at"`
		SeriesFrom int64           `json:"series_from"`
		SeriesStep float64         `json:"series_step"`
		Live       bool            `json:"live"`
		Level      string          `json:"level"`
		Topics     []diag.FlowNode `json:"topics"`
		Groups     []diag.FlowNode `json:"groups"`
		Scope      []diag.FlowNode `json:"scope"`
		Producers  []diag.FlowNode `json:"producers"`
		// Distinct over the whole flow: the counts of the topics do not add up.
		ProducersTotal int             `json:"producers_total"`
		Brokers        []diag.FlowNode `json:"brokers"`
		Members        []diag.FlowNode `json:"members"`
		Links          []diag.FlowLink `json:"links"`
		Paths          []diag.FlowPath `json:"paths"`
		Pairs          []diag.FlowPair `json:"pairs"`
		TopicsTotal    int             `json:"topics_total"`
		GroupsTotal    int             `json:"groups_total"`

		StoppedGroups   int                    `json:"stopped_groups"`
		Whole           *diag.FlowWhole        `json:"whole"`
		Reads           *diag.FlowReads        `json:"reads"`
		NoReaderUnknown bool                   `json:"no_reader_unknown"`
		BrokerLoad      []diag.BrokerLoad      `json:"broker_load"`
		BrokerMedian    *float64               `json:"broker_median"`
		BehindSeries    map[string]seriesCells `json:"behind_series"`
		Upstream        map[string]struct {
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
		t := flowTopicOut{Name: n.Name, Kind: n.Kind, Rate: floorRate(n.Rate, n.RatePartial), RatePartial: n.RatePartial, BytesRate: wholeBytes(n.BytesRate, n.BytesPartial), Bad: n.Bad, NoReader: n.NoReader, Lag: n.Lag, State: n.State, Readers: n.Readers, Trouble: ofTotal(n.Trouble, n.Pairs), DelayS: n.Delay, Delay: x.inWords(n.Delay),
			LastWriteOpen: n.LastWriteOpen, NeverWritten: n.NeverWritten, MeanSize: n.MeanSize}
		t.BytesPartial = t.BytesRate != nil && n.BytesPartial
		if n.NoReader > 0 {
			t.NoReaderRate = floorRate(n.NoReaderRate, n.RatePartial)
		}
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
		g := flowGroupOut{Name: n.Name, Kind: n.Kind, Rate: floorRate(n.Rate, n.RatePartial), RatePartial: n.RatePartial, BytesRate: wholeBytes(n.BytesRate, n.BytesPartial), Bad: n.Bad, Stopped: n.Stopped, MembersUnknown: n.MembersUnknown, People: top(n.People, limit), Lag: n.Lag, State: n.State, DelayS: n.Delay, Delay: x.inWords(n.Delay), Trouble: ofTotal(n.Trouble, n.Pairs), WorstTopic: n.WorstTopic, GroupState: n.GroupState}
		g.BytesPartial = g.BytesRate != nil && n.BytesPartial
		if n.Kind == diag.NodeGroup && !n.MembersUnknown {
			count := n.Members
			g.Members = &count
		}
		if curves {
			if g.Behind = behindOfCurve(f.BehindSeries[n.ID], "last hour, highest of each slot of 5 minutes"); g.Behind != nil {
				g.Behind.LastAt = x.date(f.SeriesFrom + int64(float64(g.Behind.cell)*f.SeriesStep))
			}
		}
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
			up := &flowUpgroup{Read: u.Read, Usual: u.Usual, Note: "coincides with the lag, does not explain it; means of the last hour against the median of the same hour of the days of the same kind of the 14 days before (the 7 days before when they are too few)"}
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
	if f.Live && !compare {
		res["producers_total"] = f.ProducersTotal
		if slices.ContainsFunc(f.Producers, func(n diag.FlowNode) bool { return n.Uncounted }) {
			res["producers_partial"] = true
		}
	}
	if f.Reads != nil {
		// The words of the screen, not the levels of the code: a small model says « 3 bad » of what it reads as bad.
		reads := map[string]any{"total": f.Reads.Total, "late": f.Reads.Late, "very_late": f.Reads.Bad}
		if f.Reads.Unjudged > 0 {
			reads["unjudged"] = f.Reads.Unjudged
		}
		res["reads"] = reads
	}
	if f.Whole != nil {
		res["whole"] = f.Whole
	}
	if f.StoppedGroups > 0 {
		res["stopped_groups"] = f.StoppedGroups
	}
	if f.NoReaderUnknown {
		res["no_reader_unknown"] = true
	}
	if brokers {
		if f.BrokerMedian != nil {
			res["broker_median"] = round(*f.BrokerMedian)
		}
	}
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
	if paths {
		res["chains"] = chainsOut(f.Paths, f.Topics, f.Brokers, f.Groups)
		res["couples"] = couplesOut(x, f.Pairs, f.Topics, f.Groups, limit)
	}
	res["link"] = x.link("/c/"+esc(id)+"/flow", screen)
	// Last: what room is left for the brokers is what the rest of the answer does not take.
	if brokers {
		brokerLoadInto(res, f.BrokerLoad, limit)
	}
	return res, nil
}

// seriesCells is a curve of the flow as the answer gives it.
type seriesCells struct {
	Cells []*float64 `json:"cells"`
	Na    string     `json:"na"`
	Topic string     `json:"topic"`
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

// inWords writes a delay in seconds as a reader says it, in the language of the answer (j for the days in French);
// nothing when it is not known.
func (x *exec) inWords(s *float64) string {
	if s == nil {
		return ""
	}
	if x.env.AnswerLang == "fr" {
		return durationDays(*s, "j")
	}
	return duration(*s)
}
