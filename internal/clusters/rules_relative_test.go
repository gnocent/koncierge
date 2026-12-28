package clusters

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// seedRaw writes a series of 5 minutes in the store as the collection would have: f gives the
// integer kept at each slot of [from, to], false for a slot that has none.
func (r *rig) seedRaw(kind, key string, from, to time.Time, f func(t time.Time) (int64, bool)) {
	r.t.Helper()
	const step = int64(collector.StepAgg)
	var blocks []store.SeriesBlock
	for day := series.DayStart(from.Unix()); day <= to.Unix(); day += 86400 {
		vals := make([]int64, 86400/step)
		for i := range vals {
			t := day + int64(i)*step
			vals[i] = series.Missing
			if t < from.Unix() || t > to.Unix() {
				continue
			}
			if v, ok := f(time.Unix(t, 0).UTC()); ok {
				vals[i] = v
			}
		}
		blocks = append(blocks, store.SeriesBlock{Key: key, Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
	}
	if err := r.c.hist.PutSeries(context.Background(), kind, blocks); err != nil {
		r.t.Fatal(err)
	}
}

// seedProduction writes the total of a topic (topic_end) as a producer of `rate` messages per
// second at each slot would have made it: the slot at t has the speed rate(t). A slot for which
// hole says true is not written.
func (r *rig) seedProduction(topic string, from, to time.Time, rate func(t time.Time) float64, hole func(t time.Time) bool) {
	r.t.Helper()
	totals := map[int64]int64{}
	var total int64
	for t := from; !t.After(to); t = t.Add(5 * time.Minute) {
		total += int64(rate(t) * 300)
		totals[t.Unix()] = total
	}
	r.seedRaw(collector.KindTopicEnd, topic, from, to, func(t time.Time) (int64, bool) {
		return totals[t.Unix()], hole == nil || !hole(t)
	})
}

// goTo moves the clock of the rig to a date.
func (r *rig) goTo(t time.Time) {
	r.t.Helper()
	if d := t.Sub(r.clk.Now()); d > 0 {
		r.clk.Advance(d)
	}
}

type relItem struct {
	Name       string   `json:"name"`
	Reading    *float64 `json:"reading"`
	Reference  *float64 `json:"reference"`
	Change     *float64 `json:"change"`
	Unmeasured bool     `json:"unmeasured"`
}

// relItemsOf gives the objects of the problem of a rule, by name.
func (r *rig) relItemsOf(rule string) map[string]relItem {
	r.t.Helper()
	var out struct {
		Items []struct {
			Kind    string    `json:"kind"`
			Subject string    `json:"subject"`
			Items   []relItem `json:"items"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 {
		r.t.Fatalf("issues: %d", status)
	}
	got := map[string]relItem{}
	for _, it := range out.Items {
		if it.Kind == "rule_crossed" && it.Subject == rule {
			for _, o := range it.Items {
				got[o.Name] = o
			}
		}
	}
	return got
}

func names(m map[string]relItem) string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

const relSmall = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\nalerts:\n  rules:\n"

// base is a date on the boundary of a slice, two days after the rig starts: the last slice that is
// over is the one that starts 5 minutes before.
func (r *rig) base() time.Time { return t0.Add(49 * time.Hour) }

// A fall of the production against an hour earlier and against the day before is a problem with
// its value, its reference and its variation; a topic whose reference is under the floor, or
// that has not fallen, is not in it.
func TestAFallOfTheProductionAgainstAnHourAndAgainstTheDay(t *testing.T) {
	r := rigRules(t, relSmall+
		"    - {name: drop-1h, metric: topic.produced, vs: 1h, op: \"<\", value: -50, floor: 1}\n"+
		"    - {name: drop-1d, metric: topic.produced, vs: 1d, op: \"<\", value: -50, floor: 1}\n")
	r.run(2)
	b := r.base()
	from, to := b.Add(-3*24*time.Hour), b.Add(time.Hour)
	// clickstream has fallen from 100 to 20 for half an hour: against both references.
	r.seedProduction("clickstream", from, to, func(t time.Time) float64 {
		if t.After(b.Add(-30 * time.Minute)) {
			return 20
		}
		return 100
	}, nil)
	// orders has been at 20 for two hours: an hour earlier it already was, a day earlier it was at 100.
	r.seedProduction("orders", from, to, func(t time.Time) float64 {
		if t.After(b.Add(-2 * time.Hour)) {
			return 20
		}
		return 100
	}, nil)
	// payments was at 0.5 (under the floor of 1) and is at 0.
	r.seedProduction("payments", from, to, func(t time.Time) float64 {
		if t.After(b.Add(-30 * time.Minute)) {
			return 0
		}
		return 0.5
	}, nil)
	// audit-log is steady, and hot-events rose.
	r.seedProduction("audit-log", from, to, func(time.Time) float64 { return 50 }, nil)
	r.seedProduction("hot-events", from, to, func(t time.Time) float64 {
		if t.After(b.Add(-30 * time.Minute)) {
			return 500
		}
		return 100
	}, nil)
	r.goTo(b.Add(time.Minute))
	r.evaluate()

	hour := r.relItemsOf("drop-1h")
	if names(hour) != "clickstream" {
		t.Fatalf("against an hour: %s", names(hour))
	}
	c := hour["clickstream"]
	if c.Reading == nil || c.Reference == nil || c.Change == nil ||
		math.Abs(*c.Reading-20) > 0.01 || math.Abs(*c.Reference-100) > 0.01 || math.Abs(*c.Change+80) > 0.01 {
		t.Errorf("%+v", c)
	}
	day := r.relItemsOf("drop-1d")
	if names(day) != "clickstream,orders" {
		t.Fatalf("against a day: %s", names(day))
	}
	if o := day["orders"]; o.Reference == nil || math.Abs(*o.Reference-100) > 0.01 || o.Change == nil || math.Abs(*o.Change+80) > 0.01 {
		t.Errorf("%+v", o)
	}
}

// The value of a relative rule is that of the last slice that is over, wherever the series are
// read: a broker, a group, a host.
func TestARelativeRuleReadsBrokersGroupsAndHostsInTheSeries(t *testing.T) {
	r := rigRules(t, agentsYAML+"alerts:\n  rules:\n"+
		"    - {name: cpu-up, metric: broker.process_cpu, vs: 1h, op: \">\", value: 100}\n"+
		"    - {name: backlog, metric: group.lag_messages, vs: 1h, op: \">\", value: 100}\n"+
		"    - {name: busy, metric: host.cpu_busy, vs: 1d, op: \">\", value: 100}\n"+
		"    - {name: fs-up, metric: host.fs_used_ratio, vs: 1d, op: \">\", value: 10}\n")
	r.runAgents(3)
	b := r.base()
	from, to := b.Add(-3*24*time.Hour), b.Add(time.Hour)
	scaled := func(v float64) int64 { return int64(math.Round(v * collector.MetricScale)) }
	// Broker 4 uses 0.5 of a CPU, it used 0.2 an hour ago; broker 7 did not change.
	cpu := func(now, before float64) func(time.Time) (int64, bool) {
		return func(t time.Time) (int64, bool) {
			if t.After(b.Add(-30 * time.Minute)) {
				return scaled(now), true
			}
			return scaled(before), true
		}
	}
	r.seedRaw(collector.KindBrokerMetric, "4|process_cpu", from, to, cpu(0.5, 0.2))
	r.seedRaw(collector.KindBrokerMetric, "7|process_cpu", from, to, cpu(0.5, 0.5))
	// The group "billing" has 400 messages to read, it had 100.
	r.seedRaw(collector.KindGroupTotal, "billing", from, to, func(t time.Time) (int64, bool) {
		if t.After(b.Add(-30 * time.Minute)) {
			return 400, true
		}
		return 100, true
	})
	hosts := r.c.coll.Agents().Hosts
	if len(hosts) == 0 {
		t.Fatal("the rig has no host")
	}
	var fsItem string
	for k := range hosts[0].Values {
		if k.Metric == collector.HostFSUsed {
			fsItem = k.Item
		}
	}
	host := hosts[0].Name
	r.seedRaw(collector.KindHostMetric, host+"|cpu_busy|", from, to, func(t time.Time) (int64, bool) {
		if t.After(b.Add(-24 * time.Hour)) {
			return scaled(0.6), true
		}
		return scaled(0.2), true
	})
	if fsItem != "" {
		r.seedRaw(collector.KindHostMetric, host+"|fs_used_ratio|"+fsItem, from, to, func(t time.Time) (int64, bool) { return scaled(0.5), true })
	}
	r.goTo(b.Add(time.Minute))
	r.evaluate()

	if got := r.relItemsOf("cpu-up"); names(got) != "4" || got["4"].Change == nil || math.Abs(*got["4"].Change-150) > 0.01 ||
		math.Abs(*got["4"].Reading-0.5) > 0.001 || math.Abs(*got["4"].Reference-0.2) > 0.001 {
		t.Errorf("broker: %+v", got)
	}
	if got := r.relItemsOf("backlog"); names(got) != "billing" || got["billing"].Change == nil || math.Abs(*got["billing"].Change-300) > 0.01 {
		t.Errorf("group: %+v", got)
	}
	if got := r.relItemsOf("busy"); names(got) != host || got[host].Change == nil || math.Abs(*got[host].Change-200) > 0.01 {
		t.Errorf("host: %+v", got)
	}
	if got := r.relItemsOf("fs-up"); len(got) != 0 {
		t.Errorf("a file system that did not change: %+v", got)
	}
}

// A slice that has no measure is no measure: the day before, a hole in the collection at the
// slice of the reference leaves no crossing, though the slices before hold a value that would
// cross; the same for the value. The last value known is never taken in its place.
func TestAGapInTheSeriesIsNotACrossing(t *testing.T) {
	r := rigRules(t, relSmall+
		"    - {name: drop-1d, metric: topic.produced, vs: 1d, op: \"<\", value: -50}\n")
	r.run(2)
	b := r.base()
	from, to := b.Add(-3*24*time.Hour), b.Add(time.Hour)
	fell := func(t time.Time) float64 {
		if t.After(b.Add(-30 * time.Minute)) {
			return 10
		}
		return 100
	}
	valueSlot, refSlot := b.Add(-5*time.Minute), b.Add(-5*time.Minute-24*time.Hour)
	// clickstream: no total the day before at the slice of the reference, nor at the one before it.
	r.seedProduction("clickstream", from, to, fell, func(t time.Time) bool {
		return t.Equal(refSlot) || t.Equal(refSlot.Add(-5*time.Minute))
	})
	// orders: no total at the slice of the value (nor the one before): an older one would cross.
	r.seedProduction("orders", from, to, fell, func(t time.Time) bool {
		return t.Equal(valueSlot)
	})
	// payments is whole.
	r.seedProduction("payments", from, to, fell, nil)
	r.goTo(b.Add(time.Minute))
	r.evaluate()
	if got := r.relItemsOf("drop-1d"); names(got) != "payments" {
		t.Fatalf("with gaps: %s", names(got))
	}
}

// Koncierge that was stopped has no slice for what happened meanwhile: a fall that was seen
// before is not made again from the last value known, it stays as it was, said not measured since.
func TestAStopOfKoncierge(t *testing.T) {
	r := rigRules(t, relSmall+"    - {name: drop-1h, metric: topic.produced, vs: 1h, op: \"<\", value: -50}\n")
	r.run(2)
	b := r.base()
	// The series stop 20 minutes before the date of the rig.
	stop := b.Add(-20 * time.Minute)
	r.seedProduction("clickstream", b.Add(-3*time.Hour), stop, func(t time.Time) float64 {
		if t.After(stop.Add(-10 * time.Minute)) {
			return 10
		}
		return 100
	}, nil)
	r.goTo(stop.Add(5 * time.Minute)) // the last slice that is over is the last one written... almost
	r.evaluate()
	if got := r.relItemsOf("drop-1h"); names(got) != "clickstream" {
		t.Fatalf("the last slices are there: %s", names(got))
	}
	r.goTo(b.Add(time.Minute))
	r.evaluate()
	if after := r.relItemsOf("drop-1h"); names(after) != "clickstream" || !after["clickstream"].Unmeasured {
		t.Fatalf("no slice since 20 minutes: %+v", after)
	}
}

// Two cycles of the rules in the same slice of 5 minutes read nothing the second time; the next
// slice reads again; an absolute rule next to a relative one keeps its reading from the memory,
// and its objects carry no reference.
func TestTwoCyclesInTheSameSliceReadTheSeriesOnce(t *testing.T) {
	r := rigRules(t, relSmall+
		"    - {name: drop-1h, metric: topic.produced, vs: 1h, op: \"<\", value: -50}\n"+
		"    - {name: drop-bytes, metric: topic.bytes, vs: 1h, op: \"<\", value: -50}\n"+
		"    - {name: busy, metric: topic.produced, op: \">\", value: 10}\n")
	r.run(40) // ten minutes of production: the produced rate is live
	if got := r.relItemsOf("busy"); names(got) != "clickstream" || got["clickstream"].Reference != nil || got["clickstream"].Change != nil {
		t.Fatalf("an absolute rule: %+v", got)
	}
	if body := r.rawGetOK("/api/v1/clusters/demo/issues"); strings.Contains(body, `"reference"`) || strings.Contains(body, `"change"`) {
		t.Errorf("the JSON of an absolute rule has a reference: %s", body)
	}
	b := r.base()
	from, to := b.Add(-3*24*time.Hour), b.Add(2*time.Hour)
	r.seedProduction("clickstream", from, to, func(t time.Time) float64 {
		if t.After(b.Add(-30 * time.Minute)) {
			return 20
		}
		return 100
	}, nil)
	r.goTo(b.Add(time.Minute))
	reads := func() int64 { return r.c.rules.Load().rel.reads.Load() }
	before := reads() // the readings of the cycles of before
	r.evaluate()
	// One reading for each of the two families, whatever the number of objects.
	if first := reads() - before; first != 2 {
		t.Fatalf("%d readings of the series for two families", first)
	}
	if got := r.relItemsOf("drop-1h"); names(got) != "clickstream" {
		t.Fatalf("%s", names(got))
	}
	for i := 0; i < 3; i++ { // the rules are followed every 30 s, and at every display of the home
		r.clk.Advance(30 * time.Second)
		r.evaluate()
		r.relItemsOf("drop-1h")
	}
	if now := reads() - before; now != 2 {
		t.Fatalf("the series were read again in the same slice: %d readings", now)
	}
	// The slice that is over is another one: one more reading for each family.
	r.goTo(b.Add(6 * time.Minute))
	r.evaluate()
	if now := reads() - before; now != 4 {
		t.Fatalf("a new slice: %d readings", now)
	}
}

// A relative rule that was told is still raised after a restart (the tracker starts empty, the
// alerts of the store seed it), its objects have their readings again, and it ends once the
// fall has been over for its duration.
func TestARestartKeepsARelativeRuleRaisedThenEndsIt(t *testing.T) {
	const yaml = relSmall + "    - {name: drop, metric: topic.produced, vs: 1h, op: \"<\", value: -50, for: 5m}\n"
	r := rigRules(t, yaml)
	eng, hook := r.alerting()
	r.run(2)
	b := r.base()
	// A half hour of fall, from b+10m to b+40m (the speed of a slice is that of the five minutes before it).
	r.seedProduction("clickstream", b.Add(-3*time.Hour), b.Add(3*time.Hour), func(t time.Time) float64 {
		if t.After(b.Add(10*time.Minute)) && !t.After(b.Add(40*time.Minute)) {
			return 20
		}
		return 100
	}, nil)
	r.goTo(b)
	minute := func() {
		r.clk.Advance(time.Minute)
		r.observe(eng)
	}
	for i := 0; i < 32; i++ { // up to b+32m: the fall is in the last slice since b+20m, a problem since b+25m
		minute()
	}
	if got := hook.phases(); got != "rule_crossed:drop:start" {
		t.Fatalf("before the restart: %q", got)
	}
	r.restart(eng, yaml)
	for i := 0; i < 8; i++ { // b+40m: still in the fall
		minute()
		if got := r.relItemsOf("drop"); names(got) != "clickstream" {
			t.Fatalf("%d minutes after the restart: %s", i+1, names(got))
		} else if rd := got["clickstream"].Reading; rd == nil || math.Abs(*rd-20) > 0.01 {
			t.Fatalf("the reading after the restart is not the one of the series: %+v", got["clickstream"])
		}
	}
	if got := hook.phases(); got != "rule_crossed:drop:start" {
		t.Fatalf("told again after the restart: %q", got)
	}
	// The production is back at b+40m: the slice that says so is over at b+50m, and the end comes 5 minutes after.
	for i := 0; i < 8; i++ {
		minute()
	}
	if got := hook.phases(); got != "rule_crossed:drop:start" {
		t.Fatalf("over before its duration: %q", got)
	}
	for i := 0; i < 8; i++ {
		minute()
	}
	if got := hook.phases(); got != "rule_crossed:drop:start rule_crossed:drop:end" {
		t.Fatalf("after the fall: %q", got)
	}
	if got := r.relItemsOf("drop"); len(got) != 0 {
		t.Errorf("still a problem: %s", names(got))
	}
}
