package diag

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

func batchNear(t *testing.T, what string, got *float64, want float64) {
	t.Helper()
	if got == nil || math.Abs(*got-want) > 0.5 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// one judges a single topic in a cluster whose total is clusterLots.
func one(tp BatchTopic, clusterLots float64) BatchTopicOut {
	return Batching(BatchInput{ClusterLots: &clusterLots, Topics: []BatchTopic{tp}}).Topics[0]
}

func TestBatchingTable(t *testing.T) {
	cases := []struct {
		name                       string
		tp                         BatchTopic
		max                        int64
		target                     int64
		msgs, lots, wait, pipeline float64
		batchSize                  int64
	}{
		{"700 o (maquette)", BatchTopic{Topic: "a", Partitions: 48, Messages: 4360, Bytes: 4360 * 700, Lots: 955}, 0, 16384, 23, 190, 250, 1100, 0},
		{"3 Ko", BatchTopic{Topic: "a", Partitions: 10, Messages: 1000, Bytes: 3e6, Lots: 500}, 0, 131072, 43, 23, 430, 500, 131072},
		{"10 Ko", BatchTopic{Topic: "a", Partitions: 10, Messages: 1000, Bytes: 1e7, Lots: 500}, 0, 131072, 13, 77, 130, 500, 131072},
		{"20 Ko", BatchTopic{Topic: "a", Partitions: 10, Messages: 1000, Bytes: 2e7, Lots: 800}, 0, 262144, 13, 77, 130, 500, 262144},
		{"60 Ko", BatchTopic{Topic: "a", Partitions: 10, Messages: 1000, Bytes: 6e7, Lots: 1000}, 0, 524288, 8, 125, 80, 270, 524288},
		{"max.message.bytes 100 000", BatchTopic{Topic: "a", Partitions: 10, Messages: 1000, Bytes: 3e6, Lots: 500}, 100000, 98304, 32, 31, 320, 500, 98304},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.tp.MaxMessageBytes = c.max
			o := one(c.tp, c.tp.Lots)
			if !o.Regroup || o.Logstash == nil {
				t.Fatalf("not regrouped: %+v", o)
			}
			if *o.TargetBytes != c.target {
				t.Errorf("target bytes = %d, want %d", *o.TargetBytes, c.target)
			}
			batchNear(t, "target messages", o.TargetMessages, c.msgs)
			batchNear(t, "target lots", o.TargetLots, c.lots)
			batchNear(t, "wait", o.WaitMs, c.wait)
			// 0: the default of Logstash is enough, so nothing is said.
			var pb int64
			if o.Logstash.PipelineBatchSize != nil {
				pb = *o.Logstash.PipelineBatchSize
			}
			if math.Abs(float64(pb)-c.pipeline) > 0.5 {
				t.Errorf("pipeline = %d, want %v", pb, c.pipeline)
			}
			var bs int64
			if o.Logstash.BatchSize != nil {
				bs = *o.Logstash.BatchSize
			}
			if bs != c.batchSize {
				t.Errorf("batch_size = %d, want %d", bs, c.batchSize)
			}
		})
	}
}

func TestBatchingSlowTopic(t *testing.T) {
	// 2 messages a second on a partition: the lot waits 1 s, not 23 messages.
	o := one(BatchTopic{Topic: "slow", Partitions: 10, Messages: 20, Bytes: 14000, Lots: 20}, 100)
	if !o.Regroup {
		t.Fatalf("slow topic not regrouped: %+v", o)
	}
	batchNear(t, "target messages", o.TargetMessages, 2)
	batchNear(t, "wait", o.WaitMs, 1000)
	// Small messages, no batch_size: the pipeline is said at 500, and the wait goes with it.
	if o.Logstash.PipelineBatchSize == nil || *o.Logstash.PipelineBatchSize != 500 || o.Logstash.LingerMs == nil || o.Logstash.WorkerBytes != 500*700 {
		t.Errorf("logstash = %+v", o.Logstash)
	}
}

// Under 20 messages a second a worker of Logstash stops waiting before its batch fills: neither a bigger batch nor linger_ms is said.
func TestBatchingTooFewMessagesForThePipeline(t *testing.T) {
	small := func(n int, rate float64) []BatchTopic {
		var ts []BatchTopic
		for i := range n {
			ts = append(ts, BatchTopic{Topic: fmt.Sprintf("s-%02d", i), Partitions: 1, Messages: rate, Bytes: rate * 700, Lots: rate})
		}
		return ts
	}
	for _, c := range []struct {
		name    string
		topics  []BatchTopic
		cluster float64
		regroup int
		wait    float64
		wait4   float64
	}{
		{"one topic, 2 a second: nothing regroups it", small(1, 2), 2, 0, 0, 0},
		{"ten topics, 2 a second each: the batch of one pipeline does not fill for them", small(10, 2), 20, 0, 0, 0},
		{"one topic, 19 a second", small(1, 19), 19, 0, 0, 0},
		{"one topic, 20 a second: the batch of 500 fills in 25 s, never with four workers", small(1, 20), 20, 1, 25000, 0},
		{"one topic, 79 a second: four workers do not receive 20 each", small(1, 79), 79, 1, 6300, 0},
		{"one topic, 80 a second: four workers wait four times as long", small(1, 80), 80, 1, 6300, 25000},
		{"25 topics, 10 a second each: 250 together", small(25, 10), 250, 25, 2000, 8000},
	} {
		r := Batching(BatchInput{ClusterLots: &c.cluster, Topics: c.topics})
		if r.Regroup != c.regroup {
			t.Fatalf("%s: regroup %d, %v", c.name, r.Regroup, states(r))
		}
		if c.regroup == 0 {
			if r.State != BatchFew || r.Spared != nil || states(r)["few"] != len(c.topics) {
				t.Errorf("%s: cluster %q, spared %v, %v", c.name, r.State, r.Spared, states(r))
			}
			continue
		}
		for _, o := range r.Topics {
			if l := o.Logstash; l == nil || l.PipelineBatchSize == nil || *l.PipelineBatchSize != 500 || l.LingerMs == nil || l.PipelineWaitMs == nil || *l.PipelineWaitMs != c.wait {
				t.Fatalf("%s: %+v", c.name, l)
			} else if four := l.PipelineWait4WorkersMs; (four != nil) != (c.wait4 > 0) || (four != nil && *four != c.wait4) {
				t.Fatalf("%s: with four workers %+v, want %v", c.name, l, c.wait4)
			}
		}
	}
	// Messages of 10 KiB: batch_size is what holds the lots, it is said alone.
	o := one(BatchTopic{Topic: "big", Partitions: 1, Messages: 10, Bytes: 102400, Lots: 10}, 10)
	if l := o.Logstash; !o.Regroup || l == nil || l.BatchSize == nil || *l.BatchSize != 131072 || l.PipelineBatchSize != nil || l.LingerMs != nil || l.PipelineWaitMs != nil {
		t.Errorf("held: %+v %+v", o, l)
	}
}

func TestBatchingFullLot(t *testing.T) {
	o := one(BatchTopic{Topic: "full", Partitions: 48, Messages: 4360, Bytes: 4360 * 700, Lots: 150}, 150)
	if o.Regroup || o.Logstash != nil {
		t.Fatalf("a lot already full is said: %+v", o)
	}
	batchNear(t, "target lots", o.TargetLots, 150)
}

func TestBatchingManyPartitions(t *testing.T) {
	o := one(BatchTopic{Topic: "big", Partitions: 400, Messages: 40000, Bytes: 8e8, Lots: 40000}, 40000)
	l := o.Logstash
	if l == nil {
		t.Fatalf("not regrouped: %+v", o)
	}
	// 13 messages x 400 = 5200, over the 16 MiB of a worker (838 messages of 20 000 o): 830 once rounded down.
	if l.PipelineBatchSize == nil || *l.PipelineBatchSize != 830 || l.WorkerBytes != 830*20000 {
		t.Errorf("logstash = %+v", l)
	}
	if l.BufferMemory == nil || *l.BufferMemory != 1<<27 {
		t.Errorf("buffer_memory = %v", l.BufferMemory)
	}
	if o2 := one(BatchTopic{Topic: "x", Partitions: 10, Messages: 1000, Bytes: 1e7, Lots: 500}, 500); o2.Logstash.BufferMemory != nil {
		t.Errorf("buffer_memory said for a small topic")
	}
}

func TestBatchingNoCounter(t *testing.T) {
	r := Batching(BatchInput{Topics: []BatchTopic{{Topic: "a", Partitions: 48, Messages: 4360, Bytes: 4360 * 700, Lots: 955}}})
	if !r.Topics[0].Regroup || r.Lots == nil || *r.Lots != 955 {
		t.Errorf("without the counter, the topics are the total: %+v", r)
	}
}

func TestBatchingThreshold(t *testing.T) {
	// Target 100 lots; the cluster holds 2 200: 5 % is 110 lots spared.
	mk := func(lots float64) BatchTopic {
		return BatchTopic{Topic: "a", Partitions: 1, Messages: 2300, Bytes: 2300 * 700, Lots: lots}
	}
	if o := one(mk(211), 2200); !o.Regroup {
		t.Errorf("111 lots spared are not said")
	}
	if o := one(mk(210), 2200); o.Regroup {
		t.Errorf("exactly 5 %% is said")
	}
	if o := one(mk(209), 2200); o.Regroup {
		t.Errorf("109 lots spared are said")
	}
}

// What a real Logstash gives once it has the settings advised (measured on the three brokers of the bench): the advice stops. The bytes
// are those of the lots as they are kept, compressed once compression_type is set.
func TestBatchingTheAdviceStopsOnceFollowed(t *testing.T) {
	for _, c := range []struct {
		name                    string
		partitions              int
		messages, bytes, perLot float64
		regroup                 bool
	}{
		{"25 topics of logs, 10 aimed at", 12, 10.2, 10260, 8.95, false},
		{"the same, five times smaller once compressed, half full", 12, 10.2, 2052, 5.6, false},
		{"one topic of logs, 12 aimed at", 48, 60, 10271, 8, false},
		{"a key, 23 aimed at", 48, 1494, 726, 12.6, false},
		{"less than half of the messages aimed at", 12, 10, 3072, 4, true},
	} {
		tp := BatchTopic{Topic: "a", Partitions: c.partitions, Messages: c.messages, Bytes: c.messages * c.bytes, Lots: c.messages / c.perLot}
		if o := one(tp, tp.Lots); o.Regroup != c.regroup {
			t.Errorf("%s: regroup %v (%s, aimed at %v)", c.name, o.Regroup, o.State, *o.TargetMessages)
		} else if *o.TargetMessages <= *o.MessagesPerLot && o.WaitMs != nil {
			t.Errorf("%s: a wait of %v ms is said when the lots already hold what is aimed at", c.name, *o.WaitMs)
		}
	}
}

// The agent of the broker that leads the topic was mute: read for 5 minutes of the 15, when the total stands on all of them. 130 lots a
// second spared over a third of the time are 43 over the whole: under the 5 % of 1 000.
func TestBatchingComparesLotsNotRatesOfDifferentTimes(t *testing.T) {
	lots := 1000.0
	run := func(seconds float64) BatchTopicOut {
		tp := BatchTopic{Topic: "a", Partitions: 1, Messages: 2300, Bytes: 2300 * 700, Lots: 230, Seconds: seconds}
		return Batching(BatchInput{ClusterLots: &lots, ClusterSeconds: 900, Topics: []BatchTopic{tp}}).Topics[0]
	}
	if o := run(900); !o.Regroup {
		t.Errorf("read all along: %+v", o)
	}
	if o := run(300); o.Regroup {
		t.Errorf("read a third of the time: %+v", o)
	}
}

func TestBatchingUnknownAndOrder(t *testing.T) {
	r := Batching(BatchInput{Topics: []BatchTopic{
		{Topic: "zero-lots", Partitions: 3, Messages: 10, Bytes: 100, Lots: 0},
		{Topic: "zero-partitions", Partitions: 0, Messages: 10, Bytes: 100, Lots: 5},
		{Topic: "small", Partitions: 10, Messages: 1000, Bytes: 7e5, Lots: 500},
		{Topic: "mockup", Partitions: 48, Messages: 4360, Bytes: 4360 * 700, Lots: 955},
		{Topic: "zero-bytes", Partitions: 3, Messages: 10, Bytes: 0, Lots: 5},
	}})
	if r.Judged != 2 || r.Regroup != 2 {
		t.Errorf("judged %d, regroup %d", r.Judged, r.Regroup)
	}
	want := []string{"mockup", "small", "zero-bytes", "zero-lots", "zero-partitions"}
	for i, w := range want {
		if r.Topics[i].Topic != w {
			t.Fatalf("order %d = %s, want %s", i, r.Topics[i].Topic, w)
		}
	}
	for _, o := range r.Topics[2:] {
		if o.Regroup || o.TargetLots != nil || o.Logstash != nil {
			t.Errorf("unknown topic judged: %+v", o)
		}
	}
}

// many builds n alike topics of 48 partitions, one message per lot of 10 KiB, at rate(i) messages a second.
func many(n int, parts int, rate func(i int) float64) ([]BatchTopic, float64) {
	var ts []BatchTopic
	var sum float64
	for i := 0; i < n; i++ {
		r := rate(i)
		ts = append(ts, BatchTopic{Topic: fmt.Sprintf("logs-%02d", i), Partitions: parts, Messages: r, Bytes: r * 10240, Lots: r})
		sum += r
	}
	return ts, sum
}

func states(r BatchResult) map[string]int {
	m := map[string]int{}
	for _, o := range r.Topics {
		m[o.State]++
	}
	return m
}

func TestBatchingManyAlikeTopics(t *testing.T) {
	ts, sum := many(25, 48, func(int) float64 { return 200 })
	r := Batching(BatchInput{ClusterLots: &sum, Topics: ts})
	if r.Regroup != 25 || states(r)["regroup"] != 25 {
		t.Fatalf("regroup %d states %v", r.Regroup, states(r))
	}
	for _, o := range r.Topics {
		if o.Logstash == nil || o.Logstash.BatchSize == nil || *o.Logstash.BatchSize != 131072 {
			t.Fatalf("block: %+v", o)
		}
	}
	if r.Spared == nil || *r.Spared < 0.9 || *r.Spared > 0.93 {
		t.Errorf("spared %v", r.Spared)
	}
	ts, sum = many(25, 48, func(i int) float64 { return 200 * (1 + 2*float64(i)/24) })
	if r := Batching(BatchInput{ClusterLots: &sum, Topics: ts}); r.Regroup != 25 {
		t.Errorf("spread rates: regroup %d, %v", r.Regroup, states(r))
	}
}

func TestBatchingKeyedAndHeld(t *testing.T) {
	o := one(BatchTopic{Topic: "a", Partitions: 48, Messages: 60, Bytes: 60 * 10240, Lots: 60}, 1000)
	if !o.Regroup {
		t.Fatalf("not regrouped: %+v", o)
	}
	batchNear(t, "target messages", o.TargetMessages, 12)
	batchNear(t, "keyed", o.KeyedMessages, 1)
	batchNear(t, "wait", o.WaitMs, 200)
	if o.Logstash.BatchSize == nil || *o.Logstash.BatchSize != 131072 || o.Logstash.PipelineBatchSize != nil || o.Logstash.LingerMs != nil {
		t.Errorf("logstash %+v", o.Logstash)
	}
	// Both: many topics at that pace.
	ts, sum := many(25, 48, func(int) float64 { return 60 })
	if r := Batching(BatchInput{ClusterLots: &sum, Topics: ts}); r.Regroup != 25 {
		t.Errorf("regroup %d, %v", r.Regroup, states(r))
	}
	// A key that leaves a gain.
	o = one(BatchTopic{Topic: "a", Partitions: 24, Messages: 240, Bytes: 240 * 10240, Lots: 240}, 240)
	batchNear(t, "target messages", o.TargetMessages, 12)
	batchNear(t, "keyed", o.KeyedMessages, 10)
	if o.Logstash == nil || o.Logstash.PipelineBatchSize == nil || *o.Logstash.PipelineBatchSize != 500 || o.Logstash.LingerMs == nil {
		t.Errorf("logstash %+v", o.Logstash)
	}
}

func TestBatchingLittleOnesStayLittle(t *testing.T) {
	ts, sum := many(25, 48, func(int) float64 { return 200 })
	for i := 0; i < 10; i++ {
		r := sum * 0.001 / (1 - 0.001*10) * 1
		ts = append(ts, BatchTopic{Topic: fmt.Sprintf("tiny-%d", i), Partitions: 48, Messages: r, Bytes: r * 10240, Lots: r})
	}
	total := sum / (1 - 0.01)
	res := Batching(BatchInput{ClusterLots: &total, Topics: ts})
	for _, o := range res.Topics {
		want := "regroup"
		if strings.HasPrefix(o.Topic, "tiny") {
			want = "little"
		}
		if o.State != want {
			t.Fatalf("%s is %s, want %s", o.Topic, o.State, want)
		}
	}
}

func TestBatchingFiftyOfOnePercentBesideAFullOne(t *testing.T) {
	total := 10000.0
	var ts []BatchTopic
	for i := 0; i < 50; i++ {
		lots := total * 0.01
		ts = append(ts, BatchTopic{Topic: fmt.Sprintf("s-%02d", i), Partitions: 4, Messages: lots * 2, Bytes: lots * 2 * 700, Lots: lots})
	}
	// 700 bytes: 23 messages fit in 16 KiB; this one sends them 23 by lot.
	big := total * 0.5
	ts = append(ts, BatchTopic{Topic: "big", Partitions: 48, Messages: big * 23, Bytes: big * 23 * 700, Lots: big})
	r := Batching(BatchInput{ClusterLots: &total, Topics: ts})
	if r.Regroup != 50 || states(r)["full"] != 1 {
		t.Errorf("regroup %d, %v", r.Regroup, states(r))
	}
}

func TestBatchingFilledTopicsAreFull(t *testing.T) {
	total := 2000.0
	var ts []BatchTopic
	for i := 0; i < 20; i++ {
		// 23 messages fit, 18 are sent: 80 %.
		r := 100.0
		ts = append(ts, BatchTopic{Topic: fmt.Sprintf("f-%02d", i), Partitions: 48, Messages: r * 18, Bytes: r * 18 * 700, Lots: r})
	}
	r := Batching(BatchInput{ClusterLots: &total, Topics: ts})
	if r.Regroup != 0 || states(r)["full"] != 20 || r.Spared != nil {
		t.Errorf("regroup %d, %v, spared %v", r.Regroup, states(r), r.Spared)
	}
}

func TestBatchingFewMessages(t *testing.T) {
	// batch_size already raised: 5 messages a lot, 1.25 a second on a partition.
	o := one(BatchTopic{Topic: "a", Partitions: 48, Messages: 60, Bytes: 60 * 10240, Lots: 12}, 100)
	if o.Regroup || o.State != BatchFew || o.Logstash != nil {
		t.Errorf("raised: %+v", o)
	}
	// Small messages, one a lot, 1.25 a second on a partition.
	o = one(BatchTopic{Topic: "a", Partitions: 48, Messages: 60, Bytes: 60 * 700, Lots: 60}, 100)
	if o.Regroup || o.State != BatchFew {
		t.Errorf("small: %+v", o)
	}
	// The whole topic under 2 a second.
	o = one(BatchTopic{Topic: "a", Partitions: 48, Messages: 1.5, Bytes: 1.5 * 10240, Lots: 1.5}, 100)
	if o.Regroup || o.State != BatchFew {
		t.Errorf("slow: %+v", o)
	}
}

func TestBatchingPartial(t *testing.T) {
	var ts []BatchTopic
	var sum float64
	for i := 0; i < 50; i++ {
		ts = append(ts, BatchTopic{Topic: fmt.Sprintf("p-%02d", i), Partitions: 48, Messages: 120, Bytes: 120 * 10240, Lots: 120})
		sum += 120
	}
	cluster := sum / 0.03
	if r := Batching(BatchInput{ClusterLots: &cluster, Partial: true, Topics: ts}); r.Regroup != 50 {
		t.Errorf("partial: regroup %d, %v", r.Regroup, states(r))
	}
	if r := Batching(BatchInput{ClusterLots: &cluster, Topics: ts}); r.Regroup != 0 || states(r)["little"] != 50 {
		t.Errorf("whole: regroup %d, %v", r.Regroup, states(r))
	}
}

func TestBatchingProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	for n := 0; n < 500; n++ {
		var ts []BatchTopic
		var sum float64
		for i, k := 0, 1+rng.IntN(60); i < k; i++ {
			msg := 100 + rng.Float64()*30000
			rate := 0.5 + rng.Float64()*rng.Float64()*3000
			perLot := 1 + rng.Float64()*rng.Float64()*30
			ts = append(ts, BatchTopic{Topic: fmt.Sprintf("t-%02d", i), Partitions: 1 + rng.IntN(100), Messages: rate, Bytes: rate * msg, Lots: rate / perLot})
			sum += rate / perLot
		}
		cluster := sum * (1 + rng.Float64()*3)
		partial := rng.IntN(2) == 0
		r := Batching(BatchInput{ClusterLots: &cluster, Partial: partial, Topics: ts})
		base, regroup, little := cluster, 0, 0.0
		if partial {
			base = min(cluster, sum)
		}
		for _, o := range r.Topics {
			switch o.State {
			case BatchLittle:
				little += o.Lots - *o.TargetLots
			case BatchRegroup:
				regroup++
				if o.Lots < 1.5**o.TargetLots {
					t.Fatalf("regroup is not a candidate: %+v", o)
				}
			}
			if (o.State == BatchRegroup) != (o.Logstash != nil) || o.Regroup != (o.State == BatchRegroup) {
				t.Fatalf("block and state differ: %+v", o)
			}
			if l := o.Logstash; l != nil {
				given := l.PipelineBatchSize != nil && *l.PipelineBatchSize >= 500
				if given != (l.LingerMs != nil) || (l.LingerMs != nil && *l.LingerMs != 20) {
					t.Fatalf("the wait and the pipeline do not go together: %+v", l)
				}
				// Each block has something to change, and the wait it says is one a worker accepts: a message every 50 ms at least.
				if l.BatchSize == nil && l.PipelineBatchSize == nil {
					t.Fatalf("nothing to set: %+v %+v", o, l)
				}
				// Two figures are said: 5 % over at most.
				tooLong := func(wait *float64) bool { return *wait > float64(*l.PipelineBatchSize)*50*1.05 }
				if (l.PipelineBatchSize != nil) != (l.PipelineWaitMs != nil) || (l.PipelineWaitMs != nil && tooLong(l.PipelineWaitMs)) {
					t.Fatalf("the wait said is not one: %+v", l)
				}
				if four := l.PipelineWait4WorkersMs; four != nil && (l.PipelineWaitMs == nil || *four <= *l.PipelineWaitMs || tooLong(four)) {
					t.Fatalf("the wait said for four workers is not one: %+v", l)
				}
			}
		}
		if little > 0.05*base+1e-6 {
			t.Fatalf("draw %d: the little ones gain %v of %v", n, little, base)
		}
		if r.Regroup != regroup {
			t.Fatalf("regroup %d, counted %d", r.Regroup, regroup)
		}
	}
}

func TestBatchingPipelineForTopics(t *testing.T) {
	ts, sum := many(25, 6, func(int) float64 { return 10 })
	r := Batching(BatchInput{ClusterLots: &sum, Topics: ts})
	o := r.Topics[0]
	batchNear(t, "target messages", o.TargetMessages, 10)
	batchNear(t, "keyed", o.KeyedMessages, 1)
	if r.Regroup != 25 || o.Logstash == nil || *o.Logstash.BatchSize != 131072 || o.Logstash.PipelineBatchSize == nil || *o.Logstash.PipelineBatchSize != 500 || o.Logstash.LingerMs == nil || o.Logstash.PipelineFor != "topics" || r.State != BatchRegroup {
		t.Errorf("%+v %+v", o, o.Logstash)
	}
	// batch_size already raised: 2.57 messages a lot.
	var fs []BatchTopic
	for i := 0; i < 25; i++ {
		fs = append(fs, BatchTopic{Topic: fmt.Sprintf("f-%02d", i), Partitions: 6, Messages: 10, Bytes: 10 * 10240, Lots: 10 / 2.57})
	}
	sum = 10 / 2.57 * 25
	r = Batching(BatchInput{ClusterLots: &sum, Topics: fs})
	if r.Regroup != 0 || states(r)["few"] != 25 || r.State != BatchFew {
		t.Errorf("raised: regroup %d %v cluster %q", r.Regroup, states(r), r.State)
	}
}

func TestBatchingClusterFull(t *testing.T) {
	total := 10000.0
	ts := []BatchTopic{{Topic: "big", Partitions: 48, Messages: 5000 * 23, Bytes: 5000 * 23 * 700, Lots: 5000}}
	for i := 0; i < 3; i++ {
		ts = append(ts, BatchTopic{Topic: fmt.Sprintf("tiny-%d", i), Partitions: 48, Messages: 0.5, Bytes: 0.5 * 700, Lots: 0.5})
	}
	if r := Batching(BatchInput{ClusterLots: &total, Topics: ts}); r.State != BatchFull {
		t.Errorf("cluster %q, %v", r.State, states(r))
	}
	if r := Batching(BatchInput{}); r.State != "" {
		t.Errorf("nothing judged: %q", r.State)
	}
}

func TestBatchingPipelineForKey(t *testing.T) {
	o := one(BatchTopic{Topic: "a", Partitions: 48, Messages: 4360, Bytes: 4360 * 700, Lots: 955}, 955)
	if o.Logstash.PipelineFor != "key" || *o.Logstash.PipelineBatchSize != 1100 {
		t.Errorf("%+v", o.Logstash)
	}
}

func TestBatchingTargetBetweenTwoSizes(t *testing.T) {
	// 10 KiB messages, a limit of 100 000: 98 304 (six 16 KiB), not 16 KiB with one message a lot.
	o := one(BatchTopic{Topic: "a", Partitions: 10, Messages: 1000, Bytes: 1e7, Lots: 500, MaxMessageBytes: 100000}, 500)
	if !o.Regroup || *o.TargetBytes != 98304 || o.State != BatchRegroup {
		t.Errorf("%+v", o)
	}
	if got := batchTarget(1e6, 5000); got != batchBase {
		t.Errorf("under 16 KiB: %v", got)
	}
}

func TestBatchingSpareIsCountedOnWhatDecidesIt(t *testing.T) {
	ts, sum := many(10, 6, func(int) float64 { return 10 })
	// The cluster sends ten times more than these ten topics, which are all there is to judge: the part is that of their lots.
	cluster := sum * 10
	r := Batching(BatchInput{ClusterLots: &cluster, Partial: true, Topics: ts})
	if !r.Partial || r.Spared == nil || *r.Spared < 0.5 {
		t.Errorf("partial: %v %v", r.Partial, r.Spared)
	}
	if r := Batching(BatchInput{ClusterLots: &cluster, Topics: ts}); r.Partial || r.Spared == nil || *r.Spared > 0.1 {
		t.Errorf("whole: %v %v", r.Partial, r.Spared)
	}
}

func TestBatchingPipelineIsOneValueForTheTopicsThatShareIt(t *testing.T) {
	// 25 topics at 3, 10 and 30 msg/s: one pipeline_batch_size and one worker size for all.
	ts, sum := many(25, 6, func(i int) float64 { return []float64{3, 10, 30}[i%3] })
	r := Batching(BatchInput{ClusterLots: &sum, Topics: ts})
	if r.Regroup != 25 {
		t.Fatalf("regroup %d, %v", r.Regroup, states(r))
	}
	first := r.Topics[0].Logstash
	for _, o := range r.Topics {
		l := o.Logstash
		if l.PipelineBatchSize == nil || first.PipelineBatchSize == nil || *l.PipelineBatchSize != *first.PipelineBatchSize || l.WorkerBytes != first.WorkerBytes || l.PipelineFor != "topics" {
			t.Fatalf("%s: %+v, first %+v", o.Topic, l, first)
		}
	}
	// 25 topics of 100 partitions at 500 msg/s: 500 together as well as for the keys.
	big, bsum := many(25, 100, func(int) float64 { return 500 })
	r = Batching(BatchInput{ClusterLots: &bsum, Topics: big})
	if l := r.Topics[0].Logstash; r.Regroup != 25 || l == nil || l.PipelineFor != "topics" || l.PipelineBatchSize == nil || *l.PipelineBatchSize != 500 {
		t.Errorf("100 partitions: regroup %d, %+v", r.Regroup, l)
	}
	// Two topics whose sum stays under a third of 125 (16 messages aimed at each): each its own, by key.
	two := []BatchTopic{
		{Topic: "a", Partitions: 48, Messages: 4360, Bytes: 4360 * 1000, Lots: 955},
		{Topic: "b", Partitions: 10, Messages: 4360, Bytes: 4360 * 1000, Lots: 955},
	}
	tot := 1910.0
	r = Batching(BatchInput{ClusterLots: &tot, Topics: two})
	for _, o := range r.Topics {
		if r.Regroup != 2 || o.Logstash.PipelineFor == "topics" {
			t.Errorf("%s: regroup %d %+v", o.Topic, r.Regroup, o.Logstash)
		}
	}
	if r.Topics[0].Logstash.PipelineBatchSize != nil && r.Topics[1].Logstash.PipelineBatchSize != nil && *r.Topics[0].Logstash.PipelineBatchSize == *r.Topics[1].Logstash.PipelineBatchSize {
		t.Errorf("same value for topics that are alone: %+v %+v", r.Topics[0].Logstash, r.Topics[1].Logstash)
	}
}

func TestBatchingSmallMessagesAtHighRateShareTheKeyValue(t *testing.T) {
	var ts []BatchTopic
	var sum float64
	for i := 0; i < 6; i++ {
		ts = append(ts, BatchTopic{Topic: fmt.Sprintf("s-%d", i), Partitions: 48, Messages: 4360, Bytes: 4360 * 700, Lots: 955})
		sum += 955
	}
	r := Batching(BatchInput{ClusterLots: &sum, Topics: ts})
	for _, o := range r.Topics {
		if l := o.Logstash; r.Regroup != 6 || l == nil || l.PipelineFor != "topics" || l.PipelineBatchSize == nil || *l.PipelineBatchSize != 1100 {
			t.Fatalf("%s: regroup %d %+v", o.Topic, r.Regroup, l)
		}
	}
}

// The block of the pipeline and the wait: linger_ms goes with a pipeline.batch.size of 500 at least, never alone.
func TestBatchingLingerWithPipeline(t *testing.T) {
	cases := []struct {
		name       string
		n, parts   int
		perTopic   float64
		bytes      float64
		wantBatch  bool
		wantPipe   int64 // 0: not said
		wantLinger bool
		wantFor    string
	}{
		{"10 alike topics, 12 messages aimed", 10, 6, 12, 10240, true, 500, true, "topics"},
		{"5 alike topics", 5, 6, 12, 10240, true, 500, true, "topics"},
		{"3 alike topics", 3, 6, 12, 10240, true, 0, false, ""},
		{"60 msg/s on 48 partitions, 10 Kio", 1, 48, 60, 10240, true, 0, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ts []BatchTopic
			sum := 0.0
			for i := 0; i < c.n; i++ {
				lots := c.perTopic
				ts = append(ts, BatchTopic{Topic: fmt.Sprintf("t-%02d", i), Partitions: c.parts, Messages: c.perTopic, Bytes: c.perTopic * c.bytes, Lots: lots})
				sum += lots
			}
			r := Batching(BatchInput{ClusterLots: &sum, Topics: ts})
			if r.Regroup != c.n {
				t.Fatalf("regroup %d: %v", r.Regroup, states(r))
			}
			l := r.Topics[0].Logstash
			if (l.BatchSize != nil) != c.wantBatch {
				t.Errorf("batch_size %+v", l)
			}
			var pb int64
			if l.PipelineBatchSize != nil {
				pb = *l.PipelineBatchSize
			}
			if pb != c.wantPipe || (l.LingerMs != nil) != c.wantLinger || l.PipelineFor != c.wantFor {
				t.Errorf("logstash %+v pipeline %d", l, pb)
			}
			// What a message may wait for each worker: the batch over what all these topics receive.
			if pb == 0 && l.PipelineWaitMs != nil {
				t.Errorf("a wait of %v ms without a batch to set", *l.PipelineWaitMs)
			} else if pb > 0 {
				batchNear(t, "wait of the batch", l.PipelineWaitMs, sig2(float64(pb)/sum*1000, 0))
			}
		})
	}
}

// Messages of 40 Kio with a key and enough partitions: the pipeline is under 500, so no wait.
func TestBatchingBigKeyedNoLinger(t *testing.T) {
	o := one(BatchTopic{Topic: "a", Partitions: 48, Messages: 480, Bytes: 480 * 40960, Lots: 480}, 480)
	l := o.Logstash
	if !o.Regroup || l == nil || l.PipelineBatchSize == nil || *l.PipelineBatchSize >= 500 || l.LingerMs != nil {
		t.Errorf("%+v %+v", o, l)
	}
}
