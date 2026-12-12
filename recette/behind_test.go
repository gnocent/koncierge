//go:build bench

package recette

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// C6.F of the v15 on a real Kafka: the bounds of the delay in seconds hold the truth. The bench is
// banc-consoles/offsets (recette/pass-behind.sh plays 3.9.2 and 4.4.0). Scenarios of the file of
// scenarios of the market (S1 to S4, S10), played together on one Koncierge that reads every 5 s:
//
//	S1   a production in bursts, minutes apart; a consumer that keeps up and one that does not
//	S2   a consumer stopped while the production goes on
//	S3   a consumer stopped, then the production stopped, and a consumer that stays
//	S4   a consumer that commits every three minutes
//	S10  groups empty for a long time (the bench has them commit and wait before Koncierge starts);
//	     one of them has its messages deleted from the log (DeleteRecords: what the retention does)
//
// The oracle is Kafka: the topics have message.timestamp.type=LogAppendTime, and the date of the
// message at the offset a group has committed is the timestamp that a consumer of the test reads at
// that offset. When that message is gone from the log (S10), the first message left stands for it: it
// is younger than the one that went, so the true date is no later than its own.
//
// What Koncierge says is the date bracket of each partition of the group, GET .../topics/{t}/timeline
// ?group=g: the message was produced no earlier than `since` and no later than `until`; `since` is null
// when the bound is open. The offset it is about is the commit that GET .../groups/{g} gives; a
// measure is kept when two reads of the commits around the timeline agree, so that both are of the
// same reading. At each measure the date of the oracle must be within the bracket (a second more
// on each side: a millisecond clock and a network). The width of the brackets is logged as
// "fact: WIDTH ..." lines, which pass-behind.sh prints.

const behindEvery = 5 * time.Second // the offsets of Koncierge are read at this pace

// behindTopic makes a topic of three partitions whose messages are dated by the broker.
func (b *offsBench) behindTopic(name string) {
	b.t.Helper()
	r, err := b.adm.CreateTopic(context.Background(), 3, 3, map[string]*string{"message.timestamp.type": kadm.StringPtr("LogAppendTime")}, name)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		b.t.Fatalf("create topic %s: %v", name, err)
	}
}

// send writes n messages on the topic, spread over its three partitions; an error is told to the test
// and does not stop it (it is called from the goroutines of the scenarios).
func (b *offsBench) send(topic string, n int) {
	recs := make([]*kgo.Record, n)
	for i := range recs {
		recs[i] = &kgo.Record{Topic: topic, Partition: int32(i % 3), Value: []byte("m")}
	}
	if err := b.prod.ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
		b.t.Errorf("produce on %s: %v", topic, err)
	}
}

// steady writes rate messages a second on the topic until ctx ends, or until stopAfter has passed
// when it is positive.
func (b *offsBench) steady(ctx context.Context, wg *sync.WaitGroup, topic string, rate int, stopAfter time.Duration) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		began := time.Now()
		for tick := time.NewTicker(time.Second); ; {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if stopAfter > 0 && time.Since(began) >= stopAfter {
					return
				}
				b.send(topic, rate)
			}
		}
	}()
}

// behindMember is a consumer of a group that processes a message in delay and commits what it has
// processed every commitEvery.
type behindMember struct {
	cl   *kgo.Client
	stop context.CancelFunc
	done chan struct{}
}

func (b *offsBench) behindMember(group, topic string, delay, commitEvery time.Duration) *behindMember {
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("behind-"+group), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.Balancers(kgo.RangeBalancer()), kgo.HeartbeatInterval(time.Second),
		kgo.AutoCommitMarks(), kgo.AutoCommitInterval(commitEvery))
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &behindMember{cl: cl, stop: cancel, done: make(chan struct{})}
	go func() {
		defer close(m.done)
		for ctx.Err() == nil {
			fs := cl.PollRecords(ctx, 20)
			if fs.IsClientClosed() {
				return
			}
			fs.EachRecord(func(r *kgo.Record) {
				if delay > 0 {
					time.Sleep(delay)
				}
				cl.MarkCommitRecords(r)
			})
		}
	}()
	b.t.Cleanup(m.close)
	return m
}

// close leaves the group; what was processed is committed by the departure.
func (m *behindMember) close() {
	m.stop()
	<-m.done
	m.cl.Close()
}

// behindOracle reads the date of the message at an offset, in Kafka.
type behindOracle struct {
	b     *offsBench
	mu    sync.Mutex
	dates map[string]int64
}

type behindDate struct {
	ms    int64
	exact bool // false: the message is gone, this is the first one left, no earlier than it
	ok    bool // false: nothing at the offset yet (the group has caught up)
}

func (o *behindOracle) at(topic string, part int32, offset int64) behindDate {
	o.b.t.Helper()
	ctx := context.Background()
	key := fmt.Sprintf("%s/%d/%d", topic, part, offset)
	o.mu.Lock()
	ms, hit := o.dates[key]
	o.mu.Unlock()
	if hit {
		return behindDate{ms, true, true}
	}
	starts, err := o.b.adm.ListStartOffsets(ctx, topic)
	if err != nil {
		o.b.t.Fatal(err)
	}
	ends, err := o.b.adm.ListEndOffsets(ctx, topic)
	if err != nil {
		o.b.t.Fatal(err)
	}
	start, _ := starts.Lookup(topic, part)
	end, _ := ends.Lookup(topic, part)
	exact := true
	switch {
	case offset >= end.Offset:
		return behindDate{}
	case offset < start.Offset:
		offset, exact = start.Offset, false
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("behind-oracle"),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {part: kgo.NewOffset().At(offset)}}))
	if err != nil {
		o.b.t.Fatal(err)
	}
	defer cl.Close()
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for pctx.Err() == nil {
		var found *kgo.Record
		cl.PollFetches(pctx).EachRecord(func(r *kgo.Record) {
			if found == nil {
				found = r
			}
		})
		if found != nil {
			if exact {
				o.mu.Lock()
				o.dates[key] = found.Timestamp.UnixMilli()
				o.mu.Unlock()
			}
			return behindDate{found.Timestamp.UnixMilli(), exact, true}
		}
	}
	o.b.t.Fatalf("no message at %s", key)
	return behindDate{}
}

// behindBracket is what Koncierge says of one partition.
type behindBracket struct {
	commit int64
	since  *int64
	until  int64
	caught bool // the commit is at the end of the reading: there is no message to date yet
}

// brackets reads, for a group and a topic, the commits and the brackets of Koncierge, and says
// whether they are of the same reading.
func (r *behindRun) brackets(group, topic string) (map[int32]behindBracket, bool) {
	commits := func() map[int32][2]int64 { // the commit and the end of the reading
		var g struct {
			Positions []struct {
				Topic     string `json:"topic"`
				Partition int32  `json:"partition"`
				Commit    *int64 `json:"commit"`
				End       *int64 `json:"end"`
			} `json:"positions"`
		}
		if r.c.get("/api/v1/clusters/"+r.cluster+"/groups/"+group, &g) != 200 {
			return nil
		}
		out := map[int32][2]int64{}
		for _, p := range g.Positions {
			if p.Topic == topic && p.Commit != nil && p.End != nil {
				out[p.Partition] = [2]int64{*p.Commit, *p.End}
			}
		}
		return out
	}
	before := commits()
	var tl struct {
		Items []struct {
			Partition int32 `json:"partition"`
			Commit    *struct {
				Since *int64 `json:"since"`
				Until int64  `json:"until"`
			} `json:"commit"`
		} `json:"items"`
	}
	status := r.c.get(fmt.Sprintf("/api/v1/clusters/%s/topics/%s/timeline?range=1h&group=%s", r.cluster, topic, group), &tl)
	after := commits()
	if status != 200 || len(before) == 0 || len(before) != len(after) {
		return nil, false
	}
	out := map[int32]behindBracket{}
	for _, it := range tl.Items {
		if it.Commit == nil {
			continue
		}
		if before[it.Partition] != after[it.Partition] {
			return nil, false
		}
		c := before[it.Partition]
		out[it.Partition] = behindBracket{c[0], it.Commit.Since, it.Commit.Until, c[0] >= c[1]}
	}
	return out, true
}

// behindStats is what the measures of a group say of the width of its brackets.
type behindStats struct {
	measures, open, skipped, caught int
	width                           []int64 // ms, closed brackets whose message is there
	worstShare                      float64 // widest bracket over the age of the message, ages of a minute or more
}

type behindRun struct {
	t       *testing.T
	b       *offsBench
	c       *client
	cluster string
	oracle  *behindOracle
	stats   map[string]*behindStats
	order   []string
}

// tolerance, in ms, on each side of a bracket.
const behindTolerance = 1000

// measure checks every partition of a group on a topic against Kafka; a violation fails the test.
func (r *behindRun) measure(scenario, group, topic string) {
	r.t.Helper()
	key := scenario + "/" + group
	st := r.stats[key]
	if st == nil {
		st = &behindStats{}
		r.stats[key] = st
		r.order = append(r.order, key)
	}
	bs, ok := r.brackets(group, topic)
	if !ok {
		st.skipped++
		return
	}
	now := time.Now().UnixMilli()
	for part, br := range bs {
		if br.caught { // the group is at the end of the reading: the message it will read is not there yet
			st.caught++
			continue
		}
		d := r.oracle.at(topic, part, br.commit)
		if !d.ok { // not there at the end either: the oracle has nothing to date
			st.caught++
			continue
		}
		st.measures++
		switch {
		case !d.exact:
			// The message is gone; it is no later than the first one left.
			if br.since != nil && *br.since > d.ms+behindTolerance {
				r.t.Errorf("%s %s/%d at offset %d: the bracket begins at %d, after the first message left (%d)", scenario, topic, part, br.commit, *br.since, d.ms)
			}
		case d.ms > br.until+behindTolerance || (br.since != nil && d.ms < *br.since-behindTolerance):
			since := "open"
			if br.since != nil {
				since = fmt.Sprint(*br.since)
			}
			r.t.Errorf("%s %s %s/%d at offset %d: the message is from %d, outside [%s, %d] (%.1f s ago, bracket %s)", scenario, group, topic, part, br.commit, d.ms, since, br.until, float64(now-d.ms)/1000, since)
		}
		if br.since == nil {
			st.open++
			continue
		}
		if d.exact {
			w := br.until - *br.since
			st.width = append(st.width, w)
			if age := now - d.ms; age >= time.Minute.Milliseconds() {
				st.worstShare = max(st.worstShare, float64(w)/float64(age))
			}
		}
	}
}

func (r *behindRun) report(image string) {
	for _, key := range r.order {
		st := r.stats[key]
		w := slices.Clone(st.width)
		slices.Sort(w)
		pick := func(q float64) float64 {
			if len(w) == 0 {
				return 0
			}
			return float64(w[min(int(q*float64(len(w))), len(w)-1)]) / 1000
		}
		r.t.Logf("fact: WIDTH %s %-22s measures=%d open=%d caught_up=%d skipped=%d width_s: median=%.0f p95=%.0f max=%.0f max_share_of_age=%.2f",
			image, key, st.measures, st.open, st.caught, st.skipped, pick(.5), pick(.95), pick(1), st.worstShare)
	}
}

// TestBehindOnARealKafka plays S1 to S4 and S10 together, for about nine minutes.
func TestBehindOnARealKafka(t *testing.T) {
	b := offsUp(t)
	ctx, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() { stop(); wg.Wait() }() // the producers end with the test, the first thing

	// S10 first: the messages, and the groups that commit early and leave, before Koncierge starts.
	b.behindTopic("s10")
	for range 150 {
		b.send("s10", 20)
		time.Sleep(time.Second)
	}
	for _, g := range []string{"s10-old", "s10-lost"} {
		if err := b.commitAdmin(g, "s10", 3, 50); err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{"s1", "s2", "s3", "s4"} {
		b.behindTopic(name)
	}
	s := offsKoncierge(t, offsCluster("main", offsPlain, "topology_interval: 10s, offsets_interval: 5s, config_interval: 10s", ""))
	r := &behindRun{t: t, b: b, c: s.client(), cluster: "main", oracle: &behindOracle{b: b, dates: map[string]int64{}}, stats: map[string]*behindStats{}}
	waitFor(t, "the first reading", 90*time.Second, func() bool { return captureAt(r.c, "main") != 0 })

	// The scenarios, from the start of Koncierge.
	b.steady(ctx, &wg, "s10", 5, 0)
	b.steady(ctx, &wg, "s2", 10, 0)
	b.steady(ctx, &wg, "s3", 10, 120*time.Second)
	b.steady(ctx, &wg, "s4", 10, 0)
	wg.Add(1)
	go func() { // S1: 300 messages at once, every two and a half minutes
		defer wg.Done()
		for tick := time.NewTicker(150 * time.Second); ; {
			select {
			case <-ctx.Done():
				return
			case <-time.After(20 * time.Second):
				b.send("s1", 300)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	b.behindMember("s1-up", "s1", 0, time.Second)
	b.behindMember("s1-slow", "s1", 70*time.Millisecond, time.Second)
	s2 := b.behindMember("s2-g", "s2", 0, time.Second)
	s3gone := b.behindMember("s3-gone", "s3", 0, time.Second)
	b.behindMember("s3-up", "s3", 0, time.Second)
	b.behindMember("s4-g", "s4", 0, 3*time.Minute)

	began := time.Now()
	type check struct{ scenario, group, topic string }
	checks := []check{{"S1", "s1-up", "s1"}, {"S1", "s1-slow", "s1"}, {"S2", "s2-g", "s2"}, {"S3", "s3-gone", "s3"}, {"S3", "s3-up", "s3"},
		{"S4", "s4-g", "s4"}, {"S10", "s10-old", "s10"}, {"S10", "s10-lost", "s10"}}
	var did = map[string]bool{}
	for time.Since(began) < 9*time.Minute {
		time.Sleep(10 * time.Second)
		el := time.Since(began)
		switch {
		case el >= 60*time.Second && !did["s3"]:
			did["s3"] = true
			s3gone.close()
		case el >= 120*time.Second && !did["s2"]:
			did["s2"] = true
			s2.close()
		case el >= 150*time.Second && !did["lost"]:
			did["lost"] = true
			if _, err := b.adm.DeleteRecords(context.Background(), kadm.Offsets{"s10": {0: {Topic: "s10", Partition: 0, At: 200}, 1: {Topic: "s10", Partition: 1, At: 200}, 2: {Topic: "s10", Partition: 2, At: 200}}}); err != nil {
				t.Fatal(err)
			}
		}
		if el < 30*time.Second {
			continue
		}
		for _, ck := range checks {
			r.measure(ck.scenario, ck.group, ck.topic)
		}
	}
	// A consumer that keeps up is caught up most of the time, and a caught-up group has no message to
	// date: it is measured while a burst is being read.
	for key, least := range map[string]int{"S1/s1-up": 3, "S1/s1-slow": 10, "S2/s2-g": 20, "S3/s3-gone": 20, "S4/s4-g": 20, "S10/s10-old": 20} {
		if st := r.stats[key]; st == nil || st.measures < least {
			t.Errorf("%s: %+v, at least %d measures expected", key, st, least)
		}
	}
	// A group empty for a long time has no known end to its delay; a group out of the log is said lost.
	if st := r.stats["S10/s10-old"]; st != nil && st.open == 0 {
		t.Errorf("s10-old: the bounds were never open: %+v", st)
	}
	var topicGroups struct {
		Items []struct {
			Group string `json:"group"`
			Lost  bool   `json:"lost"`
		} `json:"items"`
	}
	r.c.get("/api/v1/clusters/main/topics/s10/groups", &topicGroups)
	lost := false
	for _, it := range topicGroups.Items {
		lost = lost || (it.Group == "s10-lost" && it.Lost)
	}
	if !lost {
		t.Errorf("s10-lost is not said lost: %+v", topicGroups.Items)
	}
	r.report(env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"))
}
