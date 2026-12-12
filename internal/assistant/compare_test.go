package assistant

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// compareBench is two simulated clusters read for 150 minutes: enough for a window shifted by an hour.
func compareBench(t *testing.T) *bench {
	b := newBench(t, "clusters:\n  - {id: a, sim: small}\n  - {id: c, sim: small}\n")
	b.collect(600)
	return b
}

// seriesOf reads the series of the answer of compare, as the model reads them.
func seriesOf(t *testing.T, ans map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, s := range ans["series"].([]any) {
		out = append(out, s.(map[string]any))
	}
	return out
}

// Two periods of one measure: the second series is read further back and brought onto the window, the gap is
// worked out by the server, and the model is given a summary and an id, never the points.
func TestCompareTwoPeriods(t *testing.T) {
	b := compareBench(t)
	ans, bin, err := b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"topic_rate","object":"clickstream"},
		{"cluster":"a","measure":"topic_rate","object":"clickstream","shift":"1h"}],"from":"-30m"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(bin.all()) != 1 || ans["chart_id"] != bin.all()[0].ID {
		t.Fatalf("charts %d, id %v", len(bin.all()), ans["chart_id"])
	}
	c := bin.all()[0]
	if c.Type != "line" || c.Unit != "messages/s" || len(c.Points) != 0 || len(c.Series) != 2 || c.Cluster != "a" || c.Object != "clickstream" || c.Measure != "topic_rate" {
		t.Fatalf("descriptor: %+v", c)
	}
	ref, old := c.Series[0], c.Series[1]
	if ref.ShiftMS != 0 || old.ShiftMS != 3600000 || ref.Label != "" || old.Label != "" || ref.Cluster != "a" || ref.Link == "" || ref.Link != old.Link {
		t.Errorf("series: %+v %+v", ref, old)
	}
	if len(ref.Points) < 3 || len(old.Points) < 3 {
		t.Fatalf("points: %d and %d", len(ref.Points), len(old.Points))
	}
	// Both are on the window of the chart: the series read an hour back has its instants brought forward.
	for _, s := range c.Series {
		for i, p := range s.Points {
			if p.T < c.From || p.T > c.To || (i > 0 && p.T <= s.Points[i-1].T) {
				t.Fatalf("a point out of the window or of the order: %v (%d..%d)", p, c.From, c.To)
			}
		}
	}
	// The gap is the server's: the first series over the one read back, at their last points, in whole percent.
	want := math.Round((ref.Points[len(ref.Points)-1].V - old.Points[len(old.Points)-1].V) / old.Points[len(old.Points)-1].V * 100)
	if old.Points[len(old.Points)-1].V == 0 {
		if old.GapPct != nil {
			t.Errorf("a gap against zero: %v", *old.GapPct)
		}
	} else if ref.GapPct != nil || old.GapPct == nil || *old.GapPct != want {
		t.Errorf("gap %v, want %v (and none on the reference)", old.GapPct, want)
	}
	// What the model reads is a summary: no points, the window, and each series' figures.
	raw, _ := json.Marshal(ans)
	if strings.Contains(string(raw), `"points"`) || ans["unit"] != "messages/s" {
		t.Errorf("answer: %s", raw)
	}
	ss := seriesOf(t, ans)
	if len(ss) != 2 || ss[0]["last"] == nil || ss[0]["min"] == nil || ss[0]["max"] == nil || ss[0]["avg"] == nil || ss[1]["shift"] != "1h" || ss[0]["shift"] != nil {
		t.Errorf("series: %v", ss)
	}
	if old.GapPct != nil && ss[1]["gap_pct"] != *old.GapPct {
		t.Errorf("the model is told another gap than the chart: %v / %v", ss[1]["gap_pct"], *old.GapPct)
	}
	// Outside the panel nothing is deposited, and the answer still holds the figures.
	out := b.run("compare", `{"series":[{"cluster":"a","measure":"topic_rate","object":"clickstream"},{"cluster":"a","measure":"topic_rate","object":"clickstream","shift":"1h"}],"from":"-30m"}`)
	if out["chart_id"] != nil || len(seriesOf(t, out)) != 2 {
		t.Errorf("without a receiver: %v", out)
	}
}

// A series read further back whose history stops before the end of the window (the collection was cut) is not at the
// same hour as the first one at its last point: the gap would compare 12 h with 10 h. The curve is still drawn, there
// is no gap, and the answer says why.
func TestCompareNoGapBetweenTwoLastPointsThatAreNotTheSameMoment(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: a, sim: small}\n")
	b.collect(300)                  // 75 minutes of history, then the collection is cut
	b.clk.Advance(40 * time.Minute) // for 40 minutes
	b.collect(160)                  // and goes on for the last 40
	ans, bin, err := b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"topic_rate","object":"clickstream"},
		{"cluster":"a","measure":"topic_rate","object":"clickstream","shift":"1h"}],"from":"-40m"}`)
	if err != nil {
		t.Fatal(err)
	}
	c := bin.all()[0]
	ref, old := c.Series[0], c.Series[1]
	if len(ref.Points) < 3 || len(old.Points) < 3 {
		t.Fatalf("points: %d and %d", len(ref.Points), len(old.Points))
	}
	if lag := ref.Points[len(ref.Points)-1].T - old.Points[len(old.Points)-1].T; lag < 15*60*1000 {
		t.Fatalf("the bench is wrong: the last points are %d ms apart", lag)
	}
	if old.GapPct != nil || ref.GapPct != nil {
		t.Errorf("a gap between two moments that are not the same: %v %v", ref.GapPct, old.GapPct)
	}
	ss := seriesOf(t, ans)
	if _, ok := ss[1]["gap_pct"]; ok {
		t.Errorf("the model is told a gap: %v", ss[1]["gap_pct"])
	}
	if _, ok := ans["gap_pct"]; ok {
		t.Errorf("the answer explains a gap that no series has: %v", ans["gap_pct"])
	}
	if note, _ := ss[1]["gap_note"].(string); !strings.Contains(note, "same moment") || !strings.Contains(note, "stops earlier") {
		t.Errorf("the model is not told why there is no gap: %v", ss[1])
	}
}

// Objects and clusters tell the series apart by their label, and there is no gap, which is for periods.
func TestCompareObjectsAndClusters(t *testing.T) {
	b := compareBench(t)
	_, bin, err := b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"group_lag","object":"clickstream-agg"},
		{"cluster":"a","measure":"group_lag","object":"reporting-batch"}],"from":"-30m"}`)
	if err != nil || len(bin.all()) != 1 {
		t.Fatalf("groups: %v, %d charts", err, len(bin.all()))
	}
	c := bin.all()[0]
	if c.Unit != "messages" || c.Series[0].Label != "clickstream-agg" || c.Series[1].Label != "reporting-batch" || c.Object != "" || c.Cluster != "a" || c.Link != "" ||
		c.Series[0].Link == c.Series[1].Link || c.Series[0].GapPct != nil || c.Series[1].GapPct != nil {
		t.Errorf("two groups: %+v", c)
	}
	_, bin, err = b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"topic_rate","object":"clickstream"},
		{"cluster":"c","measure":"topic_rate","object":"clickstream"}],"from":"-30m"}`)
	if err != nil || len(bin.all()) != 1 {
		t.Fatalf("clusters: %v, %d charts", err, len(bin.all()))
	}
	c = bin.all()[0]
	if c.Series[0].Label != "a" || c.Series[1].Label != "c" || c.Cluster != "" || c.Object != "clickstream" || c.Series[0].GapPct != nil || c.Series[1].GapPct != nil {
		t.Errorf("two clusters: %+v", c)
	}
	// A group on a topic: the topic is the one the group reads when left out, and it is said.
	_, bin, err = b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"group_read","object":"clickstream-agg"},
		{"cluster":"a","measure":"topic_rate","object":"clickstream"}],"from":"-30m"}`)
	if err != nil || len(bin.all()) != 1 || bin.all()[0].Series[0].Topic != "clickstream" || bin.all()[0].Series[0].Label == "" {
		t.Errorf("a measure of a group on a topic: %v %+v", err, bin.all())
	}
}

// Up to four series, from the periods and the objects at once; the gap is the one of a series read back on the
// object of the first.
func TestCompareFourSeriesAndTheGapOnlyOfAPeriod(t *testing.T) {
	b := compareBench(t)
	_, bin, err := b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"group_lag","object":"clickstream-agg"},
		{"cluster":"a","measure":"group_lag","object":"clickstream-agg","shift":"1h"},
		{"cluster":"a","measure":"group_lag","object":"reporting-batch"},
		{"cluster":"a","measure":"group_lag","object":"reporting-batch","shift":"1h"}],"from":"-30m"}`)
	if err != nil || len(bin.all()) != 1 || len(bin.all()[0].Series) != 4 {
		t.Fatalf("four series: %v, %+v", err, bin.all())
	}
	s := bin.all()[0].Series
	if s[0].GapPct != nil || s[2].GapPct != nil || s[3].GapPct != nil {
		t.Errorf("a gap on a series that is not the period of the first: %+v", s)
	}
	if s[1].GapPct == nil && s[1].Points[len(s[1].Points)-1].V != 0 {
		t.Errorf("no gap on the period of the first series")
	}
	if s[1].Label != "" && s[1].Label == s[0].Label && s[1].ShiftMS == 0 {
		t.Errorf("labels: %+v", s)
	}
	// Reading back the first series: no reference, no gap.
	_, bin, err = b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"topic_rate","object":"clickstream","shift":"1h"},
		{"cluster":"a","measure":"topic_rate","object":"clickstream","shift":"24h"}],"from":"-30m"}`)
	if err != nil {
		// 24 hours back there is nothing: the series is missing, not an error.
		t.Fatalf("two shifted series: %v", err)
	}
	if got := bin.all(); len(got) == 1 && (got[0].Series[0].GapPct != nil || got[0].Series[1].GapPct != nil) {
		t.Errorf("a gap without an unshifted first series: %+v", got[0].Series)
	}
}

// A series with nothing stored over its window is said, the others are drawn; with nothing in any, the call fails
// and nothing is deposited.
func TestCompareMissingSeries(t *testing.T) {
	b := compareBench(t)
	ans, bin, err := b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"topic_rate","object":"clickstream"},
		{"cluster":"a","measure":"topic_rate","object":"clickstream","shift":"7d"}],"from":"-30m"}`)
	if err != nil || len(bin.all()) != 1 {
		t.Fatalf("a missing series: %v, %d charts", err, len(bin.all()))
	}
	c := bin.all()[0]
	if c.Series[1].State != "missing" || len(c.Series[1].Points) != 0 || c.Series[1].GapPct != nil || len(c.Series[0].Points) == 0 || c.Series[0].State == "missing" {
		t.Errorf("states: %+v", c.Series)
	}
	ss := seriesOf(t, ans)
	if ss[1]["state"] != "missing" || ss[1]["note"] == nil || ss[1]["last"] != nil || ss[0]["state"] == "missing" {
		t.Errorf("the model is not told: %v", ss)
	}
	// An object that does not exist stores nothing either: missing, as for history.
	ans, bin, err = b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"topic_rate","object":"clickstream"},
		{"cluster":"a","measure":"topic_rate","object":"no-such-topic"}],"from":"-30m"}`)
	if err != nil || len(bin.all()) != 1 || bin.all()[0].Series[1].State != "missing" {
		t.Errorf("unknown object: %v %+v", err, bin.all())
	}
	// Nothing anywhere: an error, no chart, and the reason for each.
	_, bin, err = b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"topic_rate","object":"clickstream"},
		{"cluster":"c","measure":"topic_rate","object":"clickstream"}],"from":"-400h","to":"-399h"}`)
	if err == nil || len(bin.all()) != 0 || !strings.Contains(err.Error(), "nothing") {
		t.Errorf("every series empty: %v, %d charts", err, len(bin.all()))
	}
}

// A series of a cluster the person does not see refuses the whole comparison, in the words of a cluster that
// does not exist: the answer does not tell which of the two it is, and none of the other series is drawn.
func TestCompareRefusesWhatItCannotShow(t *testing.T) {
	b := compareBench(t)
	alice := auth.User{Name: "alice", Clusters: map[string]auth.Role{"a": auth.RoleOperator, "c": auth.RoleNone}}
	call := func(cluster string) (string, int) {
		_, bin, err := b.runCharts(alice, "compare", `{"series":[
			{"cluster":"a","measure":"topic_rate","object":"clickstream"},
			{"cluster":"`+cluster+`","measure":"topic_rate","object":"clickstream"}],"from":"-30m"}`)
		if err == nil {
			t.Fatalf("a comparison with the cluster %q is made", cluster)
		}
		return err.Error(), len(bin.all())
	}
	hidden, n := call("c")
	unknown, m := call("zz")
	if hidden != unknown || n != 0 || m != 0 {
		t.Errorf("hidden: %q (%d charts), unknown: %q (%d charts)", hidden, n, unknown, m)
	}
	if !strings.Contains(hidden, "unknown cluster") || !strings.Contains(hidden, "2") {
		t.Errorf("the message does not say which series: %q", hidden)
	}
	// The same at the first place, behind a series that is fine and one that is not worth reading.
	_, bin, err := b.runCharts(alice, "compare", `{"series":[
		{"cluster":"c","measure":"topic_rate","object":"clickstream"},
		{"cluster":"a","measure":"topic_rate","object":"clickstream"},
		{"cluster":"a","measure":"topic_rate","object":"nothing","shift":"7d"}],"from":"-30m"}`)
	if err == nil || len(bin.all()) != 0 || !strings.Contains(err.Error(), "unknown cluster") {
		t.Errorf("hidden first: %v, %d charts", err, len(bin.all()))
	}
}

// The calls that cannot make one curve are refused before anything is read, with a reason the model can act on.
func TestCompareRefusesBadCalls(t *testing.T) {
	b := compareBench(t)
	s := func(n int, extra string) string {
		var parts []string
		for i := 0; i < n; i++ {
			parts = append(parts, `{"cluster":"a","measure":"topic_rate","object":"clickstream"`+extra+`}`)
		}
		return `{"series":[` + strings.Join(parts, ",") + `],"from":"-30m"}`
	}
	for _, c := range []struct{ name, in, want string }{
		{"none", `{"from":"-30m"}`, "series"},
		{"one series", s(1, ""), "2 to 4"},
		{"five series", s(5, ""), "4"},
		{"two units", `{"series":[{"cluster":"a","measure":"topic_rate","object":"clickstream"},{"cluster":"a","measure":"group_lag","object":"clickstream-agg"}]}`, "unit"},
		{"a shift that is not one", s(2, `,"shift":"2h"`), "shift"},
		{"a measure that does not exist", `{"series":[{"cluster":"a","measure":"cpu","object":"x"},{"cluster":"a","measure":"topic_rate","object":"clickstream"}]}`, "measure"},
		{"no object", `{"series":[{"cluster":"a","measure":"topic_rate"},{"cluster":"a","measure":"topic_rate","object":"clickstream"}]}`, "object"},
		{"not an object", `{"series":["clickstream","orders"]}`, "series"},
	} {
		_, bin, err := b.runCharts(operator, "compare", c.in)
		if err == nil || len(bin.all()) != 0 || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (%d charts), want a mention of %q", c.name, err, len(bin.all()), c.want)
		}
	}
	// The two units are named, to be told to the person.
	_, _, err := b.runCharts(operator, "compare", `{"series":[{"cluster":"a","measure":"topic_rate","object":"clickstream"},{"cluster":"a","measure":"group_lag","object":"clickstream-agg"}]}`)
	if err == nil || !strings.Contains(err.Error(), "messages/s") || !strings.Contains(err.Error(), "messages") {
		t.Errorf("units: %v", err)
	}
}

// failing makes the API answer that a cluster is down, as a cluster that failed to start does.
type failing struct {
	Caller
	cluster string
}

func (f failing) Call(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error) {
	if p, _ := url.Parse(target); strings.HasPrefix(p.Path, "/api/v1/clusters/"+f.cluster+"/series") {
		return 503, []byte(`{"error":"cluster failed to start: see the server log","code":"cluster_failed"}`), nil
	}
	return f.Caller.Call(ctx, u, method, target, body)
}

// A cluster that is down has no data, which is not a right it lacks: its series is missing and the others stay.
func TestCompareAClusterThatIsDownIsMissing(t *testing.T) {
	b := compareBench(t)
	b.cat.api = failing{b.cat.api, "c"}
	_, bin, err := b.runCharts(operator, "compare", `{"series":[
		{"cluster":"a","measure":"topic_rate","object":"clickstream"},
		{"cluster":"c","measure":"topic_rate","object":"clickstream"}],"from":"-30m"}`)
	if err != nil || len(bin.all()) != 1 || bin.all()[0].Series[1].State != "missing" || bin.all()[0].Series[0].State == "missing" {
		t.Errorf("a cluster that is down: %v %+v", err, bin.all())
	}
}

// compare is a tool of the catalogue that only reads, whose description says how to place its chart and when to
// prefer it to two calls of history.
func TestCompareIsDescribed(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	tool := b.cat.by["compare"]
	if tool == nil {
		t.Fatal("no compare tool")
	}
	for _, want := range []string{"chart_id", "[[graphique:", "2 to 4", "unit", "shift", "gap_pct", "history"} {
		if !strings.Contains(tool.Description, want) {
			t.Errorf("the description does not hold %q: %s", want, tool.Description)
		}
	}
	found := false
	for _, r := range b.cat.reading {
		found = found || r.Name == "compare"
	}
	if !found {
		t.Errorf("compare is not among the tools that read")
	}
	if !strings.Contains(systemPrompt, "one call of compare") || !strings.Contains(systemPrompt, "history, activity, compare") {
		t.Errorf("the rules do not send a comparison to compare")
	}
}
