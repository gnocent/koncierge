package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/dashboard"
)

var chartID = regexp.MustCompile(`"chart_id":"([a-z0-9]{4})"`)

// runCharts calls a tool as the person, with a receiver of charts like the one of the panel.
func (b *bench) runCharts(u auth.User, name, args string) (map[string]any, *chartBin, error) {
	b.t.Helper()
	env := b.env(u)
	env.charts = &chartBin{}
	out, err := b.cat.Run(context.Background(), env, name, json.RawMessage(args))
	if err != nil {
		return nil, env.charts, err
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		b.t.Fatalf("%s: %v: %s", name, err, out)
	}
	return m, env.charts, nil
}

// The curve of a measure comes from the tool, with the values it read: the model is given an id.
func TestHistoryDepositsACurve(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(140) // 35 minutes
	ans, bin, err := b.runCharts(operator, "history", `{"measure":"group_lag","object":"clickstream-agg","from":"-35m"}`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ans["chart_id"].(string)
	if len(id) != 4 || len(bin.all()) != 1 {
		t.Fatalf("chart_id %q, %d charts", id, len(bin.all()))
	}
	c := bin.all()[0]
	pts := ans["points"].([]any)
	last := ans["last"].(map[string]any)["value"].(float64)
	if c.ID != id || c.Type != "line" || c.Measure != "group_lag" || c.Object != "clickstream-agg" || c.Cluster != "demo" || c.Unit != "messages" ||
		c.Link != ans["link"] || c.State != "" || len(c.Points) < len(pts) || len(c.Points) > maxChartPoints || len(c.Items) != 0 {
		t.Errorf("descriptor: %+v", c)
	}
	if c.Points[len(c.Points)-1].V != last || c.From >= c.To || c.To > c.At || c.At != b.clk.Now().UnixMilli() {
		t.Errorf("values or window: last %v/%v, %d..%d at %d", c.Points[len(c.Points)-1].V, last, c.From, c.To, c.At)
	}
	for i := 1; i < len(c.Points); i++ {
		if c.Points[i].T <= c.Points[i-1].T || c.Points[i].T < c.From || c.Points[i].T > c.To {
			t.Fatalf("points out of order or of the window: %v", c.Points)
		}
	}
	// A rate has its unit in the same words as the panel translates.
	if _, bin, err := b.runCharts(operator, "history", `{"measure":"topic_rate","object":"clickstream","from":"-35m"}`); err != nil || len(bin.all()) != 1 || bin.all()[0].Unit != "messages/s" {
		t.Errorf("topic_rate: %v %+v", err, bin.all())
	}
	// Outside the panel (MCP, comments on the alerts) nothing is deposited and the answer holds no id.
	if out := b.run("history", `{"measure":"group_lag","object":"clickstream-agg","from":"-35m"}`); out["chart_id"] != nil {
		t.Errorf("chart_id without a receiver: %v", out["chart_id"])
	}
}

// The commits of a group are a count per 30 s, the mean of each 5 minutes: the group billing commits to the 6 partitions of
// orders every 5 s, 36 commits in 30 s.
func TestHistoryOfTheCommits(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n    collect: {consumer_offsets: true}\n")
	ctx := context.Background()
	for range 24 { // 12 minutes of slices of 30 s
		for _, c := range b.reg.List() {
			c.Collector().CollectTopology(ctx)
			c.Collector().CollectOffsets(ctx)
			c.Collector().CollectCommits(ctx)
		}
		b.clk.Advance(30 * time.Second)
	}
	ans, bin, err := b.runCharts(operator, "history", `{"measure":"group_commits","object":"billing","from":"-30m"}`)
	if err != nil {
		t.Fatal(err)
	}
	last, _ := ans["last"].(map[string]any)
	if ans["unit"] != "commits per 30 s" || last["value"] != 36.0 || len(bin.all()) != 1 || bin.all()[0].Unit != "commits/30 s" {
		t.Errorf("the commits of billing: %v %+v", ans, bin.all())
	}
}

// The ranking of the activity is a bar chart, one bar per object, at ten bars.
func TestActivityDepositsBars(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: wide\n    sim: wide\n")
	b.collect(4)
	ans, bin, err := b.runCharts(operator, "activity", `{"of":"topics","from":"-1m","limit":30}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(bin.all()) != 1 || ans["chart_id"] != bin.all()[0].ID {
		t.Fatalf("charts %d, id %v", len(bin.all()), ans["chart_id"])
	}
	c := bin.all()[0]
	rows := ans["items"].([]any)
	if c.Type != "bars" || c.Measure != "activity_topics" || c.Unit != "messages" || len(c.Items) != min(len(rows), maxChartBars) || len(c.Points) != 0 {
		t.Fatalf("descriptor: %+v (%d rows)", c, len(rows))
	}
	for i, it := range c.Items {
		row := rows[i].(map[string]any)
		if it.Label != row["name"] || it.Value != row["messages"].(float64) || it.Link != row["link"] {
			t.Errorf("bar %d: %+v, row %v", i, it, row)
		}
	}
	if len(rows) > maxChartBars && c.Total != len(rows) && c.Total != int(ans["matched"].(float64)) {
		t.Errorf("total %d, matched %v", c.Total, ans["matched"])
	}
}

// A list of topics in its default order (by size) deposits no chart: the person asked for a list, not for a
// ranking, and a chart at every call buries the answers. A threshold, which sorts on its measure, does not ask for
// one either. The order asked for does.
func TestListTopicsDepositsNothingInItsDefaultOrder(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for _, in := range []string{`{}`, `{"limit":5}`, `{"min_size":1}`} {
		if ans, bin, err := b.runCharts(operator, "list_topics", in); err != nil || ans["chart_id"] != nil || len(bin.all()) != 0 {
			t.Errorf("list_topics %s: %v, %v, %d charts", in, err, ans["chart_id"], len(bin.all()))
		}
	}
	if ans, bin, err := b.runCharts(operator, "list_topics", `{"sort":"size"}`); err != nil || len(bin.all()) != 1 || ans["chart_id"] != bin.all()[0].ID {
		t.Errorf("sort=size: %v, %d charts", err, len(bin.all()))
	}
}

// The bars of the brokers are drawn from the whole list, not from the part of it that the limit and the size of the
// answer keep.
func TestTheBarsOfTheBrokersComeFromTheWholeListNotFromTheCutOne(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	ans, bin, err := b.runCharts(operator, "list_brokers", `{"chart":"leaders","limit":1}`)
	if err != nil || len(bin.all()) != 1 {
		t.Fatalf("list_brokers: %v, %d charts", err, len(bin.all()))
	}
	listed, total := len(ans["brokers"].([]any)), int(ans["matched"].(float64))
	if listed != 1 || total < 2 {
		t.Fatalf("the list holds %d of %d brokers, want 1 of at least 2", listed, total)
	}
	if got := len(bin.all()[0].Items); got != min(total, maxChartBars) {
		t.Errorf("the chart has %d bars, want %d (every broker): drawn from the cut list", got, min(total, maxChartBars))
	}
}

func TestListsDepositBars(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	ans, bin, err := b.runCharts(operator, "list_topics", `{"sort":"size","limit":5}`)
	if err != nil {
		t.Fatal(err)
	}
	rows := ans["topics"].([]any)
	if len(bin.all()) != 1 || ans["chart_id"] != bin.all()[0].ID {
		t.Fatalf("list_topics: %d charts", len(bin.all()))
	}
	if c := bin.all()[0]; c.Type != "bars" || c.Measure != "topics_size" || c.Unit != "bytes" || len(c.Items) != len(rows) ||
		c.Items[0].Label != rows[0].(map[string]any)["name"] || c.Items[0].Value != rows[0].(map[string]any)["size_bytes"].(float64) {
		t.Errorf("list_topics: %+v", c)
	}
	// An order that has no bar (by name) deposits nothing.
	if ans, bin, _ := b.runCharts(operator, "list_topics", `{"sort":"name"}`); ans["chart_id"] != nil || len(bin.all()) != 0 {
		t.Errorf("sort by name: %v", ans["chart_id"])
	}
	// The brokers: a chart only when the question asks for a measure.
	if ans, bin, _ := b.runCharts(operator, "list_brokers", `{}`); ans["chart_id"] != nil || len(bin.all()) != 0 {
		t.Errorf("list_brokers without chart: %v", ans["chart_id"])
	}
	ans, bin, err = b.runCharts(operator, "list_brokers", `{"chart":"leaders"}`)
	if err != nil || len(bin.all()) != 1 || ans["chart_id"] != bin.all()[0].ID {
		t.Fatalf("list_brokers: %v, %d charts", err, len(bin.all()))
	}
	c := bin.all()[0]
	brokers := ans["brokers"].([]any)
	if c.Type != "bars" || c.Measure != "brokers_leaders" || c.Unit != "partitions" || len(c.Items) != min(len(brokers), maxChartBars) {
		t.Fatalf("list_brokers: %+v", c)
	}
	// The biggest first, whatever the order of the list.
	for i := 1; i < len(c.Items); i++ {
		if c.Items[i].Value > c.Items[i-1].Value {
			t.Errorf("bars not in order: %+v", c.Items)
		}
	}
	if _, _, err := b.runCharts(operator, "list_brokers", `{"chart":"cpu"}`); err == nil {
		t.Errorf("a measure that does not exist is accepted")
	}
}

// The states that make a poor drawing say so in the descriptor, with no value of their own.
func TestChartStates(t *testing.T) {
	pt := func(vs ...float64) []ChartPoint {
		var out []ChartPoint
		for i, v := range vs {
			out = append(out, ChartPoint{T: int64(i+1) * 300000, V: v})
		}
		return out
	}
	for _, c := range []struct {
		name  string
		chart Chart
		state string
	}{
		{"a curve", lineChart("group_lag", "g", "demo", "/l", 0, 1, 1, pt(1, 5, 2)), ""},
		{"one point", lineChart("group_lag", "g", "demo", "/l", 0, 1, 1, pt(7)), "single"},
		{"all zero", lineChart("group_lag", "g", "demo", "/l", 0, 1, 1, pt(0, 0, 0)), "zero"},
		{"bars all zero", barsChart("activity_topics", "messages", "demo", 0, 1, 1, []ChartItem{{Label: "a"}, {Label: "b"}}, 2), "zero"},
		{"bars", barsChart("activity_topics", "messages", "demo", 0, 1, 1, []ChartItem{{Label: "a", Value: 3}}, 1), ""},
	} {
		if c.chart.State != c.state {
			t.Errorf("%s: state %q, want %q", c.name, c.chart.State, c.state)
		}
	}
	// Not a number, not a value: dropped, never drawn.
	c := lineChart("group_lag", "g", "demo", "/l", 0, 1, 1, pt(1, math.NaN(), math.Inf(1), 3))
	if len(c.Points) != 2 || c.Points[0].V != 1 || c.Points[1].V != 3 {
		t.Errorf("non finite values kept: %+v", c.Points)
	}
	if _, err := json.Marshal(c); err != nil {
		t.Errorf("marshal: %v", err)
	}
	// Too many points: 120 at most, the first and the last kept.
	var many []float64
	for i := 0; i < 500; i++ {
		many = append(many, float64(i))
	}
	c = lineChart("group_lag", "g", "demo", "/l", 0, 1, 1, pt(many...))
	if len(c.Points) != maxChartPoints || c.Points[0].V != 0 || c.Points[len(c.Points)-1].V != 499 {
		t.Errorf("sampling: %d points, %v..%v", len(c.Points), c.Points[0], c.Points[len(c.Points)-1])
	}
	// A peak and a dip between two picked points stay in the curve, whatever the sampling: the card gives the
	// minimum and the maximum of the series, the ones the text says.
	for _, at := range [][2]int{{250, 251}, {1, 498}, {0, 499}, {3, 4}} {
		var wave []float64
		for i := 0; i < 500; i++ {
			wave = append(wave, float64(100+i%7))
		}
		wave[at[0]], wave[at[1]] = 241900, -5
		c = lineChart("group_lag", "g", "demo", "/l", 0, 1, 1, pt(wave...))
		lo, hi := c.Points[0].V, c.Points[0].V
		for i, p := range c.Points {
			lo, hi = min(lo, p.V), max(hi, p.V)
			if i > 0 && p.T <= c.Points[i-1].T {
				t.Errorf("peak at %v: the points are not in time order: %v", at, c.Points)
				break
			}
		}
		if len(c.Points) != maxChartPoints || hi != 241900 || lo != -5 {
			t.Errorf("peak at %v: %d points, min %v max %v", at, len(c.Points), lo, hi)
		}
	}
	// Ten bars at most, the total kept; a long label is bounded.
	var items []ChartItem
	for i := 0; i < 25; i++ {
		items = append(items, ChartItem{Label: strings.Repeat("n", 500), Value: float64(25 - i)})
	}
	bars := barsChart("activity_topics", "messages", "demo", 0, 1, 1, items, 25)
	if len(bars.Items) != maxChartBars || bars.Total != 25 || len([]rune(bars.Items[0].Label)) > maxChartLabel {
		t.Errorf("bars: %d items, total %d, label %d", len(bars.Items), bars.Total, len([]rune(bars.Items[0].Label)))
	}
}

// Nothing to draw, nothing deposited: an empty series, a cluster the person has no right to.
func TestNoChartWhenNothingToDraw(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: a, sim: small}\n  - {id: c, sim: small}\n")
	b.collect(140)
	ans, bin, err := b.runCharts(operator, "history", `{"cluster":"a","measure":"group_lag","object":"clickstream-agg","from":"-400h","to":"-399h"}`)
	if err != nil || ans["chart_id"] != nil || len(bin.all()) != 0 || ans["note"] == nil {
		t.Errorf("empty series: %v %v %v", err, ans["chart_id"], len(bin.all()))
	}
	// A rate needs two readings: one reading gives no curve.
	if ans, bin, _ := b.runCharts(operator, "history", `{"cluster":"a","measure":"topic_rate","object":"clickstream","from":"-1m"}`); len(bin.all()) != 0 && ans["chart_id"] == nil {
		t.Errorf("chart without id: %+v", bin.all())
	}
	// A person with no role on the cluster: the tool fails, there is nothing to draw.
	alice := auth.User{Name: "alice", Clusters: map[string]auth.Role{"a": auth.RoleOperator, "c": auth.RoleNone}}
	for _, c := range []struct{ tool, args string }{
		{"history", `{"cluster":"c","measure":"group_lag","object":"clickstream-agg","from":"-35m"}`},
		{"activity", `{"cluster":"c","of":"topics","from":"-35m"}`},
		{"list_topics", `{"cluster":"c"}`},
		{"list_brokers", `{"cluster":"c","chart":"leaders"}`},
	} {
		if _, bin, err := b.runCharts(alice, c.tool, c.args); err == nil || len(bin.all()) != 0 {
			t.Errorf("%s on c: %v, %d charts", c.tool, err, len(bin.all()))
		}
	}
	// A tool that deposited then failed (an answer too large, say) leaves no chart behind.
	b.cat.add(&Tool{Name: "deposits_then_fails", run: func(x *exec, a args) (any, error) {
		x.deposit(lineChart("group_lag", "g", "a", "/l", 0, 1, 1, []ChartPoint{{T: 1, V: 1}, {T: 2, V: 2}}))
		return nil, errors.New("boom")
	}})
	if _, bin, err := b.runCharts(operator, "deposits_then_fails", `{}`); err == nil || len(bin.all()) != 0 {
		t.Errorf("failed tool: %v, %d charts", err, len(bin.all()))
	}
}

// The deposits of one request are bounded, and their ids do not repeat.
func TestChartBinBounds(t *testing.T) {
	bin := &chartBin{}
	seen := map[string]bool{}
	pts := []ChartPoint{{T: 1, V: 1}, {T: 2, V: 2}}
	for i := 0; i < maxDeposited+5; i++ {
		id := bin.put(lineChart("group_lag", "g", "a", "/l", 0, 1, 1, pts))
		switch {
		case i < maxDeposited && (len(id) != 4 || seen[id]):
			t.Fatalf("deposit %d: id %q", i, id)
		case i >= maxDeposited && id != "":
			t.Fatalf("deposit %d over the bound: id %q", i, id)
		}
		seen[id] = true
	}
	// No receiver: nothing happens, the id is empty.
	var none *chartBin
	if id := none.put(lineChart("group_lag", "g", "a", "/l", 0, 1, 1, pts)); id != "" || len(none.all()) != 0 {
		t.Errorf("nil receiver: %q", id)
	}
}

// The answer of the chat carries the descriptors, whole and not streamed.
func TestChatAnswerCarriesCharts(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(140)
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		last := msgs[len(msgs)-1]
		if last["role"] == "tool" {
			m := chartID.FindStringSubmatch(last["content"].(string))
			if m == nil {
				return 200, say("no chart_id in " + last["content"].(string))
			}
			return 200, say("The lag grows.\n\n[[graphique:" + m[1] + "]]\n\nThat is all.")
		}
		return 200, callTool("c1", "history", `{"measure":"group_lag","object":"clickstream-agg","from":"-35m"}`)
	}
	srv := b.chatServer(fake.serve(t))
	body := `{"messages":[{"role":"user","content":"Le retard de clickstream-agg ?"}],"page":"/c/demo","tz":"UTC","lang":"en"`
	code, ans, raw := ask(t, srv, body+`}`)
	if code != 200 || len(ans.Charts) != 1 || ans.Charts[0].Type != "line" || !strings.Contains(ans.Reply, "[[graphique:"+ans.Charts[0].ID+"]]") {
		t.Fatalf("chat: %d %s", code, raw)
	}
	// The tool call is not changed by the chart: the model still reads the figures and the link.
	if len(ans.Steps) != 1 || !ans.Steps[0].OK || ans.Charts[0].Link == "" {
		t.Errorf("steps %+v, chart %+v", ans.Steps, ans.Charts[0])
	}

	// Streamed: the step carries the descriptor as soon as the tool has run, the last line the answer with it.
	evs := streamed(t, srv, body+`,"stream":true}`)
	var stepChart *Chart
	for _, e := range evs {
		if e.Type == "step" {
			stepChart = e.Chart
		}
	}
	done := evs[len(evs)-1]
	if stepChart == nil || done.Type != "done" || len(done.Answer.Charts) != 1 || done.Answer.Charts[0].ID != stepChart.ID || len(stepChart.Points) == 0 {
		t.Errorf("stream: step chart %+v, done %+v", stepChart, done)
	}
	// What the steps say of the call does not hold the values twice.
	if raw, _ := json.Marshal(done.Answer.Steps); strings.Contains(string(raw), `"points"`) {
		t.Errorf("steps hold the chart: %s", raw)
	}
}

// openapi.yaml says what the answer carries: every key of a descriptor is documented.
func TestOpenAPIDescribesCharts(t *testing.T) {
	var doc map[string]any
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	// down follows keys through the document; a missing one gives an empty map.
	down := func(v map[string]any, keys ...string) map[string]any {
		for _, k := range keys {
			next, _ := v[k].(map[string]any)
			v = next
		}
		return v
	}
	props := down(doc, "paths", "/api/v1/assistant/chat", "post", "responses", "200", "content", "application/json", "schema", "properties")
	if _, ok := props["charts_omitted"]; !ok {
		t.Errorf("charts_omitted is not documented")
	}
	documented := down(props, "charts", "items", "properties")
	if len(documented) == 0 {
		t.Fatalf("charts is not documented")
	}
	full := Chart{ID: "k7f2", Type: "line", Measure: "m", Object: "o", Cluster: "c", Unit: "u", State: "single", From: 1, To: 2, At: 3, Link: "/l", Total: 1,
		Points: []ChartPoint{{T: 1, V: 1}}, Items: []ChartItem{{Label: "a", Value: 1, Link: "/l"}}}
	raw, _ := json.Marshal(full)
	var keys map[string]any
	json.Unmarshal(raw, &keys)
	for k := range keys {
		if _, ok := documented[k]; !ok {
			t.Errorf("descriptor key %q is not in openapi.yaml", k)
		}
	}
}

// binOf is a bin that holds n charts, whose ids are those given.
func binOf(ids ...string) *chartBin {
	bin := &chartBin{}
	for _, id := range ids {
		bin.list = append(bin.list, lineChart("group_lag", "g", "demo", "/l", 0, 1, 1, []ChartPoint{{T: 1, V: 1}, {T: 2, V: 2}}))
		bin.list[len(bin.list)-1].ID = id
	}
	return bin
}

func chartIDs(cs []Chart) string {
	var ids []string
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	return strings.Join(ids, ",")
}

// The server keeps the markers of the charts it deposited in this request, alone on their line, three at most;
// every other one is taken out of the text, which keeps together.
func TestPlaceMarkers(t *testing.T) {
	for _, c := range []struct {
		name, reply string
		ids         []string
		text        string
		placed      string
		omitted     int
	}{
		{"placed", "Lag grows.\n\n[[graphique:aaaa]]\n\nDone.", []string{"aaaa"}, "Lag grows.\n\n[[graphique:aaaa]]\n\nDone.", "aaaa", 0},
		{"spaces around", "A\n  [[graphique:aaaa]]  \nB", []string{"aaaa"}, "A\n[[graphique:aaaa]]\nB", "aaaa", 0},
		{"unknown id", "A\n\n[[graphique:zzzz]]\n\nB", []string{"aaaa"}, "A\n\nB", "", 0},
		{"twice", "A\n[[graphique:aaaa]]\nB\n[[graphique:aaaa]]\nC", []string{"aaaa"}, "A\n[[graphique:aaaa]]\nB\nC", "aaaa", 0},
		{"inline", "Look [[graphique:aaaa]] here.", []string{"aaaa"}, "Look here.", "", 0},
		{"inline unknown", "x [[graphique:../../etc]] y [[graphique:]] z", nil, "x y z", "", 0},
		{"in a code block", "```\n[[graphique:aaaa]]\n```", []string{"aaaa"}, "```\n```", "", 0},
		{"not deposited here", "[[graphique:bbbb]]", []string{"aaaa"}, "", "", 0},
		{"four of four", "[[graphique:aaaa]]\n[[graphique:bbbb]]\n[[graphique:cccc]]\n[[graphique:dddd]]\ntext", []string{"aaaa", "bbbb", "cccc", "dddd"}, "[[graphique:aaaa]]\n[[graphique:bbbb]]\n[[graphique:cccc]]\ntext", "aaaa,bbbb,cccc", 1},
		{"deposited, not placed", "No chart here.", []string{"aaaa"}, "No chart here.", "", 0},
		{"another case", "[[Graphique:AAAA]]", []string{"aaaa"}, "[[graphique:aaaa]]", "aaaa", 0},
		// The forms near the marker: written back right when the chart is one of the request, taken out if not.
		{"keyword in English", "A\n[[chart:aaaa]]\nB", []string{"aaaa"}, "A\n[[graphique:aaaa]]\nB", "aaaa", 0},
		{"one closing bracket", "A\n[[graphique:aaaa]\nB", []string{"aaaa"}, "A\n[[graphique:aaaa]]\nB", "aaaa", 0},
		{"no closing bracket at the end of the line", "A\n[[chart:aaaa\nB", []string{"aaaa"}, "A\n[[graphique:aaaa]]\nB", "aaaa", 0},
		{"unknown, in English", "A\n\n[[chart:zzzz]]\n\nB", []string{"aaaa"}, "A\n\nB", "", 0},
		{"unknown, one bracket", "A\n\n[[graphique:zzzz]\n\nB", []string{"aaaa"}, "A\n\nB", "", 0},
		{"a long id", "A\n\n[[graphique:payments-settle]]\n\nB\n[[graphique:abcdefghijklmnop]]\nC", []string{"aaaa"}, "A\n\nB\nC", "", 0},
		{"an id of one character", "A\n[[chart:a]]\nB", []string{"aaaa"}, "A\nB", "", 0},
		{"inline, English, not closed", "Look [[chart:aaaa here, and [[graphique:aaaa] there; [[chart:aaaa]] too.", []string{"aaaa"}, "Look here, and there; too.", "", 0},
	} {
		text, placed, omitted := binOf(c.ids...).place(c.reply)
		if text != c.text || chartIDs(placed) != c.placed || omitted != c.omitted {
			t.Errorf("%s: %q, placed %q, omitted %d; want %q, %q, %d", c.name, text, chartIDs(placed), omitted, c.text, c.placed, c.omitted)
		}
	}
	// A request that deposited nothing (the bin is nil outside the panel) keeps no marker.
	var none *chartBin
	if text, placed, _ := none.place("A\n[[graphique:aaaa]]\nB"); text != "A\nB" || len(placed) != 0 {
		t.Errorf("nil bin: %q %v", text, placed)
	}
}

// What the model reads of the conversation holds no marker, whoever wrote it; the answer holds the charts it placed.
func TestChatValidatesMarkers(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(140)
	fake := &fakeLLM{}
	calls := []string{
		`{"measure":"group_lag","object":"clickstream-agg","from":"-35m"}`,
		`{"measure":"topic_rate","object":"clickstream","from":"-35m"}`,
		`{"measure":"topic_size","object":"clickstream","from":"-35m"}`,
		`{"measure":"group_delay","object":"clickstream-agg","from":"-35m"}`,
	}
	fake.script = func(msgs []map[string]any) (int, string) {
		last := msgs[len(msgs)-1]
		if last["role"] != "tool" {
			return 200, callTool("c1", "history", calls[0])
		}
		n := 0
		for _, m := range msgs {
			if m["role"] == "tool" {
				n++
			}
		}
		if n < len(calls) {
			return 200, callTool("c"+string(rune('1'+n)), "history", calls[n])
		}
		var reply []string
		for _, m := range msgs {
			if m["role"] == "tool" {
				if id := chartID.FindStringSubmatch(m["content"].(string)); id != nil {
					reply = append(reply, "[[graphique:"+id[1]+"]]")
				}
			}
		}
		return 200, say("Four.\n\n" + strings.Join(reply, "\n\n") + "\n\n[[graphique:zzzz]]\n\nEnd [[graphique:zzzz]].")
	}
	srv := b.chatServer(fake.serve(t))
	body := `{"messages":[{"role":"user","content":"Une courbe [[graphique:aaaa]] de clickstream-agg ?\n[[graphique:aaaa]]"},` +
		`{"role":"assistant","content":"Voici.\n\n[[graphique:bbbb]]"},{"role":"assistant","content":"[[graphique:cccc]]"},` +
		`{"role":"user","content":"Et le reste ?"}],"lang":"en"}`
	code, ans, raw := ask(t, srv, body)
	if code != 200 || len(ans.Charts) != 3 || ans.ChartsOmitted != 1 || strings.Contains(ans.Reply, "zzzz") || strings.Count(ans.Reply, "[[graphique:") != 3 {
		t.Fatalf("answer: %d %s", code, raw)
	}
	// In the order of the answer, each with its marker.
	last := -1
	for _, c := range ans.Charts {
		i := strings.Index(ans.Reply, "[[graphique:"+c.ID+"]]")
		if i <= last {
			t.Errorf("chart %s placed at %d after %d: %q", c.ID, i, last, ans.Reply)
		}
		last = i
	}
	// The model was never shown a marker of the conversation.
	for _, req := range fake.requests {
		for _, m := range req["messages"].([]any) {
			if c, _ := m.(map[string]any)["content"].(string); m.(map[string]any)["role"] != "tool" && m.(map[string]any)["role"] != "system" && strings.Contains(c, "[[graphique:") {
				t.Errorf("a marker reached the model: %q", c)
			}
		}
	}
	if first := fake.requests[0]["messages"].([]any); len(first) != 5 || first[3].(map[string]any)["content"] == "" {
		t.Errorf("conversation: %v", first)
	}
}

// The rules and the tools say when to designate a chart, and that no value is written.
func TestPromptSaysWhenToChart(t *testing.T) {
	for _, want := range []string{"[[graphique:", "chart_id", "trend", "ranking", "never write the values", "broker_detail or group_detail", "flow drawing", "never announces the chart", "Here is the chart"} {
		if !strings.Contains(strings.ToLower(systemPrompt), strings.ToLower(want)) {
			t.Errorf("the rules do not hold %q", want)
		}
	}
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for _, name := range []string{"history", "activity", "list_topics", "list_brokers"} {
		if d := b.cat.by[name].Description; !strings.Contains(d, "chart_id") || !strings.Contains(d, "[[graphique:") {
			t.Errorf("%s does not say how to place its chart: %s", name, d)
		}
	}
}

// Outside the panel there is no chart: the comments on the alerts lose a marker the model writes, the
// MCP server gives no chart_id.
func TestNoChartsOutsideThePanel(t *testing.T) {
	b := demoProblems(t)
	alert := b.stoppedGroupAlert()
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		return 200, say("[reporting-batch](/c/prod/g/reporting-batch) is stopped.\n\n[[graphique:abcd]]\n\nNothing reads it [[graphique:abcd]].")
	}
	cm := b.cat.AlertCommenter(config.Assistant{URL: fake.serve(t).URL + "/v1", Model: "fake-model", Label: "Fake", APIKey: "k", Language: "en"}, b.clk.Now, nil)
	c, err := cm.Comment(context.Background(), alert)
	if err != nil || strings.Contains(c.Text, "graphique") || !strings.Contains(c.Text, "is stopped.") || !strings.Contains(c.Text, "Nothing reads it") {
		t.Errorf("comment: %v %q", err, c.Text)
	}

	m := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	m.collect(140)
	srv := m.mcpServer(true)
	_, body := post(t, srv, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"history","arguments":{"measure":"group_lag","object":"clickstream-agg","from":"-35m"}}}`,
		map[string]string{"MCP-Protocol-Version": "2025-06-18"})
	if call := decode(t, body); call.Result.IsError || len(call.Result.Content) != 1 || !strings.Contains(call.Result.Content[0].Text, `"points"`) || strings.Contains(call.Result.Content[0].Text, "chart_id") {
		t.Errorf("mcp history: %s", body)
	}
}

// ser is a series of a compared curve whose values are those given, one every five minutes.
func ser(label string, vs ...float64) ChartSeries {
	s := ChartSeries{Label: label, Cluster: "demo", Object: "clickstream", Measure: "topic_rate", Link: "/c/demo/t/clickstream"}
	for i, v := range vs {
		s.Points = append(s.Points, ChartPoint{T: int64(i+1) * 300000, V: v})
	}
	return s
}

// A compared curve keeps each series as a curve is kept, tells its state, and brings up what the series share.
func TestSeriesChart(t *testing.T) {
	var many []float64
	for i := 0; i < 500; i++ {
		many = append(many, float64(i))
	}
	c := seriesChart("messages/s", 1, 9, 10, []ChartSeries{
		ser("", 1, 5, 2), ser("a", 7), ser("b", 0, 0, 0), ser("c", many...)})
	if c.Type != "line" || c.Unit != "messages/s" || c.From != 1 || c.To != 9 || c.At != 10 || len(c.Points) != 0 || len(c.Series) != 4 {
		t.Fatalf("descriptor: %+v", c)
	}
	for i, want := range []string{"", "single", "zero", ""} {
		if c.Series[i].State != want {
			t.Errorf("series %d: state %q, want %q", i, c.Series[i].State, want)
		}
	}
	if got := len(c.Series[3].Points); got != maxChartPoints || c.Series[3].Points[0].V != 0 || c.Series[3].Points[got-1].V != 499 {
		t.Errorf("a series is bounded as a curve is: %d points", got)
	}
	if c.State != "" || c.Measure != "topic_rate" || c.Object != "clickstream" || c.Cluster != "demo" || c.Link != "/c/demo/t/clickstream" {
		t.Errorf("what the series share: %+v", c)
	}
	// Not a number, not a value: dropped from a series too.
	nan := seriesChart("messages", 0, 1, 1, []ChartSeries{ser("a", 1, math.NaN(), 3), ser("b", 2)})
	if len(nan.Series[0].Points) != 2 {
		t.Errorf("non finite values kept: %+v", nan.Series[0].Points)
	}
	// A series with nothing is missing, and the others stay.
	miss := seriesChart("messages", 0, 1, 1, []ChartSeries{ser("a", 1, 2), ser("b")})
	if miss.Series[1].State != "missing" || miss.Series[0].State != "" || miss.State != "" {
		t.Errorf("missing: %+v", miss)
	}
	// What differs is not carried up: two objects, two clusters, two links.
	other := ser("b", 1, 2)
	other.Cluster, other.Object, other.Measure, other.Link = "dr", "orders", "group_read", "/c/dr/t/orders"
	diff := seriesChart("messages/s", 0, 1, 1, []ChartSeries{ser("a", 1, 2), other})
	if diff.Measure != "" || diff.Object != "" || diff.Cluster != "" || diff.Link != "" {
		t.Errorf("what differs is carried up: %+v", diff)
	}
	// Every series that holds something is at zero: the chart is.
	if z := seriesChart("messages", 0, 1, 1, []ChartSeries{ser("a", 0, 0), ser("b"), ser("c", 0)}); z.State != "zero" {
		t.Errorf("all zero: %q", z.State)
	}
}

// A curve with points only is the curve of the v24, and a compared curve has no points of its own: both round
// trip through the JSON the conversations store.
func TestSeriesDescriptorJSON(t *testing.T) {
	old := `{"id":"k7f2","type":"line","measure":"group_lag","object":"g","cluster":"demo","unit":"messages","at":3,"points":[{"t":1,"v":1},{"t":2,"v":2}]}`
	var c Chart
	if err := json.Unmarshal([]byte(old), &c); err != nil || len(c.Points) != 2 || len(c.Series) != 0 || !c.drawable() {
		t.Fatalf("a stored curve: %v %+v", err, c)
	}
	if raw, _ := json.Marshal(c); strings.Contains(string(raw), `"series"`) {
		t.Errorf("a simple curve gets a series key: %s", raw)
	}
	cmp := seriesChart("messages", 0, 1, 1, []ChartSeries{ser("a", 1, 2), ser("b", 3, 4)})
	cmp.Series[1].ShiftMS = 3600000
	gap := 40.0
	cmp.Series[1].GapPct = &gap
	raw, _ := json.Marshal(cmp)
	if !strings.Contains(string(raw), `"series":[`) {
		t.Errorf("compared curve: %s", raw)
	}
	var back Chart
	if err := json.Unmarshal(raw, &back); err != nil || len(back.Series) != 2 || back.Series[1].ShiftMS != 3600000 || back.Series[1].GapPct == nil || *back.Series[1].GapPct != 40 || back.Series[0].GapPct != nil || len(back.Points) != 0 {
		t.Errorf("round trip: %v %+v", err, back)
	}
	var keys struct {
		Series []map[string]any `json:"series"`
	}
	json.Unmarshal(raw, &keys)
	if _, ok := keys.Series[0]["gap_pct"]; ok {
		t.Errorf("a series without a gap says one: %v", keys.Series[0])
	}
	// A gap of zero is a gap: it is said.
	zero := 0.0
	cmp.Series[1].GapPct = &zero
	if raw, _ := json.Marshal(cmp); !strings.Contains(string(raw), `"gap_pct":0`) {
		t.Errorf("gap of zero not said: %s", raw)
	}
}

// A compared curve with nothing in any series is not deposited, one with two to four series is, and it counts
// for one descriptor in the bound of a request, not for one per series.
func TestSeriesChartDeposit(t *testing.T) {
	bin := &chartBin{}
	two := func(s ...ChartSeries) Chart { return seriesChart("messages/s", 0, 1, 1, s) }
	if id := bin.put(two(ser("a"), ser("b"))); id != "" || len(bin.all()) != 0 {
		t.Errorf("every series empty: %q deposited", id)
	}
	if id := bin.put(two(ser("a"), ser("b", 1, 2))); len(id) != 4 || len(bin.all()) != 1 {
		t.Errorf("one series with points: %q", id)
	}
	// From two to four series only.
	one := seriesChart("messages/s", 0, 1, 1, []ChartSeries{ser("a", 1, 2)})
	five := seriesChart("messages/s", 0, 1, 1, []ChartSeries{ser("a", 1), ser("b", 1), ser("c", 1), ser("d", 1), ser("e", 1)})
	if bin.put(one) != "" || bin.put(five) != "" || len(bin.all()) != 1 {
		t.Errorf("a curve of one or five series is deposited: %d", len(bin.all()))
	}
	// Twelve descriptors, whatever the series they hold.
	bin = &chartBin{}
	for i := 0; i < maxDeposited; i++ {
		if id := bin.put(two(ser("a", 1, 2), ser("b", 1, 2))); id == "" {
			t.Fatalf("deposit %d refused: %d series charts are bounded as one descriptor each", i, i)
		}
	}
	if id := bin.put(two(ser("a", 1, 2), ser("b", 1, 2))); id != "" || len(bin.all()) != maxDeposited {
		t.Errorf("over the bound: %q, %d", id, len(bin.all()))
	}
	// And a request keeps placing three at most, as before: a compared curve is one of them.
	bin = binOf("aaaa", "bbbb")
	cmp := two(ser("a", 1, 2), ser("b", 1, 2))
	cmp.ID = "cccc"
	bin.list = append(bin.list, cmp)
	if _, placed, omitted := bin.place("[[graphique:aaaa]]\n[[graphique:bbbb]]\n[[graphique:cccc]]"); len(placed) != 3 || omitted != 0 || len(placed[2].Series) != 2 {
		t.Errorf("place: %d placed, %d omitted", len(placed), omitted)
	}
}

// openapi.yaml says what a compared curve carries: every key of a series is documented.
func TestOpenAPIDescribesSeries(t *testing.T) {
	var doc map[string]any
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	down := func(v map[string]any, keys ...string) map[string]any {
		for _, k := range keys {
			next, _ := v[k].(map[string]any)
			v = next
		}
		return v
	}
	documented := down(doc, "paths", "/api/v1/assistant/chat", "post", "responses", "200", "content", "application/json", "schema", "properties", "charts", "items", "properties", "series", "items", "properties")
	if len(documented) == 0 {
		t.Fatalf("series is not documented")
	}
	gap := 1.0
	full := ChartSeries{Label: "l", Cluster: "c", Object: "o", Topic: "t", Measure: "m", ShiftMS: 1, State: "single", Link: "/l", GapPct: &gap, Points: []ChartPoint{{T: 1, V: 1}}}
	raw, _ := json.Marshal(full)
	var keys map[string]any
	json.Unmarshal(raw, &keys)
	for k := range keys {
		if _, ok := documented[k]; !ok {
			t.Errorf("series key %q is not in openapi.yaml", k)
		}
	}
}

// runFakeFlow calls a tool on canned bodies, with a receiver of charts (bin nil: the MCP path).
func runFakeFlow(t *testing.T, bodies map[string]any, bin *chartBin, tool, args string) map[string]any {
	t.Helper()
	out, err := New(&fakeAPI{bodies: bodies}).Run(context.Background(), Env{Now: t0, charts: bin}, tool, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func groupReadings(lags ...int) map[string]any {
	var rs []any
	for i, l := range lags {
		rs = append(rs, map[string]any{"topic": fmt.Sprintf("t%d", i), "lag": l})
	}
	return map[string]any{"/clusters/c/groups/g": map[string]any{"at": t0.UnixMilli(), "readings": rs}}
}

// The lag of a group by topic is a flow: the 5 topics most behind are the bands, the others and the total
// are worked out on every topic read.
func TestGroupDetailDepositsAFlow(t *testing.T) {
	bin := &chartBin{}
	m := runFakeFlow(t, groupReadings(10, 700, 30, 500, 20, 900, 40), bin, "group_detail", `{"cluster":"c","group":"g"}`)
	if len(bin.all()) != 1 || m["chart_id"] != bin.all()[0].ID {
		t.Fatalf("charts %d, id %v", len(bin.all()), m["chart_id"])
	}
	c := bin.all()[0]
	if c.Type != "flow" || c.Measure != "lag_by_topic" || c.Unit != "messages" || c.Object != "g" || c.Cluster != "c" || c.Others != 2 || c.Total != 2200 || len(c.Items) != 5 {
		t.Fatalf("descriptor: %+v", c)
	}
	want := []string{"t5", "t1", "t3", "t6", "t2"}
	for i, it := range c.Items {
		if it.Label != want[i] || !strings.HasSuffix(it.Link, "/t/"+want[i]) {
			t.Errorf("band %d: %+v, want %s", i, it, want[i])
		}
	}
	if c.Items[0].Value != 900 || c.Items[0].Link == "" {
		t.Errorf("first band: %+v", c.Items[0])
	}
	// More than 20 topics: the others and the total still count them all.
	lags := make([]int, 25)
	for i := range lags {
		lags[i] = 10
	}
	bin = &chartBin{}
	runFakeFlow(t, groupReadings(lags...), bin, "group_detail", `{"cluster":"c","group":"g"}`)
	if c := bin.all()[0]; c.Others != 20 || c.Total != 250 {
		t.Errorf("25 topics: others %d, total %d", c.Others, c.Total)
	}
}

// One topic, or no lag, is not worth a flow; without a receiver (MCP) nothing is deposited.
func TestGroupDetailDepositsNoFlowWhenThereIsNothingToSplit(t *testing.T) {
	for name, lags := range map[string][]int{"one topic": {900}, "no lag": {0, 0, 0}} {
		bin := &chartBin{}
		m := runFakeFlow(t, groupReadings(lags...), bin, "group_detail", `{"cluster":"c","group":"g"}`)
		if len(bin.all()) != 0 || m["chart_id"] != nil {
			t.Errorf("%s: %d charts, id %v", name, len(bin.all()), m["chart_id"])
		}
	}
	if m := runFakeFlow(t, groupReadings(5, 6), nil, "group_detail", `{"cluster":"c","group":"g"}`); m["chart_id"] != nil {
		t.Errorf("no receiver: %v", m["chart_id"])
	}
}

// A marker of a flow is kept like the one of a curve.
func TestPlaceKeepsAMarkerToAFlow(t *testing.T) {
	bin := &chartBin{}
	id := bin.put(flowChart("lag_by_topic", "g", "c", 1, []ChartItem{{Label: "a", Value: 3}, {Label: "b", Value: 1}}, 0, 4))
	if id == "" {
		t.Fatal("flow not deposited")
	}
	text, placed, _ := bin.place("Mostly a.\n\n[[graphique:" + id + "]]\n\nDone.")
	if len(placed) != 1 || placed[0].Type != "flow" || !strings.Contains(text, "[[graphique:"+id+"]]") {
		t.Errorf("text %q, placed %+v", text, placed)
	}
}

// A band without a value is left out of a flow, and a single band that has one does not make a flow.
func TestFlowLeavesOutBandsWithoutValue(t *testing.T) {
	c := flowChart("lag_by_topic", "g", "c", 1, []ChartItem{{Label: "a", Value: 3}, {Label: "b", Value: 1}, {Label: "z", Value: 0}}, 0, 4)
	if len(c.Items) != 2 || c.Items[0].Label != "a" || c.Items[1].Label != "b" || c.Total != 4 {
		t.Errorf("flow %+v", c)
	}
	bin := &chartBin{}
	if id := bin.put(flowChart("lag_by_topic", "g", "c", 1, []ChartItem{{Label: "a", Value: 3}, {Label: "z", Value: 0}}, 0, 3)); id != "" {
		t.Errorf("a flow of one band was deposited: %q", id)
	}
}

func brokerLeaders(topics ...string) map[string]any {
	var items []any
	for _, t := range topics {
		items = append(items, map[string]any{"topic": t, "partition": len(items), "role": "leader"})
	}
	items = append(items, map[string]any{"topic": "followed", "partition": 0, "role": "follower"})
	return map[string]any{
		"/clusters/c/brokers/1": map[string]any{"id": 1, "at": t0.UnixMilli(), "items": items},
		"/clusters/c/issues":    map[string]any{"items": []any{}},
	}
}

// broker_detail gives the leaders by topic in its JSON, with no receiver of charts (the MCP path), and
// with one it deposits the flow.
func TestBrokerDetailLeadersByTopic(t *testing.T) {
	// a:3 b:2 c:2 d:1 e:1 f:1 g:1 (a follower replica is not a leader): 11 leaders, 7 topics.
	topics := []string{"a", "a", "a", "b", "b", "c", "c", "d", "e", "f", "g"}
	m := runFakeFlow(t, brokerLeaders(topics...), nil, "broker_detail", `{"cluster":"c","broker":1}`)
	l, _ := m["leaders_by_topic"].(map[string]any)
	top, _ := l["topics"].([]any)
	if len(top) != 5 || l["others"] != 2.0 || l["total"] != 11.0 || m["chart_id"] != nil {
		t.Fatalf("no receiver: %v, chart_id %v", l, m["chart_id"])
	}
	var names []string
	for _, e := range top {
		names = append(names, e.(map[string]any)["topic"].(string))
	}
	if strings.Join(names, ",") != "a,b,c,d,e" || top[0].(map[string]any)["leaders"] != 3.0 || top[0].(map[string]any)["link"] == "" {
		t.Errorf("top: %v", top)
	}
	bin := &chartBin{}
	m = runFakeFlow(t, brokerLeaders(topics...), bin, "broker_detail", `{"cluster":"c","broker":1}`)
	if len(bin.all()) != 1 || m["chart_id"] != bin.all()[0].ID {
		t.Fatalf("charts %d, id %v", len(bin.all()), m["chart_id"])
	}
	c := bin.all()[0]
	if c.Type != "flow" || c.Measure != "leaders_by_topic" || c.Unit != "leaders" || c.Object != "1" || c.Others != 2 || c.Total != 11 || len(c.Items) != 5 || c.Items[0].Link == "" {
		t.Errorf("descriptor: %+v", c)
	}
	// One topic, or no leader: nothing to split.
	for name, ts := range map[string][]string{"one topic": {"a", "a"}, "no leader": nil} {
		bin = &chartBin{}
		m = runFakeFlow(t, brokerLeaders(ts...), bin, "broker_detail", `{"cluster":"c","broker":1}`)
		if len(bin.all()) != 0 || m["chart_id"] != nil {
			t.Errorf("%s: %d charts", name, len(bin.all()))
		}
	}
}

// A curve of history carries the block that pins it only when it translates as is.
func TestPinOf(t *testing.T) {
	const h = int64(3600e3)
	win := func(d int64) (int64, int64) { return 1e12 - d, 1e12 }
	for _, c := range []struct {
		name, measure, object string
		span                  int64
		toGiven, topicGiven   bool
		window                string // empty: no pin
	}{
		{"24h lag", "group_lag", "g", 24 * h, false, false, "24h"},
		{"1h within 10 %", "topic_size", "t", h + h/20, false, false, "1h"},
		// Adapted in 0.56 (windows 6h and 72h asked at the human pass): the default 6h of a curve now pins as is.
		{"default 6h", "group_lag", "g", 6 * h, false, false, "6h"},
		{"72h", "topic_rate", "t", 72 * h, false, false, "72h"},
		{"to given", "group_lag", "g", 24 * h, true, false, ""},
		{"group_topic_lag", "group_topic_lag", "g", 24 * h, false, false, ""},
		{"group_read with a topic", "group_read", "g", 24 * h, false, true, ""},
		{"group_read of a single topic", "group_read", "g", 24 * h, false, false, "24h"},
		{"broker_disk 7d", "broker_disk", "1", 7 * 24 * h, false, false, "7d"},
		{"15d", "topic_rate", "t", 15 * 24 * h, false, false, "15d"},
	} {
		t.Run(c.name, func(t *testing.T) {
			from, to := win(c.span)
			got := pinOf(c.measure, c.object, "demo", from, to, !c.toGiven, !c.topicGiven)
			if c.window == "" {
				if got != nil {
					t.Fatalf("want no pin, got %+v", got)
				}
				return
			}
			if got == nil {
				t.Fatal("no pin")
			}
			obj := map[string]string{"g": "group", "t": "topic", "1": "broker"}[c.object]
			want := dashboard.Block{Form: "line", Clusters: []string{"demo"}, Object: obj,
				Select: dashboard.Selection{Mode: "names", Names: []string{c.object}}, Measure: c.measure, Reduce: "each", Window: c.window}
			if !reflect.DeepEqual(*got, want) {
				t.Errorf("got %+v, want %+v", *got, want)
			}
		})
	}
}
