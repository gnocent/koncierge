//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Criteria 2 and 3 of the v16 on a real Kafka (items C1.2 and C1.3 of the frame), on the bench
// banc-consoles/offsets (recette/pass-stuck.sh plays 3.9.2 and 4.4.0). One Koncierge collects two
// clusters of the bench: main (with the stream of __consumer_offsets) and caps (consumer_offsets: false,
// so that the captures alone judge). The scenarios run side by side, each on topics and groups of its own:
//
//   - S6, stuck: a member that goes on polling and commits the same offset every 5 s (then one that
//     commits no more), while the topic is written to, is "group_stuck" with the verdict stuck once the
//     window of 5 minutes has passed since its last advance, on main and on caps; resumed, the problem
//     goes and the verdict is healthy again. Never before the window.
//   - a group that reads slower than the topic is written to is slow, never stuck;
//   - S4: a member that commits every 4 minutes is neither stuck nor stopped;
//   - S7 (a): a reset to the earliest made by kafka-consumer-groups on a stopped group is the event
//     offsets_rewound made "outside"; the consumer started again is read at its speed;
//     (b): a reset made by Koncierge is the event "by koncierge", with the entry of the audit trail;
//     (c): a commit 1000 past the end is offset_beyond_end, beyond_end on the positions, and the group is
//     not healthy; (d): a group up to date under 600 msg/s is never beyond the end.
//
// The oracles are the clock of the test, the commits that its consumers made, and Kafka itself
// (OffsetFetch, ListEndOffsets, ListGroups). The facts that the run finds out are logged as "fact: ...".

const (
	// stkWindow is the window of a group that commits often (diag.activeFloor, a constant of the code).
	stkWindow = 5 * time.Minute
	// stkTick is the pace of the watcher, the pace of the captures of the bench.
	stkTick = 2 * time.Second

	stkRewound = "offsets_rewound"
	stkBeyond  = "offset_beyond_end"
)

var stkClusters = []string{"main", "caps"}

// as gives a copy of the bench and of the client that fail the test t (the subtests run in parallel,
// each one reports to its own t, not to the one that made the bench).
func (b *offsBench) as(t *testing.T) *offsBench {
	cp := *b
	cp.t = t
	return &cp
}

func (c *client) as(t *testing.T) *client {
	cp := *c
	cp.t = t
	return &cp
}

// --- the watcher: what Koncierge says of every group, every 2 s ------------------------------------

// stkObs is what one reading of the API says of a group on a cluster.
type stkObs struct {
	at      time.Time
	verdict string
	issues  []string // the kinds of problem that name the group
}

func (o stkObs) has(kind string) bool { return slices.Contains(o.issues, kind) }

func (o stkObs) String() string {
	return fmt.Sprintf("verdict=%s issues=%v", o.verdict, o.issues)
}

// stkWatcher keeps, per cluster and group, the list of problems and the verdict at each reading.
type stkWatcher struct {
	mu   sync.Mutex
	obs  map[string][]stkObs // key: cluster/group
	stop context.CancelFunc
	done chan struct{}
}

func stkGetJSON(addr, path string, v any) bool {
	cl := http.Client{Timeout: 10 * time.Second}
	resp, err := cl.Get("http://" + addr + path)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode == 200 && json.Unmarshal(b, v) == nil
}

func stkWatch(t *testing.T, s *server) *stkWatcher {
	ctx, cancel := context.WithCancel(context.Background())
	w := &stkWatcher{obs: map[string][]stkObs{}, stop: cancel, done: make(chan struct{})}
	t.Cleanup(w.close)
	go func() {
		defer close(w.done)
		tick := time.NewTicker(stkTick)
		defer tick.Stop()
		for {
			for _, cluster := range stkClusters {
				w.read(s.addr, cluster)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return w
}

func (w *stkWatcher) close() {
	w.stop()
	<-w.done
}

func (w *stkWatcher) read(addr, cluster string) {
	var issues struct {
		Items []struct {
			Kind  string `json:"kind"`
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		} `json:"items"`
	}
	var list struct {
		Items []struct {
			Name    string `json:"name"`
			Verdict *struct {
				Name string `json:"name"`
			} `json:"verdict"`
		} `json:"items"`
	}
	if !stkGetJSON(addr, "/api/v1/clusters/"+cluster+"/issues", &issues) || !stkGetJSON(addr, "/api/v1/clusters/"+cluster+"/groups?limit=1000", &list) {
		return
	}
	now := time.Now()
	kinds := map[string][]string{}
	for _, is := range issues.Items {
		for _, it := range is.Items {
			kinds[it.Name] = append(kinds[it.Name], is.Kind)
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, g := range list.Items {
		o := stkObs{at: now, issues: kinds[g.Name]}
		if g.Verdict != nil {
			o.verdict = g.Verdict.Name
		}
		slices.Sort(o.issues)
		key := cluster + "/" + g.Name
		w.obs[key] = append(w.obs[key], o)
	}
}

// first is the first reading after since that satisfies pred.
func (w *stkWatcher) first(cluster, group string, since time.Time, pred func(stkObs) bool) (stkObs, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, o := range w.obs[cluster+"/"+group] {
		if o.at.After(since) && pred(o) {
			return o, true
		}
	}
	return stkObs{}, false
}

// ever says whether a reading after since satisfies pred.
func (w *stkWatcher) ever(cluster, group string, since time.Time, pred func(stkObs) bool) (stkObs, bool) {
	return w.first(cluster, group, since, pred)
}

// share is the part of the readings after since that satisfy pred, and how many there are.
func (w *stkWatcher) share(cluster, group string, since time.Time, pred func(stkObs) bool) (float64, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, hit := 0, 0
	for _, o := range w.obs[cluster+"/"+group] {
		if o.at.After(since) {
			n++
			if pred(o) {
				hit++
			}
		}
	}
	if n == 0 {
		return 0, 0
	}
	return float64(hit) / float64(n), n
}

func (w *stkWatcher) latest(cluster, group string) (stkObs, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	list := w.obs[cluster+"/"+group]
	if len(list) == 0 {
		return stkObs{}, false
	}
	return list[len(list)-1], true
}

// timeline is what changed in the readings of a group, as text, from origin.
func (w *stkWatcher) timeline(cluster, group string, origin time.Time) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var parts []string
	var last string
	for _, o := range w.obs[cluster+"/"+group] {
		if s := o.String(); s != last {
			parts = append(parts, fmt.Sprintf("+%ds %s", int(o.at.Sub(origin).Seconds()), s))
			last = s
		}
	}
	return strings.Join(parts, " | ")
}

// --- the consumers of the test ------------------------------------------------------------------------

type stkMode int32

const (
	stkModeRun    stkMode = iota // commits what it read
	stkModeRepeat                // commits again the offsets it held when it froze: the same, every time
	stkModeSilent                // commits nothing
)

// stkSpec is how a member reads and commits.
type stkSpec struct {
	group, topic string
	perSec       int // 0: as fast as it can
	// gaps are the waits before the commits: gaps[n] before the commit number n+1 (the last one
	// repeats), counted from the previous commit (the start for the first).
	gaps []time.Duration
}

// stkMember is a member of a group (subscribe, the classic protocol) that commits by itself, at the
// pace of its spec, and that the test can freeze: it goes on polling, as a consumer that is stuck on
// something it does downstream does, and commits the same offsets or nothing.
type stkMember struct {
	cl     *kgo.Client
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once

	mode atomic.Int32
	read atomic.Int64
	// commits made, and the dates (Unix ms) of the first, the last, and of the last that moved a position.
	commits                            atomic.Int64
	firstCommit, lastCommit, lastMoved atomic.Int64
}

func (b *offsBench) stkMemberStart(sp stkSpec) *stkMember {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-"+sp.group), kgo.ConsumerGroup(sp.group), kgo.ConsumeTopics(sp.topic),
		kgo.Balancers(kgo.RangeBalancer()), kgo.DisableAutoCommit(), kgo.HeartbeatInterval(time.Second), kgo.FetchMaxWait(500*time.Millisecond))
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &stkMember{cl: cl, cancel: cancel, done: make(chan struct{})}
	b.t.Cleanup(m.stop)
	batch := 1000
	if sp.perSec > 0 {
		batch = 10
	}
	go func() {
		defer close(m.done)
		next := map[int32]kgo.EpochOffset{}
		committed := map[int32]int64{}
		var frozen map[int32]kgo.EpochOffset
		lastAt, due := time.Now(), time.Now()
		n := 0
		commit := func(offs map[int32]kgo.EpochOffset) bool {
			if len(offs) == 0 {
				return false
			}
			cctx, cc := context.WithTimeout(ctx, 10*time.Second)
			defer cc()
			var failed error
			cl.CommitOffsetsSync(cctx, map[string]map[int32]kgo.EpochOffset{sp.topic: offs}, func(_ *kgo.Client, _ *kmsg.OffsetCommitRequest, resp *kmsg.OffsetCommitResponse, err error) {
				failed = err
				if err != nil {
					return
				}
				for _, t := range resp.Topics {
					for _, p := range t.Partitions {
						if e := kerr.ErrorForCode(p.ErrorCode); e != nil && failed == nil {
							failed = e
						}
					}
				}
			})
			if failed != nil {
				return false
			}
			now := time.Now().UnixMilli()
			moved := false
			for p, eo := range offs {
				if eo.Offset > committed[p] {
					moved = true
				}
				committed[p] = eo.Offset
			}
			m.commits.Add(1)
			m.firstCommit.CompareAndSwap(0, now)
			m.lastCommit.Store(now)
			if moved {
				m.lastMoved.Store(now)
			}
			return true
		}
		for ctx.Err() == nil {
			pctx, pc := context.WithTimeout(ctx, time.Second)
			cnt := 0
			cl.PollRecords(pctx, batch).EachRecord(func(r *kgo.Record) {
				next[r.Partition] = kgo.EpochOffset{Epoch: r.LeaderEpoch, Offset: r.Offset + 1}
				cnt++
			})
			pc()
			m.read.Add(int64(cnt))
			if mode := stkMode(m.mode.Load()); mode != stkModeRepeat {
				frozen = nil
			}
			if time.Since(lastAt) >= sp.gaps[min(n, len(sp.gaps)-1)] {
				switch stkMode(m.mode.Load()) {
				case stkModeRun:
					if commit(next) {
						n++
						lastAt = time.Now()
					}
				case stkModeRepeat:
					if frozen == nil {
						frozen = map[int32]kgo.EpochOffset{}
						for p, eo := range next {
							frozen[p] = eo
						}
					}
					if commit(frozen) {
						n++
						lastAt = time.Now()
					}
				case stkModeSilent:
					lastAt = time.Now()
				}
			}
			if sp.perSec > 0 {
				due = due.Add(time.Duration(cnt) * time.Second / time.Duration(sp.perSec))
				if d := time.Until(due); d > 0 {
					select {
					case <-ctx.Done():
					case <-time.After(d):
					}
				} else if d < -time.Second {
					due = time.Now()
				}
			}
		}
	}()
	return m
}

func (m *stkMember) setMode(mode stkMode) { m.mode.Store(int32(mode)) }

// stop leaves the group.
func (m *stkMember) stop() {
	m.once.Do(func() {
		m.cancel()
		<-m.done
		m.cl.Close()
	})
}

// --- the API --------------------------------------------------------------------------------------------

// stkPage is the page of a group as the API says it.
type stkPage struct {
	Summary struct {
		Lag     *int64  `json:"lag"`
		Rate    float64 `json:"rate"`
		Members int     `json:"members"`
		Active  string  `json:"active"`
		Verdict struct {
			Name   string `json:"name"`
			Proofs []struct {
				Code string `json:"code"`
				Text string `json:"text"`
			} `json:"proofs"`
		} `json:"verdict"`
		Stalled []struct {
			Topic     string `json:"topic"`
			Partition *int32 `json:"partition"`
			Since     int64  `json:"since"`
		} `json:"stalled"`
		StalledTotal int `json:"stalled_total"`
	} `json:"summary"`
	Positions []struct {
		Topic       string   `json:"topic"`
		Partition   int32    `json:"partition"`
		Commit      *int64   `json:"commit"`
		End         *int64   `json:"end"`
		Lag         *int64   `json:"lag"`
		Rate        *float64 `json:"rate"`
		LastAdvance *int64   `json:"last_advance"`
		BeyondEnd   int64    `json:"beyond_end"`
	} `json:"positions"`
}

func stkGroup(c *client, cluster, group string) stkPage {
	c.t.Helper()
	var p stkPage
	c.get("/api/v1/clusters/"+cluster+"/groups/"+group, &p)
	return p
}

func (p stkPage) String() string {
	codes := []string{}
	for _, pr := range p.Summary.Verdict.Proofs {
		codes = append(codes, pr.Code)
	}
	lag := "?"
	if p.Summary.Lag != nil {
		lag = fmt.Sprint(*p.Summary.Lag)
	}
	return fmt.Sprintf("verdict %s %v, lag %s, rate %.1f, members %d, active %q, stalled %d", p.Summary.Verdict.Name, codes, lag, p.Summary.Rate, p.Summary.Members, p.Summary.Active, p.Summary.StalledTotal)
}

// stkAudit is the entry of the audit trail of a cluster that an event names.
func stkAudit(c *client, cluster string, id int64) (action, target string, found bool) {
	c.t.Helper()
	var entries []struct {
		ID     int64  `json:"id"`
		Action string `json:"action"`
		Target string `json:"target"`
	}
	c.get("/api/v1/audit?cluster="+cluster, &entries)
	for _, e := range entries {
		if e.ID == id {
			return e.Action, e.Target, true
		}
	}
	return "", "", false
}

// stkWaitEvent waits for an event of a group, written after since, and gives it.
func stkWaitEvent(t *testing.T, c *client, cluster, group, typ string, since time.Time, timeout time.Duration) offsEvent {
	t.Helper()
	var ev offsEvent
	waitDump(t, typ+" of "+group+" on "+cluster, timeout, func() bool {
		for _, e := range offsEvents(c, cluster, group, typ) {
			if e.TsHi >= since.UnixMilli()-3000 {
				ev = e
				return true
			}
		}
		return false
	}, offsDump(c, cluster, group))
	return ev
}

func (b *offsBench) endsSum(topic string) int64 {
	b.t.Helper()
	ends, err := b.adm.ListEndOffsets(context.Background(), topic)
	if err != nil {
		b.t.Fatal(err)
	}
	var sum int64
	ends.Each(func(o kadm.ListedOffset) { sum += o.Offset })
	return sum
}

// committedSum is what Kafka holds for the group on a topic, summed.
func (b *offsBench) committedSum(group, topic string) int64 {
	var sum int64
	for _, at := range b.committed(group)[topic] {
		sum += at
	}
	return sum
}

// stkRun is what the scenarios share.
type stkRun struct {
	b *offsBench
	c *client
	w *stkWatcher
	// start is when the consumers began.
	start time.Time
}

// stkTopics are the topics of the run: three partitions, written to as the scenarios say.
var stkTopics = []string{"stk-rec-t", "stk-sil-t", "slw-t", "s4-t", "rw-a-t", "rw-b-t", "bey-t", "sus-t"}

func TestStuckAndRewindOnARealKafka(t *testing.T) {
	b := offsUp(t)
	for _, topic := range stkTopics {
		b.topic(topic, asgParts)
		b.produce(topic, 30, asgParts)
	}
	// The internal topic is made by the first commit, and the stream of main reads it from there.
	if err := b.commitAdmin("stk-boot", stkTopics[0], asgParts, 1); err != nil {
		t.Fatal(err)
	}
	s := offsKoncierge(t, offsCluster("main", offsPlain, offsFast, asgActions), offsCluster("caps", offsPlain, offsFastNoStream, asgActions))
	c := s.client()
	for _, id := range stkClusters {
		waitFor(t, "the first reading of "+id, 90*time.Second, func() bool {
			var sum struct{ Counts struct{ Brokers int } }
			return c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200
		})
	}
	offsLive(t, c, "main")
	if st := offsStream(c, "caps"); st.State == "live" {
		t.Fatalf("caps reads the stream of __consumer_offsets: %+v", st)
	}
	r := &stkRun{b: b, c: c, w: stkWatch(t, s), start: time.Now()}

	t.Run("scenarios", func(t *testing.T) {
		t.Run("S6_commits_the_same_offset", func(t *testing.T) { r.stuck(t, "rec", stkModeRepeat) })
		t.Run("S6_commits_nothing", func(t *testing.T) { r.stuck(t, "sil", stkModeSilent) })
		t.Run("slow_group", r.slow)
		t.Run("S4_commits_every_4_minutes", r.coordinated)
		t.Run("S7a_reset_outside_koncierge", r.rewindOutside)
		t.Run("S7b_reset_by_koncierge", r.rewindByKoncierge)
		t.Run("S7c_commit_past_the_end", r.beyondEnd)
		t.Run("S7d_up_to_date_under_load", r.upToDate)
	})

	// Whatever the scenarios did, no group got an event that none of them provoked.
	rewinders := []string{"rw-a-g", "rw-b-g"}
	for _, cluster := range stkClusters {
		for _, e := range offsEvents(c, cluster, "", stkRewound) {
			if !slices.Contains(rewinders, e.Subject) {
				t.Errorf("%s: a rewind of %s that no scenario made: %s", cluster, e.Subject, e)
			}
		}
		for _, e := range offsEvents(c, cluster, "", stkBeyond) {
			if e.Subject != "bey-g" {
				t.Errorf("%s: %s for %s that no scenario put beyond the end: %s", cluster, stkBeyond, e.Subject, e)
			}
		}
	}
	for _, g := range []string{"stk-rec-g", "stk-sil-g", "slw-g", "s4-g", "rw-a-g", "rw-b-g", "bey-g", "sus-g"} {
		for _, cluster := range stkClusters {
			t.Logf("fact: timeline of %s on %s: %s", g, cluster, r.w.timeline(cluster, g, r.start))
		}
	}
}

// stuck (S6): a member that stops advancing while it goes on polling, the topic written to at 20 msg/s.
func (r *stkRun) stuck(t *testing.T, variant string, mode stkMode) {
	t.Parallel()
	b, c := r.b.as(t), r.c.as(t)
	group, topic := "stk-"+variant+"-g", "stk-"+variant+"-t"
	b.writeContinuously(topic, 20)
	m := b.stkMemberStart(stkSpec{group: group, topic: topic, gaps: []time.Duration{5 * time.Second}})
	began := time.Now()
	for _, cluster := range stkClusters {
		waitDump(t, group+" to be healthy on "+cluster, 120*time.Second, func() bool {
			o, ok := r.w.latest(cluster, group)
			return ok && o.verdict == "healthy" && m.commits.Load() >= 3
		}, offsDump(c, cluster, group))
	}
	time.Sleep(30 * time.Second) // advances of the position, seen by both
	// A group that is up to date by a few dozen messages is told hot_partition for a reading now and then
	// (one partition holds more than half of a lag of 60): healthy most of the time, and no problem.
	for _, cluster := range stkClusters {
		since := time.Now().Add(-30 * time.Second)
		healthy, n := r.w.share(cluster, group, since, func(o stkObs) bool { return o.verdict == "healthy" })
		t.Logf("fact: %s on %s before it freezes: healthy in %.0f %% of the %d readings of the last 30 s", group, cluster, healthy*100, n)
		if o, bad := r.w.ever(cluster, group, since, func(o stkObs) bool {
			return len(o.issues) > 0 || o.verdict == "stuck" || o.verdict == "stopped" || o.verdict == "slow"
		}); bad || healthy < 0.6 {
			t.Errorf("%s on %s before it freezes: healthy in %.0f %% of the readings, and %v (%s), want healthy and no problem", group, cluster, healthy*100, bad, o)
		}
	}
	t.Logf("fact: %s healthy on both clusters %s after it began", group, time.Since(began).Round(time.Second))

	frozen := time.Now()
	m.setMode(mode)
	time.Sleep(8 * time.Second) // the first commit of the frozen mode, the one that may still move the position
	moved := time.UnixMilli(m.lastMoved.Load())
	t.Logf("fact: %s frozen (%s) at %s, its position moved for the last time at %s (+%s), commits so far %d",
		group, map[stkMode]string{stkModeRepeat: "the same offsets again", stkModeSilent: "no commit"}[mode], frozen.Format("15:04:05"), moved.Format("15:04:05.000"), moved.Sub(frozen).Round(100*time.Millisecond), m.commits.Load())

	isStuck := func(o stkObs) bool { return o.has("group_stuck") }
	for _, cluster := range stkClusters {
		waitDump(t, group+" to be group_stuck on "+cluster, (stkWindow + 4*time.Minute), func() bool {
			_, ok := r.w.first(cluster, group, frozen, isStuck)
			return ok
		}, offsDump(c, cluster, group))
		o, _ := r.w.first(cluster, group, frozen, isStuck)
		sinceMoved := o.at.Sub(moved)
		t.Logf("fact: %s group_stuck on %s %s after the freeze, %s after its last advance (window %s): %s", group, cluster, o.at.Sub(frozen).Round(time.Second), sinceMoved.Round(time.Second), stkWindow, o)
		if sinceMoved < stkWindow-6*time.Second {
			t.Errorf("%s on %s: group_stuck %s after its last advance, before the window of %s", group, cluster, sinceMoved.Round(time.Second), stkWindow)
		}
		if sinceMoved > stkWindow+60*time.Second {
			t.Errorf("%s on %s: group_stuck only %s after its last advance, the window is %s", group, cluster, sinceMoved.Round(time.Second), stkWindow)
		}
		if o.has("growing_lag") {
			t.Errorf("%s on %s: growing_lag and group_stuck together: %s", group, cluster, o)
		}
		waitDump(t, group+" to have the verdict stuck on "+cluster, 30*time.Second, func() bool {
			l, ok := r.w.latest(cluster, group)
			return ok && l.verdict == "stuck"
		}, offsDump(c, cluster, group))
		if vo, ok := r.w.first(cluster, group, frozen, func(o stkObs) bool { return o.verdict == "stuck" }); ok {
			t.Logf("fact: %s verdict stuck on %s %s after its last advance", group, cluster, vo.at.Sub(moved).Round(time.Second))
		}
		page := stkGroup(c, cluster, group)
		t.Logf("fact: page of %s on %s while stuck: %s", group, cluster, page)
		if page.Summary.Verdict.Name != "stuck" || page.Summary.StalledTotal == 0 || page.Summary.Members != 1 {
			t.Errorf("page of %s on %s: %s, want stuck, with frozen partitions and one member", group, cluster, page)
		}
	}
	// A group that has members is not stopped, whoever judges it.
	for _, cluster := range stkClusters {
		if o, bad := r.w.ever(cluster, group, began, func(o stkObs) bool { return o.has("stopped_with_lag") || o.verdict == "stopped" }); bad {
			t.Errorf("%s on %s is told stopped while it has a member: %s", group, cluster, o)
		}
	}

	// It goes on again.
	resumed := time.Now()
	m.setMode(stkModeRun)
	for _, cluster := range stkClusters {
		waitDump(t, group+" to have no group_stuck on "+cluster, 3*time.Minute, func() bool {
			l, ok := r.w.latest(cluster, group)
			return ok && l.at.After(resumed) && !l.has("group_stuck") && l.verdict != "stuck"
		}, offsDump(c, cluster, group))
		o, _ := r.w.first(cluster, group, resumed, func(o stkObs) bool { return !o.has("group_stuck") && o.verdict != "stuck" })
		gone := o.at.Sub(resumed)
		waitDump(t, group+" to be healthy again on "+cluster, 3*time.Minute, func() bool {
			l, ok := r.w.latest(cluster, group)
			return ok && l.at.After(resumed) && l.verdict == "healthy" && len(l.issues) == 0
		}, offsDump(c, cluster, group))
		h, _ := r.w.first(cluster, group, resumed, func(o stkObs) bool { return o.verdict == "healthy" && len(o.issues) == 0 })
		t.Logf("fact: %s resumed: group_stuck gone on %s after %s, healthy with no problem after %s", group, cluster, gone.Round(time.Second), h.at.Sub(resumed).Round(time.Second))
		if gone > 60*time.Second {
			t.Errorf("%s on %s: group_stuck still there %s after the resumption", group, cluster, gone.Round(time.Second))
		}
		if h.at.Sub(resumed) > 2*time.Minute {
			t.Errorf("%s on %s: healthy only %s after the resumption", group, cluster, h.at.Sub(resumed).Round(time.Second))
		}
	}
	time.Sleep(20 * time.Second)
	for _, cluster := range stkClusters {
		if o, bad := r.w.ever(cluster, group, resumed.Add(2*time.Minute), func(o stkObs) bool { return o.has("group_stuck") || o.verdict == "stuck" }); bad {
			t.Errorf("%s on %s: stuck again after it resumed: %s", group, cluster, o)
		}
	}
}

// slow: a member that reads 15 msg/s of a topic written to at 40 is behind more and more, and is not
// stuck: its position moves every 5 s.
func (r *stkRun) slow(t *testing.T) {
	t.Parallel()
	b, c := r.b.as(t), r.c.as(t)
	group, topic := "slw-g", "slw-t"
	b.writeContinuously(topic, 40)
	b.stkMemberStart(stkSpec{group: group, topic: topic, perSec: 15, gaps: []time.Duration{5 * time.Second}})
	began := time.Now()
	for _, cluster := range stkClusters {
		waitDump(t, group+" to be slow on "+cluster, 4*time.Minute, func() bool {
			o, ok := r.w.latest(cluster, group)
			return ok && o.verdict == "slow"
		}, offsDump(c, cluster, group))
		o, _ := r.w.first(cluster, group, began, func(o stkObs) bool { return o.verdict == "slow" })
		t.Logf("fact: %s slow on %s %s after it began: %s", group, cluster, o.at.Sub(began).Round(time.Second), o)
	}
	// Longer than the window: a group that is judged on a window would be stuck by now.
	time.Sleep(max(time.Until(began.Add(stkWindow+90*time.Second)), 0))
	for _, cluster := range stkClusters {
		if o, bad := r.w.ever(cluster, group, began, func(o stkObs) bool {
			return o.has("group_stuck") || o.verdict == "stuck" || o.has("stopped_with_lag") || o.verdict == "stopped"
		}); bad {
			t.Errorf("%s on %s is stuck or stopped though it reads: %s", group, cluster, o)
		}
		// The rule of the growing lag (every value of the second half above every value of the first)
		// flaps on a consumer that commits every 5 s when the captures come every 2 s: the verdict is slow
		// in about half of the readings. It is said as it is; it must be slow most of the time at least.
		slow, n := r.w.share(cluster, group, began.Add(time.Minute), func(o stkObs) bool { return o.verdict == "slow" })
		t.Logf("fact: %s on %s: slow in %.0f %% of the %d readings after the first minute", group, cluster, slow*100, n)
		if slow < 0.3 {
			t.Errorf("%s on %s: slow in %.0f %% of the readings, want 30 %% at least", group, cluster, slow*100)
		}
		if p := stkGroup(c, cluster, group); p.Summary.Lag == nil || *p.Summary.Lag < 5000 {
			t.Errorf("%s on %s: %s, want a lag that grew (15 read for 40 written, 5 minutes)", group, cluster, p)
		}
		t.Logf("fact: page of %s on %s: %s", group, cluster, stkGroup(c, cluster, group))
	}
}

// coordinated (S4): a member that commits every 4 minutes, after a first advance, is neither stuck nor
// stopped: the window is twice what its interval is.
func (r *stkRun) coordinated(t *testing.T) {
	t.Parallel()
	b, c := r.b.as(t), r.c.as(t)
	group, topic := "s4-g", "s4-t"
	b.writeContinuously(topic, 5)
	m := b.stkMemberStart(stkSpec{group: group, topic: topic, gaps: []time.Duration{0, 30 * time.Second, 4 * time.Minute}})
	began := time.Now()
	// Commits at 0, 30 s, 4:30 and 8:30: two minutes past the last one.
	time.Sleep(max(time.Until(began.Add(10*time.Minute+30*time.Second)), 0))
	if n := m.commits.Load(); n < 4 {
		t.Errorf("the member committed %d times in 10 minutes, want 4 at least", n)
	}
	for _, cluster := range stkClusters {
		if o, bad := r.w.ever(cluster, group, began, func(o stkObs) bool {
			return o.has("group_stuck") || o.verdict == "stuck" || o.has("stopped_with_lag") || o.verdict == "stopped"
		}); bad {
			t.Errorf("%s on %s: stuck or stopped though it commits every 4 minutes: %s", group, cluster, o)
		}
		t.Logf("fact: page of %s on %s after 10 minutes: %s", group, cluster, stkGroup(c, cluster, group))
	}
}

// consumed makes a topic hold n records, read to its end by a group that then leaves: the group is
// empty and up to date, and Koncierge has seen it so on both clusters.
func (r *stkRun) consumed(t *testing.T, b *offsBench, c *client, group, topic string, n int) {
	t.Helper()
	b.produce(topic, n, asgParts)
	m := b.stkMemberStart(stkSpec{group: group, topic: topic, gaps: []time.Duration{500 * time.Millisecond}})
	waitFor(t, group+" to have read "+topic, 120*time.Second, func() bool { return b.committedSum(group, topic) == b.endsSum(topic) })
	m.stop()
	waitFor(t, "Kafka to say "+group+" Empty", 30*time.Second, func() bool { state, _ := b.kafkaSays(group); return state == "Empty" })
	for _, cluster := range stkClusters {
		waitDump(t, "the end of the group "+group+" to be seen on "+cluster, 60*time.Second, func() bool {
			p := stkGroup(c, cluster, group)
			return p.Summary.Lag != nil && *p.Summary.Lag == 0 && p.Summary.Members == 0
		}, offsDump(c, cluster, group))
	}
	time.Sleep(4 * time.Second) // two captures more
}

// rewindOutside (S7 a): kafka-consumer-groups resets a stopped group to the earliest; the consumer
// started again reads at 30 msg/s.
func (r *stkRun) rewindOutside(t *testing.T) {
	t.Parallel()
	b, c := r.b.as(t), r.c.as(t)
	group, topic := "rw-a-g", "rw-a-t"
	const backlog = 6000
	r.consumed(t, b, c, group, topic, backlog)

	reset := time.Now()
	out := b.tool("kafka-consumer-groups.sh", "--group", group, "--topic", topic, "--reset-offsets", "--to-earliest", "--execute")
	done := time.Now()
	t.Logf("fact: kafka-consumer-groups reset %s to the earliest at %s (the command took %s)", group, reset.Format("15:04:05.000"), done.Sub(reset).Round(100*time.Millisecond))
	if got := b.committedSum(group, topic); got != 0 {
		t.Fatalf("Kafka holds %d for %s after the reset:\n%s", got, group, out)
	}
	m := b.stkMemberStart(stkSpec{group: group, topic: topic, perSec: 30, gaps: []time.Duration{500 * time.Millisecond}})

	// The speed: the consumer reads 30 msg/s; Koncierge must say so from the readings that follow the
	// rewind. It is read every 500 ms for 45 s from the end of the reset, before anything else is awaited.
	type point struct {
		at         time.Time
		main, caps float64
	}
	var series []point
	for time.Since(done) < 45*time.Second {
		time.Sleep(500 * time.Millisecond)
		g1, _ := asgList(c, "main", group)
		g2, _ := asgList(c, "caps", group)
		series = append(series, point{time.Now(), g1.Rate, g2.Rate})
	}
	read := m.read.Load()
	if m.firstCommit.Load() == 0 {
		t.Fatalf("the consumer started again never committed")
	}
	resumed := time.UnixMilli(m.firstCommit.Load())
	t.Logf("fact: the consumer started again committed for the first time %s after the end of the reset, and read %.1f msg/s on average since", resumed.Sub(done).Round(100*time.Millisecond), float64(read)/time.Since(resumed).Seconds())

	for _, cluster := range stkClusters {
		ev := stkWaitEvent(t, c, cluster, group, stkRewound, reset, 90*time.Second)
		t.Logf("fact: %s on %s, %s after the reset: %s", stkRewound, cluster, time.Since(reset).Round(time.Second), ev)
		if by, _ := ev.Details["by"].(string); by != "outside" || ev.num("audit_id") != 0 {
			t.Errorf("%s on %s: %s, want by outside and no audit entry", stkRewound, cluster, ev)
		}
		// The captures see the position when they come: on caps one of them may come after the consumer
		// started again, which says 30 for a partition and not 0 (the event counts what it saw).
		if want := int64(backlog + 30); ev.num("messages") > want || ev.num("messages") < want-500 || ev.num("partitions_total") != asgParts || (cluster == "main" && ev.num("messages") != want) {
			t.Errorf("%s on %s: %s, want %d messages on %d partitions (500 fewer at most on the captures)", stkRewound, cluster, ev, backlog+30, asgParts)
		}
	}

	firstOK := map[string]time.Duration{}
	var line []string
	for i, p := range series {
		since := p.at.Sub(resumed)
		if _, seen := firstOK["main"]; !seen && since >= 0 && p.main >= 24 && p.main <= 36 {
			firstOK["main"] = since
		}
		if _, seen := firstOK["caps"]; !seen && since >= 0 && p.caps >= 24 && p.caps <= 36 {
			firstOK["caps"] = since
		}
		if i%4 == 0 && since >= -2*time.Second {
			line = append(line, fmt.Sprintf("%+.1fs main %.1f caps %.1f", since.Seconds(), p.main, p.caps))
		}
	}
	t.Logf("fact: speed read by Koncierge, from the first commit of the consumer started again (30 msg/s asked) : %s", strings.Join(line, " ; "))
	t.Logf("fact: first reading of the speed within 30 +/- 20 %% after the first commit: main %v, caps %v (captures every 2 s)", firstOK["main"], firstOK["caps"])
	for _, cluster := range stkClusters {
		d, ok := firstOK[cluster]
		if !ok || d > 2*stkTick+2*time.Second {
			t.Errorf("speed on %s: within 30 +/- 20 %% after %v (found %v), want at the second reading after the resumption (%s)", cluster, d, ok, 2*stkTick+2*time.Second)
		}
	}
	// And it stays right.
	last := series[len(series)-1]
	if last.main < 24 || last.main > 36 || last.caps < 24 || last.caps > 36 {
		t.Errorf("speed at the end: main %.1f, caps %.1f, want 30 +/- 20 %%", last.main, last.caps)
	}
}

// rewindByKoncierge (S7 b): the reset made by Koncierge is the event "by koncierge", with the audit entry.
func (r *stkRun) rewindByKoncierge(t *testing.T) {
	t.Parallel()
	b, c := r.b.as(t), r.c.as(t)
	group, topic := "rw-b-g", "rw-b-t"
	const backlog = 6000
	r.consumed(t, b, c, group, topic, backlog)

	reset := time.Now()
	asgApply(c, "main", action{"kind": "offsets.reset", "group": group, "to": "earliest", "topics": []string{topic}, "force": true})
	if got := b.committedSum(group, topic); got != 0 {
		t.Fatalf("Kafka holds %d for %s after the reset by Koncierge", got, group)
	}
	ev := stkWaitEvent(t, c, "main", group, stkRewound, reset, 90*time.Second)
	t.Logf("fact: %s on main, %s after the reset by Koncierge: %s", stkRewound, time.Since(reset).Round(time.Second), ev)
	if by, _ := ev.Details["by"].(string); by != "koncierge" || ev.num("audit_id") <= 0 {
		t.Errorf("%s on main: %s, want by koncierge with an audit_id", stkRewound, ev)
	}
	if ev.num("messages") != backlog+30 {
		t.Errorf("%s on main: %s, want %d messages", stkRewound, ev, backlog+30)
	}
	if act, target, found := stkAudit(c, "main", ev.num("audit_id")); !found || act != "action.offsets.reset" {
		t.Errorf("the audit entry %d of the event: action %q target %q (found %v), want action.offsets.reset", ev.num("audit_id"), act, target, found)
	} else {
		t.Logf("fact: the audit entry %d of the event is %s on %s", ev.num("audit_id"), act, target)
	}
	// Koncierge's audit says nothing of the other cluster of the bench, which reads the same Kafka: the
	// reset is "outside" for it.
	ev2 := stkWaitEvent(t, c, "caps", group, stkRewound, reset, 90*time.Second)
	t.Logf("fact: %s of the same reset on caps (another cluster for Koncierge, same Kafka): %s", stkRewound, ev2)
}

// beyondEnd (S7 c): a commit 1000 past the end of every partition.
func (r *stkRun) beyondEnd(t *testing.T) {
	t.Parallel()
	b, c := r.b.as(t), r.c.as(t)
	group, topic := "bey-g", "bey-t"
	b.produce(topic, 3000-30, asgParts) // 1000 on each partition, with the 30 of the start
	ends, err := b.adm.ListEndOffsets(context.Background(), topic)
	if err != nil {
		t.Fatal(err)
	}
	offs := kadm.Offsets{topic: map[int32]kadm.Offset{}}
	ends.Each(func(o kadm.ListedOffset) {
		offs[topic][o.Partition] = kadm.Offset{Topic: topic, Partition: o.Partition, At: o.Offset + 1000}
	})
	committed := time.Now()
	rs, err := b.adm.CommitOffsets(context.Background(), group, offs)
	if err == nil {
		err = rs.Error()
	}
	if err != nil {
		t.Fatalf("commit beyond the end: %v", err)
	}
	t.Logf("fact: Kafka accepted a commit at end+1000 on %v partitions of %s (ends summed %v)", len(offs[topic]), topic, b.endsSum(topic))

	for _, cluster := range stkClusters {
		ev := stkWaitEvent(t, c, cluster, group, stkBeyond, committed, 90*time.Second)
		t.Logf("fact: %s on %s, %s after the commit: %s", stkBeyond, cluster, time.Since(committed).Round(time.Second), ev)
		if ev.num("beyond") != 3000 || ev.num("partitions_total") != asgParts {
			t.Errorf("%s on %s: %s, want 3000 beyond the end on %d partitions", stkBeyond, cluster, ev, asgParts)
		}
		var p stkPage
		waitDump(t, "beyond_end on the positions of "+group+" on "+cluster, 60*time.Second, func() bool {
			p = stkGroup(c, cluster, group)
			n := 0
			for _, pos := range p.Positions {
				if pos.BeyondEnd == 1000 {
					n++
				}
			}
			return n == asgParts
		}, offsDump(c, cluster, group))
		t.Logf("fact: page of %s on %s: %s, beyond_end %v", group, cluster, p, func() []int64 {
			var out []int64
			for _, pos := range p.Positions {
				out = append(out, pos.BeyondEnd)
			}
			return out
		}())
		if p.Summary.Verdict.Name == "healthy" || p.Summary.Active == "active" {
			t.Errorf("%s on %s: verdict %s, active %q, a group past the end is neither healthy nor active", group, cluster, p.Summary.Verdict.Name, p.Summary.Active)
		}
		if p.Summary.Lag != nil && *p.Summary.Lag != 0 {
			t.Errorf("%s on %s: lag %d, want 0 (beyond_end is the figure that tells)", group, cluster, *p.Summary.Lag)
		}
	}
}

// upToDate (S7 d): a group that keeps up with 600 msg/s is never told beyond the end, whatever the
// captures read first (the ends before the commits).
func (r *stkRun) upToDate(t *testing.T) {
	t.Parallel()
	b, c := r.b.as(t), r.c.as(t)
	group, topic := "sus-g", "sus-t"
	b.writeContinuously(topic, 600)
	b.stkMemberStart(stkSpec{group: group, topic: topic, gaps: []time.Duration{500 * time.Millisecond}})
	began := time.Now()
	ends0 := b.endsSum(topic)
	waitFor(t, group+" to read", 60*time.Second, func() bool { return b.committedSum(group, topic) > 0 })
	checks := 0
	for time.Since(began) < 150*time.Second {
		time.Sleep(2 * time.Second)
		for _, cluster := range stkClusters {
			p := stkGroup(c, cluster, group)
			for _, pos := range p.Positions {
				if pos.BeyondEnd != 0 {
					t.Errorf("%s on %s: beyond_end %d on %s/%d (commit %v, end %v)", group, cluster, pos.BeyondEnd, pos.Topic, pos.Partition, pos.Commit, pos.End)
				}
			}
			checks++
		}
	}
	produced := float64(b.endsSum(topic)-ends0) / time.Since(began).Seconds()
	t.Logf("fact: %s followed 2 minutes under %.0f msg/s produced (oracle: the ends of the topic), %d readings of the positions, lag at the end %s", group, produced, checks, stkGroup(c, "main", group))
	// A member that commits twice a second is judged like the others: up to date, so healthy (a balanced
	// group may be told hot_partition for a reading when its lag is a few dozen messages), never "no
	// advance seen" (the first minute left aside).
	for _, cluster := range stkClusters {
		since := time.Now().Add(-90 * time.Second)
		healthy, n := r.w.share(cluster, group, since, func(o stkObs) bool { return o.verdict == "healthy" })
		t.Logf("fact: %s on %s: healthy in %.0f %% of the %d readings of the last 90 s", group, cluster, healthy*100, n)
		if o, bad := r.w.ever(cluster, group, since, func(o stkObs) bool { return o.verdict == "unknown" || o.verdict == "stuck" || o.verdict == "stopped" }); bad || healthy < 0.8 {
			t.Errorf("%s on %s under load: healthy in %.0f %% of the readings, and %v (%s), want healthy (a member that commits every 500 ms, up to date)", group, cluster, healthy*100, bad, o)
		}
	}
	if produced < 500 {
		t.Errorf("the topic was written to at %.0f msg/s, the scenario wants 500 at least", produced)
	}
	for _, cluster := range stkClusters {
		for _, e := range offsEvents(c, cluster, group, stkBeyond) {
			t.Errorf("%s on %s: %s", stkBeyond, cluster, e)
		}
	}
}
