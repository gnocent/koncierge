package assistant

import (
	"crypto/rand"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"

	"koncierge/internal/dashboard"
)

// The charts of the answers of the panel. The model never gives a value to draw: a tool
// that reads a series or a ranking (history, activity, the lists) deposits a descriptor
// with the values it read, in the receiver of the request, and gives the model a short
// id (chart_id). The model designates the chart by that id, alone on a line, where the
// answer wants it; the panel draws the descriptors the server keeps (see place).

const (
	chartLine = "line"
	chartBars = "bars"
	chartFlow = "flow"

	maxChartPoints = 120 // points of a curve, and of each series of a compared curve
	minChartSeries = 2   // series of a compared curve
	maxChartSeries = 4   // beyond, the strokes cannot be told apart
	maxChartBars   = 10  // bars of a ranking
	maxFlowBands   = 5   // bands of a flow
	maxChartLabel  = 120 // characters of the label of a bar, names being written outside
	maxDeposited   = 12  // descriptors deposited in one request
)

// Chart is what the panel draws: a curve or a ranking in horizontal bars, with the values
// the server read and the screen that holds them. The title and the units are worded by the
// panel from Measure and Unit.
type Chart struct {
	// ID is the id of the request that the model writes in its marker.
	ID   string `json:"id"`
	Type string `json:"type"` // line, bars or flow
	// Measure names what is drawn: a measure of history (group_lag, topic_rate...), activity_topics,
	// activity_groups, topics_size, topics_partitions, brokers_leaders, brokers_replicas, brokers_disk, racks_rate, families_rate.
	Measure string `json:"measure"`
	// Object is the group, the topic or the broker of a curve, and the target of a flow.
	Object  string `json:"object,omitempty"`
	Cluster string `json:"cluster"`
	// Unit is messages, messages/s, bytes, seconds, partitions, replicas or percent.
	Unit string `json:"unit"`
	// State is single for a curve of one point, zero when every value is zero; empty otherwise.
	State string `json:"state,omitempty"`
	// From and To bound the window read (a curve, the activity; a list has none), At is the instant of the
	// reading: epoch milliseconds.
	From int64 `json:"from,omitempty"`
	To   int64 `json:"to,omitempty"`
	At   int64 `json:"at"`
	// Link is the screen of the curve, as the tool gave it.
	Link string `json:"link,omitempty"`
	// Pin is the block of a dashboard that draws this curve as it is, ready to write; absent when the curve does not
	// translate as is (a window off the windows of a block, a rack, a machine, a topic of a group).
	Pin    *dashboard.Block `json:"pin,omitempty"`
	Points []ChartPoint     `json:"points,omitempty"`
	// Series is a compared curve: two to four series of one unit on one axis, Points then empty. A descriptor
	// with Points only is the curve of one measure, as the conversations already stored hold it. For a compared
	// curve Measure, Object and Cluster are set only when every series has the same, and Link when they share one.
	Series []ChartSeries `json:"series,omitempty"`
	Items  []ChartItem   `json:"items,omitempty"`
	// Total is the objects of the ranking when it keeps only the first ones; for a flow, the sum of every value,
	// the bands left out included.
	Total int `json:"total,omitempty"`
	// Others is the number of topics of a flow beyond its bands.
	Others int `json:"others,omitempty"`
	// Estimated says that the values of the bars are estimates, not measures: the panel writes "≈" before them.
	Estimated bool `json:"estimated,omitempty"`
}

// ChartPoint is a reading of a curve, T in epoch milliseconds.
type ChartPoint struct {
	T int64   `json:"t"`
	V float64 `json:"v"`
	// Partial says that messages of unknown size are left out of this byte rate.
	Partial bool `json:"partial,omitempty"`
}

// ChartSeries is one curve of a compared curve. The points are those of the window of the chart: a series read
// further back (ShiftMS) has its instants brought forward by the shift.
type ChartSeries struct {
	// Label is what tells this series from the others by its object, topic, cluster or measure, joined by " · ";
	// empty when only the shift differs. The panel words the shift itself from ShiftMS.
	Label   string `json:"label,omitempty"`
	Cluster string `json:"cluster"`
	Object  string `json:"object"`
	// Topic is the topic of a measure of a group on one of its topics.
	Topic   string `json:"topic,omitempty"`
	Measure string `json:"measure"`
	// ShiftMS is how far back the series was read, 0 for the reference.
	ShiftMS int64 `json:"shift_ms,omitempty"`
	// State is single for one point, zero when every value is zero, missing when nothing is stored over the window.
	State string `json:"state,omitempty"`
	Link  string `json:"link,omitempty"`
	// GapPct is, for a series read further back on the object of the first one, how far above (or below, when
	// negative) it the first series is at its last point, in percent, worked out by the server; absent otherwise.
	GapPct *float64     `json:"gap_pct,omitempty"`
	Points []ChartPoint `json:"points,omitempty"`
}

// ChartItem is a bar: the name of the object, its value and the link of its screen. A bar that groups objects
// (a rack) names them in Members; Unnamed is the group of the objects that belong to none (the brokers with no
// rack), whose Label is then empty: the panel words it, so that it is never taken for a rack of that name.
type ChartItem struct {
	Label   string   `json:"label"`
	Value   float64  `json:"value"`
	Link    string   `json:"link,omitempty"`
	Members []string `json:"members,omitempty"`
	Unnamed bool     `json:"unnamed,omitempty"`
}

// chartUnits gives the unit of each measure of history.
var chartUnits = map[string]string{
	"group_lag": "messages", "group_topic_lag": "messages", "group_delay": "seconds", "group_read": "messages/s", "group_commits": "commits/30 s",
	"topic_size": "bytes", "topic_rate": "messages/s", "topic_bytes_in": "bytes/s", "broker_disk": "bytes", "broker_leaders": "partitions",
	"broker_out_of_isr": "replicas", "broker_in": "bytes/s", "broker_out": "bytes/s", "broker_replicated": "bytes/s", "broker_served": "bytes/s",
	"lag_by_topic": "messages", "leaders_by_topic": "leaders",
}

// lineChart is the curve of a measure over a window read at at. Values that are not numbers are
// dropped, more than maxChartPoints are picked evenly with the first and the last kept.
func lineChart(measure, object, cluster, link string, from, to, at int64, points []ChartPoint) Chart {
	kept := keepPoints(points)
	return Chart{Type: chartLine, Measure: measure, Object: object, Cluster: cluster, Unit: chartUnits[measure], From: from, To: to, At: at, Link: link, Points: kept, State: pointsState(kept)}
}

// keepPoints drops the values that are not numbers and picks evenly more than maxChartPoints.
func keepPoints(points []ChartPoint) []ChartPoint {
	kept := make([]ChartPoint, 0, len(points))
	for _, p := range points {
		if !math.IsNaN(p.V) && !math.IsInf(p.V, 0) {
			kept = append(kept, p)
		}
	}
	if len(kept) > maxChartPoints {
		kept = samplePoints(kept)
	}
	return kept
}

// pointsState is single for one point, zero when every value is zero, empty otherwise.
func pointsState(kept []ChartPoint) string {
	zero := len(kept) > 0
	for _, p := range kept {
		zero = zero && p.V == 0
	}
	switch {
	case len(kept) == 1:
		return "single"
	case zero:
		return "zero"
	}
	return ""
}

// seriesChart is a compared curve: the series of one unit read over a window at at. Each series is kept as a
// curve is (finite values, maxChartPoints at most) with its own state, missing when it holds nothing; the
// chart is zero when every series that holds something is at zero. The fields that every series shares (measure,
// object, cluster, link) go up to the chart, for the panel to word its title.
func seriesChart(unit string, from, to, at int64, series []ChartSeries) Chart {
	c := Chart{Type: chartLine, Unit: unit, From: from, To: to, At: at, Series: make([]ChartSeries, len(series))}
	zero, drawn := true, 0
	for i, s := range series {
		s.Points = keepPoints(s.Points)
		s.State = pointsState(s.Points)
		if len(s.Points) == 0 {
			s.State = "missing"
		} else {
			drawn++
			for _, p := range s.Points {
				zero = zero && p.V == 0
			}
		}
		c.Series[i] = s
	}
	if drawn > 0 && zero {
		c.State = "zero"
	}
	first := series[0]
	c.Measure, c.Object, c.Cluster, c.Link = first.Measure, first.Object, first.Cluster, first.Link
	for _, s := range series[1:] {
		if s.Measure != c.Measure {
			c.Measure = ""
		}
		if s.Object != c.Object {
			c.Object = ""
		}
		if s.Cluster != c.Cluster {
			c.Cluster = ""
		}
		if s.Link != c.Link {
			c.Link = ""
		}
	}
	return c
}

// samplePoints picks maxChartPoints points evenly, the first and the last kept, and the points of the lowest
// and of the highest value of the whole series too: a peak between two picked points would disappear, and the
// card would give a maximum other than the one the text of the answer says. Each of these two takes the place
// of the nearest point picked.
func samplePoints(kept []ChartPoint) []ChartPoint {
	n := len(kept)
	idx := make([]int, maxChartPoints)
	for i := range idx {
		idx[i] = i * (n - 1) / (maxChartPoints - 1)
	}
	lo, hi := 0, 0
	for i, p := range kept {
		if p.V < kept[lo].V {
			lo = i
		}
		if p.V > kept[hi].V {
			hi = i
		}
	}
	for _, e := range []int{lo, hi} {
		at, best := -1, n
		for j := 1; j < len(idx)-1; j++ {
			if idx[j] == lo || idx[j] == hi {
				continue
			}
			if d := max(idx[j]-e, e-idx[j]); d < best {
				at, best = j, d
			}
		}
		if slices.Contains(idx, e) || at < 0 {
			continue
		}
		idx[at] = e
		slices.Sort(idx)
	}
	picked := make([]ChartPoint, len(idx))
	for i, j := range idx {
		picked[i] = kept[j]
	}
	return picked
}

// barsChart is a ranking, its biggest first: maxChartBars at most, total the
// objects that matched.
func barsChart(measure, unit, cluster string, from, to, at int64, items []ChartItem, total int) Chart {
	items = append([]ChartItem(nil), items...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].Value > items[j].Value })
	if len(items) > maxChartBars {
		items = items[:maxChartBars]
	}
	kept := make([]ChartItem, 0, len(items))
	zero := len(items) > 0
	for _, it := range items {
		if math.IsNaN(it.Value) || math.IsInf(it.Value, 0) {
			continue
		}
		if r := []rune(it.Label); len(r) > maxChartLabel {
			it.Label = string(r[:maxChartLabel-1]) + "…"
		}
		zero = zero && it.Value == 0
		kept = append(kept, it)
	}
	c := Chart{Type: chartBars, Measure: measure, Unit: unit, Cluster: cluster, From: from, To: to, At: at, Items: kept}
	if total > len(kept) {
		c.Total = total
	}
	if zero {
		c.State = "zero"
	}
	return c
}

// flowChart is the flow of a measure (lag_by_topic, leaders_by_topic) from the topics to the object: the bands
// given biggest first, maxFlowBands at most; others counts the topics read and left out, total is the sum of all
// the values, kept or not. A band without a value is left out. It is drawable only with at least two topics that
// have a value and a total above zero.
func flowChart(measure, object, cluster string, at int64, bands []ChartItem, others int, total float64) Chart {
	if len(bands) > maxFlowBands {
		bands = bands[:maxFlowBands]
	}
	c := Chart{Type: chartFlow, Measure: measure, Object: object, Cluster: cluster, Unit: chartUnits[measure], At: at}
	// A band of nothing is not drawn: a topic the group is not late on has no place in the flow of its lag.
	kept := make([]ChartItem, 0, len(bands))
	for _, b := range bands {
		if b.Value > 0 && !math.IsNaN(b.Value) && !math.IsInf(b.Value, 0) {
			kept = append(kept, b)
		}
	}
	bands = kept
	if len(bands)+others < 2 || total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return c
	}
	for _, b := range bands {
		if r := []rune(b.Label); len(r) > maxChartLabel {
			b.Label = string(r[:maxChartLabel-1]) + "…"
		}
		c.Items = append(c.Items, b)
	}
	c.Others, c.Total = others, int(total)
	return c
}

// chartBin receives the charts that the tools deposit during one request. A nil bin (MCP, the
// comments on the alerts) receives nothing.
type chartBin struct {
	list []Chart
}

const chartAlphabet = "abcdefghjkmnpqrstuvwxyz23456789" // no 0, o, 1, l, i: a model copies the id

// drawable says that c holds something to draw: a point, a bar, or a point in at least one of two to four series.
// A compared curve counts for one descriptor, whatever its series.
func (c Chart) drawable() bool {
	if len(c.Series) > 0 {
		if len(c.Series) < minChartSeries || len(c.Series) > maxChartSeries {
			return false
		}
		for _, s := range c.Series {
			if len(s.Points) > 0 {
				return true
			}
		}
		return false
	}
	return len(c.Points) > 0 || len(c.Items) > 0
}

// put keeps c and returns its id; "" when there is no receiver, nothing to draw (no point, no bar, a compared
// curve whose series are all empty) or the bound of the request is reached.
func (b *chartBin) put(c Chart) string {
	if b == nil || len(b.list) >= maxDeposited || !c.drawable() {
		return ""
	}
	for {
		var raw [4]byte
		rand.Read(raw[:])
		var id strings.Builder
		for _, r := range raw {
			id.WriteByte(chartAlphabet[int(r)%len(chartAlphabet)])
		}
		c.ID = id.String()
		if !b.has(c.ID) {
			break
		}
	}
	b.list = append(b.list, c)
	return c.ID
}

func (b *chartBin) has(id string) bool {
	for _, c := range b.list {
		if c.ID == id {
			return true
		}
	}
	return false
}

// all is the charts deposited, in order.
func (b *chartBin) all() []Chart {
	if b == nil {
		return nil
	}
	return b.list
}

// size and cut bracket a call of a tool: a call that fails takes back what it deposited.
func (b *chartBin) size() int {
	if b == nil {
		return 0
	}
	return len(b.list)
}

func (b *chartBin) cut(size int) {
	if b != nil && size < len(b.list) {
		b.list = b.list[:size]
	}
}

// deposit gives the chart of a tool to the request and returns its id, to add to the answer of
// the tool as chart_id; "" when nothing is deposited.
func (x *exec) deposit(c Chart) string { return x.env.charts.put(c) }

// A marker designates a chart: [[graphique:<id>]], alone on its line. The models write it also in a form close
// to it: the keyword in English ([[chart:<id>]]), an id of any length, a closing bracket missing. markerLine
// reads these forms alone on a line, and place writes the one right form back when the id is a chart of the
// request. markerAny finds one anywhere, whatever is written between the brackets, so that no marker is ever
// left in a text to show as it is; its second form is the marker that is never closed.
var (
	markerLine = regexp.MustCompile(`(?i)^\s*\[\[(?:graphique|chart):([a-z0-9]{1,16})\]{0,2}\s*$`)
	markerAny  = regexp.MustCompile(`(?i)\[\[(?:graphique|chart):(?:[^\]\n]*\]\]|[a-z0-9]{0,16}\]?)`)
	spaces2    = regexp.MustCompile(`[ \t]{2,}`)
)

// withoutMarkers takes every marker out of a text, and the line that holds nothing else.
func withoutMarkers(s string) string {
	if !markerAny.MatchString(s) {
		return s
	}
	text, _, _ := (*chartBin)(nil).place(s)
	return text
}

// maxShown is the charts one answer shows.
const maxShown = 3

// place validates the markers of the reply of the model. A marker is kept, written the same way, when it is
// alone on its line and names a chart deposited in this request that no marker placed before; the charts are
// those kept, in the order of the reply, maxShown at most, omitted counting the valid ones beyond. Any other
// marker (an id that no tool gave, a second one, one in the middle of a sentence or of a block of code) is
// taken out, the text around it staying as it was. A nil bin deposited nothing: every marker goes.
func (b *chartBin) place(reply string) (string, []Chart, int) {
	var out []string
	var placed []Chart
	omitted, fenced, dropped := 0, false, false
	for _, line := range strings.Split(reply, "\n") {
		// A line taken out between two blank lines leaves one.
		if dropped && strings.TrimSpace(line) == "" && len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
			continue
		}
		dropped = false
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
		}
		if m := markerLine.FindStringSubmatch(line); m != nil && !fenced {
			id := strings.ToLower(m[1])
			already := false
			for _, c := range placed {
				already = already || c.ID == id
			}
			i := -1
			for j, c := range b.all() {
				if c.ID == id {
					i = j
				}
			}
			switch {
			case i < 0 || already:
				dropped = true
			case len(placed) >= maxShown:
				omitted++
				dropped = true
			default:
				placed = append(placed, b.list[i])
				out = append(out, "[[graphique:"+id+"]]")
			}
			continue
		}
		if markerAny.MatchString(line) {
			line = spaces2.ReplaceAllString(markerAny.ReplaceAllString(line, ""), " ")
			if strings.TrimSpace(line) == "" {
				dropped = true
				continue
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"), placed, omitted
}
