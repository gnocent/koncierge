package collector

import (
	"context"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/config"
	"koncierge/internal/promtext"
	"koncierge/internal/source"
)

var lotsT0 = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

func lotsAt(min float64) time.Time { return lotsT0.Add(time.Duration(min * float64(time.Minute))) }

// sample is what a broker says of the topics it was asked, from the counters it holds.
func lotsCounts(topics map[string]brokermetrics.TopicCount) brokermetrics.Sample {
	return brokermetrics.Sample{Topics: topics}
}

func lotsTC(m float64) brokermetrics.TopicCount { // m messages, 100 bytes each, 10 messages a batch
	return brokermetrics.TopicCount{Messages: m, Bytes: m * 100, Lots: m / 10}
}

func lotsOnly(t *testing.T, v TopicLotsView, topic string) TopicLots {
	t.Helper()
	for _, x := range v.Topics {
		if x.Topic == topic {
			return x
		}
	}
	t.Fatalf("no %s in %+v", topic, v)
	return TopicLots{}
}

func lotsNear(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func lotsAsk(ids ...int32) map[int32][]string {
	m := map[int32][]string{}
	for _, id := range ids {
		m[id] = []string{"orders"}
	}
	return m
}

func lotsRead(m map[int32]float64) map[int32]brokermetrics.Sample {
	out := map[int32]brokermetrics.Sample{}
	for id, v := range m {
		out[id] = lotsCounts(map[string]brokermetrics.TopicCount{"orders": lotsTC(v)})
	}
	return out
}

func TestTheRatesOfThreeBrokersAreAddedUp(t *testing.T) {
	l := newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1, 2, 3), lotsRead(map[int32]float64{1: 0, 2: 1000, 3: 5}))
	if v := l.view(lotsAt(0)); !v.Measured || len(v.Topics) != 0 {
		t.Fatalf("one reading gives no rate: %+v", v)
	}
	// 600, 1200 and 60 messages in a minute: 10, 20 and 1 msg/s.
	l.absorb(lotsAt(1), lotsAsk(1, 2, 3), lotsRead(map[int32]float64{1: 600, 2: 2200, 3: 65}))
	x := lotsOnly(t, l.view(lotsAt(1)), "orders")
	lotsNear(t, "messages", x.Messages, 31)
	lotsNear(t, "bytes", x.Bytes, 3100)
	lotsNear(t, "lots", x.Lots, 3.1)
	if x.Covered != time.Minute {
		t.Errorf("covered %v", x.Covered)
	}
}

func TestABrokerReadForTheFirstTimeCountsAtItsSecondReading(t *testing.T) {
	l := newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1), lotsRead(map[int32]float64{1: 0}))
	// Broker 2 comes in with 10 million messages behind it: not a pic.
	l.absorb(lotsAt(1), lotsAsk(1, 2), lotsRead(map[int32]float64{1: 600, 2: 10_000_000}))
	lotsNear(t, "after the first reading of 2", lotsOnly(t, l.view(lotsAt(1)), "orders").Messages, 10)
	l.absorb(lotsAt(2), lotsAsk(1, 2), lotsRead(map[int32]float64{1: 1200, 2: 10_000_600}))
	lotsNear(t, "after its second", lotsOnly(t, l.view(lotsAt(2)), "orders").Messages, 15) // 1800 messages over the 2 minutes that someone covers
}

func TestARestartGivesNeitherAPicNorANegativeRate(t *testing.T) {
	l := newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1, 2), lotsRead(map[int32]float64{1: 1_000_000, 2: 0}))
	l.absorb(lotsAt(1), lotsAsk(1, 2), lotsRead(map[int32]float64{1: 1_000_600, 2: 600}))
	// Broker 1 restarts: its counter starts again from 30.
	l.absorb(lotsAt(2), lotsAsk(1, 2), lotsRead(map[int32]float64{1: 30, 2: 1200}))
	x := lotsOnly(t, l.view(lotsAt(2)), "orders")
	// Over two minutes: broker 1 made 600 messages in the first one only (10 msg/s over 1 minute of readings),
	// broker 2 10 msg/s over two.
	lotsNear(t, "messages", x.Messages, 15)
	l.absorb(lotsAt(3), lotsAsk(1, 2), lotsRead(map[int32]float64{1: 630, 2: 1800}))
	lotsNear(t, "after the restart", lotsOnly(t, l.view(lotsAt(3)), "orders").Messages, 3000/180.0)
}

func TestAChangeOfLeaderStartsTheNewLeaderAtItsSecondReading(t *testing.T) {
	l := newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1), lotsRead(map[int32]float64{1: 0}))
	l.absorb(lotsAt(1), lotsAsk(1), lotsRead(map[int32]float64{1: 600}))
	// Broker 1 no longer leads the topic (not asked); broker 2, which has a counter of long ago, does.
	l.absorb(lotsAt(2), lotsAsk(2), lotsRead(map[int32]float64{2: 9_000_000}))
	l.absorb(lotsAt(3), lotsAsk(1), lotsRead(map[int32]float64{1: 1_000_000_000})) // back, and its counter went on in the meantime
	l.absorb(lotsAt(4), lotsAsk(1), lotsRead(map[int32]float64{1: 1_000_000_600}))
	v := l.view(lotsAt(4))
	x := lotsOnly(t, v, "orders")
	// Intervals made: 1 from minute 0 to 1 (600), and 1 from minute 3 to 4 (600): 1200 messages over 2 minutes of readings.
	lotsNear(t, "messages", x.Messages, 10)
	if x.Covered != 2*time.Minute {
		t.Errorf("covered %v", x.Covered)
	}
}

func TestAMissedRoundGivesNoPic(t *testing.T) {
	l := newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1), lotsRead(map[int32]float64{1: 0}))
	// Two rounds without an answer from broker 1 (it is asked, and gives nothing), then it answers.
	l.absorb(lotsAt(1), lotsAsk(1), nil)
	l.absorb(lotsAt(2), lotsAsk(1), nil)
	l.absorb(lotsAt(3), lotsAsk(1), lotsRead(map[int32]float64{1: 1800}))
	lotsNear(t, "over the gap", lotsOnly(t, l.view(lotsAt(3)), "orders").Messages, 10)
	// A silence past lotsMaxGap is no interval: the reading starts the topic again.
	l = newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1), lotsRead(map[int32]float64{1: 0}))
	l.absorb(lotsAt(10), lotsAsk(1), lotsRead(map[int32]float64{1: 6_000_000}))
	if v := l.view(lotsAt(10)); len(v.Topics) != 0 {
		t.Fatalf("%+v", v)
	}
	l.absorb(lotsAt(11), lotsAsk(1), lotsRead(map[int32]float64{1: 6_000_600}))
	lotsNear(t, "after", lotsOnly(t, l.view(lotsAt(11)), "orders").Messages, 10)
}

func TestTheWindowIsFifteenMinutesAndEmptiesByItself(t *testing.T) {
	l := newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1), lotsRead(map[int32]float64{1: 0}))
	for i := 1; i <= 20; i++ {
		l.absorb(lotsAt(float64(i)), lotsAsk(1), lotsRead(map[int32]float64{1: float64(i) * 600}))
	}
	x := lotsOnly(t, l.view(lotsAt(20)), "orders")
	lotsNear(t, "messages", x.Messages, 10)
	if x.Covered != LotsWindow {
		t.Errorf("covered %v", x.Covered)
	}
	// The topic left the most written: it is no longer asked, its window empties.
	l.absorb(lotsAt(21), map[int32][]string{1: {"other"}}, map[int32]brokermetrics.Sample{1: lotsCounts(map[string]brokermetrics.TopicCount{"other": lotsTC(5)})})
	if v := l.view(lotsAt(21)); len(v.Topics) != 1 || v.Topics[0].Topic != "orders" || v.Topics[0].Covered != 14*time.Minute {
		t.Fatalf("%+v", v.Topics)
	}
	l.absorb(lotsAt(36), nil, nil)
	if v := l.view(lotsAt(36)); len(v.Topics) != 0 || v.Measured {
		t.Fatalf("%+v", v)
	}
}

func TestNotMeasuredWithoutCounters(t *testing.T) {
	l := newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1), map[int32]brokermetrics.Sample{1: {}})
	l.absorb(lotsAt(1), lotsAsk(1), map[int32]brokermetrics.Sample{1: {}})
	if v := l.view(lotsAt(1)); v.Measured || len(v.Topics) != 0 {
		t.Fatalf("%+v", v)
	}
}

// fiftyAtMost: the topics asked of the brokers.
func TestOnlyTheFiftyMostWrittenTopicsOfAProducerAreAsked(t *testing.T) {
	c := &Cluster{topics: map[string]*topicTrack{}}
	topo := &source.Topology{}
	for i := 0; i < 70; i++ {
		name := fmt.Sprintf("t%02d", i)
		c.topics[name] = &topicTrack{}
		for k := int64(0); k < 3; k++ { // 10 * (i+1) msg/s
			c.trackTopic(name, k*15*10*int64(i+1), k*15_000)
		}
		leader := int32(i%3 + 1)
		topo.Topics = append(topo.Topics, source.Topic{Name: name, Partitions: []source.Partition{{Leader: leader}, {Leader: 4}}})
	}
	c.topics["__consumer_offsets"] = &topicTrack{}
	for k := int64(0); k < 3; k++ {
		c.trackTopic("__consumer_offsets", k*1_000_000, k*15_000)
	}
	topo.Topics = append(topo.Topics, source.Topic{Name: "__consumer_offsets", Internal: true, Partitions: []source.Partition{{Leader: 1}}})
	got, more := c.writtenTopics(topo)
	if !more {
		t.Error("70 topics written, 50 read: more must be said")
	}
	n := 0
	seen := map[string]bool{}
	for id, ts := range got {
		for _, tp := range ts {
			if tp == "__consumer_offsets" {
				t.Errorf("internal topic asked of %d", id)
			}
			if !seen[tp] {
				seen[tp] = true
				n++
			}
		}
	}
	if n != 50 || !seen["t69"] || !seen["t20"] || seen["t19"] {
		t.Fatalf("%d topics, t69 %v t20 %v t19 %v", n, seen["t69"], seen["t20"], seen["t19"])
	}
	// Broker 4 leads one partition of each; brokers 1 to 3 only the topics of their own.
	if len(got[4]) != 50 {
		t.Errorf("broker 4 is asked %d", len(got[4]))
	}
	for _, tp := range got[1] {
		var i int
		fmt.Sscanf(tp, "t%d", &i)
		if i%3+1 != 1 {
			t.Errorf("broker 1 is asked %s, which it does not lead", tp)
		}
	}
}

// lotsReader is an agent that has the counters of the topics: each of its readings is a minute of
// 10 messages per second on every topic it is asked.
type lotsReader struct {
	mu    sync.Mutex
	calls map[string]int
	asked map[string][]string
	bare  bool
}

func (r *lotsReader) Read(ctx context.Context, e promtext.Endpoint) (brokermetrics.Sample, error) {
	return brokermetrics.Sample{At: lotsT0, Gauges: map[brokermetrics.Metric]float64{brokermetrics.NetworkIdle: 0.9}}, nil
}

func (r *lotsReader) ReadTopics(ctx context.Context, e promtext.Endpoint, topics []string) (brokermetrics.Sample, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := fmt.Sprintf("%s:%d", e.Host, e.Port)
	r.calls[key]++
	r.asked[key] = topics
	s, _ := r.Read(ctx, e)
	if !r.bare {
		s.Topics = map[string]brokermetrics.TopicCount{}
		for _, t := range topics {
			s.Topics[t] = lotsTC(float64(r.calls[key]) * 600)
		}
	}
	return s, nil
}

func TestTheCollectorAsksEachBrokerTheTopicsItLeadsAndAddsUpTheLots(t *testing.T) {
	for _, bare := range []bool{false, true} {
		t.Run(fmt.Sprint("bare=", bare), func(t *testing.T) {
			cfg := testConfig()
			cfg.Metrics = &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Sim: true}}
			r := newRigWith(t, cfg)
			rd := &lotsReader{calls: map[string]int{}, asked: map[string][]string{}, bare: bare}
			r.coll = New(cfg, r.sim, r.hist, Options{Clock: r.clk, BrokerReader: rd})
			r.run(21) // five minutes of offsets: the rates of the topics are known
			for i := 0; i < 3; i++ {
				r.coll.CollectBrokerAgents(r.ctx)
				r.clk.Advance(time.Minute)
			}
			topo := r.coll.Latest().Topology
			if len(rd.asked) == 0 {
				t.Fatal("no topic asked of any broker")
			}
			leaders := map[string]map[int32]bool{}
			for _, tp := range topo.Topics {
				leaders[tp.Name] = map[int32]bool{}
				for _, p := range tp.Partitions {
					leaders[tp.Name][p.Leader] = true
				}
			}
			byPort := map[string]int32{}
			for _, b := range topo.Brokers {
				byPort[fmt.Sprintf("%s:%d", b.Host, b.Port)] = b.ID
			}
			for port, ts := range rd.asked {
				if len(ts) > 50 {
					t.Errorf("%d topics", len(ts))
				}
				for _, tp := range ts {
					if !leaders[tp][byPort[port]] {
						t.Errorf("broker %d is asked %s, which it does not lead", byPort[port], tp)
					}
				}
			}
			v := r.coll.TopicLots()
			if bare {
				if v.Measured || len(v.Topics) != 0 {
					t.Fatalf("agents without the counters: %+v", v)
				}
				return
			}
			if !v.Measured || len(v.Topics) == 0 {
				t.Fatalf("%+v", v)
			}
			for _, x := range v.Topics {
				lotsNear(t, x.Topic, x.Messages, 10*float64(len(leaders[x.Topic])))
				lotsNear(t, x.Topic+" lots", x.Lots, x.Messages/10)
			}
		})
	}
}

func TestAChangeOfLeaderDoesNotDoubleTheRate(t *testing.T) {
	l := newLotsStore()
	// One partition at 100 msg/s: broker 1 leads it for 10 minutes, then broker 2 for 4.
	l.absorb(lotsAt(0), lotsAsk(1), lotsRead(map[int32]float64{1: 0}))
	for i := 1; i <= 10; i++ {
		l.absorb(lotsAt(float64(i)), lotsAsk(1), lotsRead(map[int32]float64{1: float64(i) * 6000}))
	}
	l.absorb(lotsAt(11), lotsAsk(2), lotsRead(map[int32]float64{2: 777}))
	for i := 12; i <= 14; i++ {
		l.absorb(lotsAt(float64(i)), lotsAsk(2), lotsRead(map[int32]float64{2: 777 + float64(i-11)*6000}))
	}
	x := lotsOnly(t, l.view(lotsAt(14)), "orders")
	if math.Abs(x.Messages-100) > 5 {
		t.Fatalf("%v msg/s, want about 100", x.Messages)
	}
}

func TestThreeBrokersWritingTogetherStayAdded(t *testing.T) {
	l := newLotsStore()
	l.absorb(lotsAt(0), lotsAsk(1, 2, 3), lotsRead(map[int32]float64{1: 0, 2: 0, 3: 0}))
	for i := 1; i <= 12; i++ {
		v := float64(i) * 600
		l.absorb(lotsAt(float64(i)), lotsAsk(1, 2, 3), lotsRead(map[int32]float64{1: v, 2: 2 * v, 3: 3 * v}))
	}
	lotsNear(t, "messages", lotsOnly(t, l.view(lotsAt(12)), "orders").Messages, 60)
}

func lotsProduce(n float64, topics map[string]brokermetrics.TopicCount) brokermetrics.Sample {
	return brokermetrics.Sample{Topics: topics, Counters: map[brokermetrics.Metric]float64{brokermetrics.ProduceRequests: n}}
}

// The lots of the cluster stand on the same window as those of the topics: a topic whose processing stopped five minutes ago keeps
// its own figures over the five minutes it was written, the cluster ones over the ten of the window, and a broker that no topic
// was asked of counts in the total.
func TestTheLotsOfTheClusterAreOverTheWindowOfTheTopicsAndCountEveryBroker(t *testing.T) {
	l := newLotsStore()
	for m := 0; m <= 10; m++ {
		read := map[int32]brokermetrics.Sample{2: lotsProduce(float64(m)*300, nil)} // 5 lots/s, nothing asked of it
		asked := map[int32][]string{}
		topics := map[string]brokermetrics.TopicCount(nil)
		if m <= 5 { // the topic is written during the first five minutes only
			topics = map[string]brokermetrics.TopicCount{"orders": lotsTC(float64(m) * 600)}
			asked[1] = []string{"orders"}
		}
		read[1] = lotsProduce(float64(m)*600, topics) // 10 lots/s
		l.absorb(lotsAt(float64(m)), asked, read)
	}
	v := l.view(lotsAt(10))
	if v.Cluster == nil {
		t.Fatal("no cluster lots")
	}
	lotsNear(t, "cluster", *v.Cluster, 15)
	if v.ClusterCovered != 10*time.Minute {
		t.Errorf("the total covers %v", v.ClusterCovered)
	}
	x := lotsOnly(t, v, "orders")
	lotsNear(t, "topic lots", x.Lots, 1) // 60 lots a minute
	if x.Covered != 5*time.Minute {
		t.Errorf("covered %v", x.Covered)
	}
	// Nothing read: no figure. A counter that went back, or a gap past lotsMaxGap, makes no interval.
	if e := newLotsStore().view(lotsAt(0)); e.Cluster != nil {
		t.Errorf("%v", *e.Cluster)
	}
	l = newLotsStore()
	l.absorb(lotsAt(0), nil, map[int32]brokermetrics.Sample{1: lotsProduce(1000, nil)})
	l.absorb(lotsAt(1), nil, map[int32]brokermetrics.Sample{1: lotsProduce(10, nil)})   // restart
	l.absorb(lotsAt(8), nil, map[int32]brokermetrics.Sample{1: lotsProduce(9000, nil)}) // seven minutes later
	l.absorb(lotsAt(9), nil, map[int32]brokermetrics.Sample{1: lotsProduce(9060, nil)})
	l.view(lotsAt(9))
	if c := l.view(lotsAt(9)).Cluster; c != nil {
		lotsNear(t, "after restart and gap", *c, 1)
	} else {
		t.Error("no cluster lots after the gap")
	}
}

// The topics are asked for three minutes after the first reading of the brokers (their rates must be known first): the total of the cluster
// starts with them, else the part of a topic that writes alone would be under its due until the window has passed.
func TestTheLotsOfTheClusterStartWithTheTopics(t *testing.T) {
	l := newLotsStore()
	for m := 0; m <= 8; m++ {
		var topics map[string]brokermetrics.TopicCount
		asked := map[int32][]string{}
		if m >= 3 {
			topics, asked[1] = map[string]brokermetrics.TopicCount{"orders": lotsTC(float64(m) * 6000)}, []string{"orders"}
		}
		l.absorb(lotsAt(float64(m)), asked, map[int32]brokermetrics.Sample{1: lotsProduce(float64(m)*600, topics)})
	}
	v := l.view(lotsAt(8))
	x := lotsOnly(t, v, "orders")
	if v.Cluster == nil || x.Covered != 5*time.Minute || v.ClusterCovered != x.Covered {
		t.Fatalf("the topic covers %v, the total %v", x.Covered, v.ClusterCovered)
	}
	lotsNear(t, "topic lots", x.Lots, 10)
	lotsNear(t, "cluster", *v.Cluster, 10)
}

// Partial is what the collector knows: topics written beyond the ones read, not how many came back.
func TestLotsArePartialOnlyWhenWrittenTopicsAreLeftUnread(t *testing.T) {
	for _, tc := range []struct {
		n    int
		more bool
	}{{LotsTopics, false}, {LotsTopics + 1, true}, {10, false}} {
		c := &Cluster{topics: map[string]*topicTrack{}}
		topo := &source.Topology{}
		for i := 0; i < tc.n; i++ {
			name := fmt.Sprintf("t%02d", i)
			c.topics[name] = &topicTrack{}
			for k := int64(0); k < 3; k++ {
				c.trackTopic(name, k*15*10*int64(i+1), k*15_000)
			}
			topo.Topics = append(topo.Topics, source.Topic{Name: name, Partitions: []source.Partition{{Leader: 1}}})
		}
		_, more := c.writtenTopics(topo)
		if more != tc.more {
			t.Errorf("%d topics written: more %v, want %v", tc.n, more, tc.more)
		}
		l := newLotsStore()
		l.absorb(lotsAt(0), lotsAsk(1), lotsRead(map[int32]float64{1: 0}))
		l.setMore(more)
		if v := l.view(lotsAt(0)); v.Partial != tc.more {
			t.Errorf("%d topics written: view partial %v, want %v", tc.n, v.Partial, tc.more)
		}
	}
}
