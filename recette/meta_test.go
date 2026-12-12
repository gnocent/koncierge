//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/collector"
)

// Criterion 6 of the v11 (lot 2) on a real Kafka: Koncierge reads the log of the metadata
// (__cluster_metadata) of the controllers and dates the events of a capture at the time of the record
// that tells them. The bench is banc-consoles/meta (four brokers in KRaft, three of them controllers
// whose listener CONTROLLER is SASL PLAIN, the fourth a broker only); the image is KC_KAFKA_IMAGE
// (recette/pass-meta.sh plays 3.9.2 and 4.4.0). Koncierge is configured with the section controller and
// a topology interval of 15 s (metaInterval): the captures come at that pace, and every gesture below
// waits for them (it never forces one).
//
// The oracles are Kafka itself and the clock of the test (the containers share the clock of the VM):
//   - an administration gesture (a topic created or deleted, a configuration altered): the time before
//     the request and the time of its answer, the record is written in between;
//   - a broker that leaves and an ISR that shrinks or comes back: the first Metadata, asked every 100 ms
//     without Koncierge, that shows it.
//
// The events must be exact (ts_lo = ts_hi) and within one second of the oracle (metaWithin). The tests
// are subtests of one bench and of one Koncierge, in the order below; each starts by waiting for the
// cluster to be whole again. The facts that the run finds out (the gaps measured, the states the reader
// goes through) are logged as "fact: ..." lines.
//
//   - topic_created, topic_config, broker_config, topic_deleted: the administration gestures;
//   - broker_stop: a controlled stop of the broker 4 (broker_left), and its return;
//   - isr_shrunk: the broker 4 paused (docker pause) while the topic is written to, long enough for a
//     capture to see the ISR shrunk and short enough not to isolate the broker (9 s);
//   - flap: the same pause, but right after a capture and lifted before the next: the ISR is shrunk and
//     back between two captures, and the journal has it (one isr_shrunk with returned_after_ms);
//   - round_trip: a topic created then deleted between two captures;
//   - quorum_leader: the leader of the quorum restarted while the reader reads;
//   - rights: an account without the rights (none, ClusterAction only, Describe only, both).

const (
	metaInterval = 15 * time.Second
	metaWithin   = time.Second
	metaID       = "meta"
	metaFollow   = "kc-meta-t" // broker 4 is a follower of each of its partitions
)

// metaCluster is the YAML of the cluster of the bench with the section controller, signed in as user.
func metaCluster(id, user, pass string) string {
	return offsCluster(id, metaPlain[:3], "topology_interval: "+metaInterval.String(), fmt.Sprintf(
		"    controller:\n      addresses: [%s]\n      sasl: {mechanism: PLAIN, username: %s, password: %s}\n",
		strings.Join(metaCtl, ", "), user, pass))
}

func nowMs() int64 { return time.Now().UnixMilli() }

func sleepUntil(at time.Time) {
	if d := time.Until(at); d > 0 {
		time.Sleep(d)
	}
}

func stamp(ms int64) string { return time.UnixMilli(ms).Format("15:04:05.000") }

// --- Koncierge, as the API says it ------------------------------------------------------

// metaState is what the summary of a cluster says of its collection.
type metaState struct {
	At  int64 // last_topology_at: the date of the Metadata of the last capture (ms)
	OK  bool
	Ms  int64
	Log *collector.MetaLogHealth
}

func metaStateOf(c *client, cluster string) (metaState, bool) {
	var s struct {
		Collection collector.Health `json:"collection"`
	}
	if c.get("/api/v1/clusters/"+cluster+"/summary", &s) != 200 {
		return metaState{}, false
	}
	h := s.Collection
	return metaState{At: h.LastTopologyAt, OK: h.LastTopologyOK, Ms: h.TopologyDuration, Log: h.MetaLog}, true
}

type metaIssue struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Detail   string `json:"detail"`
}

// metaProblem is the problem metadata_log_unreadable of a cluster, nil when it is not raised.
func metaProblem(c *client, cluster string) *metaIssue {
	var out struct {
		Items []metaIssue `json:"items"`
	}
	if c.get("/api/v1/clusters/"+cluster+"/issues", &out) != 200 {
		return nil
	}
	for i := range out.Items {
		if out.Items[i].Kind == "metadata_log_unreadable" {
			return &out.Items[i]
		}
	}
	return nil
}

// --- the run -----------------------------------------------------------------------------

type metaRun struct {
	t   *testing.T
	b   *metaBench
	c   *client
	ver string
}

func (r *metaRun) fact(format string, args ...any) {
	r.t.Helper()
	r.t.Logf("fact: %s %s", r.ver, fmt.Sprintf(format, args...))
}

// sub runs a subtest: the bench, the client and the logs follow its T.
func (r *metaRun) sub(name string, fn func()) {
	parent := r.t
	parent.Run(name, func(t *testing.T) {
		r.t, r.b.t, r.c.t = t, t, t
		defer func() { r.t, r.b.t, r.c.t = parent, parent, parent }()
		fn()
	})
}

func (r *metaRun) state() metaState {
	st, _ := metaStateOf(r.c, metaID)
	return st
}

// waitCapture waits for a capture newer than after, and gives its date and the time it was seen,
// which is the end of the capture: the next one begins metaInterval later.
func (r *metaRun) waitCapture(after int64, timeout time.Duration) (int64, time.Time) {
	r.t.Helper()
	at, seen, ok := metaWaitCapture(r.c, metaID, after, timeout)
	if !ok {
		r.dump(0)
		r.t.Fatalf("no capture after %s within %s", stamp(after), timeout)
	}
	return at, seen
}

// metaWaitCapture polls the summary of a cluster until a capture is newer than after.
func metaWaitCapture(c *client, cluster string, after int64, timeout time.Duration) (int64, time.Time, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if st, ok := metaStateOf(c, cluster); ok && st.OK && st.At > after {
			return st.At, time.Now(), true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return 0, time.Time{}, false
}

// settled says whether the four brokers are there and every partition has its leader and its full ISR.
func (r *metaRun) settled() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	md, err := r.b.adm.Metadata(ctx)
	if err != nil || len(md.Brokers) < 4 {
		return false
	}
	for _, td := range md.Topics {
		if td.Err != nil {
			return false
		}
		for _, p := range td.Partitions {
			if p.Err != nil || p.Leader < 0 || len(p.ISR) != len(p.Replicas) {
				return false
			}
		}
	}
	return true
}

// calm waits for the cluster to be whole and the reader live, then for that many captures after it:
// a capture is dated by the log only when the reader was live at it and at the one before.
func (r *metaRun) calm(captures int) (at int64, seen time.Time) {
	r.t.Helper()
	waitDump(r.t, "the cluster to be whole and the reader live", 5*time.Minute, func() bool {
		st := r.state()
		return r.settled() && st.Log != nil && st.Log.State == "live"
	}, func() { r.dump(0) })
	at = r.state().At
	for i := 0; i < captures; i++ {
		at, seen = r.waitCapture(at, 2*metaInterval+30*time.Second)
	}
	return at, seen
}

// events are the events of the types whose subject is subject (any when empty), oldest first.
func (r *metaRun) events(subject string, types ...string) []offsEvent {
	var out []offsEvent
	for _, e := range offsEvents(r.c, metaID, "", types...) {
		if subject == "" || e.Subject == subject {
			out = append(out, e)
		}
	}
	return out
}

// waitEvent waits for an event of a type and subject dated since, and gives the first.
func (r *metaRun) waitEvent(timeout time.Duration, since int64, typ, subject string) (offsEvent, bool) {
	r.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		for _, e := range r.events(subject, typ) {
			if e.TsHi >= since {
				return e, true
			}
		}
		if time.Now().After(deadline) {
			return offsEvent{}, false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// dump says what the journal and the reader held, for the reader of a failure.
func (r *metaRun) dump(since int64, types ...string) {
	r.t.Helper()
	st, _ := metaStateOf(r.c, metaID)
	j, _ := json.Marshal(st.Log)
	r.t.Logf("dump: capture at %s (ok %v, %d ms); health metadata_log: %s", stamp(st.At), st.OK, st.Ms, j)
	for _, e := range offsEvents(r.c, metaID, "", types...) {
		if e.TsHi >= since {
			r.t.Logf("dump: event %s (%s .. %s)", e, stamp(e.TsLo), stamp(e.TsHi))
		}
	}
}

// judge says whether an event is exact and within metaWithin of the window [lo, hi] of the oracle
// (the same instant twice when it is a point), and logs the gap.
func (r *metaRun) judge(gesture string, e offsEvent, lo, hi int64) bool {
	r.t.Helper()
	dist := int64(0)
	switch {
	case e.TsHi < lo:
		dist = lo - e.TsHi
	case e.TsHi > hi:
		dist = e.TsHi - hi
	}
	exact := e.TsLo == e.TsHi
	r.fact("%s: %s %s, exact %v, at %s: %+d ms from the end of the oracle window, %+d ms from its start (outside it by %d ms)",
		gesture, e.Type, e.Subject, exact, stamp(e.TsHi), e.TsHi-hi, e.TsHi-lo, dist)
	ok := true
	if !exact {
		r.t.Errorf("%s: %s %s is not exact (ts_lo %s, ts_hi %s, %d ms apart)", gesture, e.Type, e.Subject, stamp(e.TsLo), stamp(e.TsHi), e.TsHi-e.TsLo)
		ok = false
	}
	if dist > metaWithin.Milliseconds() {
		r.t.Errorf("%s: %s %s is %d ms from the gesture, expected under %d", gesture, e.Type, e.Subject, dist, metaWithin.Milliseconds())
		ok = false
	}
	return ok
}

// must waits for an event and judges it; a missing one is a failure that dumps the journal.
func (r *metaRun) must(gesture string, since int64, typ, subject string, lo, hi int64) (offsEvent, bool) {
	r.t.Helper()
	e, ok := r.waitEvent(2*metaInterval+30*time.Second, since, typ, subject)
	if !ok {
		r.dump(since-5000, typ, "topic_config_changed", "broker_config_changed", "isr_shrunk", "isr_expanded", "broker_left", "broker_joined", "topic_created", "topic_deleted", "leader_changed", "metadata_log_gap")
		r.t.Errorf("%s: no %s event for %s after %s", gesture, typ, subject, stamp(since))
		return offsEvent{}, false
	}
	r.judge(gesture, e, lo, hi)
	return e, true
}

// admin runs a request of administration and gives the time before it and the time of its answer.
func (r *metaRun) admin(do func(ctx context.Context) error) (before, after int64) {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	before = nowMs()
	err := do(ctx)
	after = nowMs()
	if err != nil {
		r.t.Fatalf("the gesture failed: %v", err)
	}
	return before, after
}

func alterErr(rs kadm.AlterConfigsResponses, err error) error {
	if err != nil {
		return err
	}
	for _, r := range rs {
		if r.Err != nil {
			return fmt.Errorf("%s: %w (%s)", r.Name, r.Err, r.ErrMessage)
		}
	}
	return nil
}

// --- the pause of the broker 4 --------------------------------------------------------------

// writer writes to a topic every 50 ms (an ISR only shrinks behind a follower that falls behind).
func (r *metaRun) writer(topic string) (stop func()) {
	prod, err := kgo.NewClient(kgo.SeedBrokers(metaPlain[:3]...), kgo.ClientID("recette-meta-prod"), kgo.RecordPartitioner(kgo.RoundRobinPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		r.t.Fatal(err)
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				prod.Produce(context.Background(), &kgo.Record{Topic: topic, Value: []byte("kc-meta")}, nil)
			}
		}
	}()
	return func() { close(done); wg.Wait(); prod.Close() }
}

// followed are the partitions of the topic that the broker 4 follows (the others never lose it from
// their ISR to a pause).
func (r *metaRun) followed(topic string) []int32 {
	v, err := r.b.view(topic)
	if err != nil {
		r.t.Fatalf("Metadata: %v", err)
	}
	var out []int32
	for _, p := range v.topics[topic] {
		if has(p.replicas, 4) && p.leader != 4 {
			out = append(out, p.id)
		}
	}
	if len(out) == 0 {
		r.t.Fatalf("the broker 4 follows no partition of %s: %+v", topic, v.topics[topic])
	}
	return out
}

// isrWatch polls Metadata every 100 ms until every partition has (in: true) or has not (in: false) the
// broker 4 in its ISR, or until the deadline; it gives the first time each partition showed it.
func (r *metaRun) isrWatch(topic string, parts []int32, in bool, deadline time.Time) map[int32]int64 {
	seen := map[int32]int64{}
	for time.Now().Before(deadline) && len(seen) < len(parts) {
		if v, err := r.b.view(topic); err == nil {
			at := nowMs()
			for _, p := range v.topics[topic] {
				if _, done := seen[p.id]; !done && has(p.isr, 4) == in && has(parts, p.id) {
					seen[p.id] = at
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return seen
}

func dockerRun(args ...string) error {
	return exec.Command("docker", args...).Run()
}

// --- the test -----------------------------------------------------------------------------

func TestMetaLogOnARealKafka(t *testing.T) {
	b := metaUp(t)
	r := &metaRun{t: t, b: b, ver: b.version}
	b.tool("kafka-topics.sh", "--create", "--topic", metaFollow, "--replica-assignment", "1:2:4,2:3:4,3:4:1")

	// `koncierge check` first: the line of the controller, with every right.
	out, code := offsCheck(t, metaCluster(metaID, "broker", "broker-banc"))
	line := regexp.MustCompile(`(?m)^  ok +controller +(.*)$`).FindStringSubmatch(out)
	if line == nil || code != 0 {
		t.Fatalf("koncierge check with both rights: exit %d, no line ok controller:\n%s", code, out)
	}
	r.fact("check with ClusterAction and Describe: exit 0, line controller: %s", line[1])

	srv := offsKoncierge(t, metaCluster(metaID, "broker", "broker-banc"))
	r.c = srv.client()
	r.fact("Koncierge reads the controllers 127.0.0.1:18131-18133 (SASL PLAIN), topology_interval %s", metaInterval)
	// Two captures after the reader is live: the first window it covers.
	waitDump(t, "the reader of the log to be live", 3*time.Minute, func() bool {
		st := r.state()
		return st.Log != nil && st.Log.State == "live"
	}, func() { r.dump(0) })
	r.calm(2)
	st := r.state()
	r.fact("the reader is live at offset %d (high watermark %d), the first captures are done", st.Log.Offset, st.Log.HighWatermark)

	var created string
	r.sub("topic_created", func() {
		created = fmt.Sprintf("kc-meta-a-%d", time.Now().Unix()%100000)
		before, after := r.admin(func(ctx context.Context) error {
			_, err := r.b.adm.CreateTopic(ctx, 3, 3, nil, created)
			return err
		})
		r.must("topic_created", before-2000, "topic_created", created, before, after)
	})

	r.sub("topic_config", func() {
		if created == "" {
			r.t.Fatal("no topic: topic_created did not create one, so this step proved nothing")
		}
		before, after := r.admin(func(ctx context.Context) error {
			return alterErr(r.b.adm.AlterTopicConfigs(ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "retention.ms", Value: kadm.StringPtr("3600000")}}, created))
		})
		r.must("topic_config", before-2000, "topic_config_changed", created, before, after)
	})

	r.sub("broker_config", func() {
		before, after := r.admin(func(ctx context.Context) error {
			return alterErr(r.b.adm.AlterBrokerConfigs(ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "log.retention.ms", Value: kadm.StringPtr("259200000")}}, 4))
		})
		r.must("broker_config", before-2000, "broker_config_changed", "4", before, after)
	})

	r.sub("topic_deleted", func() {
		if created == "" {
			r.t.Fatal("no topic: topic_created did not create one, so this step proved nothing")
		}
		before, after := r.admin(func(ctx context.Context) error {
			rs, err := r.b.adm.DeleteTopics(ctx, created)
			if err != nil {
				return err
			}
			for _, d := range rs {
				if d.Err != nil {
					return d.Err
				}
			}
			return nil
		})
		r.must("topic_deleted", before-2000, "topic_deleted", created, before, after)
	})

	r.sub("broker_stop", func() { r.brokerStop("broker_stop", 0) })
	r.sub("broker_stop_early", func() { r.brokerStop("broker_stop_early", 4*time.Second) })
	r.sub("isr_shrunk", r.isrShrunk)
	r.sub("flap", r.flap)
	r.sub("round_trip", r.roundTrip)
	r.sub("quorum_leader", r.quorumLeader)
	r.sub("rights", r.rights)

	st = r.state()
	j, _ := json.Marshal(st.Log)
	r.fact("end of the run, health metadata_log of the cluster: %s", j)
	if st.Log != nil && st.Log.Gaps != 0 {
		t.Errorf("the reader counts %d gaps at the end of the run, expected 0", st.Log.Gaps)
	}
}

// brokerStop: a controlled stop of the broker 4 is a broker_left at the time Metadata drops it, and its
// start a broker_joined at the time Metadata lists it again (told, not asserted). The stop is made right
// after a capture, the next one coming about 15 s later; with a lead, it is made that long before the next
// capture instead, so that the capture falls while the broker is gone from Metadata and not yet fenced.
func (r *metaRun) brokerStop(label string, lead time.Duration) {
	t := r.t
	_, seen := r.calm(1)
	if lead > 0 {
		sleepUntil(seen.Add(metaInterval - lead))
	}
	began := nowMs()
	stopped := make(chan error, 1)
	var stoppedAt int64
	go func() {
		err := dockerRun("stop", "-t", "60", "kc-meta-n4")
		stoppedAt = nowMs()
		stopped <- err
	}()
	// The captures that come while the broker leaves (told with the gap of the event to the gesture).
	var capMu sync.Mutex
	var captures []int64
	sampling := make(chan struct{})
	defer close(sampling)
	go func() {
		last := r.state().At
		for {
			select {
			case <-sampling:
				return
			case <-time.After(200 * time.Millisecond):
			}
			if st, ok := metaStateOf(r.c, metaID); ok && st.At != last {
				last = st.At
				capMu.Lock()
				captures = append(captures, st.At-began)
				capMu.Unlock()
			}
		}
	}()
	var gone int64
	r.b.until("the broker 4 to leave Metadata", 90*time.Second, func() bool {
		v, err := r.b.view()
		if err == nil && !v.brokers[4] {
			gone = nowMs()
			return true
		}
		return false
	})
	r.fact("%s: Metadata drops the broker 4 %d ms after docker stop", label, gone-began)
	if err := <-stopped; err != nil {
		t.Fatalf("docker stop: %v", err)
	}
	e, ok := r.must(label, began-2000, "broker_left", "4", gone, gone)
	if ok {
		r.fact("%s: docker stop returned %d ms after it began; broker_left is %+d ms from that (details %v)", label, stoppedAt-began, e.TsHi-stoppedAt, e.Details)
	}
	for _, ev := range r.events("4", "broker_left", "broker_joined", "isr_shrunk") {
		if ev.TsHi >= began-2000 {
			r.fact("%s: journal, %s, %d ms after the gesture began (ts_lo %+d, ts_hi %+d ms)", label, ev, ev.TsHi-began, ev.TsLo-began, ev.TsHi-began)
		}
	}
	sleepUntil(time.UnixMilli(began).Add(12 * time.Second)) // the session of the stopped broker expires at 9 s
	for _, rec := range r.brokerRecords(4, began-2000) {
		r.fact("%s: the log of the metadata holds, %s", label, rec)
	}
	capMu.Lock()
	r.fact("%s: captures (the date of their Metadata) %v ms after the gesture began; Metadata dropped the broker at %d ms", label, captures, gone-began)
	capMu.Unlock()

	startedAt := nowMs()
	if err := dockerRun("start", "kc-meta-n4"); err != nil {
		t.Fatalf("docker start: %v", err)
	}
	var back int64
	r.b.until("the broker 4 to be listed again", 180*time.Second, func() bool {
		v, err := r.b.view()
		if err == nil && v.brokers[4] {
			back = nowMs()
			return true
		}
		return false
	})
	r.fact("%s: Metadata lists the broker 4 again %d ms after docker start", label, back-startedAt)
	if e, ok := r.waitEvent(2*metaInterval+30*time.Second, startedAt-2000, "broker_joined", "4"); ok {
		r.judge("broker_joined (told)", e, back, back)
	} else {
		r.fact("%s: no broker_joined for the broker 4 after its start (told, not asserted)", label)
	}
	r.b.waitBack4(180 * time.Second)
}

// isrShrunk pauses the broker 4 so that one capture sees the ISR shrunk: the pause begins about 5.5 s
// before the next capture (the ISR shrinks 4.3 to 4.5 s after it) and lasts a second beyond it, 7.5 s
// at the most (the broker is isolated at 9 s). A pause that no capture saw is made again.
func (r *metaRun) isrShrunk() {
	t := r.t
	for attempt := 1; attempt <= 3; attempt++ {
		_, seen := r.calm(1)
		parts := r.followed(metaFollow)
		next := seen.Add(metaInterval) // the capture that follows begins about then
		sleepUntil(next.Add(-5500 * time.Millisecond))
		stop := r.writer(metaFollow)
		began := time.Now()
		if err := dockerRun("pause", "kc-meta-n4"); err != nil {
			stop()
			t.Fatalf("docker pause: %v", err)
		}
		// The oracle, while the pause lasts: the first Metadata that shows each ISR shrunk.
		out := r.isrWatch(metaFollow, parts, false, began.Add(7500*time.Millisecond))
		sleepUntil(next.Add(1200 * time.Millisecond)) // the capture has read Metadata by then
		lifted := time.Now()
		if err := dockerRun("unpause", "kc-meta-n4"); err != nil {
			t.Fatalf("docker unpause: %v", err)
		}
		stop()
		r.fact("isr_shrunk (attempt %d): paused %s, ISR shrunk seen on %d of %d partitions %v ms after the pause began (capture expected %.1f s into it)",
			attempt, lifted.Sub(began).Round(100*time.Millisecond), len(out), len(parts), shrunkAfter(out, began), next.Sub(began).Seconds())
		r.b.waitBack4(120 * time.Second)
		r.calm(0)
		r.waitCapture(lifted.UnixMilli(), 2*metaInterval)
		// Did a capture see the ISR shrunk? An event isr_shrunk of the topic, whatever its date, says so.
		var found []offsEvent
		for _, p := range parts {
			subject := fmt.Sprintf("%s/%d", metaFollow, p)
			for _, e := range r.events(subject, "isr_shrunk") {
				if e.TsHi >= began.UnixMilli()-2000 {
					found = append(found, e)
				}
			}
		}
		if len(found) == 0 {
			r.fact("isr_shrunk (attempt %d): no capture saw the ISR shrunk, the pause is made again", attempt)
			continue
		}
		for _, e := range found {
			p := int32(0)
			fmt.Sscanf(e.Subject[strings.LastIndex(e.Subject, "/")+1:], "%d", &p)
			oracle, ok := out[p]
			if !ok {
				r.fact("isr_shrunk: %s has no oracle (Metadata never showed it shrunk)", e.Subject)
				continue
			}
			r.judge("isr_shrunk", e, oracle, oracle)
		}
		return
	}
	r.dump(nowMs()-10*60*1000, "isr_shrunk", "isr_expanded", "broker_left")
	t.Errorf("isr_shrunk: three pauses of the broker 4 and no capture saw the ISR shrunk")
}

func shrunkAfter(seen map[int32]int64, began time.Time) []int64 {
	var out []int64
	for _, at := range seen {
		out = append(out, at-began.UnixMilli())
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// flap pauses the broker 4 right after a capture and lifts the pause, the ISR shrunk then back, before
// the next one: no capture sees the ISR shrunk, and the journal has it all the same.
func (r *metaRun) flap() {
	t := r.t
	for attempt := 1; attempt <= 3; attempt++ {
		at, seen := r.calm(1)
		parts := r.followed(metaFollow)
		stop := r.writer(metaFollow)
		began := time.Now()
		if err := dockerRun("pause", "kc-meta-n4"); err != nil {
			stop()
			t.Fatalf("docker pause: %v", err)
		}
		out := r.isrWatch(metaFollow, parts, false, began.Add(7500*time.Millisecond))
		lifted := time.Now()
		if err := dockerRun("unpause", "kc-meta-n4"); err != nil {
			t.Fatalf("docker unpause: %v", err)
		}
		back := r.isrWatch(metaFollow, parts, true, lifted.Add(20*time.Second))
		stop()
		intercepted := r.state().At != at
		r.fact("flap (attempt %d): %d s after a capture, paused %s, ISR shrunk on %d of %d partitions (%v ms after the pause began), back %v ms after it was lifted, a capture in between: %v",
			attempt, int(began.Sub(seen).Seconds()), lifted.Sub(began).Round(100*time.Millisecond), len(out), len(parts), shrunkAfter(out, began), shrunkAfter(back, lifted), intercepted)
		if intercepted || len(out) < len(parts) || len(back) < len(parts) {
			r.fact("flap (attempt %d): not a flap between two captures, made again", attempt)
			r.b.waitBack4(120 * time.Second)
			continue
		}
		r.b.waitBack4(120 * time.Second)
		r.waitCapture(at, 2*metaInterval)
		for _, p := range parts {
			subject := fmt.Sprintf("%s/%d", metaFollow, p)
			var shrunk, expanded []offsEvent
			for _, e := range r.events(subject, "isr_shrunk", "isr_expanded") {
				if e.TsHi < began.UnixMilli()-2000 {
					continue
				}
				if e.Type == "isr_shrunk" {
					shrunk = append(shrunk, e)
				} else {
					expanded = append(expanded, e)
				}
			}
			if len(shrunk) != 1 || len(expanded) != 0 {
				r.dump(began.UnixMilli()-5000, "isr_shrunk", "isr_expanded")
				t.Errorf("flap: %s has %d isr_shrunk and %d isr_expanded, expected one isr_shrunk and no other", subject, len(shrunk), len(expanded))
				continue
			}
			e := shrunk[0]
			if !r.judge("flap", e, out[p], out[p]) {
				continue
			}
			ret := e.num("returned_after_ms")
			want := back[p] - out[p]
			r.fact("flap: %s returned_after_ms %d, Metadata shows %d ms between the ISR shrunk and back (%+d ms)", subject, ret, want, ret-want)
			if ret <= 0 || ret-want > metaWithin.Milliseconds() || want-ret > metaWithin.Milliseconds() {
				t.Errorf("flap: %s returned_after_ms %d, expected about %d (within %d ms)", subject, ret, want, metaWithin.Milliseconds())
			}
		}
		return
	}
	r.dump(nowMs()-10*60*1000, "isr_shrunk", "isr_expanded")
	t.Errorf("flap: three tries and the pause never fell between two captures")
}

// roundTrip creates a topic and deletes it right after a capture, before the next.
func (r *metaRun) roundTrip() {
	t := r.t
	for attempt := 1; attempt <= 3; attempt++ {
		at, seen := r.calm(1)
		name := fmt.Sprintf("kc-meta-flash-%d", attempt)
		cBefore, cAfter := r.admin(func(ctx context.Context) error {
			_, err := r.b.adm.CreateTopic(ctx, 1, 3, nil, name)
			return err
		})
		r.b.until("the new topic to be settled", 30*time.Second, func() bool {
			v, err := r.b.view(name)
			return err == nil && len(v.topics[name]) == 1 && v.settled(name)
		})
		time.Sleep(time.Second)
		dBefore, dAfter := r.admin(func(ctx context.Context) error {
			rs, err := r.b.adm.DeleteTopics(ctx, name)
			if err == nil {
				for _, d := range rs {
					err = d.Err
				}
			}
			return err
		})
		r.b.until("the topic to be gone", 30*time.Second, func() bool {
			v, err := r.b.view(name)
			return err == nil && len(v.topics[name]) == 0
		})
		if r.state().At != at {
			r.fact("round_trip (attempt %d): a capture came in between (%d s after the last), made again", attempt, int(time.Since(seen).Seconds()))
			continue
		}
		r.fact("round_trip (attempt %d): %s created at %s, deleted at %s, no capture in between", attempt, name, stamp(cAfter), stamp(dAfter))
		r.waitCapture(at, 2*metaInterval)
		r.must("round_trip created", cBefore-2000, "topic_created", name, cBefore, cAfter)
		r.must("round_trip deleted", cBefore-2000, "topic_deleted", name, dBefore, dAfter)
		return
	}
	t.Errorf("round_trip: three tries and a capture always came in between")
}

// quorumLeader restarts the controller that leads the quorum, while the reader reads: it records the
// states the reader goes through and how long it takes to be live again, then checks that the reading
// goes on (no gap, an event dated by the log after it).
func (r *metaRun) quorumLeader() {
	t := r.t
	r.calm(1)
	ctls := factCtls(t, factBroker())
	q := r.b.factQuorum(ctls)
	node := q.leader
	before := r.state().Log
	r.fact("quorum_leader: the leader is the node %d (epoch %d, high watermark %d), the reader is %s at offset %d, %d gaps", node, q.epoch, q.hw, before.State, before.Offset, before.Gaps)

	began := time.Now()
	done := make(chan error, 1)
	go func() { done <- dockerRun("restart", "-t", "60", fmt.Sprintf("kc-meta-n%d", node)) }()
	type step struct {
		state string
		at    time.Duration
	}
	var steps []step
	var restarted, liveAgain time.Duration
	var problemSeen bool
	for deadline := time.Now().Add(6 * time.Minute); ; time.Sleep(150 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.dump(0)
			t.Fatalf("quorum_leader: the reader is not live again 6 minutes after the restart: %v", steps)
		}
		s, ok := metaStateOf(r.c, metaID)
		if !ok || s.Log == nil {
			continue
		}
		if len(steps) == 0 || steps[len(steps)-1].state != s.Log.State {
			steps = append(steps, step{s.Log.State, time.Since(began).Round(100 * time.Millisecond)})
		}
		if metaProblem(r.c, metaID) != nil {
			problemSeen = true
		}
		if restarted == 0 {
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("docker restart: %v", err)
				}
				restarted = time.Since(began)
			default:
			}
		}
		if restarted != 0 && s.Log.State == "live" {
			liveAgain = time.Since(began)
			break
		}
	}
	var trail []string
	for _, s := range steps {
		trail = append(trail, fmt.Sprintf("%s@%s", s.state, s.at))
	}
	r.fact("quorum_leader: docker restart of the node %d ended after %s, the reader is live again after %s; it went through %s (sampled every 150 ms); the problem metadata_log_unreadable was raised: %v",
		node, restarted.Round(100*time.Millisecond), liveAgain.Round(100*time.Millisecond), strings.Join(trail, " > "), problemSeen)
	// The whole cluster back (the node was a broker too), then the reading must be live and the log still dates.
	r.calm(2)
	after := r.state().Log
	j, _ := json.Marshal(after)
	r.fact("quorum_leader: after the restart the reader is %s at offset %d (it was at %d), %d gaps; health %s", after.State, after.Offset, before.Offset, after.Gaps, j)
	if after.Gaps != before.Gaps {
		t.Errorf("quorum_leader: gaps went from %d to %d, expected none", before.Gaps, after.Gaps)
	}
	if after.State != "live" || after.Offset <= before.Offset {
		t.Errorf("quorum_leader: the reading did not go on (state %s, offset %d, was %d)", after.State, after.Offset, before.Offset)
	}
	if p := metaProblem(r.c, metaID); p != nil {
		t.Errorf("quorum_leader: the problem metadata_log_unreadable is still raised: %+v", *p)
	}
	name := fmt.Sprintf("kc-meta-b-%d", time.Now().Unix()%100000)
	cBefore, cAfter := r.admin(func(ctx context.Context) error {
		_, err := r.b.adm.CreateTopic(ctx, 1, 3, nil, name)
		return err
	})
	r.must("quorum_leader, topic created after the restart", cBefore-2000, "topic_created", name, cBefore, cAfter)
	// The window of the restart in the journal: told, not asserted.
	for _, e := range r.events("", "broker_left", "broker_joined") {
		if e.TsHi >= began.UnixMilli()-2000 {
			r.fact("quorum_leader: during the restart, %s %s exact %v (%s .. %s)", e.Type, e.Subject, e.TsLo == e.TsHi, stamp(e.TsLo), stamp(e.TsHi))
		}
	}
}

// --- the rights ---------------------------------------------------------------------------

var (
	checkLine   = regexp.MustCompile(`(?m)^  (\w+) +controller +(.*)$`)
	missingLine = regexp.MustCompile(`(?m)^    (ClusterAction|Describe) on the controller listener \(`)
)

// controllerCheck runs koncierge check and gives the state of the line controller, its text and the
// rights it names, until they are the ones wanted (an ACL takes a moment to reach the controllers).
func (r *metaRun) controllerCheck(cluster string, want []string, state string) (string, int) {
	t := r.t
	t.Helper()
	deadline := time.Now().Add(40 * time.Second)
	var out string
	var code int
	for {
		out, code = offsCheck(t, cluster)
		got := []string{}
		for _, m := range missingLine.FindAllStringSubmatch(out, -1) {
			got = append(got, m[1])
		}
		sort.Strings(got)
		line := checkLine.FindStringSubmatch(out)
		if line != nil && line[1] == state && strings.Join(got, ",") == strings.Join(want, ",") {
			return out, code
		}
		if time.Now().After(deadline) {
			t.Errorf("koncierge check: expected the line controller %q with the rights %v missing, got exit %d and:\n%s", state, want, code, out)
			return out, code
		}
		time.Sleep(2 * time.Second)
	}
}

func (r *metaRun) rights() {
	t := r.t
	denied := metaCluster("denied", "reader", "reader-banc")
	srv := offsKoncierge(t, denied)
	c := srv.client()
	state := func() (metaState, bool) { return metaStateOf(c, "denied") }
	waitDump(t, "the reader without the rights to be denied", 2*time.Minute, func() bool {
		s, ok := state()
		return ok && s.Log != nil && s.Log.State == "denied"
	}, func() {
		s, _ := state()
		j, _ := json.Marshal(s.Log)
		t.Logf("dump: health metadata_log of the account reader: %s", j)
	})
	waitDump(t, "the problem metadata_log_unreadable", time.Minute, func() bool { return metaProblem(c, "denied") != nil }, func() {})
	p := metaProblem(c, "denied")
	s, _ := state()
	r.fact("rights, none: the reader is %s (right %q), the problem metadata_log_unreadable is raised (%s, subject %q): %s", s.Log.State, s.Log.Right, p.Severity, p.Subject, shorten(p.Detail, 160))

	// A gesture while the reader is refused: the event is dated as in the v10, between two captures.
	name := fmt.Sprintf("kc-meta-c-%d", time.Now().Unix()%100000)
	before, after := r.admin(func(ctx context.Context) error {
		_, err := r.b.adm.CreateTopic(ctx, 1, 3, nil, name)
		return err
	})
	eventOf := func(cluster string, typ, subject string, since int64) (offsEvent, bool) {
		deadline := time.Now().Add(2*metaInterval + 30*time.Second)
		for {
			for _, e := range offsEvents(c, cluster, "", typ) {
				if e.Subject == subject && e.TsHi >= since {
					return e, true
				}
			}
			if time.Now().After(deadline) {
				return offsEvent{}, false
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	if e, ok := eventOf("denied", "topic_created", name, before-2000); !ok {
		t.Errorf("rights: no topic_created for %s in the journal of the refused account", name)
	} else {
		r.fact("rights, none: topic_created %s is bounded as in the v10: ts_lo %s, ts_hi %s (%d ms apart), the gesture was between %s and %s", name, stamp(e.TsLo), stamp(e.TsHi), e.TsHi-e.TsLo, stamp(before), stamp(after))
		if e.TsLo == e.TsHi {
			t.Errorf("rights: topic_created %s is exact while the reader is refused", name)
		}
	}

	step := func(label string, grant, revoke []string, want []string) {
		if len(revoke) > 0 {
			r.b.acl(false, "reader", revoke...)
		}
		if len(grant) > 0 {
			r.b.acl(true, "reader", grant...)
		}
		out, code := r.controllerCheck(denied, want, "denied")
		if code == 0 {
			t.Errorf("rights, %s: koncierge check exits 0, expected a failure", label)
		}
		line := checkLine.FindStringSubmatch(out)
		if line != nil {
			r.fact("rights, %s: koncierge check exit %d, line controller: %s %s", label, code, "denied", line[2])
		}
		if metaProblem(c, "denied") == nil {
			t.Errorf("rights, %s: the problem metadata_log_unreadable is not raised", label)
		}
	}
	// The line of check before any right.
	out, code := r.controllerCheck(denied, []string{"ClusterAction", "Describe"}, "denied")
	if code == 0 {
		t.Errorf("rights, none: koncierge check exits 0, expected a failure")
	}
	if m := checkLine.FindStringSubmatch(out); m != nil {
		r.fact("rights, none: koncierge check exit %d, line controller: denied %s", code, m[2])
	}
	step("ClusterAction only", []string{"ClusterAction"}, nil, []string{"Describe"})
	step("Describe only", []string{"Describe"}, []string{"ClusterAction"}, []string{"ClusterAction"})

	// Both rights: check is ok, and the problem falls at the next try of the reader (every minute).
	r.b.acl(true, "reader", "ClusterAction")
	granted := time.Now()
	out, code = r.controllerCheck(denied, nil, "ok")
	if code != 0 {
		t.Errorf("rights, both: koncierge check exits %d, expected 0:\n%s", code, out)
	}
	waitDump(t, "the problem to fall once the rights are given", 3*time.Minute, func() bool {
		s, ok := state()
		return ok && s.Log != nil && s.Log.State == "live" && metaProblem(c, "denied") == nil
	}, func() {
		s, _ := state()
		j, _ := json.Marshal(s.Log)
		t.Logf("dump: health metadata_log of the account reader: %s", j)
	})
	r.fact("rights, both: the reader is live and the problem is gone %s after the second right was given (the retry of a refusal is every minute)", time.Since(granted).Round(time.Second))

	// And the log dates again, once the reader has been live for two captures.
	cur, _ := state()
	at := cur.At
	for i := 0; i < 2; i++ {
		var ok bool
		if at, _, ok = metaWaitCapture(c, "denied", at, 2*metaInterval+30*time.Second); !ok {
			t.Fatalf("rights: no capture of the cluster after the rights are given")
		}
	}
	name = fmt.Sprintf("kc-meta-d-%d", time.Now().Unix()%100000)
	before, after = r.admin(func(ctx context.Context) error {
		_, err := r.b.adm.CreateTopic(ctx, 1, 3, nil, name)
		return err
	})
	if e, ok := eventOf("denied", "topic_created", name, before-2000); !ok {
		t.Errorf("rights: no topic_created for %s once the rights are given", name)
	} else {
		r.judge("rights, both given", e, before, after)
	}
}

// brokerRecords are the records of the log of the metadata about a broker (registration, fencing,
// unregistration), as kafka-dump-log of a controller prints them, from a date on (the time after the
// gesture is counted from that date plus 2 s, the margin the callers take). It tells what the
// controller wrote when Koncierge's date does not fit.
func (r *metaRun) brokerRecords(id int, since int64) []string {
	const sh = `/opt/kafka/bin/kafka-dump-log.sh --cluster-metadata-decoder --files "$(ls /tmp/kraft-logs/__cluster_metadata-0/*.log | tr '\n' ',' | sed 's/,$//')"`
	var out []string
	for _, node := range []string{"kc-meta-n1", "kc-meta-n2", "kc-meta-n3"} {
		raw, err := exec.Command("docker", "exec", "-e", "KAFKA_HEAP_OPTS=-Xms64m -Xmx128m", node, "sh", "-c", sh).Output()
		if err != nil {
			continue
		}
		re := regexp.MustCompile(`offset: (\d+) CreateTime: (\d+) .*payload: (\{"type":"(?:BROKER_REGISTRATION_CHANGE_RECORD|REGISTER_BROKER_RECORD|UNREGISTER_BROKER_RECORD|FENCE_BROKER_RECORD|UNFENCE_BROKER_RECORD)".*)`)
		for _, line := range strings.Split(string(raw), "\n") {
			m := re.FindStringSubmatch(line)
			if m == nil || !strings.Contains(m[3], fmt.Sprintf(`"brokerId":%d`, id)) {
				continue
			}
			var at int64
			fmt.Sscan(m[2], &at)
			if at >= since {
				out = append(out, fmt.Sprintf("offset %s at %s (%d ms after the gesture began): %s", m[1], stamp(at), at-since-2000, m[3]))
			}
		}
		return out
	}
	return out
}
