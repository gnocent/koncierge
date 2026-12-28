package clusters

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

func (r *rig) exchanges(query string) exchangesOut {
	r.t.Helper()
	var out exchangesOut
	if status := r.get("/api/v1/clusters/demo/exchanges"+query, &out); status != 200 {
		r.t.Fatalf("exchanges%s: status %d", query, status)
	}
	return out
}

// checkExchanges: something is written and read, and the racks and their brokers add up to the cluster.
func checkExchanges(t *testing.T, out exchangesOut) {
	t.Helper()
	if out.Total.In == nil || *out.Total.In <= 0 || out.Total.Read == nil || len(out.Families) == 0 || len(out.Groups) == 0 || len(out.Copies) == 0 {
		t.Fatalf("answer: %+v", out)
	}
	var racks, brokers float64
	for _, rack := range out.Racks {
		if rack.Rate != nil {
			racks += *rack.Rate
		}
		for _, b := range rack.Brokers {
			if b.Rate != nil {
				brokers += *b.Rate
			}
		}
	}
	if math.Abs(racks-*out.Total.In) > 1e-6**out.Total.In || math.Abs(brokers-racks) > 1e-6**out.Total.In {
		t.Errorf("total %v, racks %v, brokers %v", *out.Total.In, racks, brokers)
	}
}

func TestExchangesRoute(t *testing.T) {
	r := newRig(t)
	r.run(4 * 90)
	// Live, the states are those of the last cycle of the alerts.
	r.evaluate()
	msgs := r.exchanges("?unit=msgs")
	checkExchanges(t, msgs)
	bytes := r.exchanges("")
	checkExchanges(t, bytes)
	if bytes.Unit != unitBytes || msgs.Unit != unitMsgs || *bytes.Total.In <= *msgs.Total.In {
		t.Errorf("units: %s %v, %s %v", bytes.Unit, *bytes.Total.In, msgs.Unit, *msgs.Total.In)
	}
	for _, g := range msgs.Groups {
		if !g.Others && g.State == "" {
			t.Errorf("group %s has no state", g.Name)
		}
	}
	if status := r.get("/api/v1/clusters/demo/exchanges?unit=files", nil); status != 400 {
		t.Errorf("unit=files: status %d", status)
	}

	at := r.clk.Now().Add(-5 * time.Minute).UnixMilli()
	past := r.exchanges(fmt.Sprintf("?unit=msgs&at=%d", at))
	checkExchanges(t, past)
	if past.Live || past.At != at || past.Traffic != "" {
		t.Errorf("at a date: live %v, at %d, traffic %q", past.Live, past.At, past.Traffic)
	}

	// In bytes, a date reads the bytes that were kept, not the sizes of today.
	old := r.exchanges(fmt.Sprintf("?at=%d", at))
	names := []string{}
	for _, tp := range r.c.coll.Latest().Topology.Topics {
		names = append(names, tp.Name)
	}
	kept, err := (&handlers{reg: r.reg}).ratesByStep(context.Background(), r.c, collector.KindTopicEst, names, at, collector.StepAgg)
	if err != nil {
		t.Fatal(err)
	}
	var want float64
	for _, x := range kept {
		want += x
	}
	if old.Total.In == nil || want <= 0 || math.Abs(*old.Total.In-want) > 1e-6*want {
		t.Errorf("bytes at a date: %+v, kept %v", old.Total, want)
	}

	// The series are gone: the names are still given, without any rate.
	r.c.Cfg.Retention.Coarse = time.Minute
	gone := r.exchanges(fmt.Sprintf("?unit=msgs&at=%d", at))
	if gone.Traffic != "not_kept" || gone.Total.In != nil || gone.Total.Read != nil || gone.Total.InUnmeasured == 0 || len(gone.Families) == 0 {
		t.Errorf("not kept: %q %+v", gone.Traffic, gone.Total)
	}
}

// Bytes of a date are held against a rate that is known: messages of 1,000 bytes. A window of 5 minutes that holds a start of Koncierge
// has counters of bytes that started again from zero, and a topic whose sizes are partial has a sum that is too small:
// neither gives bytes.
func TestExchangesBytesOfADate(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "known.t", Partitions: 3, RF: 3, RateMsgsPerSec: 50_000, MsgBytes: 1000}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 90)
	at := r.clk.Now().Add(-5 * time.Minute).UnixMilli()
	family := func(unit string) *float64 {
		for _, f := range r.exchanges(fmt.Sprintf("?unit=%s&at=%d", unit, at)).Families {
			if f.Name == "known.t" {
				return f.Rate
			}
		}
		t.Fatalf("no family known: %+v", r.exchanges(fmt.Sprintf("?unit=%s&at=%d", unit, at)).Families)
		return nil
	}
	msgs, bytes := family("msgs"), family("bytes")
	if msgs == nil || bytes == nil || math.Abs(*bytes-1000**msgs) > 100**msgs {
		t.Fatalf("known topic: %v msg/s, %v B/s", msgs, bytes)
	}

	h := &handlers{reg: r.reg}
	topology := *r.c.coll.Latest().Topology
	topology.SizeGaps = []string{"known.t"}
	produced := map[string]float64{source.PartitionKey("known.t", 0): 100}
	sizes, _, err := h.sizesAt(r.ctx, r.c, &view{At: at, Topology: &topology}, produced)
	if _, ok := sizes["known.t"]; err != nil || ok {
		t.Errorf("partial sizes: %v %v", sizes["known.t"], err)
	}

	restart := at - (6 * time.Minute).Milliseconds()
	if err := r.c.hist.MarkIssueRun(r.ctx, 0, t0.UnixMilli()); err != nil { // the first run of all
		t.Fatal(err)
	}
	if err := r.c.hist.MarkIssueRun(r.ctx, restart-60_000, restart); err != nil {
		t.Fatal(err)
	}
	// The partitions without any message stay at 0 byte; those that were written to have no size.
	past := r.exchanges(fmt.Sprintf("?at=%d", at))
	if past.Total.In != nil && *past.Total.In != 0 || past.Total.InUnmeasured == 0 || family("bytes") != nil || family("msgs") == nil {
		t.Errorf("window with a start: %+v", past.Total)
	}
}

// At a date, the rate of a partition is the one of the 5 minutes that end there, the window of the aggregates that the topics
// read: a topic that climbs is not given the mean of the hour.
func TestRatesOfADateAreOver5Minutes(t *testing.T) {
	r := newRig(t)
	from, to := t0.Add(-3*time.Hour), t0
	ramp := func(at time.Time) float64 { return 10 + at.Sub(from).Minutes() }
	r.seedRate(collector.KindEnd, "climb/0", from, to, ramp)
	h := &handlers{reg: r.reg}
	at := t0.Add(-time.Hour).Add(37 * time.Second) // 37 s into a slice of 5 minutes
	got, err := h.ratesByStep(context.Background(), r.c, collector.KindEnd, []string{"climb/0"}, at.UnixMilli(), collector.StepAgg)
	if err != nil {
		t.Fatal(err)
	}
	want := ramp(at.Truncate(5 * time.Minute))
	if x, ok := got["climb/0"]; !ok || math.Abs(x-want) > 1e-6 {
		t.Errorf("rate at a date: %v (%v), want the %v of the last 5 minutes", x, ok, want)
	}
}

// The families narrowed one by one add up to the whole; a topic or a group narrows to what it has; an unknown name is a 404.
func TestExchangesNarrowed(t *testing.T) {
	r := newRig(t)
	r.run(4 * 90)
	r.evaluate()
	all := r.exchanges("?unit=msgs")
	var sum float64
	for _, f := range all.Families {
		if f.Others {
			t.Skip("families gathered in a line of others: the sum by name is not possible")
		}
		one := r.exchanges("?unit=msgs&family=" + url.QueryEscape(f.Name))
		if one.Total.In != nil {
			sum += *one.Total.In
		}
		if f.Rate != nil && (one.Total.In == nil || math.Abs(*one.Total.In-*f.Rate) > 1e-6*(*f.Rate)) {
			t.Errorf("family %s: %v, narrowed %v", f.Name, *f.Rate, one.Total.In)
		}
		if len(one.Families) != f.Topics && len(one.Families) < 12 {
			t.Errorf("family %s: %d topics, %d lines", f.Name, f.Topics, len(one.Families))
		}
		topic := one.Families[0].Name
		if one.Families[0].Others {
			continue
		}
		if tp := r.exchanges("?unit=msgs&topic=" + url.QueryEscape(topic)); len(tp.Families) != 1 || tp.Families[0].Name != topic {
			t.Errorf("topic %s: %+v", topic, tp.Families)
		}
	}
	if all.Total.In == nil || math.Abs(sum-*all.Total.In) > 1e-6**all.Total.In {
		t.Errorf("families add up to %v, total %v", sum, all.Total.In)
	}
	for _, g := range all.Groups {
		if g.Others {
			continue
		}
		one := r.exchanges("?unit=msgs&group=" + url.QueryEscape(g.Name))
		if len(one.Groups) != 1 || one.Groups[0].Name != g.Name || len(one.Copies) != 0 {
			t.Errorf("group %s: %d groups, %d copies", g.Name, len(one.Groups), len(one.Copies))
		}
		if one.Groups[0].Rate != nil && g.Rate != nil && math.Abs(*one.Groups[0].Rate-*g.Rate) > 1e-6**g.Rate {
			t.Errorf("group %s read %v, narrowed %v", g.Name, *g.Rate, *one.Groups[0].Rate)
		}
		break
	}
	for _, q := range []string{"family=nope", "topic=nope", "group=nope"} {
		if status := r.get("/api/v1/clusters/demo/exchanges?"+q, nil); status != 404 {
			t.Errorf("%s: status %d", q, status)
		}
	}
}
