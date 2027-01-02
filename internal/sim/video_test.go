package sim

import (
	"context"
	"koncierge/internal/diag"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

// videoStart is a Monday at noon, so the end of the replay (15 days later) is a Tuesday at noon UTC (13:00 in Paris).
var videoStart = time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)

type videoRun struct {
	t   *testing.T
	c   *Cluster
	clk *clock.Manual
	end time.Time
}

func newVideoRun(t *testing.T, preset string) *videoRun {
	t.Helper()
	clk := clock.NewManual(videoStart)
	c, err := New(preset, clk)
	if err != nil {
		t.Fatal(err)
	}
	return &videoRun{t: t, c: c, clk: clk, end: videoStart.Add(videoReplay)}
}

// to plays the cluster up to the date, a step at a time, reading it as the collector does.
func (r *videoRun) to(date time.Time) {
	r.t.Helper()
	for r.clk.Now().Before(date) {
		r.clk.Advance(videoStep)
		if _, err := r.c.Offsets(context.Background(), nil, nil); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *videoRun) lag(group string) int64 {
	r.t.Helper()
	s, err := r.c.Offsets(context.Background(), nil, []string{group})
	if err != nil {
		r.t.Fatal(err)
	}
	var lag int64
	for topic, parts := range s.Commits[group] {
		for p, off := range parts {
			lag += s.End[topic][p] - off
		}
	}
	return lag
}

func (r *videoRun) underReplicated() int {
	n := 0
	for _, tp := range read(r.t, r.c).Topics {
		for _, p := range tp.Partitions {
			if len(p.ISR) < len(p.Replicas) {
				n++
			}
		}
	}
	return n
}

func TestVideoPresetsHaveTheNamesOfThePlan(t *testing.T) {
	want := map[string]struct{ brokers, topics, groups []string }{
		VideoPar1: {nil, []string{"orders.created.v1", "orders.status-changed.v1", "orders.created.dlq", "payments.authorized.v1", "payments.refunded.v1",
			"inventory.stock-levels.v1", "customers.profiles.v1", "shipments.tracking-events.v1", "web.clickstream.raw.v1", "notifications.email.outbox.v1",
			"audit.user-actions.v1", "orders.created.v0-legacy"},
			[]string{"order-service-consumer", "payment-processor-consumer", "fraud-scoring-consumer", "inventory-sync-consumer", "shipment-tracker-consumer",
				"clickstream-enricher-consumer", "notification-sender-consumer", "audit-archiver-consumer", "order-analytics-consumer", "eta-predictor-consumer"}},
		VideoAms1: {nil, []string{"par1.orders.created.v1", "par1.payments.authorized.v1", "par1.customers.profiles.v1", "mm2-offset-syncs.par1.internal", "heartbeats"},
			[]string{"dr-order-service-consumer", "mirrormaker2-par1-consumer"}},
		VideoStaging: {nil, []string{"orders.created.v1", "payments.authorized.v1", "notifications.email.outbox.v1"},
			[]string{"order-service-consumer", "notification-sender-consumer", "load-test-consumer"}},
		VideoAnalytics: {nil, []string{"web.clickstream.sessionized.v1", "metrics.business.hourly.v1", "crm.accounts.snapshot.v1", "marketing.campaign-events.v1"},
			[]string{"spark-sessionizer-consumer", "bi-hourly-aggregator-consumer", "connect-s3-sink-clickstream"}},
	}
	brokers := map[string]int{VideoPar1: 12, VideoAms1: 6, VideoStaging: 3, VideoAnalytics: 6}
	for name, w := range want {
		topo := read(t, newVideoRun(t, name).c)
		if len(topo.Brokers) != brokers[name] {
			t.Errorf("%s: %d brokers, want %d", name, len(topo.Brokers), brokers[name])
		}
		for _, n := range w.topics {
			if topo.Topic(n) == nil {
				t.Errorf("%s: no topic %s", name, n)
			}
		}
		for _, n := range w.groups {
			if !slices.ContainsFunc(topo.Groups, func(g source.Group) bool { return g.Name == n }) {
				t.Errorf("%s: no group %s", name, n)
			}
		}
	}
	// Broker 7 is in par1-c, the clickstream has 48 partitions.
	topo := read(t, newVideoRun(t, VideoPar1).c)
	for _, b := range topo.Brokers {
		if b.ID == 7 && b.Rack != "par1-c" {
			t.Errorf("broker 7 is in %s", b.Rack)
		}
	}
	if n := len(topo.Topic("web.clickstream.raw.v1").Partitions); n != 48 {
		t.Errorf("clickstream: %d partitions", n)
	}
	// Three consumer groups read orders.* in par1: the sentence of the dashboard video.
	readers := 0
	for _, g := range topo.Groups {
		if slices.ContainsFunc(g.Members, func(m source.Member) bool {
			for tp := range m.Assigned {
				if strings.HasPrefix(tp, "orders.") {
					return true
				}
			}
			return false
		}) {
			readers++
		}
	}
	if readers != 3 {
		t.Errorf("par1: %d readers of orders.*, want 3", readers)
	}
}

func TestVideoSameStartSameSeries(t *testing.T) {
	ends := func() map[string]map[int32]int64 {
		r := newVideoRun(t, VideoPar1)
		r.to(videoStart.Add(36 * time.Hour))
		s, err := r.c.Offsets(context.Background(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return s.End
	}
	a, b := ends(), ends()
	for topic, parts := range a {
		for p, off := range parts {
			if b[topic][p] != off {
				t.Fatalf("%s/%d: %d then %d", topic, p, off, b[topic][p])
			}
		}
	}
	if len(a) < 12 {
		t.Errorf("%d topics read", len(a))
	}
}

func TestVideoPar1PlaysItsCases(t *testing.T) {
	r := newVideoRun(t, VideoPar1)
	v := videoCtx{end: r.end}
	// Case 2: nothing before, partitions under-replicated after 14:10 at J-9, restored after the reassignment, broker 7 back at J-8.
	r.to(v.at(9, 14, 0))
	if n := r.underReplicated(); n != 0 {
		t.Errorf("J-9 14:00: %d under-replicated partitions", n)
	}
	r.to(v.at(9, 15, 0))
	if n := r.underReplicated(); n == 0 {
		t.Error("J-9 15:00: no under-replicated partition")
	}
	r.to(v.at(9, 22, 0))
	if n := r.underReplicated(); n != 0 {
		t.Errorf("J-9 22:00: %d partitions still under-replicated", n)
	}
	// Case 1: the payment processor falls behind in the evening of a working day, and has caught up by 22:00.
	r.to(v.at(7, 12, 0))
	calm := r.lag("payment-processor-consumer")
	var peak int64
	for r.clk.Now().Before(v.at(7, 22, 0)) {
		r.to(r.clk.Now().Add(30 * time.Minute))
		peak = max(peak, r.lag("payment-processor-consumer"))
	}
	if peak < 10*calm+1000 {
		t.Errorf("payment processor: lag %d at most in the evening, %d at noon", peak, calm)
	}
	// Case 11: the lag of the fraud scoring is far higher after J-3 than before, and still high at J0.
	r.to(v.at(3, 10, 0))
	before := r.lag("fraud-scoring-consumer")
	r.to(v.at(0, 6, 0))
	nowLag := r.lag("fraud-scoring-consumer")
	if nowLag < 20*before+20_000 {
		t.Errorf("fraud scoring: lag %d at J-3 10:00, %d at J0 6:00", before, nowLag)
	}
	// Case 12: the enricher climbs until J-2 16:00, then resorbs it by J-1 evening.
	r2 := newVideoRun(t, VideoPar1)
	r2.to(v.at(7, 0, 0))
	l7 := r2.lag("clickstream-enricher-consumer")
	r2.to(v.at(2, 16, 0))
	top := r2.lag("clickstream-enricher-consumer")
	r2.to(v.at(1, 22, 0))
	low := r2.lag("clickstream-enricher-consumer")
	t.Logf("enricher lag: J-7 %d, J-2 16:00 %d, J-1 22:00 %d", l7, top, low)
	if top < 50*l7+1_000_000 || low > top/10 {
		t.Errorf("enricher: lag %d at J-7, %d at J-2 16:00, %d at J-1 22:00", l7, top, low)
	}
	// Case 5, 8, 10: the loop of rebalances, the importer that stopped, the release.
	topo := read(r2.t, r2.c)
	for _, g := range topo.Groups {
		if g.Name == "legacy-order-importer" && len(g.Members) != 0 {
			t.Errorf("legacy-order-importer has %d members", len(g.Members))
		}
	}
}

func TestVideoStagingAndAnalyticsCases(t *testing.T) {
	r := newVideoRun(t, VideoStaging)
	v := videoCtx{end: r.end}
	r.to(v.at(2, 12, 0))
	for _, g := range read(t, r.c).Groups {
		if g.Name == "notification-sender-consumer" && len(g.Members) != 0 {
			t.Errorf("the sender still has %d members at J-2 12:00", len(g.Members))
		}
	}
	a := newVideoRun(t, VideoAnalytics)
	a.to(v.at(1, 4, 0))
	for _, g := range read(t, a.c).Groups {
		if g.Name == "connect-s3-sink-clickstream" && len(g.Members) != 0 {
			t.Errorf("the group of the failed sink has %d members at J-1 4:00", len(g.Members))
		}
	}
	ams := newVideoRun(t, VideoAms1)
	certs := ams.c.CertEnds()
	if len(certs) != 1 || certs[0].NotAfter.Sub(ams.end) < 9*24*time.Hour || certs[0].NotAfter.Sub(ams.end) > 10*24*time.Hour {
		t.Errorf("certificates: %+v, want one ending 9 to 10 days after the end of the replay", certs)
	}
}

// loopEvery is the period of the rebalance loop of a group (0 for none).
func (r *videoRun) loopEvery(group string) time.Duration {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	return r.c.byGroup[group].rebal.every
}

// produced is what a topic received between two dates.
func (r *videoRun) produced(topic string, from, to time.Time) int64 {
	r.t.Helper()
	sum := func() int64 {
		s, err := r.c.Offsets(context.Background(), []string{topic}, nil)
		if err != nil {
			r.t.Fatal(err)
		}
		var n int64
		for _, off := range s.End[topic] {
			n += off
		}
		return n
	}
	r.to(from)
	a := sum()
	r.to(to)
	return sum() - a
}

// The payment processor falls behind every evening, the week-end too (it reads at 0.86 of the day's peak, which is 0.7 of the form on
// Saturday and Sunday).
func TestVideoPaymentProcessorFallsBehindOnSaturdayToo(t *testing.T) {
	r := newVideoRun(t, VideoPar1)
	v := videoCtx{end: r.end}
	// The end is a Tuesday: J-3 is a Saturday.
	if wd := v.at(3, 12, 0).In(videoParis).Weekday(); wd != time.Saturday {
		t.Fatalf("J-3 is a %s", wd)
	}
	r.to(v.at(3, 12, 0))
	calm := r.lag("payment-processor-consumer")
	var peak int64
	for r.clk.Now().Before(v.at(3, 22, 0)) {
		r.to(r.clk.Now().Add(30 * time.Minute))
		peak = max(peak, r.lag("payment-processor-consumer"))
	}
	if peak < 10*calm+1000 {
		t.Errorf("payment processor on Saturday: lag %d at most in the evening, %d at noon", peak, calm)
	}
}

// Cases 3, 4, 5 and 10 begin at their dates and not before.
func TestVideoCasesBeginAtTheirInstants(t *testing.T) {
	r := newVideoRun(t, VideoPar1)
	v := videoCtx{end: r.end}
	// Case 3: from the start, broker 3 leads a third of the 48 partitions of the clickstream.
	led := 0
	for _, p := range read(t, r.c).Topic("web.clickstream.raw.v1").Partitions {
		if p.Leader == 3 {
			led++
		}
	}
	if led != 16 {
		t.Errorf("case 3: broker 3 leads %d partitions of the clickstream, want 16", led)
	}
	// Case 10: the traffic of the status topic is 1.6 times higher from J-5 10:00. The same hour of the day before is the reference.
	ratio := func(back int) float64 {
		before := r.produced("orders.status-changed.v1", v.at(back, 8, 0), v.at(back, 10, 0))
		after := r.produced("orders.status-changed.v1", v.at(back, 10, 0), v.at(back, 12, 0))
		return float64(after) / float64(before)
	}
	r10 := ratio(6) // a Wednesday, J-5 is the Thursday
	r10b := ratio(5)
	if r10b/r10 < 1.35 || r10b/r10 > 1.9 {
		t.Errorf("case 10: the traffic grows by %.2f the day before J-5 10:00 and by %.2f at it", r10, r10b)
	}
	// Case 5: the loop of rebalances from J-4 9:00 to J-3 9:00.
	r = newVideoRun(t, VideoPar1)
	r.to(v.at(4, 8, 0))
	if e := r.loopEvery("shipment-tracker-consumer"); e != 0 {
		t.Errorf("case 5: a loop of %s before J-4 9:00", e)
	}
	r.to(v.at(4, 9, 10))
	if e := r.loopEvery("shipment-tracker-consumer"); e != 4*time.Minute {
		t.Errorf("case 5: a loop of %s after J-4 9:00", e)
	}
	r.to(v.at(3, 9, 10))
	if e := r.loopEvery("shipment-tracker-consumer"); e != 0 {
		t.Errorf("case 5: a loop of %s after J-3 9:00", e)
	}
	// Case 4: the archiver reads next to nothing from J-6, its lag climbs by the production of the day.
	r2 := newVideoRun(t, VideoPar1)
	r2.to(v.at(6, 0, 0))
	l0 := r2.lag("audit-archiver-consumer")
	r2.to(v.at(5, 12, 0))
	l1 := r2.lag("audit-archiver-consumer")
	if l1 < 20*l0+100_000 {
		t.Errorf("case 4: the lag of the archiver is %d at J-6 0:00 and %d at J-5 12:00", l0, l1)
	}
}

func TestVideoEtaPredictorSlowMachine(t *testing.T) {
	r := newVideoRun(t, VideoPar1)
	r.to(r.end)
	const group, topic = "eta-predictor-consumer", "shipments.tracking-events.v1"
	s, err := r.c.Offsets(context.Background(), nil, []string{group})
	if err != nil {
		t.Fatal(err)
	}
	var g *source.Group
	topo := read(t, r.c)
	for i := range topo.Groups {
		if topo.Groups[i].Name == group {
			g = &topo.Groups[i]
		}
	}
	if g == nil || len(g.Members) != 8 {
		t.Fatalf("group %+v", g)
	}
	var lagHost [4]int64
	for rank, m := range g.Members {
		for _, p := range m.Assigned[topic] {
			lagHost[rank%4] += s.End[topic][p] - s.Commits[group][topic][p]
		}
	}
	t.Logf("lag by machine: %v", lagHost)
	if lagHost[0] < 1000 || max(lagHost[1], lagHost[2], lagHost[3]) > lagHost[0]/20 {
		t.Errorf("lag by machine: %v, want the machine 0 behind and the others about even", lagHost)
	}
	// The radiography keeps the machine (not the rack of the client, which coincides with it here) for the lag.
	var parts []diag.ConcentrationPart
	for _, m := range g.Members {
		for _, p := range m.Assigned[topic] {
			parts = append(parts, diag.ConcentrationPart{Topic: topic, Partition: int(p), Member: m.ClientID, Host: m.ClientHost, ClientRack: m.Rack,
				Broker: -1, Lag: s.End[topic][p] - s.Commits[group][topic][p], Produced: 10, Read: 10})
		}
	}
	if c := diag.Concentrate(parts, true); c.Conclusion != diag.ConcOneValue || c.ConclusionAxis != diag.AxisHost || c.DefaultAxis != diag.AxisHost {
		t.Errorf("radiography: %q on %q (default %q), want the machine", c.Conclusion, c.ConclusionAxis, c.DefaultAxis)
	}
	racks := map[string]string{}
	for _, m := range g.Members {
		if r, ok := racks[m.ClientHost]; ok && r != m.Rack {
			t.Errorf("machine %s declares the racks %s and %s", m.ClientHost, r, m.Rack)
		}
		racks[m.ClientHost] = m.Rack
	}
	if total := lagHost[0] + lagHost[1] + lagHost[2] + lagHost[3]; total > 1_000_000 {
		t.Errorf("total lag %d, more than the topic keeps", total)
	}
}

// No consumer group of the demo commits past the end of a log, at any date of the scenario.
func TestNoVideoGroupCommitsPastTheEnd(t *testing.T) {
	for _, preset := range []string{VideoPar1, VideoAms1, VideoStaging, VideoAnalytics} {
		r := newVideoRun(t, preset)
		v := videoCtx{end: r.end}
		for _, date := range []time.Time{videoStart, videoStart.Add(videoStep), videoStart.Add(3 * time.Hour),
			v.at(9, 15, 0), v.at(7, 20, 0), v.at(2, 16, 0), r.end} {
			r.to(date)
			s, err := r.c.Offsets(context.Background(), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			past := map[string]int{}
			for group, topics := range s.Commits {
				for topic, parts := range topics {
					for p, off := range parts {
						if off > s.End[topic][p] {
							past[group+" "+topic]++
						}
					}
				}
			}
			if len(past) > 0 {
				t.Errorf("%s at %s: partitions committed past the end: %v", preset, date.Format(time.DateTime), past)
				break
			}
		}
	}
}

// The two machines of the order service declare one rack each: a machine that shows several is a case of its own, kept by other groups.
func TestVideoOrderServiceDeclaresOneRackPerMachine(t *testing.T) {
	r := newVideoRun(t, VideoPar1)
	g := read(t, r.c).Group("order-service-consumer")
	if g == nil || len(g.Members) != 4 {
		t.Fatalf("group %+v", g)
	}
	racks := map[string]string{}
	for _, m := range g.Members {
		if was, ok := racks[m.ClientHost]; ok && was != m.Rack {
			t.Errorf("machine %s declares the racks %s and %s", m.ClientHost, was, m.Rack)
		}
		racks[m.ClientHost] = m.Rack
	}
	if len(racks) != 2 {
		t.Errorf("%d machines, want 2", len(racks))
	}
}

// The clusters of the video hide super.users and the default of the ACLs, as real brokers do; the others show them.
func TestTheVideoClustersHideTheSettingsOfTheirAuthorizer(t *testing.T) {
	for name, hidden := range map[string]bool{VideoPar1: true, VideoAms1: true, "small": false} {
		spec, err := Preset(name)
		if err != nil {
			t.Fatal(err)
		}
		if spec.Security == nil || spec.Security.ShowSettings == hidden {
			t.Errorf("%s: security %+v, hidden %v", name, spec.Security, hidden)
		}
	}
}
