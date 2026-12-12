package clusters

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// seedTotals writes in the store the history of the total of a topic, as the collection
// would have made it: one point in five minutes from `from` to the rig's date, a steady
// rate (msgs/s) that ends at `end` messages now.
func (r *rig) seedTotals(topic string, from time.Duration, rate float64, end int64) {
	r.t.Helper()
	const step = int64(collector.StepAgg)
	now := r.clk.Now().Unix()
	var blocks []store.SeriesBlock
	for day := series.DayStart(now - int64(from.Seconds())); day <= now; day += 86400 {
		vals := make([]int64, 86400/step)
		for i := range vals {
			t := day + int64(i)*step
			vals[i] = series.Missing
			if t >= now-int64(from.Seconds()) && t <= now {
				vals[i] = end - int64(rate*float64(now-t))
			}
		}
		blocks = append(blocks, store.SeriesBlock{Key: topic, Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
	}
	if err := r.c.hist.PutSeries(context.Background(), collector.KindTopicEnd, blocks); err != nil {
		r.t.Fatal(err)
	}
}

// silentRig is a rig with the detector set (a silence of five minutes, two exceptions) and the
// topics of the scenario: all of them written at 20 msgs/s (but quiet, 0.3 a minute) with a
// week and more of history, but "young", which has three days of it.
func silentRig(t *testing.T) *muteRig {
	t.Helper()
	const alertsYAML = `alerts:
  producer_silent:
    min_rate: 1
    silence: 5m
    topics:
      - {match: "^batch\\.", silence: 0}
      - {match: "^nightly\\.", silence: 26h}
`
	r := rigWith(t, alertsYAML+"clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	cfg, err := config.Parse([]byte(alertsYAML + "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n"))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetProducerSilent(cfg.Alerts.ProducerSilent)
	const week = 8 * 24 * time.Hour
	for _, ts := range []sim.TopicSpec{
		{Name: "busy", Partitions: 2, RF: 3, RateMsgsPerSec: 20},
		{Name: "batch.exports", Partitions: 2, RF: 3, RateMsgsPerSec: 20},
		{Name: "nightly.report", Partitions: 2, RF: 3, RateMsgsPerSec: 20},
		{Name: "young", Partitions: 2, RF: 3, RateMsgsPerSec: 20},
		{Name: "quiet", Partitions: 1, RF: 3, RateMsgsPerSec: 0.005},
		{Name: "lonely", Partitions: 1, Assignment: [][]int32{{3}}, RateMsgsPerSec: 20},
	} {
		ts.Messages = int64(ts.RateMsgsPerSec * week.Seconds())
		if err := r.sim.CreateTopic(ts); err != nil {
			t.Fatal(err)
		}
		if ts.Name == "young" { // three days of history, not seven
			r.seedTotals(ts.Name, 3*24*time.Hour, ts.RateMsgsPerSec, ts.Messages)
		} else {
			r.seedTotals(ts.Name, week, ts.RateMsgsPerSec, ts.Messages)
		}
	}
	q := &quiet{Source: r.c.src}
	r.c.coll.SetSource(q)
	return &muteRig{rig: r, q: q}
}

// silentNow reads the problem producer_silent, nil when it is not raised, and the topics
// that the list says silent.
func (r *rig) silentNow() (*diag.Issue, map[string]bool) {
	r.t.Helper()
	var issues struct {
		Items []diag.Issue `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &issues); status != 200 {
		r.t.Fatalf("issues: %d", status)
	}
	var found *diag.Issue
	for i := range issues.Items {
		if issues.Items[i].Kind == diag.KindProducerSilent {
			found = &issues.Items[i]
		}
	}
	var page struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics", &page); status != 200 {
		r.t.Fatalf("topics: %d", status)
	}
	listed := map[string]bool{}
	for _, it := range page.Items {
		if it.Silent {
			listed[it.Name] = true
		}
	}
	return found, listed
}

// A topic usually written to that nothing writes to for its silence is a problem, in the
// problems and in the list of the topics, and ends when it is written to again. A topic that an
// exception covers, one with less than a week of history, one that is hardly ever written to, a
// collection that is late and an end that is not read say nothing.
func TestAStoppedProducerRaisesProducerSilentAndTheResumeEndsIt(t *testing.T) {
	r := silentRig(t)
	r.run(8) // two minutes of production
	if iss, listed := r.silentNow(); iss != nil || len(listed) != 0 {
		t.Fatalf("while everything is written to: %+v %v", iss, listed)
	}

	for _, name := range []string{"busy", "batch.exports", "nightly.report", "young", "quiet", "lonely"} {
		if err := r.sim.SetTopicRate(name, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.sim.BrokerDown(3); err != nil { // "lonely" has its only replica there: its end is no longer read
		t.Fatal(err)
	}
	r.run(16) // four minutes without a write: under the silence
	if iss, listed := r.silentNow(); iss != nil || len(listed) != 0 {
		t.Fatalf("under its silence: %+v %v", iss, listed)
	}

	r.run(8) // six minutes
	iss, listed := r.silentNow()
	if iss == nil {
		t.Fatal("six minutes without a write: no problem")
	}
	// Only the topic that is usually active, has its week of data, no exception and a known end.
	if iss.Severity != diag.Warn || iss.Total != 1 || len(iss.Items) != 1 || iss.Items[0].Name != "busy" {
		t.Fatalf("the problem: %+v", iss)
	}
	if v := time.Duration(iss.Items[0].Value) * time.Millisecond; v < 5*time.Minute || v > 7*time.Minute {
		t.Errorf("silent for %v", v)
	}
	if rd := iss.Items[0].Reading; rd == nil || *rd < 1100 || *rd > 1300 { // 20 msgs/s, in messages per minute
		t.Errorf("usual rate: %v", rd)
	}
	if len(listed) != 1 || !listed["busy"] {
		t.Errorf("the list says silent: %v", listed)
	}
	// The problem says the silence that applied to the topic (five minutes in this rig), not the default one.
	if got := time.Duration(iss.Items[0].SilenceMs) * time.Millisecond; got != 5*time.Minute {
		t.Errorf("silence applied: %v", got)
	}
	// A silent topic counts as a problem in the sort by health, above a topic with none.
	var byHealth struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?sort=problems&desc=true", &byHealth); status != 200 {
		t.Fatalf("topics by health: %d", status)
	}
	pos := map[string]int{}
	for i, it := range byHealth.Items {
		pos[it.Name] = i
	}
	if pos["busy"] > pos["young"] {
		t.Errorf("by health, busy (silent) is after young (nothing wrong): %v", pos)
	}

	// It takes the usual road of the alerts.
	eng := alerts.New(config.Alerts{MinDuration: time.Minute, Exclude: []string{"no_reader"}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	issues, known, err := r.c.liveIssues(r.ctx)
	if err != nil || !known {
		t.Fatalf("issues: %v %v", known, err)
	}
	if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
		t.Fatal(err)
	}
	var out alertsOut
	r.get("/api/v1/alerts?cluster=demo", &out)
	told := false
	for _, a := range out.Items {
		told = told || a.ID == diag.KindProducerSilent
	}
	if !told {
		t.Errorf("no alert: %+v", out.Items)
	}

	// A collection that is late says nothing: the ends read are not those of now.
	r.topology([]int32{5})
	r.offsets([]int32{5})
	if iss, listed := r.silentNow(); iss != nil || len(listed) != 0 {
		t.Errorf("a late collection: %+v %v", iss, listed)
	}
	r.topology()
	r.offsets()
	if iss, _ := r.silentNow(); iss == nil {
		t.Error("the collection is back: the silence is still there")
	}

	// The producer is back: the last write is recent, the problem is over.
	if err := r.sim.SetTopicRate("busy", 20); err != nil {
		t.Fatal(err)
	}
	r.run(3)
	if iss, listed := r.silentNow(); iss != nil || len(listed) != 0 {
		t.Errorf("after the resume: %+v %v", iss, listed)
	}
}
