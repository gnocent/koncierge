package clusters

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// seedSteps writes a series of a kind at a step, a block of `span` seconds each, from `from` to `to`.
func (r *rig) seedSteps(kind, key string, step int32, span int64, from, to time.Time, f func(t time.Time) int64) {
	r.t.Helper()
	var blocks []store.SeriesBlock
	for start := series.SpanStart(from.Unix(), span); start <= to.Unix(); start += span {
		vals := make([]int64, span/int64(step))
		for i := range vals {
			t := start + int64(i)*int64(step)
			vals[i] = series.Missing
			if t >= from.Unix() && t <= to.Unix() {
				vals[i] = f(time.Unix(t, 0).UTC())
			}
		}
		blocks = append(blocks, store.SeriesBlock{Key: key, Start: start, Step: step, Data: series.Encode(start, step, vals)})
	}
	if err := r.c.hist.PutSeries(context.Background(), kind, blocks); err != nil {
		r.t.Fatal(err)
	}
}

// A broker over its threshold for one minute every hour is 72 crossings over the last 72 hours of a replay, as it is live: the
// series of 5 minutes (the mean of 5 minutes, under the threshold) is what the 12 days before are left with, and the
// replay says where it changes.
func TestAMinuteOverTheThresholdEveryHourSoundsAtEachHourInTheReplay(t *testing.T) {
	r := rigRules(t, agentsYAML+"alerts:\n  rules:\n"+`    - {name: cpu-spike, metric: broker.process_cpu, op: ">", value: 0.8}`+"\n")
	r.runAgents(2)
	base := r.base()
	r.goTo(base)
	now := r.clk.Now()
	scaled := func(v float64) int64 { return int64(math.Round(v * collector.MetricScale)) }
	spike := func(t time.Time) bool { return t.Unix()%3600 == 1800 } // the minute that ends at :31
	for _, br := range r.c.coll.Agents().Brokers {
		key := br.Name + "|process_cpu"
		r.seedSteps(collector.KindBrokerMetric, key, collector.StepAgg, 86400, now.Add(-14*24*time.Hour), now, func(t time.Time) int64 {
			if t.Unix()%3600 >= 1800 && t.Unix()%3600 < 2100 { // the slice of 5 minutes that holds it: (0.5*4+0.9)/5
				return scaled(0.58)
			}
			return scaled(0.5)
		})
		r.seedSteps(collector.KindBrokerMetric, key, collector.StepCoarse, 3600, now.Add(-72*time.Hour-time.Hour), now, func(t time.Time) int64 {
			if spike(t) {
				return scaled(0.9)
			}
			return scaled(0.5)
		})
	}
	rep := r.replayed()["cpu-spike"].Replay
	if rep.State != replayOK || rep.FineFrom == 0 || rep.FineFrom/1000 < now.Add(-73*time.Hour).Unix() || rep.FineFrom/1000 > now.Add(-71*time.Hour).Unix() {
		t.Fatalf("%+v", rep)
	}
	// Each spike is one minute, for each broker: the episodes of the brokers overlap, so one episode an hour.
	want := 0
	for tt := time.Unix(rep.FineFrom/1000, 0); tt.Before(now.Add(-time.Minute)); tt = tt.Add(time.Minute) {
		if spike(tt) {
			want++
		}
	}
	if rep.Count != want || want < 70 {
		t.Errorf("%d crossings for %d spikes: %+v", rep.Count, want, rep)
	}
	for _, e := range rep.Episodes {
		if e.DurationMs != 60000 || e.Start < rep.FineFrom {
			t.Errorf("an episode of one minute is told as %+v (the minutes begin at %d)", e, rep.FineFrom)
		}
	}
	if !rep.Coarse {
		t.Errorf("a rule with no duration is coarse before %d", rep.FineFrom)
	}
	// The curve of the most affected broker, given for a draft, keeps the days before the minutes, a point each 5 minutes.
	draft := map[string]any{"metric": "broker.process_cpu", "op": ">", "value": 0.8}
	status, b := r.post("/api/v1/clusters/demo/rules/replay", draft)
	for i := 0; i < 500 && status == 200 && strings.Contains(string(b), `"pending"`); i++ {
		time.Sleep(20 * time.Millisecond)
		status, b = r.post("/api/v1/clusters/demo/rules/replay", draft)
	}
	var out replayOut
	if err := json.Unmarshal(b, &out); err != nil || status != 200 || out.Top == nil {
		t.Fatalf("%d %.300s", status, b)
	}
	before := 0
	for _, p := range out.Top.Points {
		if int64(p[0]) < out.FineFrom {
			before++
		}
	}
	if days := (out.FineFrom - int64(out.Top.Points[0][0])) / 86_400_000; days < 10 || int64(before) < days*280 || before > 4320 {
		t.Errorf("%d points over the %d days before the minutes", before, days)
	}
}
