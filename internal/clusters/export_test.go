package clusters

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/export"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// exportRig is a rig that also gives its registry, to hang an export on it.
func exportRig(t *testing.T, yaml string) (*rig, *Registry) {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(t0)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	reg := New(cfg.Clusters)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := reg.Open(ctx, t.TempDir(), clk, log); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := api.New(api.Options{Log: log, Clock: clk, Store: st})
	Register(s, reg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	c, _ := reg.Get("demo")
	sc, _ := c.src.(*sim.Cluster)
	return &rig{t: t, ctx: ctx, clk: clk, c: c, sim: sc, http: srv, server: s}, reg
}

// compareWithTheAPI checks a sample of every level of the frame against what the
// API answers for the same objects: the API is the oracle. step spaces the sample
// (1: every object).
func compareWithTheAPI(t *testing.T, r *rig, f export.Frame, step int) {
	t.Helper()
	get := func(path string, v any) {
		t.Helper()
		if status := r.get("/api/v1/clusters/demo"+path, v); status != 200 {
			t.Fatalf("GET %s: %d", path, status)
		}
	}
	sample := func(n int) []int {
		var out []int
		for i := 0; i < n; i += step {
			out = append(out, i)
		}
		return out
	}
	same := func(what string, got, want any) {
		t.Helper()
		if got != want {
			t.Errorf("%s: the frame says %v, the API %v", what, got, want)
		}
	}
	unknownOr := func(p *float64) float64 {
		if p == nil {
			return export.Unknown
		}
		return *p
	}

	// Topics: the list gives the size, the speed, the partitions under replicated.
	for _, i := range sample(len(f.Topics)) {
		tp := f.Topics[i]
		var list struct {
			Items []topicOut `json:"items"`
		}
		get("/topics?internal=true&q="+url.QueryEscape(tp.Name), &list)
		var o *topicOut
		for j := range list.Items {
			if list.Items[j].Name == tp.Name {
				o = &list.Items[j]
			}
		}
		if o == nil {
			t.Errorf("topic %s: not in the API", tp.Name)
			continue
		}
		// A size that the list does not give, or gives as a floor, is one that the frame does not know.
		size := int64(export.Unknown)
		if o.Bytes != nil && (!o.SizePartial || tp.Bytes != export.Unknown) {
			size = *o.Bytes
		}
		same("topic "+tp.Name+" bytes", tp.Bytes, size)
		same("topic "+tp.Name+" partitions", tp.Partitions, o.Partitions)
		same("topic "+tp.Name+" under replicated", tp.UnderReplicated, o.UnderReplicated)
		same("topic "+tp.Name+" rate", tp.Rate, unknownOr(o.Rate))
	}

	// Partitions: size, offsets, speed, leader, replicas.
	for _, i := range sample(len(f.Partitions)) {
		p := f.Partitions[i]
		var detail struct {
			Partitions []partitionOut `json:"partitions"`
		}
		get("/topics/"+url.PathEscape(p.Topic), &detail)
		var o *partitionOut
		for j := range detail.Partitions {
			if detail.Partitions[j].ID == p.ID {
				o = &detail.Partitions[j]
			}
		}
		if o == nil {
			t.Errorf("partition %s/%d: not in the API", p.Topic, p.ID)
			continue
		}
		name := fmt.Sprintf("partition %s/%d ", p.Topic, p.ID)
		orUnknown := func(p *int64) int64 {
			if p == nil {
				return export.Unknown
			}
			return *p
		}
		same(name+"size", p.Bytes, orUnknown(o.Size))
		same(name+"leader", p.Leader, o.Leader)
		if !slices.Equal(p.Replicas, o.Replicas) || !slices.Equal(p.ISR, o.ISR) {
			t.Errorf("%s: replicas %v in sync %v, the API %v %v", name, p.Replicas, p.ISR, o.Replicas, o.ISR)
		}
		same(name+"newest", p.Newest, orUnknown(o.End))
		same(name+"oldest", p.Oldest, orUnknown(o.Start))
		same(name+"rate", p.Rate, unknownOr(o.Rate))
	}

	// Groups.
	for _, i := range sample(len(f.Groups)) {
		g := f.Groups[i]
		var list struct {
			Items []groupOut `json:"items"`
		}
		get("/groups?q="+url.QueryEscape(g.ID), &list)
		var o *groupOut
		for j := range list.Items {
			if list.Items[j].Name == g.ID {
				o = &list.Items[j]
			}
		}
		if o == nil {
			t.Errorf("group %s: not in the API", g.ID)
			continue
		}
		same("group "+g.ID+" state", g.State, o.State)
		same("group "+g.ID+" members", g.Members, o.Members)
		same("group "+g.ID+" lag", g.Lag, *o.Lag)
		same("group "+g.ID+" read", g.Read, o.Rate)
	}

	// Groups on a topic.
	for _, i := range sample(len(f.Pairs)) {
		p := f.Pairs[i]
		var out struct {
			Reading *struct {
				Rate   float64 `json:"rate"`
				Lag    int64   `json:"lag"`
				Lost   bool    `json:"lost"`
				Behind *struct {
					Lo   int64 `json:"lo"`
					Hi   int64 `json:"hi"`
					Open bool  `json:"open"`
				} `json:"behind"`
			} `json:"reading"`
		}
		get("/groups/"+url.PathEscape(p.Group)+"/topics/"+url.PathEscape(p.Topic), &out)
		name := "pair " + p.Group + "|" + p.Topic + " "
		if out.Reading == nil {
			t.Errorf("%s: not in the API", name)
			continue
		}
		same(name+"lag", p.Lag, out.Reading.Lag)
		same(name+"read", p.Read, out.Reading.Rate)
		same(name+"lost", p.Lost, out.Reading.Lost)
		switch b := out.Reading.Behind; {
		case b == nil && p.Behind != nil, b != nil && p.Behind == nil:
			t.Errorf("%s: behind %+v in the frame, %+v in the API", name, p.Behind, b)
		case b != nil:
			same(name+"behind", *p.Behind, export.Behind{Lo: b.Lo, Hi: b.Hi, Open: b.Open})
		}
	}

	// Groups on a partition.
	for _, i := range sample(len(f.Positions)) {
		p := f.Positions[i]
		var out struct {
			Positions []positionOut `json:"positions"`
		}
		get("/groups/"+url.PathEscape(p.Group)+"?limit=5000&q="+url.QueryEscape(p.Topic), &out)
		var o *positionOut
		for j := range out.Positions {
			if out.Positions[j].Topic == p.Topic && out.Positions[j].Partition == p.Partition {
				o = &out.Positions[j]
			}
		}
		if o == nil {
			continue // past the page of the most behind
		}
		name := fmt.Sprintf("position %s on %s/%d ", p.Group, p.Topic, p.Partition)
		same(name+"committed", p.Committed, *o.Commit)
		if o.Lag != nil {
			same(name+"lag", p.Lag, *o.Lag)
		}
	}

	// Brokers: what they hold, and their disks, from the map.
	var m struct {
		Racks []struct {
			Machines []struct {
				Brokers []struct {
					ID         int32 `json:"id"`
					Lost       bool  `json:"lost"`
					Leaders    int   `json:"leaders"`
					Replicas   int   `json:"replicas"`
					DiskTotal  int64 `json:"disk_total"`
					DiskUsable int64 `json:"disk_usable"`
				} `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	get("/map", &m)
	seen := 0
	for _, rack := range m.Racks {
		for _, machine := range rack.Machines {
			for _, o := range machine.Brokers {
				i := slices.IndexFunc(f.Brokers, func(b export.Broker) bool { return b.ID == o.ID })
				if i < 0 {
					t.Errorf("broker %d: not in the frame", o.ID)
					continue
				}
				seen++
				b := f.Brokers[i]
				name := fmt.Sprintf("broker %d ", o.ID)
				same(name+"online", b.Online, !o.Lost)
				same(name+"partitions", b.Partitions, o.Replicas)
				same(name+"leaders", b.Leaders, o.Leaders)
				same(name+"disk total", b.DiskTotal, o.DiskTotal)
				if o.DiskTotal >= 0 {
					same(name+"disk used", b.DiskUsed, o.DiskTotal-o.DiskUsable)
				}
			}
		}
	}
	same("brokers", len(f.Brokers), seen)

	// Problems.
	var issues struct {
		Items []struct {
			ID       string `json:"id"`
			Severity string `json:"severity"`
		} `json:"items"`
	}
	get("/issues", &issues)
	same("problems", len(f.Problems), len(issues.Items))
	counts := map[string]int{}
	for _, it := range issues.Items {
		counts[it.Severity]++
	}
	same("severe problems", f.Totals.Severe, counts["severe"])
	same("warnings", f.Totals.Warn, counts["warn"])
	same("information", f.Totals.Info, counts["info"])
}

func TestTheFrameAgreesWithTheAPI(t *testing.T) {
	r := newRig(t)
	r.run(13)
	f, err := r.c.ExportFrame(r.ctx, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if f.Cluster != "demo" || f.Name != "Demo" || f.KafkaID == "" || f.Dropped != 0 || f.Cut != "" {
		t.Errorf("frame: %+v", f)
	}
	if o := r.c.coll.Latest().Offsets; !f.At.Equal(time.UnixMilli(o.At)) {
		t.Errorf("the frame is of %v, the reading of %v", f.At, time.UnixMilli(o.At))
	}
	// The small preset has them all, so every level is looked at in full.
	for what, n := range map[string]int{"brokers": len(f.Brokers), "topics": len(f.Topics), "partitions": len(f.Partitions),
		"groups": len(f.Groups), "pairs": len(f.Pairs), "positions": len(f.Positions), "problems": len(f.Problems)} {
		if n == 0 {
			t.Errorf("no %s in the frame", what)
		}
	}
	if f.Totals.Severe+f.Totals.Warn+f.Totals.Info != len(f.Problems) {
		t.Errorf("problems: %+v", f.Totals)
	}
	compareWithTheAPI(t, r, f, 1)

	// The cap cuts the frame by levels and keeps count.
	full := f.Series
	for _, limit := range []int{full - 1, full / 2, 40, 1} {
		c, err := r.c.ExportFrame(r.ctx, limit)
		if err != nil {
			t.Fatal(err)
		}
		if c.Series > limit || c.Series+c.Dropped != full || c.Cut == "" {
			t.Errorf("max %d: %d series, %d dropped, cut at %q; the whole frame has %d", limit, c.Series, c.Dropped, c.Cut, full)
		}
	}
}

func TestNoFrameBeforeTheFirstReading(t *testing.T) {
	r := newRig(t)
	if _, err := r.c.ExportFrame(r.ctx, 1000); err == nil {
		t.Error("a frame with no reading")
	}
	_, reg := exportRig(t, "clusters:\n  - id: demo\n    sim: small\n")
	if frames := reg.ExportFrames(context.Background(), 1000); len(frames) != 0 {
		t.Errorf("frames with no reading: %d", len(frames))
	}
}

// stuckSink takes a period and never gives it back.
type stuckSink struct {
	block   chan struct{}
	started chan struct{}
	once    sync.Once
}

func (*stuckSink) Name() string { return "stuck" }
func (s *stuckSink) SendMetrics(ctx context.Context, frames []export.Frame) error {
	s.once.Do(func() { close(s.started) })
	<-s.block
	return nil
}
func (*stuckSink) SendEvents(context.Context, []export.Event) error { return nil }
func (*stuckSink) Check(context.Context) error                      { return nil }

func (r *rig) metrics() string {
	r.t.Helper()
	resp, err := http.Get(r.http.URL + "/metrics")
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// A target that does not answer costs the collection and the screens nothing:
// the periods go by skipped and counted, the cycles take what they took, and
// /metrics says it.
func TestABlockedTargetHoldsNothingBack(t *testing.T) {
	r, reg := exportRig(t, "clusters:\n  - id: demo\n    sim: small\n")
	if strings.Contains(r.metrics(), "koncierge_export_") {
		t.Error("export figures on /metrics without an export")
	}
	r.run(3)

	stuck := &stuckSink{block: make(chan struct{}), started: make(chan struct{})}
	runner := export.NewRunner(config.Export{Interval: 15 * time.Second, MaxSeries: 60}, reg, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), stuck)
	reg.SetExport(runner)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() {
		cancel()
		close(stuck.block)
		<-done
	}()

	const periods = 40
	var slowest time.Duration
	for i := 0; i < periods; i++ {
		r.clk.BlockUntil(1) // the runner waits for the next period
		start := time.Now()
		r.c.coll.CollectOffsets(r.ctx)
		var out struct {
			Items []topicOut `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/topics", &out); status != 200 {
			t.Fatalf("topics: %d", status)
		}
		slowest = max(slowest, time.Since(start))
		r.clk.Advance(15 * time.Second)
		if i == 0 {
			<-stuck.started
		}
		want := int64(i)
		deadline := time.Now().Add(5 * time.Second)
		for {
			sinks, _ := runner.Stats()
			if sinks[0].PeriodsSkipped == want {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("period %d: %d skipped, want %d", i+1, sinks[0].PeriodsSkipped, want)
			}
			time.Sleep(time.Millisecond)
		}
	}
	if slowest > 2*time.Second {
		t.Errorf("a cycle of the collection and a screen took %s with a target stuck", slowest)
	}
	text := r.metrics()
	for _, want := range []string{
		fmt.Sprintf("koncierge_export_periods_skipped_total{target=\"stuck\"} %d\n", periods-1),
		"koncierge_export_periods_sent_total{target=\"stuck\"} 0\n",
		"koncierge_export_errors_total{target=\"stuck\"} 0\n",
		"koncierge_export_series{cluster=\"demo\"} ",
		"koncierge_export_series_dropped{cluster=\"demo\"} ",
		"koncierge_export_series_dropped_total{target=\"stuck\"} ",
		"koncierge_export_last_success_timestamp_seconds{target=\"stuck\"} 0\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("/metrics lacks %q", want)
		}
	}
	// 60 series for a cluster of 12 brokers: the cap cut, and /metrics says how much.
	_, clusters := runner.Stats()
	if len(clusters) != 1 || clusters[0].Cut == "" || clusters[0].Series > 60 || clusters[0].Dropped == 0 {
		t.Errorf("clusters: %+v", clusters)
	}
}

// At 100,000 partitions the frame is built in one pass, from what the
// collection holds, and the API agrees on a sample of every level.
func TestTheFrameAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	big, _ := exportRig(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
	big.c.coll.CollectTopology(big.ctx)
	big.c.coll.CollectOffsets(big.ctx)
	big.clk.Advance(15 * time.Second)
	big.c.coll.CollectOffsets(big.ctx)
	partitions := big.c.coll.Latest().Topology.Counts().Partitions
	var whole export.Frame
	for _, tc := range []struct {
		limit int
		cut   export.Level
	}{{500_000, ""}, {384_000, export.LevelPosition}, {200_000, export.LevelPartition}} {
		begin := time.Now()
		f, err := big.c.ExportFrame(big.ctx, tc.limit)
		took := time.Since(begin)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("max %d: %d series (%d dropped, cut at %q) in %s: %d brokers, %d topics, %d partitions, %d groups, %d pairs, %d positions",
			tc.limit, f.Series, f.Dropped, f.Cut, took, len(f.Brokers), len(f.Topics), len(f.Partitions), len(f.Groups), len(f.Pairs), len(f.Positions))
		if took > 10*time.Second {
			t.Errorf("max %d: %s", tc.limit, took)
		}
		if f.Series > tc.limit || f.Cut != tc.cut || f.Totals.Partitions != partitions || partitions < 100_000 {
			t.Errorf("max %d: series %d, cut at %q, partitions %d of %d", tc.limit, f.Series, f.Cut, f.Totals.Partitions, partitions)
		}
		if tc.cut == "" {
			whole = f
			compareWithTheAPI(t, big, f, max(1, len(f.Partitions)/25))
			continue
		}
		// The levels above the cut are whole, and nothing is lost from the count.
		if len(f.Topics) != len(whole.Topics) || len(f.Groups) != len(whole.Groups) || len(f.Pairs) != len(whole.Pairs) || f.Series+f.Dropped != whole.Series {
			t.Errorf("max %d: %d topics, %d groups, %d pairs, %d+%d series of %d", tc.limit, len(f.Topics), len(f.Groups), len(f.Pairs), f.Series, f.Dropped, whole.Series)
		}
		compareWithTheAPI(t, big, f, max(1, len(f.Partitions)/25))
	}
}

// frameSink keeps the frames of every period it is given.
type frameSink struct {
	mu      sync.Mutex
	periods [][]export.Frame
}

func (*frameSink) Name() string                                     { return "frames" }
func (*frameSink) SendEvents(context.Context, []export.Event) error { return nil }
func (*frameSink) Check(context.Context) error                      { return nil }
func (s *frameSink) SendMetrics(_ context.Context, frames []export.Frame) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.periods = append(s.periods, frames)
	return nil
}

func (s *frameSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.periods)
}

func (s *frameSink) last() export.Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.periods[len(s.periods)-1][0]
}

// A cluster that cannot be reached keeps the frame of its last reading, whose date
// does not move. Its problems must still leave, every period, without the figures
// of its objects, which are old; and when it is read again the whole frame follows.
func TestAnUnreachableClusterStillSendsItsProblems(t *testing.T) {
	r, reg := exportRig(t, "clusters:\n  - id: demo\n    sim: small\n")
	r.run(13)
	sink := &frameSink{}
	const period = 15 * time.Second
	runner := export.NewRunner(config.Export{Interval: period, MaxSeries: 1_000_000}, reg, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), sink)
	reg.SetExport(runner)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() {
		cancel()
		<-done
	}()
	// collect reads the cluster once; send lets a period go by and waits for the
	// runner to be done with it.
	collect := func() {
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
	}
	send := func(want int) export.Frame {
		t.Helper()
		r.clk.BlockUntil(1)
		r.clk.Advance(period)
		// The sink has the period, but the runner is done with it only when its
		// target is free: a clock advanced before would have the next period
		// skipped, as the runner does for a target that is still busy.
		deadline := time.Now().Add(5 * time.Second)
		for {
			sinks, _ := runner.Stats()
			if sink.count() >= want && !sinks[0].Busy {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d periods went, %d expected (busy %v, %d skipped)", sink.count(), want, sinks[0].Busy, sinks[0].PeriodsSkipped)
			}
			time.Sleep(time.Millisecond)
		}
		return sink.last()
	}
	hasFailure := func(f export.Frame) bool {
		for _, p := range f.Problems {
			if p.Kind == diag.KindCollectionFailed {
				return true
			}
		}
		return false
	}

	collect()
	first := send(1)
	if first.Light || len(first.Topics) == 0 || len(first.Brokers) == 0 || hasFailure(first) || first.Failing {
		t.Fatalf("the first period: light %v, %d topics, failing %v", first.Light, len(first.Topics), first.Failing)
	}

	// The cluster stops answering: the reading, and so its date, stand still.
	r.c.coll.SetSource(failing{r.sim})
	collect()
	var stamps []time.Time
	for i := 0; i < 3; i++ {
		f := send(2 + i)
		if !f.Light || !f.Failing || !hasFailure(f) || f.Totals.Severe == 0 || f.Series != 1 {
			t.Fatalf("period %d of the failure: light %v, failing %v, severe %d", i+1, f.Light, f.Failing, f.Totals.Severe)
		}
		if len(f.Brokers) != 0 || len(f.Topics) != 0 || len(f.Partitions) != 0 || len(f.Groups) != 0 || len(f.Positions) != 0 {
			t.Errorf("figures that are old were sent again: %d topics, %d partitions", len(f.Topics), len(f.Partitions))
		}
		if f.Totals.BrokersOnline != export.Unknown || f.Totals.Topics != export.Unknown {
			t.Errorf("counts of a reading that is old: %+v", f.Totals)
		}
		if !f.At.Equal(r.clk.Now()) || !f.At.After(first.At) {
			t.Errorf("stamp %v, the period is at %v and the reading at %v", f.At, r.clk.Now(), first.At)
		}
		stamps = append(stamps, f.At)
	}
	if !stamps[0].Before(stamps[1]) || !stamps[1].Before(stamps[2]) {
		t.Errorf("stamps: %v", stamps)
	}
	if sinks, _ := runner.Stats(); sinks[0].FramesUnchanged != 0 || sinks[0].Errors != 0 {
		t.Errorf("stats: %+v", sinks[0])
	}

	// It answers again: the whole frame goes, with no problem about the collection.
	r.c.coll.SetSource(r.sim)
	collect()
	back := send(5)
	if back.Light || back.Failing || hasFailure(back) || len(back.Topics) == 0 || !back.At.After(first.At) {
		t.Errorf("after the recovery: light %v, failing %v, %d topics", back.Light, back.Failing, len(back.Topics))
	}
}

// A cluster that was never read, because it never answered, still says why.
func TestAClusterNeverReadStillSendsItsProblems(t *testing.T) {
	r := newRig(t)
	r.c.coll.SetSource(failing{r.sim})
	if _, err := r.c.ExportFrame(r.ctx, 1000); err == nil {
		t.Fatal("a frame before the collection tried")
	}
	r.c.coll.CollectTopology(r.ctx)
	f, err := r.c.ExportFrame(r.ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if f.Cluster != "demo" || f.Name != "Demo" || !f.Light || !f.Failing || f.Totals.Severe == 0 || len(f.Problems) == 0 || len(f.Brokers) != 0 {
		t.Errorf("frame: %+v", f)
	}
	if f.Totals.BrokersOnline != export.Unknown {
		t.Errorf("a count of a cluster never read: %+v", f.Totals)
	}
}
