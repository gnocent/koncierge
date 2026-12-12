//go:build bench

package recette

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Criterion 10 of the v16 (the corridor of retention of a group, item 11 of the frame) on a real Kafka, on the bench
// banc-consoles/offsets with the check of the retention every 5 s (compose.topics.yaml; recette/pass-retention.sh
// plays 3.9.2 and 4.4.0). One Koncierge reads the cluster every 2 s without the stream of __consumer_offsets.
//
// The scenario: a topic of two partitions written to at 4 messages a second each, with retention.ms of 3 hours and
// segment.ms of 5 s (so that the log holds 43,200 messages a partition and its start climbs by a segment at a time:
// 10 s of the stream, 40 messages; Kafka closes a segment with the batch that is more than segment.ms after the
// first one of it, and the batches of the filling are 5 s long, so a segment holds two of them). A group of two members, coordinated, reads each partition at 1 message a second, and
// commits after each message: it reads, commits and stays behind, by a lag that grows by 3 messages a second. The
// start catches its position 6 minutes after the run begins on partition 0 and 12 minutes on partition 1: Koncierge
// must say a zone ("danger") and the hour of the catch, then the zone "overrun" and the messages lost.
//
// The oracles are Kafka itself, asked without Koncierge every second: ListOffsets earliest (the start of the log),
// the end, and OffsetFetch of the group. The real instant of the catch is the first sample in which the start is
// past the committed offset.
//
// THE HISTORY THAT IS WRITTEN BEFORE KONCIERGE STARTS. The route does not project with less than 2 hours of data
// (retentionHistory, internal/clusters/retention.go) and a run of 25 minutes cannot give it. So the test writes
// into the store of Koncierge, before it starts, what 2 h 15 min of the same steady regime would have left in the
// coarse series (one point a minute: start, end, position of the group, of the two partitions), ending at the last
// full hour (the block of the hour in progress is rewritten from memory by the first flush of Koncierge, which
// would erase it): the end rises by 4 messages a second, the position by 1, the start by steps of 40 (a segment),
// every value being the line that ends at the offsets that Kafka holds when Koncierge starts (read from Kafka after
// the topic has been filled). The topic itself is filled for real before that: the messages are written with their
// timestamps of the stream (record i at its date, 4 a second), the oldest ones, older than the retention, being
// purged by the broker, so that the log holds 3 hours of the stream and its start is the real start of Kafka.
// Nothing in the product is changed or switched on for it: the route finds the series where the collection leaves
// them. Between the end of the history and the start of Koncierge (up to an hour) there is no point, as there is
// none when Koncierge was stopped.
//
// The facts that the run finds out are logged as "fact: ..." lines.

const (
	rtTopic = "ret-t"
	rtGroup = "ret-g"
	rtParts = 2

	rtWrite = 4 // messages a second written to each partition
	rtRead  = 1 // messages a second read (and committed) from each partition

	rtSegmentCfg = 5 * time.Second  // segment.ms
	rtSegment    = 10 * time.Second // a segment of the log, as it comes out of the filling (checked on the run)
	rtWindow     = 3 * time.Hour    // retention.ms
	rtHistory    = 2*time.Hour + 15*time.Minute
	// rtSlack is how much older than the history the stream is written: the history ends at the last full hour, up
	// to an hour before Koncierge starts.
	rtSlack = time.Hour + 5*time.Minute
	// rtBatch is the records of a batch written during the filling: 5 s of the stream (a batch is never cut in
	// two segments).
	rtBatch = 5 * rtWrite

	// rtTol is what the hour announced may be off the real instant: a segment, and a reading of Koncierge. The start
	// climbs by steps of a segment while the position climbs smoothly, so that, the position gaining on it by 3
	// messages a second where it climbs by 4, a step of 40 messages is 13 s of the hour (a segment, times 4 over 3):
	// the segment of the tolerance is that one.
	rtTol = rtSegment*rtWrite/(rtWrite-rtRead) + 2*time.Second
	// rtTolAt is what the date of a catch that has happened (overrun_at) may be off the real instant: a minute and a
	// half, as the unit tests of the route (near): it is interpolated between the readings that stand on each side
	// of it, which are up to 5 minutes apart, and the group that reads again from the start of the log after the
	// catch (a consumer does) breaks the line that the interpolation draws.
	rtTolAt = 90 * time.Second
	// rtTolLost is what the messages lost may be off the range that the oracle gave in the window of the reading:
	// a segment of messages.
	rtTolLost = rtWrite * 10
	// rtEdge is how close to each other (messages) the start and the position are said to be about to cross.
	rtEdge = 8
)

// rtDelta is how long after the start of the run the start of the log catches the position, by partition.
var rtDelta = [rtParts]time.Duration{6 * time.Minute, 12 * time.Minute}

// --- the topic ------------------------------------------------------------------------------

func (b *offsBench) rtConfig(topic string, kv map[string]string) {
	b.t.Helper()
	var cfg []kadm.AlterConfig
	for k, v := range kv {
		cfg = append(cfg, kadm.AlterConfig{Op: kadm.SetConfig, Name: k, Value: &v})
	}
	rs, err := b.adm.AlterTopicConfigs(context.Background(), cfg, topic)
	if err == nil {
		for _, r := range rs {
			if r.Err != nil {
				err = fmt.Errorf("%s: %w (%s)", r.Name, r.Err, r.ErrMessage)
			}
		}
	}
	if err != nil {
		b.t.Fatalf("alter %v of %s: %v", kv, topic, err)
	}
	waitFor(b.t, "the settings "+fmt.Sprint(kv), 30*time.Second, func() bool {
		rcs, err := b.adm.DescribeTopicConfigs(context.Background(), topic)
		if err != nil {
			return false
		}
		rc, err := rcs.On(topic, nil)
		if err != nil {
			return false
		}
		got := 0
		for _, c := range rc.Configs {
			if v, ok := kv[c.Key]; ok && c.MaybeValue() == v {
				got++
			}
		}
		return got == len(kv)
	})
}

// rtFill writes n records on every partition, the last one at `end`, 4 a second back in time, in batches of
// `batch` records (a batch is one request, and lands in one segment), one goroutine by partition.
func (b *offsBench) rtFill(first, n, total int, end time.Time, batch int) {
	b.t.Helper()
	var wg sync.WaitGroup
	errs := make([]error, rtParts)
	for p := 0; p < rtParts; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := first; i < first+n; i += batch {
				recs := make([]*kgo.Record, 0, batch)
				for j := i; j < min(i+batch, first+n); j++ {
					// Record j of `total`: the last one is at `end`, the others 250 ms apart before it.
					at := end.Add(-time.Duration(total-1-j) * time.Second / rtWrite)
					recs = append(recs, &kgo.Record{Topic: rtTopic, Partition: int32(p), Value: []byte(fmt.Sprintf("r%d", j)), Timestamp: at})
				}
				if err := b.prod.ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
					errs[p] = fmt.Errorf("partition %d at %d: %w", p, i, err)
					return
				}
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			b.t.Fatalf("filling %s: %v", rtTopic, err)
		}
	}
}

// rtLive writes to the two partitions at the pace of the stream until the context ends.
func (b *offsBench) rtLive(ctx context.Context) {
	go func() {
		tick := time.NewTicker(time.Second / rtWrite)
		defer tick.Stop()
		for n := 0; ; n++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			for p := 0; p < rtParts; p++ {
				b.prod.Produce(ctx, &kgo.Record{Topic: rtTopic, Partition: int32(p), Value: []byte(fmt.Sprintf("live%d", n))}, nil)
			}
		}
	}()
}

// rtOffsets reads the start, the end and the committed offset of each partition, and the time in the middle of the
// three requests.
func (b *offsBench) rtOffsets() (s rtSample, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	t0 := time.Now()
	starts, err := b.adm.ListStartOffsets(ctx, rtTopic)
	if err != nil {
		return s, err
	}
	ends, err := b.adm.ListEndOffsets(ctx, rtTopic)
	if err != nil {
		return s, err
	}
	com, err := b.adm.FetchOffsets(ctx, rtGroup)
	if err != nil {
		return s, err
	}
	s.at = t0.Add(time.Since(t0) / 2)
	for p := range s.commit {
		s.commit[p] = -1
	}
	starts.Each(func(o kadm.ListedOffset) {
		if o.Err == nil && int(o.Partition) < rtParts {
			s.start[o.Partition] = o.Offset
		}
	})
	ends.Each(func(o kadm.ListedOffset) {
		if o.Err == nil && int(o.Partition) < rtParts {
			s.end[o.Partition] = o.Offset
		}
	})
	com.Each(func(o kadm.OffsetResponse) {
		if o.Err == nil && o.Topic == rtTopic && int(o.Partition) < rtParts {
			s.commit[o.Partition] = o.At
		}
	})
	return s, nil
}

// rtSample is what Kafka says at an instant.
type rtSample struct {
	at                 time.Time
	start, end, commit [rtParts]int64
}

// rtOracle samples Kafka every second.
type rtOracle struct {
	mu      sync.Mutex
	samples []rtSample
}

func (b *offsBench) rtSampling(ctx context.Context) *rtOracle {
	o := &rtOracle{}
	done := make(chan struct{})
	b.t.Cleanup(func() { <-done })
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			if s, err := b.rtOffsets(); err == nil {
				o.mu.Lock()
				o.samples = append(o.samples, s)
				o.mu.Unlock()
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return o
}

func (o *rtOracle) all() []rtSample {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.samples)
}

// crossing is the first sample in which the start of partition p is past the committed offset, and the first from
// which it stays so until the last sample (the start climbs by steps while the position climbs smoothly: for a
// moment it is caught, then read past again).
func (o *rtOracle) crossing(p int) (first, sustained time.Time, found bool) {
	ss := o.all()
	for _, s := range ss {
		if s.commit[p] >= 0 && s.start[p] > s.commit[p] {
			if !found {
				first, found = s.at, true
			}
			if sustained.IsZero() {
				sustained = s.at
			}
		} else {
			sustained = time.Time{}
		}
	}
	return first, sustained, found
}

// window says, of the samples of the oracle between two instants, whether the start of partition p was past the
// position in some, not past in some, and the least and the most of (start - position) in them.
func (o *rtOracle) window(p int, from, to time.Time) (past, notPast bool, lo, hi int64) {
	first := true
	for _, s := range o.all() {
		if s.at.Before(from) || s.at.After(to) || s.commit[p] < 0 {
			continue
		}
		d := s.start[p] - s.commit[p]
		if d > 0 {
			past = true
		} else {
			notPast = true
		}
		if first {
			lo, hi, first = d, d, false
		}
		lo, hi = min(lo, d), max(hi, d)
	}
	return
}

// distance is, of the samples of the oracle between two instants, the least that the start and the position of
// partition p are off two offsets read together (the larger of the two differences).
func (o *rtOracle) distance(p int, from, to time.Time, start, commit int64) int64 {
	best := int64(math.MaxInt64)
	for _, s := range o.all() {
		if s.at.Before(from) || s.at.After(to) || s.commit[p] < 0 {
			continue
		}
		best = min(best, max(absI(s.start[p]-start), absI(s.commit[p]-commit)))
	}
	return best
}

// trace is the start and the position of partition p every `every` between two instants, as the oracle read them.
func (o *rtOracle) trace(p int, from, to time.Time, every time.Duration) string {
	var out []string
	for at := from; !at.After(to); at = at.Add(every) {
		var best *rtSample
		for _, s := range o.all() {
			if best == nil || absDur(s.at.Sub(at)) < absDur(best.at.Sub(at)) {
				s := s
				best = &s
			}
		}
		out = append(out, fmt.Sprintf("%s=%d/%d", at.Format("05"), best.start[p], best.commit[p]))
	}
	return strings.Join(out, " ")
}

// rtLastBoth is the start and the position of the last step of an answer where both are read.
func rtLastBoth(it rtItem) (start, commit int64, ok bool) {
	for i := min(len(it.Start), len(it.Commit)) - 1; i >= 0; i-- {
		if it.Start[i] >= 0 && it.Commit[i] >= 0 {
			return it.Start[i], it.Commit[i], true
		}
	}
	return 0, 0, false
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// --- the history written before Koncierge starts ----------------------------------------------

// rtHistorySeed writes the coarse series of the two partitions, from `first` to `last` (a full hour, seconds):
// the lines that end at the offsets that Kafka holds at t0 (its start s0 by steps of a segment, its end e0, the
// position c0 of the group), one point a minute. It stops the test when a value would be negative or the lag
// would be negative somewhere in it: the regime would not be one that could have been.
func rtHistorySeed(t *testing.T, dataDir string, first, last int64, t0 time.Time, s0, e0, c0 [rtParts]int64) {
	t.Helper()
	ctx := context.Background()
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	h, err := store.OpenHistory(ctx, dataDir, tvCluster, clock.Real{}, ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	t0s := float64(t0.UnixNano()) / 1e9
	seg := rtSegment.Seconds()
	step := int64(collector.StepCoarse)
	for p := 0; p < rtParts; p++ {
		lines := map[string]func(at float64) int64{
			collector.KindStart: func(at float64) int64 {
				return s0[p] - int64(math.Ceil((t0s-at)/seg))*int64(rtWrite*seg)
			},
			collector.KindEnd:    func(at float64) int64 { return e0[p] - int64(math.Round(rtWrite*(t0s-at))) },
			collector.KindCommit: func(at float64) int64 { return c0[p] - int64(math.Round(rtRead*(t0s-at))) },
		}
		keys := map[string]string{
			collector.KindStart:  source.PartitionKey(rtTopic, int32(p)),
			collector.KindEnd:    source.PartitionKey(rtTopic, int32(p)),
			collector.KindCommit: source.CommitKey(rtGroup, rtTopic, int32(p)),
		}
		for kind, f := range lines {
			var blocks []store.SeriesBlock
			for hour := series.HourStart(first); hour < last; hour += 3600 {
				vals := make([]int64, 3600/step)
				for i := range vals {
					vals[i] = series.Missing
					if at := hour + int64(i)*step; at >= first && at < last {
						// The reading of a slot is taken in its first seconds.
						vals[i] = f(float64(at) + 1)
						if vals[i] < 0 {
							t.Fatalf("history of %s on %d: %d at %s is negative: the topic does not hold the stream that goes that far back", kind, p, vals[i], time.Unix(at, 0))
						}
					}
				}
				blocks = append(blocks, store.SeriesBlock{Key: keys[kind], Start: hour, Step: int32(step), Data: series.Encode(hour, int32(step), vals)})
			}
			if err := h.PutSeries(ctx, kind, blocks); err != nil {
				t.Fatal(err)
			}
		}
		// The lag of the group at the beginning of the history: it must not have been negative.
		if lag := f2(lines[collector.KindEnd], lines[collector.KindCommit], float64(first)+1); lag < 0 {
			t.Fatalf("history on partition %d: the group would be ahead of the end by %d at %s", p, -lag, time.Unix(first, 0))
		}
	}
}

func f2(a, b func(float64) int64, at float64) int64 { return a(at) - b(at) }

// --- what the API says ---------------------------------------------------------------------

type rtItem struct {
	Topic        string   `json:"topic"`
	Partition    int32    `json:"partition"`
	Start        []int64  `json:"start"`
	Commit       []int64  `json:"commit"`
	Zone         string   `json:"zone"`
	OverrunAt    int64    `json:"overrun_at"`
	OverrunOpen  bool     `json:"overrun_open"`
	Eta          int64    `json:"eta"`
	Lost         int64    `json:"lost"`
	PurgeRate    *float64 `json:"purge_rate"`
	ReadRate     *float64 `json:"read_rate"`
	NoOverrun    bool     `json:"no_overrun"`
	NoProjection string   `json:"no_projection"`
	HistoryMs    *int64   `json:"history_ms"`
}

type rtNext struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	At        int64  `json:"at"`
}

type rtRoute struct {
	At    int64    `json:"at"`
	Total int      `json:"total"`
	Items []rtItem `json:"items"`

	Topics []struct {
		Topic       string `json:"topic"`
		RetentionMs int64  `json:"retention_ms"`
		SegmentMs   int64  `json:"segment_ms"`
		Compacted   bool   `json:"compacted"`
	} `json:"topics"`
	Summary struct {
		Zones struct {
			Overrun int `json:"overrun"`
			Danger  int `json:"danger"`
			Risk    int `json:"risk"`
		} `json:"zones"`
		Lost int64   `json:"lost"`
		Next *rtNext `json:"next"`
	} `json:"summary"`
}

func (r rtRoute) item(p int) (rtItem, bool) {
	for _, it := range r.Items {
		if int(it.Partition) == p {
			return it, true
		}
	}
	return rtItem{}, false
}

// rtPoll is an answer of the route, and when it was asked.
type rtPoll struct {
	at    time.Time
	route rtRoute
}

// rtIssue is what the problem retention_risk says of the group at an instant.
type rtIssue struct {
	at      time.Time
	raised  bool
	overrun int
	next    *rtNext
}

type rtPolling struct {
	mu     sync.Mutex
	routes []rtPoll
	issues []rtIssue
}

// rtWatch asks the route and the problems every 2 s, as a screen that stays open would.
func rtWatch(t *testing.T, s *server) *rtPolling {
	p := &rtPolling{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); <-done })
	go func() {
		defer close(done)
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			t0 := time.Now()
			var route rtRoute
			if stkGetJSON(s.addr, "/api/v1/clusters/"+tvCluster+"/groups/"+rtGroup+"/retention?all=1", &route) {
				p.mu.Lock()
				p.routes = append(p.routes, rtPoll{t0.Add(time.Since(t0) / 2), route})
				p.mu.Unlock()
			}
			t1 := time.Now()
			var issues issuesOut
			if stkGetJSON(s.addr, "/api/v1/clusters/"+tvCluster+"/issues", &issues) {
				is := rtIssue{at: t1.Add(time.Since(t1) / 2)}
				if iss := issues.of("retention_risk"); iss != nil {
					for _, it := range iss.Items {
						if it.Name == rtGroup {
							is.raised, is.overrun = true, it.Overrun
							if it.Next != nil {
								is.next = &rtNext{it.Next.Topic, it.Next.Partition, it.Next.At}
							}
						}
					}
				}
				p.mu.Lock()
				p.issues = append(p.issues, is)
				p.mu.Unlock()
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return p
}

func (p *rtPolling) allRoutes() []rtPoll {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.routes)
}

func (p *rtPolling) allIssues() []rtIssue {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.issues)
}

// --- the members ---------------------------------------------------------------------------

// rtMember is a member of the group that reads at `rate` messages a second and commits after each one.
func (b *offsBench) rtMember(ctx context.Context, client string, rate int) {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID(client), kgo.ConsumerGroup(rtGroup), kgo.ConsumeTopics(rtTopic),
		kgo.Balancers(kgo.RangeBalancer()), kgo.DisableAutoCommit(), kgo.HeartbeatInterval(time.Second))
	if err != nil {
		b.t.Fatal(err)
	}
	done := make(chan struct{})
	b.t.Cleanup(func() { <-done; cl.Close() })
	go func() {
		defer close(done)
		period := time.Second / time.Duration(rate)
		next := time.Now()
		for ctx.Err() == nil {
			fs := cl.PollRecords(ctx, 5)
			if fs.IsClientClosed() {
				return
			}
			fs.EachRecord(func(r *kgo.Record) {
				if ctx.Err() != nil {
					return
				}
				if d := time.Until(next); d > 0 {
					select {
					case <-time.After(d):
					case <-ctx.Done():
						return
					}
				}
				// A fixed schedule: the rate is the one asked, whatever a commit costs.
				if next = next.Add(period); time.Until(next) < -2*period {
					next = time.Now()
				}
				cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				cl.CommitRecords(cctx, r)
				cancel()
			})
		}
	}()
}

// --- the test --------------------------------------------------------------------------------

func TestRetentionOnARealKafka(t *testing.T) {
	b := tvUp(t)
	image := b.image

	// The topic: the settings of the scenario, with a segment of an hour until the old part is written (it is
	// written in a few segments that the retention purges as soon as the first batch of the recent part closes
	// the last of them).
	b.tvTopicWith(rtTopic, rtParts, map[string]string{
		"retention.ms":         fmt.Sprint(rtWindow.Milliseconds()),
		"segment.ms":           fmt.Sprint(time.Hour.Milliseconds()),
		"segment.index.bytes":  "65536",
		"file.delete.delay.ms": "1000",
	})
	oldSpan := rtHistory + rtSlack // the stream older than the retention that the history will need
	total := int((rtWindow + oldSpan).Seconds()) * rtWrite
	recent := int((rtWindow + 5*time.Minute).Seconds()) * rtWrite
	old := total - recent
	tp := time.Now() // the stream ends here; the records are written for the next minute or two
	fillStart := time.Now()
	b.rtFill(0, old, total, tp, 2000)
	b.rtConfig(rtTopic, map[string]string{"segment.ms": fmt.Sprint(rtSegmentCfg.Milliseconds())})
	b.rtFill(old, recent, total, tp, rtBatch)
	t.Logf("fact: %d messages written to each of the %d partitions in %s (the stream of %s, the oldest %s of it older than the retention of %s)",
		total, rtParts, time.Since(fillStart).Round(time.Second), (rtWindow + oldSpan).Round(time.Minute), oldSpan.Round(time.Minute), rtWindow)

	// The stream goes on from here, as the producers of the topic would.
	liveCtx, stopLive := context.WithCancel(context.Background())
	defer stopLive()
	b.rtLive(liveCtx)

	// The retention purges the old part: the start is past it on both partitions, and stays so for two checks.
	waitFor(t, "the retention to purge the old part", 3*time.Minute, func() bool {
		s, err := b.rtOffsets()
		if err != nil {
			return false
		}
		for p := 0; p < rtParts; p++ {
			if s.start[p] < int64(old) {
				return false
			}
		}
		return true
	})
	time.Sleep(12 * time.Second)

	// The offsets of Kafka, which the history and the position of the group are built on.
	t0 := time.Now()
	base, err := b.rtOffsets()
	if err != nil {
		t.Fatal(err)
	}
	t0 = base.at
	var c0 [rtParts]int64
	for p := 0; p < rtParts; p++ {
		// The group reads rtRead where the start climbs rtWrite: it is caught rtDelta[p] from now.
		c0[p] = base.start[p] + int64(rtWrite-rtRead)*int64(rtDelta[p].Seconds())
		held := base.end[p] - base.start[p]
		want := int64(rtWindow.Seconds()) * rtWrite
		t.Logf("fact: partition %d at the start of the run: start %d, end %d (%d messages held, %d expected for %s), the group at %d (%d behind)",
			p, base.start[p], base.end[p], held, want, rtWindow, c0[p], base.end[p]-c0[p])
		if d := held - want; d < -4*rtWrite*int64(rtSegment.Seconds()) || d > rtWrite*(360+int64(rtSegment.Seconds())*4) {
			t.Fatalf("partition %d holds %d messages, %d expected (3 hours of the stream): the filling did not give the stream wanted", p, held, want)
		}
	}
	last := base.at.Unix() / 3600 * 3600
	first := last - int64(rtHistory/time.Second)

	// The group has no member yet: its position is committed as a tool does. Then its members, each at its pace.
	offs := kadm.Offsets{}
	for p := 0; p < rtParts; p++ {
		offs.Add(kadm.Offset{Topic: rtTopic, Partition: int32(p), At: c0[p]})
	}
	if rs, err := b.adm.CommitOffsets(context.Background(), rtGroup, offs); err != nil {
		t.Fatal(err)
	} else if err := rs.Error(); err != nil {
		t.Fatalf("commit of the group: %v", err)
	}
	memCtx, stopMembers := context.WithCancel(context.Background())
	defer stopMembers()
	b.rtMember(memCtx, "ret-m1", rtRead)
	b.rtMember(memCtx, "ret-m2", rtRead)

	oracle := b.rtSampling(memCtx)

	// Koncierge, with the history in its store.
	s := tvKoncierge(t, func(dataDir string) {
		rtHistorySeed(t, dataDir, first, last, t0, base.start, base.end, c0)
	})
	launch := time.Now()
	t.Logf("fact: Koncierge started %s after the offsets were read; the history written goes from %s to %s (%s, %d points a series), without a point from then to the start of Koncierge (%s)",
		launch.Sub(t0).Round(time.Second), time.Unix(first, 0).Format("15:04"), time.Unix(last, 0).Format("15:04"), rtHistory, (last-first)/60, launch.Sub(time.Unix(last, 0)).Round(time.Second))
	poll := rtWatch(t, s)

	// The projection is made, with the history injected and the readings of the run, before the catch.
	waitFor(t, "a projection on both partitions", 4*time.Minute, func() bool {
		rs := poll.allRoutes()
		if len(rs) == 0 {
			return false
		}
		r := rs[len(rs)-1].route
		for p := 0; p < rtParts; p++ {
			if it, ok := r.item(p); !ok || (it.Zone != "danger" && it.Zone != "risk" && it.Zone != "overrun") {
				return false
			}
		}
		return true
	})
	t.Logf("fact: the first projection on both partitions %s after Koncierge started", time.Since(launch).Round(time.Second))

	// Until the start of the log has caught the position of both partitions (at most 5 minutes late).
	deadline := t0.Add(rtDelta[rtParts-1] + 5*time.Minute)
	for time.Now().Before(deadline) {
		_, _, a := oracle.crossing(0)
		_, _, c := oracle.crossing(rtParts - 1)
		if a && c {
			break
		}
		time.Sleep(2 * time.Second)
	}
	var cross, sustained [rtParts]time.Time
	for p := 0; p < rtParts; p++ {
		f, su, ok := oracle.crossing(p)
		if !ok {
			t.Fatalf("the start of partition %d did not pass the position of the group in %s (at most %s expected)", p, time.Since(t0).Round(time.Second), rtDelta[p])
		}
		cross[p], sustained[p] = f, su
		t.Logf("fact: partition %d: the start passed the position at %s, %s after the offsets were read (%s expected); it stays past from %s (+%s)",
			p, f.Format("15:04:05"), f.Sub(t0).Round(time.Second), rtDelta[p], su.Format("15:04:05"), su.Sub(f).Round(time.Second))
	}
	// The answers settle for 2 minutes after the second catch, and the problem retention_risk is kept 5 minutes by
	// the server: wait for its item to say both partitions, at most 6.5 minutes after the second catch.
	settled := cross[rtParts-1].Add(2*time.Minute + 10*time.Second)
	for time.Now().Before(cross[rtParts-1].Add(6*time.Minute + 30*time.Second)) {
		if time.Now().After(settled) {
			if is := poll.allIssues(); len(is) > 0 && is[len(is)-1].overrun >= rtParts {
				break
			}
		}
		time.Sleep(2 * time.Second)
	}
	for p := 0; p < rtParts; p++ {
		_, sustained[p], _ = oracle.crossing(p)
	}
	// The size of the steps of the start, as Kafka made them.
	if gap := rtStairs(t, oracle); gap < rtSegment-2*time.Second || gap > rtSegment+2*time.Second {
		t.Errorf("the start climbs every %s, not every %s: the tolerance (a segment and a reading) rests on that", gap, rtSegment)
	}

	// --- before the catch: the zone and the hour announced ---
	routes := poll.allRoutes()
	for p := 0; p < rtParts; p++ {
		var devs []time.Duration
		var wrongZone []string
		first := launch.Add(150 * time.Second)
		for _, r := range routes {
			if r.at.Before(first) || r.at.After(cross[p].Add(-5*time.Second)) {
				continue
			}
			it, ok := r.route.item(p)
			if !ok {
				wrongZone = append(wrongZone, fmt.Sprintf("%s: absent", r.at.Format("15:04:05")))
				continue
			}
			if it.Zone != "danger" || it.NoProjection != "" || it.OverrunAt == 0 {
				wrongZone = append(wrongZone, fmt.Sprintf("%s: zone %q projection %q at %d", r.at.Format("15:04:05"), it.Zone, it.NoProjection, it.OverrunAt))
				continue
			}
			devs = append(devs, time.UnixMilli(it.OverrunAt).Sub(cross[p]))
		}
		if len(wrongZone) > 0 {
			t.Errorf("partition %d: %d answers between 2.5 minutes after the start and the catch are not a danger with a date, the first: %v", p, len(wrongZone), wrongZone[:min(3, len(wrongZone))])
		}
		if len(devs) == 0 {
			t.Errorf("partition %d: no answer with a projection before the catch", p)
			continue
		}
		mn, mx, sum := devs[0], devs[0], time.Duration(0)
		for _, d := range devs {
			mn, mx, sum = min(mn, d), max(mx, d), sum+d
		}
		lastDev := devs[len(devs)-1]
		t.Logf("fact: partition %d, the hour announced (overrun_at, zone danger) against the real catch, over %d answers from 2.5 minutes after the start to the catch: from %s to %s, mean %s, the last %s before the catch: %s (tolerance %s)",
			p, len(devs), mn.Round(time.Second), mx.Round(time.Second), (sum / time.Duration(len(devs))).Round(time.Second), cross[p].Sub(rtLastBefore(routes, p, cross[p])).Round(time.Second), lastDev.Round(time.Second), rtTol)
		// Within the tolerance in 98 % of the answers, and never off by more than twice that (an answer now and then
		// rests on a reading taken as the position was moving by a batch).
		outside := 0
		for _, d := range devs {
			if absDur(d) > rtTol {
				outside++
			}
		}
		t.Logf("fact: partition %d, %d of the %d answers are off the real catch by more than %s", p, outside, len(devs), rtTol)
		if outside*50 > len(devs) || absDur(mn) > 2*rtTol || absDur(mx) > 2*rtTol {
			t.Errorf("partition %d: the hour announced is off the real catch by %s to %s, %d of %d answers beyond %s (98 %% within, none beyond twice that, allowed)", p, mn.Round(time.Second), mx.Round(time.Second), outside, len(devs), rtTol)
		}
		rtPerMinute(t, routes, p, cross[p], launch)
	}
	// The first announcement in danger, before the catch.
	for p := 0; p < rtParts; p++ {
		for _, r := range routes {
			if it, ok := r.route.item(p); ok && it.Zone == "danger" {
				t.Logf("fact: partition %d: the zone danger was first said %s after Koncierge started, %s before the catch (eta %s; purge %.0f/h read %.0f/h)",
					p, r.at.Sub(launch).Round(time.Second), cross[p].Sub(r.at).Round(time.Second), time.UnixMilli(it.OverrunAt).Format("15:04:05"), rtF(it.PurgeRate), rtF(it.ReadRate))
				break
			}
		}
	}

	// The trace of partition 0 in Kafka, every 10 s from 60 s before its catch to 5 minutes after.
	{
		var lines []string
		for off := -60; off <= 300; off += 10 {
			at := cross[0].Add(time.Duration(off) * time.Second)
			var near *rtSample
			for _, sm := range oracle.all() {
				if near == nil || absDur(sm.at.Sub(at)) < absDur(near.at.Sub(at)) {
					sm := sm
					near = &sm
				}
			}
			lines = append(lines, fmt.Sprintf("%+d:%d/%d/%d", off, near.start[0], near.commit[0], near.end[0]))
		}
		t.Logf("fact: partition 0 in Kafka (start/position/end) every 10 s around its catch: %s", strings.Join(lines, " "))
	}
	// What Kafka and the route said in the minutes around each catch.
	for p := 0; p < rtParts; p++ {
		var lines []string
		for _, off := range []int{-60, -30, 0, 30, 60, 90, 120, 180, 240} {
			at := cross[p].Add(time.Duration(off) * time.Second)
			past, notPast, lo, hi := oracle.window(p, at, at.Add(time.Second))
			_ = past
			_ = notPast
			lines = append(lines, fmt.Sprintf("%+ds: %d..%d", off, lo, hi))
		}
		t.Logf("fact: partition %d, start - position in Kafka around the catch: %s", p, strings.Join(lines, ", "))
		lines = lines[:0]
		for _, r := range routes {
			if r.at.Before(cross[p].Add(50*time.Second)) || r.at.After(cross[p].Add(200*time.Second)) {
				continue
			}
			if it, ok := r.route.item(p); ok {
				lines = append(lines, fmt.Sprintf("%+ds %s at %+ds lost %d", int(r.at.Sub(cross[p]).Seconds()), it.Zone, int(time.UnixMilli(it.OverrunAt).Sub(cross[p]).Seconds()), it.Lost))
			}
		}
		t.Logf("fact: partition %d, the answers from 50 s to 200 s after the catch (zone, overrun_at less the catch, lost): %s", p, strings.Join(lines, "; "))
	}

	// For a few answers after the catch, the messages lost against what Kafka said each 2 s from the beginning of the
	// minute of the reading.
	for p := 0; p < rtParts; p++ {
		n := 0
		for _, r := range routes {
			if r.at.Before(cross[p].Add(70*time.Second)) || n >= 6 {
				continue
			}
			it, ok := r.route.item(p)
			if !ok {
				continue
			}
			n++
			reading := time.Unix((r.route.At/1000-2)/60*60, 0)
			var lines []string
			for off := -2; off <= 14; off += 2 {
				at := reading.Add(time.Duration(off) * time.Second)
				_, _, lo, _ := oracle.window(p, at, at.Add(900*time.Millisecond))
				lines = append(lines, fmt.Sprintf("%+d:%d", off, lo))
			}
			t.Logf("fact: partition %d, answer %+ds after the catch, lost %d, Kafka (start - position) from the beginning of the minute of its reading: %s", p, int(r.at.Sub(cross[p]).Seconds()), it.Lost, strings.Join(lines, " "))
		}
	}

	// --- after the catch: the zone, the date, the messages lost ---
	// The group, caught, reads again from the start of the log and is caught again some minutes later, so that the
	// start is past the position only at times: each answer is judged against what Kafka said, second by second,
	// when the point it rests on was taken (the first reading of its minute, within 16 s of its beginning). Where
	// the oracle is not of one mind in that window, the answer is not judged.
	for p := 0; p < rtParts; p++ {
		judged, overrunOK, notOverrun := 0, 0, 0
		var bad []string
		var worstAt, worstFirst time.Duration // the date of the catch, in the first answer that says it and at the worst of all
		firstSeen := false
		var worstMsgs int64
		worstDetail := ""
		for _, r := range routes {
			if r.at.Before(cross[p].Add(65 * time.Second)) {
				continue
			}
			it, ok := r.route.item(p)
			if !ok {
				continue
			}
			// The point that the answer rests on is the first reading of its minute (within 16 s of its beginning,
			// 2 s apart): only the answers of the last 40 s of a minute are judged, where it is surely taken.
			if r.route.At/1000%60 < 20 {
				continue
			}
			reading := time.Unix(r.route.At/1000/60*60, 0)
			past, notPast, lo, hi := oracle.window(p, reading.Add(-2*time.Second), reading.Add(16*time.Second))
			// A margin of 8 messages: the position and the start are read at the same instant by nobody.
			switch {
			case !past && !notPast, lo <= rtEdge && hi >= -rtEdge:
				continue // no sample in the window, or the start and the position are about to cross
			case hi < -rtEdge:
				notOverrun++
				judged++
				if it.Zone == "overrun" {
					bad = append(bad, fmt.Sprintf("%s: overrun, lost %d, the start is not past the position at %s", r.at.Format("15:04:05"), it.Lost, reading.Format("15:04:05")))
				}
				continue
			case lo <= rtEdge:
				continue // it changes sides in the window
			}
			judged++
			if it.Zone != "overrun" {
				bad = append(bad, fmt.Sprintf("%s: zone %q, the start is past the position at %s", r.at.Format("15:04:05"), it.Zone, reading.Format("15:04:05")))
				continue
			}
			overrunOK++
			// The messages lost are the start less the position, at the reading that the point rests on: the offsets of
			// the last step (start and position), which Kafka held together at some second of the window of the
			// reading, to the message near, and their difference.
			S, C, ok := rtLastBoth(it)
			if !ok || it.Lost != S-C {
				bad = append(bad, fmt.Sprintf("%s: lost %d, start %d position %d", r.at.Format("15:04:05"), it.Lost, S, C))
				continue
			}
			dist := oracle.distance(p, reading.Add(-2*time.Second), reading.Add(16*time.Second), S, C)
			if dist > worstMsgs {
				worstMsgs = dist
				worstDetail = fmt.Sprintf("the answer of %s (view %s): start %d position %d lost %d; Kafka every 5 s from 70 s before the minute to 20 s after (start/position): %s",
					r.at.Format("15:04:05"), time.UnixMilli(r.route.At).Format("15:04:05"), S, C, it.Lost, oracle.trace(p, reading.Add(-70*time.Second), reading.Add(20*time.Second), 5*time.Second))
			}
			if dev := time.UnixMilli(it.OverrunAt).Sub(cross[p]); absDur(dev) > absDur(worstFirst) {
				worstFirst = dev
			}
			// The date of the catch is judged on the first answer that says it (the pace of the start and of the
			// position changes afterwards, and the date is interpolated between the steps of 5 minutes).
			if !firstSeen {
				firstSeen = true
				worstAt = time.UnixMilli(it.OverrunAt).Sub(cross[p])
			}
		}
		if overrunOK == 0 {
			t.Errorf("partition %d: no answer to judge as an overrun after the catch (%d judged)", p, judged)
			continue
		}
		t.Logf("fact: partition %d after the catch: %d answers judged against the oracle from 65 s after the catch, %d of them an overrun in the oracle (all said overrun: %v), %d not; the date of the catch (overrun_at) is off the real one by %s in the first answer that says it, and by %s at the worst of all the answers (the pace of the start and of the position changes, see the trace above); the start and the position behind the messages lost (the last step of the answer) are off the nearest pair that Kafka held together in the window of the reading by %d messages at the worst (a segment: %d), and the messages lost are their difference",
			p, judged, overrunOK, len(bad) == 0, notOverrun, worstAt.Round(time.Second), worstFirst.Round(time.Second), worstMsgs, rtWrite*int64(rtSegment.Seconds()))
		if len(bad) > 0 {
			t.Errorf("partition %d: %d answers after the catch disagree with the oracle, the first: %v", p, len(bad), bad[:min(3, len(bad))])
		}
		if worstDetail != "" {
			t.Logf("fact: partition %d, the worst answer for the start and the position: %s", p, worstDetail)
		}
		if worstMsgs > rtTolLost {
			t.Errorf("partition %d: the start and the position behind the messages lost are off what Kafka held by %d (at most %d allowed)", p, worstMsgs, rtTolLost)
		}
		if absDur(worstAt) > rtTolAt {
			t.Errorf("partition %d: the date of the catch is off the real one by %s (at most %s allowed)", p, worstAt.Round(time.Second), rtTolAt)
		}
	}
	if r := routes[len(routes)-1].route; r.Summary.Zones.Danger != 0 || r.Summary.Zones.Risk != 0 || r.Summary.Next != nil {
		t.Errorf("the summary at the end should say no danger, no risk, no next: %+v", r.Summary)
	} else {
		var sum int64
		for _, it := range r.Items {
			sum += it.Lost
		}
		t.Logf("fact: the summary at the end: %d overrun, %d messages lost (the sum of the partitions: %d; the oracle at its last sample: %d)", r.Summary.Zones.Overrun, r.Summary.Lost, sum, rtLostNow(oracle))
		if sum != r.Summary.Lost {
			t.Errorf("the summary says %d messages lost, the partitions %d", r.Summary.Lost, sum)
		}
	}
	if r := routes[len(routes)-1].route; len(r.Topics) != 1 || r.Topics[0].RetentionMs != rtWindow.Milliseconds() || r.Topics[0].SegmentMs != rtSegmentCfg.Milliseconds() {
		t.Errorf("the topic of the route should say retention %d ms and segment %d ms: %+v", rtWindow.Milliseconds(), rtSegmentCfg.Milliseconds(), r.Topics)
	}

	// --- the problem retention_risk ---
	issues := poll.allIssues()
	rtIssueFacts(t, issues, cross, sustained, routes)

	t.Logf("fact: image %s", image)
}

// rtF reads a rate.
func rtF(f *float64) float64 {
	if f == nil {
		return math.NaN()
	}
	return *f
}

// rtOutside is how far an instant is from the interval [a, b]: 0 inside it.
func rtOutside(at, a, b time.Time) time.Duration {
	switch {
	case at.Before(a):
		return at.Sub(a)
	case at.After(b):
		return at.Sub(b)
	}
	return 0
}

func absI(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// rtLastBefore is the time of the last answer before the instant `at` for partition p.
func rtLastBefore(routes []rtPoll, p int, at time.Time) time.Time {
	var last time.Time
	for _, r := range routes {
		if r.at.After(at.Add(-5 * time.Second)) {
			break
		}
		if _, ok := r.route.item(p); ok {
			last = r.at
		}
	}
	return last
}

// rtPerMinute logs the hour announced once a minute, against the real catch.
func rtPerMinute(t *testing.T, routes []rtPoll, p int, cross, launch time.Time) {
	var lines []string
	next := launch.Add(150 * time.Second)
	for _, r := range routes {
		if r.at.Before(next) || r.at.After(cross) {
			continue
		}
		it, ok := r.route.item(p)
		if !ok || it.OverrunAt == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s eta %+ds", r.at.Format("15:04:05"), int(time.UnixMilli(it.OverrunAt).Sub(cross).Seconds())))
		next = r.at.Add(time.Minute)
	}
	t.Logf("fact: partition %d, once a minute, the hour announced less the real catch (%s): %s", p, cross.Format("15:04:05"), strings.Join(lines, ", "))
}

// rtLostNow is the messages lost that the oracle says at its last sample.
func rtLostNow(o *rtOracle) int64 {
	ss := o.all()
	s := ss[len(ss)-1]
	var n int64
	for p := 0; p < rtParts; p++ {
		if d := s.start[p] - s.commit[p]; d > 0 {
			n += d
		}
	}
	return n
}

// rtStairs says how big the steps of the start were, as Kafka made them: the jumps of the start of partition 0
// between two samples of the oracle.
func rtStairs(t *testing.T, o *rtOracle) time.Duration {
	ss := o.all()
	var jumps []int64
	var gaps []time.Duration
	var lastJump time.Time
	for i := 1; i < len(ss); i++ {
		if d := ss[i].start[0] - ss[i-1].start[0]; d > 0 {
			jumps = append(jumps, d)
			if !lastJump.IsZero() {
				gaps = append(gaps, ss[i].at.Sub(lastJump))
			}
			lastJump = ss[i].at
		}
	}
	if len(jumps) < 3 {
		t.Logf("fact: the start of partition 0 made %d jumps in the run", len(jumps))
		return 0
	}
	slices.Sort(jumps)
	slices.Sort(gaps)
	t.Logf("fact: the start of partition 0 climbed in %d steps of %d messages (median; %d to %d), %s apart (median; %s to %s)",
		len(jumps), jumps[len(jumps)/2], jumps[0], jumps[len(jumps)-1], gaps[len(gaps)/2].Round(time.Second), gaps[0].Round(time.Second), gaps[len(gaps)-1].Round(time.Second))
	return gaps[len(gaps)/2].Round(time.Second)
}

// rtIssueFacts judges the problem retention_risk against the catches.
func rtIssueFacts(t *testing.T, issues []rtIssue, cross, sustained [rtParts]time.Time, routes []rtPoll) {
	var firstRaised, firstOverrun, firstTwo time.Time
	var lastWithNext *rtIssue
	for i := range issues {
		is := issues[i]
		if is.raised && firstRaised.IsZero() {
			firstRaised = is.at
		}
		if is.raised && is.overrun >= 1 && firstOverrun.IsZero() {
			firstOverrun = is.at
		}
		if is.raised && is.overrun >= rtParts && firstTwo.IsZero() {
			firstTwo = is.at
		}
		if is.raised && is.next != nil && is.next.Partition == 1 && is.at.Before(cross[1]) {
			lastWithNext = &issues[i]
		}
	}
	if firstRaised.IsZero() {
		t.Errorf("the problem retention_risk was never raised for the group")
		return
	}
	t.Logf("fact: retention_risk raised for the group at %s: %s after the first catch (partition 0), and %s before the catch of partition 1",
		firstRaised.Format("15:04:05"), firstRaised.Sub(cross[0]).Round(time.Second), cross[1].Sub(firstRaised).Round(time.Second))
	if firstRaised.Before(cross[0].Add(-time.Minute)) {
		t.Logf("fact: it was raised before the first catch (the age of the unread messages against the retention)")
	}
	if firstRaised.After(cross[0].Add(2 * time.Minute)) {
		t.Errorf("retention_risk raised %s after the first catch (2 minutes allowed)", firstRaised.Sub(cross[0]).Round(time.Second))
	}
	if firstOverrun.IsZero() {
		t.Errorf("no item of retention_risk says overrun for the group")
	} else {
		t.Logf("fact: the item says overrun >= 1 at %s (%s after the catch of partition 0; the item is a reading kept 5 minutes by the server, and the group, caught, reads again from the start of the log: the reading can find it not caught)", firstOverrun.Format("15:04:05"), firstOverrun.Sub(cross[0]).Round(time.Second))
		if firstOverrun.Sub(cross[0]) > 11*time.Minute {
			t.Errorf("the item of retention_risk says overrun %s after the first catch (two readings of the server, 5 minutes apart, and a margin allowed)", firstOverrun.Sub(cross[0]).Round(time.Second))
		}
	}
	if firstTwo.IsZero() {
		t.Logf("fact: no item of retention_risk said %d overrun", rtParts)
	} else {
		t.Logf("fact: the item says overrun = %d at %s (%s after the catch of partition 1)", rtParts, firstTwo.Format("15:04:05"), firstTwo.Sub(cross[1]).Round(time.Second))
	}
	if lastWithNext == nil {
		t.Errorf("no item of retention_risk carried next (partition 1) before the catch of partition 1")
	} else {
		d := time.UnixMilli(lastWithNext.next.At).Sub(cross[1])
		t.Logf("fact: the last item with next = partition 1 before its catch: at %s, next at %s, off the real catch of partition 1 (%s) by %s (tolerance %s)",
			lastWithNext.at.Format("15:04:05"), time.UnixMilli(lastWithNext.next.At).Format("15:04:05"), cross[1].Format("15:04:05"), d.Round(time.Second), rtTol)
		if absDur(d) > rtTol {
			t.Errorf("the deadline of the item of retention_risk is off the real catch of partition 1 by %s (at most %s allowed)", d.Round(time.Second), rtTol)
		}
	}
	_ = routes
}
