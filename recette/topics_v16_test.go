//go:build bench

package recette

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// Criteria 5 and 7 of the v16 on a real Kafka, the columns of the topics and the producers: the last write, the
// mean size and the purge of a topic, the producers of each partition and the silent topic (recette/pass-topics.sh
// plays 3.9.2 and 4.4.0). The bench is banc-consoles/offsets with the check of the retention every 5 s
// (compose.topics.yaml): four brokers, and one Koncierge that reads the cluster every 2 s without the stream of
// __consumer_offsets. The oracles are Kafka itself, asked without Koncierge:
//   - the timestamp of the last record of each partition, read in the partition, for the last write;
//   - DescribeLogDirs (the biggest replica of each partition) over the ends and the starts, for the mean size;
//   - the start offsets of the partitions, sampled every 2 s, for the purge;
//   - DescribeProducers, for the producers and the open transaction of each partition.
//
// A silent topic is "usually active": its production over the last 7 days. A week of history does not wait at the
// bench, so the test writes it into the store of Koncierge BEFORE Koncierge starts: for each of the two topics of
// the scenario, a steady rise of the total (topic_end, one point in five minutes) from 0 to what the topic holds,
// over 7 days and 30 minutes, which is the series that a week of collection would have left. min_rate is set to
// 0.5 message a minute for it; nothing in the product is changed.
//
// The facts that the run finds out are logged as "fact: ..." lines.

const (
	tvCluster = "main"
	tvSilent  = "s12-feed"   // written to, then stopped: silent after 2 minutes
	tvExempt  = "tmp.exempt" // the same, with an exception silence: 0
	tvWrite   = "cols-w"     // written to once, 1 kB messages: last write, mean size
	tvPurge   = "cols-p"     // retention.ms of 20 s: purge
	tvCompact = "cols-c"     // compacted
	tvProd    = "prod-t"     // producers, one replica by partition, the second on the broker 4

	tvBacklog = 8000 // messages that the two silent topics hold when Koncierge starts, and of their history
	tvParts   = 3
	tvPurgeAt = 20 // messages a second written into tvPurge
)

// tvAlerts is the setting of the silent topic: usually active from 0.5 message a minute, silent after 2 minutes,
// no problem for the topics tmp.*.
const tvAlerts = `alerts:
  producer_silent:
    min_rate: 0.5
    silence: 2m
    topics:
      - {match: "^tmp\\.", silence: 0}
`

// --- the bench and Koncierge -----------------------------------------------------------

// tvUp starts the bench of the offsets with the check of the retention every 5 s, and removes it at the end of the
// test whatever happens (offsUp, with the other script).
func tvUp(t *testing.T) *offsBench {
	t.Helper()
	offsDown()
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range []string{"kc-offsets-n1", "kc-offsets-n4"} {
				out, _ := exec.Command("docker", "logs", "--tail", "15", c).CombinedOutput()
				t.Logf("docker logs %s:\n%s", c, out)
			}
		}
		offsDown()
	})
	if out, err := exec.Command("bash", "../banc-consoles/offsets/up-topics.sh").CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	prod, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-topics"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	return &offsBench{t: t, image: env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"), prod: prod, adm: kadm.NewClient(prod)}
}

// tvTopicWith creates a topic with its settings (three replicas).
func (b *offsBench) tvTopicWith(name string, partitions int32, cfg map[string]string) {
	b.t.Helper()
	conf := map[string]*string{}
	for k, v := range cfg {
		conf[k] = &v
	}
	r, err := b.adm.CreateTopic(context.Background(), partitions, 3, conf, name)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		b.t.Fatalf("create topic %s: %v", name, err)
	}
}

// tvSeed writes in the store of a cluster, before Koncierge starts, the week of history of the totals of the
// topics given: a steady rise from 0 to their end now, over span.
func tvSeed(t *testing.T, dataDir, cluster string, ends map[string]int64, span time.Duration) {
	t.Helper()
	ctx := context.Background()
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	h, err := store.OpenHistory(ctx, dataDir, cluster, clock.Real{}, ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	const step = int64(collector.StepAgg)
	now := time.Now().Unix()
	from := now - int64(span.Seconds())
	var blocks []store.SeriesBlock
	for topic, end := range ends {
		for day := series.DayStart(from); day <= now; day += 86400 {
			vals := make([]int64, 86400/step)
			for i := range vals {
				vals[i] = series.Missing
				if at := day + int64(i)*step; at >= from && at <= now {
					vals[i] = end * (at - from) / (now - from)
				}
			}
			blocks = append(blocks, store.SeriesBlock{Key: topic, Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
		}
	}
	if err := h.PutSeries(ctx, collector.KindTopicEnd, blocks); err != nil {
		t.Fatal(err)
	}
}

// tvRestart stops Koncierge as an operator does (SIGTERM: it flushes its series) and starts it again on its data.
func (s *server) tvRestart() *server {
	s.t.Helper()
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		s.t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { s.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		s.cmd.Process.Kill()
		<-done
	}
	return launch(s.t, s.path, s.addr, s.dataDir)
}

// tvKoncierge starts Koncierge on the cluster of the bench, with the history seeded in its data directory first.
func tvKoncierge(t *testing.T, seed func(dataDir string)) *server {
	t.Helper()
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	seed(dataDir)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cfg := fmt.Sprintf("server:\n  listen: %s\n  data_dir: %s\nauth:\n  mode: none\n%sclusters:\n%s", addr, filepath.ToSlash(dataDir), tvAlerts, offsCluster(tvCluster, offsPlain, offsFastNoStream, ""))
	path := filepath.Join(dir, "koncierge.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return launch(t, path, addr, dataDir)
}

// --- what the API says -------------------------------------------------------------------

// tvTopic is a topic of the list, or the summary of its page.
type tvTopic struct {
	Name          string   `json:"name"`
	Offline       int      `json:"offline"`
	End           *int64   `json:"end"`
	LastWrite     *int64   `json:"last_write"`
	LastWriteOpen bool     `json:"last_write_open"`
	NeverWritten  bool     `json:"never_written"`
	MeanSize      *int64   `json:"mean_size"`
	PurgeRate     *float64 `json:"purge_rate"`
	Compacted     bool     `json:"compacted"`
	Silent        bool     `json:"silent"`
}

type tvPart struct {
	ID            int32  `json:"id"`
	Leader        int32  `json:"leader"`
	LastWrite     *int64 `json:"last_write"`
	Producers     *int   `json:"producers"`
	OpenTxnOffset *int64 `json:"open_txn_offset"`
}

func (p tvPart) String() string {
	prod, txn := "-", "-"
	if p.Producers != nil {
		prod = fmt.Sprint(*p.Producers)
	}
	if p.OpenTxnOffset != nil {
		txn = fmt.Sprint(*p.OpenTxnOffset)
	}
	return fmt.Sprintf("p%d(leader %d, producers %s, open txn %s)", p.ID, p.Leader, prod, txn)
}

func tvList(c *client) map[string]tvTopic {
	c.t.Helper()
	var l struct {
		Items []tvTopic `json:"items"`
	}
	if status := c.get("/api/v1/clusters/"+tvCluster+"/topics?limit=500", &l); status != 200 {
		c.t.Fatalf("topics: %d", status)
	}
	out := map[string]tvTopic{}
	for _, it := range l.Items {
		out[it.Name] = it
	}
	return out
}

func tvPage(c *client, topic string) (tvTopic, []tvPart) {
	c.t.Helper()
	var v struct {
		Summary    tvTopic  `json:"summary"`
		Partitions []tvPart `json:"partitions"`
	}
	if status := c.get("/api/v1/clusters/"+tvCluster+"/topics/"+topic, &v); status != 200 {
		c.t.Fatalf("topic %s: %d", topic, status)
	}
	return v.Summary, v.Partitions
}

// tvSilentOf is the topics that the problem producer_silent names, and the problem itself (nil when not raised).
func tvSilentOf(c *client) (map[string]int64, bool) {
	c.t.Helper()
	var issues issuesOut
	if status := c.get("/api/v1/clusters/"+tvCluster+"/issues", &issues); status != 200 {
		c.t.Fatalf("issues: %d", status)
	}
	iss := issues.of("producer_silent")
	names := map[string]int64{}
	if iss != nil {
		for _, it := range iss.Items {
			names[it.Name] = it.Value
		}
	}
	return names, iss != nil
}

// tvSeries reads the points of a stored series of Koncierge, [from, to] in ms.
func tvSeries(c *client, kind, key string, step int, from, to int64) []series.Point {
	c.t.Helper()
	var v struct {
		Points []series.Point `json:"points"`
	}
	q := url.Values{"kind": {kind}, "key": {key}, "step": {fmt.Sprint(step)}, "from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}}
	if status := c.get("/api/v1/clusters/"+tvCluster+"/series?"+q.Encode(), &v); status != 200 {
		c.t.Fatalf("series %s %s: %d", kind, key, status)
	}
	return v.Points
}

// tvPoll reads the list of the topics every 2 s, as a screen that stays open would, and keeps every change of the
// purge rate of the topics (it is read again every 5 minutes by the first call after that).
type tvPoll struct {
	mu      sync.Mutex
	changes map[string][]tvChange
}

type tvChange struct {
	at   time.Time
	rate float64
}

func (b *offsBench) tvPolling(s *server) *tvPoll {
	p := &tvPoll{changes: map[string][]tvChange{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	b.t.Cleanup(func() { cancel(); <-done })
	go func() {
		defer close(done)
		cl := &http.Client{Timeout: 20 * time.Second}
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			resp, err := cl.Get("http://" + s.addr + "/api/v1/clusters/" + tvCluster + "/topics?limit=500")
			if err != nil {
				continue
			}
			var l struct {
				Items []tvTopic `json:"items"`
			}
			err = tvDecode(resp, &l)
			if err != nil {
				continue
			}
			p.mu.Lock()
			for _, it := range l.Items {
				if it.PurgeRate == nil {
					continue
				}
				h := p.changes[it.Name]
				if len(h) == 0 || h[len(h)-1].rate != *it.PurgeRate {
					p.changes[it.Name] = append(h, tvChange{time.Now(), *it.PurgeRate})
				}
			}
			p.mu.Unlock()
		}
	}()
	return p
}

// tvDecode reads a JSON answer and closes it.
func tvDecode(resp *http.Response, v any) error {
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

func (p *tvPoll) last(topic string) (tvChange, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	h := p.changes[topic]
	if len(h) == 0 {
		return tvChange{}, 0
	}
	return h[len(h)-1], len(h)
}

// --- the oracles, asked of Kafka itself -------------------------------------------------------

// tvFeed writes perSec records of size bytes a second into the first parts partitions of a topic until it is
// stopped (rounds of 200 ms, each acknowledged before the next); keyed gives them one of 50 keys.
func (b *offsBench) tvFeed(topic string, perSec, parts, size int, keyed bool) (stop func()) {
	var halt atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for i := 0; !halt.Load(); {
			<-tick.C
			recs := make([]*kgo.Record, max(perSec/5, 1))
			for k := range recs {
				// Random bytes: the client compresses what it sends, and a repeated byte would shrink to nothing.
				val := make([]byte, size)
				rand.Read(val)
				recs[k] = &kgo.Record{Topic: topic, Partition: int32(i % parts), Value: val}
				if keyed {
					recs[k].Key = []byte(fmt.Sprintf("k%d", i%50))
				}
				i++
			}
			b.prod.ProduceSync(context.Background(), recs...)
		}
	}()
	var once sync.Once
	stop = func() { once.Do(func() { halt.Store(true); <-done }) }
	b.t.Cleanup(stop)
	return stop
}

// tvLastRecords is the timestamp of the last record of each partition of a topic that holds some, read in Kafka.
func (b *offsBench) tvLastRecords(topic string) map[int32]time.Time {
	b.t.Helper()
	ends, err := b.adm.ListEndOffsets(context.Background(), topic)
	if err != nil {
		b.t.Fatal(err)
	}
	at := map[int32]kgo.Offset{}
	ends.Each(func(o kadm.ListedOffset) {
		if o.Offset > 0 {
			at[o.Partition] = kgo.NewOffset().At(o.Offset - 1)
		}
	})
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("tv-last"), kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: at}))
	if err != nil {
		b.t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out := map[int32]time.Time{}
	for len(out) < len(at) && ctx.Err() == nil {
		cl.PollFetches(ctx).EachRecord(func(r *kgo.Record) { out[r.Partition] = r.Timestamp })
	}
	if len(out) < len(at) {
		b.t.Fatalf("the last records of %s: read %d partitions of %d", topic, len(out), len(at))
	}
	return out
}

// tvMeanSize is what the sizes of the logs say of a topic: the biggest replica of each partition, over the
// messages that the log holds (end - start), added up over the partitions.
func (b *offsBench) tvMeanSize(topic string) float64 {
	b.t.Helper()
	ctx := context.Background()
	ends, err1 := b.adm.ListEndOffsets(ctx, topic)
	starts, err2 := b.adm.ListStartOffsets(ctx, topic)
	dirs, err3 := b.adm.DescribeAllLogDirs(ctx, nil)
	if err1 != nil || err2 != nil || err3 != nil {
		b.t.Fatalf("mean size of %s: %v %v %v", topic, err1, err2, err3)
	}
	biggest := map[int32]int64{}
	dirs.Each(func(d kadm.DescribedLogDir) {
		for p, dp := range d.Topics[topic] {
			biggest[p] = max(biggest[p], dp.Size)
		}
	})
	var size, msgs int64
	ends.Each(func(e kadm.ListedOffset) {
		s, ok := starts.Lookup(topic, e.Partition)
		if ok && e.Offset > s.Offset {
			size += biggest[e.Partition]
			msgs += e.Offset - s.Offset
		}
	})
	if msgs == 0 {
		b.t.Fatalf("%s holds no message", topic)
	}
	return float64(size) / float64(msgs)
}

// tvStarts samples the start offsets of a topic every 2 s.
type tvStarts struct {
	mu sync.Mutex
	at map[int32][]tvStartAt
}

type tvStartAt struct {
	t time.Time
	v int64
}

func (b *offsBench) tvSampling(topic string) *tvStarts {
	s := &tvStarts{at: map[int32][]tvStartAt{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	b.t.Cleanup(func() { cancel(); <-done })
	go func() {
		defer close(done)
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			qctx, qc := context.WithTimeout(ctx, 10*time.Second)
			now := time.Now()
			if offs, err := b.adm.ListStartOffsets(qctx, topic); err == nil {
				s.mu.Lock()
				offs.Each(func(o kadm.ListedOffset) { s.at[o.Partition] = append(s.at[o.Partition], tvStartAt{now, o.Offset}) })
				s.mu.Unlock()
			}
			qc()
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return s
}

// of is the start offset of a partition at an instant: the last sample taken at or before it.
func (s *tvStarts) of(p int32, at time.Time) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v int64
	for _, x := range s.at[p] {
		if x.t.After(at) {
			break
		}
		v = x.v
	}
	return v
}

// tvProducer is what DescribeProducers says of a partition: the distinct producers written in the last 15 minutes
// and the oldest transaction open (-1 when none), and whether the partition answered.
type tvProducer struct {
	answered bool
	active   int
	openTxn  int64
}

func (b *offsBench) tvDescribeProducers(topic string, parts int) []tvProducer {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// A partition whose leader is gone makes the request fail for that shard only: what the others said is kept.
	got, err := b.adm.DescribeProducers(ctx, kadm.TopicsSet{topic: {}})
	if got == nil {
		b.t.Fatalf("DescribeProducers %s: %v", topic, err)
	}
	out := make([]tvProducer, parts)
	for i := range out {
		out[i].openTxn = -1
	}
	since := time.Now().Add(-15 * time.Minute).UnixMilli()
	got.EachPartition(func(p kadm.DescribedProducersPartition) {
		if p.Err != nil || int(p.Partition) >= parts {
			return
		}
		o := &out[p.Partition]
		o.answered = true
		for _, pr := range p.ActiveProducers {
			if pr.LastTimestamp >= since {
				o.active++
			}
			if pr.CurrentTxnStartOffset >= 0 && (o.openTxn < 0 || pr.CurrentTxnStartOffset < o.openTxn) {
				o.openTxn = pr.CurrentTxnStartOffset
			}
		}
	})
	return out
}

// --- the run ----------------------------------------------------------------------------------

type tvRun struct {
	b    *offsBench
	s    *server
	c    *client
	poll *tvPoll
	// the feeds the scenario stops and starts again.
	stopSilent, stopExempt func()
	startedPurge           time.Time
	seededAt, fedAt        time.Time // the history seeded in the store, the feeds started
	starts                 *tvStarts
}

func TestTopicsV16OnARealKafka(t *testing.T) {
	b := tvUp(t)
	for _, name := range []string{tvSilent, tvExempt} {
		b.topic(name, tvParts)
		b.produce(name, tvBacklog, tvParts)
	}
	b.tvTopicWith(tvWrite, tvParts, nil)
	b.tvTopicWith(tvCompact, tvParts, map[string]string{"cleanup.policy": "compact"})
	b.tvTopicWith(tvPurge, tvParts, map[string]string{"retention.ms": "20000", "segment.ms": "5000"})

	var seededAt time.Time
	s := tvKoncierge(t, func(dataDir string) {
		seededAt = time.Now()
		tvSeed(t, dataDir, tvCluster, map[string]int64{tvSilent: tvBacklog, tvExempt: tvBacklog}, 7*24*time.Hour+30*time.Minute)
	})
	c := s.client()
	waitFor(t, "the first reading", 90*time.Second, func() bool {
		var sum struct{ Counts struct{ Brokers int } }
		return c.get("/api/v1/clusters/"+tvCluster+"/summary", &sum) == 200
	})
	waitFor(t, "the topics in the list", 60*time.Second, func() bool {
		l := tvList(c)
		_, a := l[tvSilent]
		_, d := l[tvPurge]
		return a && d && l[tvSilent].End != nil
	})
	r := &tvRun{b: b, s: s, c: c, poll: b.tvPolling(s), starts: b.tvSampling(tvPurge), seededAt: seededAt}
	time.Sleep(8 * time.Second) // four readings: the series of the ends show a rise only from two points

	// The topics of the scenario are written to from now on: the silent ones at 5 a second, the purged one at 20.
	r.stopSilent = b.tvFeed(tvSilent, 5, tvParts, 100, false)
	r.stopExempt = b.tvFeed(tvExempt, 5, tvParts, 100, false)
	b.tvFeed(tvPurge, tvPurgeAt, tvParts, 100, false)
	r.startedPurge = time.Now()
	r.fedAt = r.startedPurge
	// 3000 records of 1 kB in ten seconds, and 1000 keyed ones into the compacted topic: then nothing more.
	stopW := b.tvFeed(tvWrite, 300, tvParts, 1000, false)
	stopC := b.tvFeed(tvCompact, 100, tvParts, 1000, true)
	time.Sleep(10 * time.Second)
	stopW()
	stopC()

	t.Run("silent", r.silent)
	t.Run("columns", r.columns)
	if t.Run("producers", r.producers) {
		t.Run("leader_absent", r.leaderAbsent)
	}
}

// silent: S12 with a silence of 2 minutes. The topic written to steadily is not silent; its producer stops: the
// problem is raised 2 minutes after its last message (to the quarter of a minute of the dating of the last write
// and the 2 s of a reading), and the topic is in the list as silent; the producer writes again: it is resolved. A
// topic with an exception of silence 0, stopped at the same moment, raises nothing.
func (r *tvRun) silent(t *testing.T) {
	b, c := r.b, r.c
	check := func(what string, wantSilent bool) {
		t.Helper()
		names, _ := tvSilentOf(c)
		l := tvList(c)
		if _, raised := names[tvSilent]; raised != wantSilent || l[tvSilent].Silent != wantSilent {
			t.Errorf("%s: the problem names %s: %v, the list says silent: %v, want %v", what, tvSilent, raised, l[tvSilent].Silent, wantSilent)
		}
		if _, raised := names[tvExempt]; raised || l[tvExempt].Silent {
			t.Errorf("%s: %s is named by the problem (%v) or silent in the list (%v), it has an exception of silence 0", what, tvExempt, raised, l[tvExempt].Silent)
		}
	}
	// Before the feeds started the topic held its backlog and nothing was written for as long as Koncierge took to be
	// up: if that was longer than the silence, the problem is rightly raised, and the first readings that see the
	// feed resolve it. That time is a fact; the 30 s that follow must be clean.
	cleared := time.Now()
	waitDump(t, "the topics written to to be no longer silent", 60*time.Second, func() bool {
		names, _ := tvSilentOf(c)
		_, silent := names[tvSilent]
		_, exempt := names[tvExempt]
		return !silent && !exempt && !tvList(c)[tvSilent].Silent
	}, func() { t.Logf("dump: the list says %+v", tvList(c)[tvSilent]) })
	t.Logf("fact: %s and %s were written to for %s (Koncierge was seeded %s before) when producer_silent was clear of them (cleared after %s of waiting)",
		tvSilent, tvExempt, time.Since(r.fedAt).Round(100*time.Millisecond), r.fedAt.Sub(r.seededAt).Round(time.Second), time.Since(cleared).Round(100*time.Millisecond))
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(3 * time.Second) {
		check("while the producers write", false)
	}

	r.stopSilent()
	r.stopExempt()
	time.Sleep(2 * time.Second)
	last := time.Time{}
	for _, topic := range []string{tvSilent, tvExempt} {
		for _, at := range b.tvLastRecords(topic) {
			if topic == tvSilent && at.After(last) {
				last = at
			}
		}
	}
	t.Logf("fact: the producers of %s and %s stopped; the last message of %s is dated %s", tvSilent, tvExempt, tvSilent, last.Format("15:04:05.000"))

	time.Sleep(max(time.Until(last.Add(75*time.Second)), 0))
	check("75 s after the last message, silence of 2 minutes", false)

	waitDump(t, "producer_silent to be raised", max(time.Until(last.Add(200*time.Second)), time.Second), func() bool {
		names, _ := tvSilentOf(c)
		_, ok := names[tvSilent]
		return ok
	}, func() {
		t.Logf("dump: the list says %+v", tvList(c)[tvSilent])
	})
	raised := time.Since(last)
	names, _ := tvSilentOf(c)
	l := tvList(c)
	t.Logf("fact: producer_silent raised %s after the last message (silence 2m); it says %s silent for %d ms; the list says silent: %v, last write %s",
		raised.Round(100*time.Millisecond), tvSilent, names[tvSilent], l[tvSilent].Silent, time.UnixMilli(orZeroInt(l[tvSilent].LastWrite)).Format("15:04:05.000"))
	if raised < 100*time.Second || raised > 150*time.Second {
		t.Errorf("producer_silent raised %s after the last message, want about 2 minutes (100 to 150 s)", raised)
	}
	if !l[tvSilent].Silent {
		t.Errorf("the list does not say %s silent", tvSilent)
	}
	if ms := names[tvSilent]; ms < 120_000 {
		t.Errorf("the problem says %s silent for %d ms, less than the silence of 2 minutes", tvSilent, ms)
	}

	// The exception: stopped at the same moment, it is as old, and nothing is raised for it, now and 40 s later.
	time.Sleep(max(time.Until(last.Add(170*time.Second)), 0))
	check("170 s after the last message", true)
	t.Logf("fact: %s, stopped with %s, is not named 170 s after its last message (exception silence: 0); its last write is %s", tvExempt, tvSilent, time.UnixMilli(orZeroInt(tvList(c)[tvExempt].LastWrite)).Format("15:04:05.000"))

	// The producer writes again: the first reading that sees the end rise resolves the problem.
	r.stopSilent = b.tvFeed(tvSilent, 5, tvParts, 100, false)
	resumed := time.Now()
	waitDump(t, "producer_silent to be resolved", 60*time.Second, func() bool {
		names, _ := tvSilentOf(c)
		_, ok := names[tvSilent]
		return !ok
	}, func() { t.Logf("dump: the list says %+v", tvList(c)[tvSilent]) })
	t.Logf("fact: producer_silent resolved %s after the producer wrote again", time.Since(resumed).Round(100*time.Millisecond))
	check("after the resumption", false)
}

func orZeroInt(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// columns: the last write, the mean size, the purge and the compacted topic, against Kafka.
func (r *tvRun) columns(t *testing.T) {
	b, c := r.b, r.c

	// Last write: the topic was written to once and stopped. Koncierge dates it by the first point of the series
	// of the ends (every 15 s) that shows the rise: the message is dated to the quarter of a minute.
	for _, topic := range []string{tvWrite, tvCompact} {
		last := b.tvLastRecords(topic)
		var newest time.Time
		for _, at := range last {
			if at.After(newest) {
				newest = at
			}
		}
		l := tvList(c)[topic]
		if l.LastWrite == nil || l.LastWriteOpen || l.NeverWritten {
			t.Errorf("%s: last write %v (open %v, never %v), want a date", topic, l.LastWrite, l.LastWriteOpen, l.NeverWritten)
			continue
		}
		delta := time.UnixMilli(*l.LastWrite).Sub(newest)
		t.Logf("fact: last_write of %s is %s from the timestamp of its last message in Kafka (%s)", topic, delta.Round(100*time.Millisecond), newest.Format("15:04:05.000"))
		if delta < -3*time.Second || delta > 17*time.Second {
			t.Errorf("last_write of %s is %s from its last message, want from 3 s before to 17 s after (the series is at 15 s: the rise is dated at the point that shows it, the end of the slot of the message)", topic, delta)
		}
		_, parts := tvPage(c, topic)
		for _, p := range parts {
			at, ok := last[p.ID]
			if !ok || p.LastWrite == nil {
				t.Errorf("%s p%d: last write %v, Kafka holds a message: %v", topic, p.ID, p.LastWrite, ok)
				continue
			}
			if d := time.UnixMilli(*p.LastWrite).Sub(at); d < -3*time.Second || d > 17*time.Second {
				t.Errorf("last_write of %s p%d is %s from its last message", topic, p.ID, d)
			}
		}
	}

	// Mean size: Kafka holds 3000 messages of 1000 bytes of random data (a client compresses what it sends), and the
	// batches add their headers.
	var l tvTopic
	waitDump(t, tvWrite+" to have a mean size", 60*time.Second, func() bool { l = tvList(c)[tvWrite]; return l.MeanSize != nil }, func() { t.Logf("dump: %+v", l) })
	want := b.tvMeanSize(tvWrite)
	t.Logf("fact: mean_size of %s is %d bytes; sizes of the logs over the messages: %.1f bytes (messages of 1000 bytes)", tvWrite, *l.MeanSize, want)
	if *l.MeanSize < 1000 || *l.MeanSize > 1100 {
		t.Errorf("mean_size of %s is %d, the messages hold 1000 bytes of random data and the batches add their headers: want 1000 to 1100", tvWrite, *l.MeanSize)
	}
	if math.Abs(float64(*l.MeanSize)-want) > want*0.01 {
		t.Errorf("mean_size of %s is %d, Kafka says %.1f (more than 1%% apart)", tvWrite, *l.MeanSize, want)
	}
	if l.Compacted || l.PurgeRate != nil && *l.PurgeRate != 0 {
		t.Errorf("%s: compacted %v, purge_rate %v: it is not compacted and nothing purges it (retention of a week)", tvWrite, l.Compacted, l.PurgeRate)
	}

	// Compacted: neither a mean size nor a purge, and its last write is dated.
	cl := tvList(c)[tvCompact]
	t.Logf("fact: %s (cleanup.policy=compact): %+v", tvCompact, cl)
	if !cl.Compacted || cl.MeanSize != nil || cl.PurgeRate != nil || cl.LastWrite == nil {
		t.Errorf("%s: %+v, want compacted, no mean size, no purge rate, a last write", tvCompact, cl)
	}

	// Purge: retention.ms of 20 s, written to at 20 a second, so about 20 messages a second are purged once it
	// runs. The purge rate is a mean over 24 hours that Koncierge reads in its series once at the first reading
	// after its start and again every 30 minutes (C6): a topic that was empty then has none for up to 30 minutes.
	// The run does not wait that long: once the topic has been purged for 5 minutes Koncierge is stopped (SIGTERM,
	// which flushes its series) and started again on the same data, and its first reading reads the series that
	// the first instance collected. The rate is compared with the points of its own series of the starts (one a
	// minute) and with the start offsets sampled in Kafka every 2 s at the dates of those points.
	time.Sleep(max(time.Until(r.startedPurge.Add(5*time.Minute)), 0))
	restarted := time.Now()
	r.s = r.s.tvRestart()
	waitDump(t, tvPurge+" to have a purge rate of its window", 3*time.Minute, func() bool {
		ch, n := r.poll.last(tvPurge)
		return n > 0 && ch.rate > 0 && ch.at.After(restarted)
	}, func() {
		ch, n := r.poll.last(tvPurge)
		t.Logf("dump: purge rate changes %d, last %+v; the list says %+v", n, ch, tvList(c)[tvPurge])
		for p := int32(0); p < tvParts; p++ {
			t.Logf("dump: %s/%d: Kafka start %d; points of the series of the starts of Koncierge: %v", tvPurge, p, r.starts.of(p, time.Now()), tvSeries(c, collector.KindStart, fmt.Sprintf("%s/%d", tvPurge, p), int(collector.StepCoarse), time.Now().Add(-time.Hour).UnixMilli(), time.Now().UnixMilli()))
		}
	})
	ch, n := r.poll.last(tvPurge)
	// A point of the series is dated at the start of its minute and holds the last reading of that minute, and the
	// last one was still moving when Koncierge read it: the start of Kafka at the date of the last point is the
	// floor of what it computed, and the start a minute later (or now) the ceiling.
	var kc, oracle, ceiling float64
	for p := int32(0); p < tvParts; p++ {
		pts := tvSeries(c, collector.KindStart, fmt.Sprintf("%s/%d", tvPurge, p), int(collector.StepCoarse), ch.at.Add(-24*time.Hour).UnixMilli(), ch.at.Add(-10*time.Second).UnixMilli())
		if len(pts) < 2 {
			t.Fatalf("%s p%d: %d points of the series of the starts", tvPurge, p, len(pts))
		}
		first, last := pts[0], pts[len(pts)-1]
		var rises int64
		for i := 1; i < len(pts); i++ {
			rises += max(pts[i].V-pts[i-1].V, 0)
		}
		span := float64(last.T - first.T)
		kc += float64(rises) / span
		oracle += float64(r.starts.of(p, time.Unix(last.T, 0))-r.starts.of(p, time.Unix(first.T, 0))) / span
		ceiling += float64(r.starts.of(p, minTime(time.Unix(last.T+60, 0), ch.at))-r.starts.of(p, time.Unix(first.T, 0))) / span
		t.Logf("fact: %s p%d: points of Koncierge %d, from %s to %s, start %d to %d; Kafka's sampled starts %d to %d", tvPurge, p, len(pts),
			time.Unix(first.T, 0).Format("15:04:05"), time.Unix(last.T, 0).Format("15:04:05"), first.V, last.V,
			r.starts.of(p, time.Unix(first.T, 0)), r.starts.of(p, time.Unix(last.T, 0)))
	}
	t.Logf("fact: purge_rate of %s is %.2f msg/s (first value seen by the poll, %s after the restart of Koncierge, change %d, at %s); by the start offsets sampled in Kafka at the dates of the points %.2f, a minute after the last one %.2f (its own series read afterwards, with the last minute grown: %.2f); the topic is written at %d",
		tvPurge, ch.rate, ch.at.Sub(restarted).Round(time.Second), n, ch.at.Format("15:04:05"), oracle, ceiling, kc, tvPurgeAt)
	if oracle <= 0 || ch.rate < oracle*0.97 || ch.rate > ceiling*1.03 {
		t.Errorf("purge_rate of %s is %.2f, the start offsets of Kafka over the same points give %.2f to %.2f", tvPurge, ch.rate, oracle, ceiling)
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// tvCreateProd makes the topic of the producers: three partitions of one replica, the second on the broker 4, whose
// stop leaves it without a leader (the others stay), and min.insync.replicas of 1 so that one replica can be written.
func (b *offsBench) tvCreateProd() {
	b.t.Helper()
	req := kmsg.NewPtrCreateTopicsRequest()
	t := kmsg.NewCreateTopicsRequestTopic()
	t.Topic = tvProd
	t.NumPartitions = -1
	t.ReplicationFactor = -1
	for p, broker := range []int32{1, 4, 2} {
		a := kmsg.NewCreateTopicsRequestTopicReplicaAssignment()
		a.Partition = int32(p)
		a.Replicas = []int32{broker}
		t.ReplicaAssignment = append(t.ReplicaAssignment, a)
	}
	cfg := kmsg.NewCreateTopicsRequestTopicConfig()
	cfg.Name, cfg.Value = "min.insync.replicas", kmsg.StringPtr("1")
	t.Configs = append(t.Configs, cfg)
	req.Topics = append(req.Topics, t)
	resp, err := req.RequestWith(context.Background(), b.prod)
	if err != nil {
		b.t.Fatal(err)
	}
	if e := resp.Topics[0].ErrorCode; e != 0 {
		b.t.Fatalf("create %s: error %d %v", tvProd, e, resp.Topics[0].ErrorMessage)
	}
}

// producers: an idempotent producer on the three partitions, and a transactional one that leaves a transaction open
// on the partition of the broker 4. The producers and the open transaction of each partition are those of
// DescribeProducers.
func (r *tvRun) producers(t *testing.T) {
	b, c := r.b, r.c
	b.tvCreateProd()
	waitFor(t, tvProd+" in the list", 30*time.Second, func() bool { _, ok := tvList(c)[tvProd]; return ok })

	idem, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("tv-idem"), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idem.Close)
	for i := 0; i < 15; i++ {
		if err := idem.ProduceSync(context.Background(), &kgo.Record{Topic: tvProd, Partition: int32(i % tvParts), Value: []byte("idem")}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	txn, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("tv-txn"), kgo.TransactionalID("tv-txn-1"), kgo.TransactionTimeout(10*time.Minute), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(txn.Close)
	if err := txn.BeginTransaction(); err != nil {
		t.Fatal(err)
	}
	first := int64(-1)
	for i := 0; i < 3; i++ {
		rs := txn.ProduceSync(context.Background(), &kgo.Record{Topic: tvProd, Partition: 1, Value: []byte("txn")})
		if err := rs.FirstErr(); err != nil {
			t.Fatal(err)
		}
		if first < 0 {
			first = rs[0].Record.Offset
		}
	}
	// The transaction stays open: nothing commits or aborts it (its timeout is 10 minutes).

	want := b.tvDescribeProducers(tvProd, tvParts)
	t.Logf("fact: DescribeProducers of %s: %+v (the first record of the transaction is at offset %d of p1)", tvProd, want, first)
	if !want[0].answered || want[0].active != 1 || want[1].active != 2 || want[2].active != 1 || want[1].openTxn != first || want[0].openTxn >= 0 || want[2].openTxn >= 0 {
		t.Fatalf("Kafka does not say what the scenario made: %+v (p1 should have 2 producers and a transaction open from %d)", want, first)
	}
	began := time.Now()
	waitDump(t, "the producers of "+tvProd+" to be those of Kafka", 150*time.Second, func() bool {
		_, parts := tvPage(c, tvProd)
		return tvSame(parts, want)
	}, func() { _, parts := tvPage(c, tvProd); t.Logf("dump: Koncierge says %v, Kafka %+v", parts, want) })
	_, parts := tvPage(c, tvProd)
	t.Logf("fact: the page of %s says %v, as DescribeProducers (%s after the writes; the answers are kept 1 minute)", tvProd, parts, time.Since(began).Round(time.Second))
}

// tvSame says whether the partitions of the page say what DescribeProducers says: the count of producers where
// the partition answered (none where it did not), and the offset of the open transaction (none when closed).
func tvSame(parts []tvPart, want []tvProducer) bool {
	if len(parts) != len(want) {
		return false
	}
	for _, p := range parts {
		w := want[p.ID]
		switch {
		case !w.answered:
			if p.Producers != nil || p.OpenTxnOffset != nil {
				return false
			}
		case p.Producers == nil || *p.Producers != w.active:
			return false
		case w.openTxn < 0 && p.OpenTxnOffset != nil, w.openTxn >= 0 && (p.OpenTxnOffset == nil || *p.OpenTxnOffset != w.openTxn):
			return false
		}
	}
	return true
}

// leaderAbsent: the broker 4 stops; the partition it leads, alone, has no leader and no producers (and no open
// transaction known); the two others still say theirs.
func (r *tvRun) leaderAbsent(t *testing.T) {
	b, c := r.b, r.c
	if out, err := exec.Command("docker", "stop", "-t", "2", "kc-offsets-n4").CombinedOutput(); err != nil {
		t.Fatalf("stop the broker 4: %v\n%s", err, out)
	}
	stopped := time.Now()
	waitDump(t, "Kafka to say p1 of "+tvProd+" has no leader", 60*time.Second, func() bool {
		ts, err := b.adm.ListTopics(context.Background(), tvProd)
		if err != nil {
			return false
		}
		for _, p := range ts[tvProd].Partitions {
			if p.Partition == 1 {
				return p.Leader < 0
			}
		}
		return false
	}, func() {})
	t.Logf("fact: Kafka says p1 of %s has no leader %s after the stop of the broker 4", tvProd, time.Since(stopped).Round(time.Second))
	want := b.tvDescribeProducers(tvProd, tvParts)
	t.Logf("fact: DescribeProducers of %s with the broker 4 stopped: %+v", tvProd, want)
	if want[1].answered || !want[0].answered || !want[2].answered {
		t.Fatalf("DescribeProducers with the broker 4 stopped: %+v, want p1 alone without an answer", want)
	}
	waitDump(t, "the page of "+tvProd+" to lose the producers of p1 alone", 180*time.Second, func() bool {
		_, parts := tvPage(c, tvProd)
		return tvSame(parts, want)
	}, func() { _, parts := tvPage(c, tvProd); t.Logf("dump: Koncierge says %v, Kafka %+v", parts, want) })
	sum, parts := tvPage(c, tvProd)
	t.Logf("fact: the page of %s says %v (%d partition offline), %s after the stop of the broker 4", tvProd, parts, sum.Offline, time.Since(stopped).Round(time.Second))
	if sum.Offline != 1 {
		t.Errorf("%s: %d partitions offline, want 1", tvProd, sum.Offline)
	}
}
