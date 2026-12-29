package sim

import (
	"context"
	"koncierge/internal/hostmetrics"
	"math"
	"slices"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/clock"
)

var produceStepMetrics = []brokermetrics.Metric{
	brokermetrics.ProduceQueueMean, brokermetrics.ProduceLocalMean, brokermetrics.ProduceRemoteMean,
	brokermetrics.ProduceResponseQueueMean, brokermetrics.ProduceSendMean,
}

// steps reads the mean of the five steps of a broker over a minute, and its total.
func steps(t *testing.T, c *Cluster, clk *clock.Manual, id int32) ([5]float64, float64, brokermetrics.RateSet) {
	t.Helper()
	a, z := readTwice(t, c, clk, id)
	rs := brokermetrics.Rates(a, z)
	rs.Values[brokermetrics.ProduceP99] = z.Gauges[brokermetrics.ProduceP99]
	var out [5]float64
	for i, m := range produceStepMetrics {
		v, ok := rs.Values[m]
		if !ok {
			t.Fatalf("broker %d: no mean for %s (%v)", id, m, rs.Values)
		}
		out[i] = v
	}
	return out, rs.Values[brokermetrics.ProduceMean], rs
}

func TestTheFiveStepsOfAWriteMakeItsTotal(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range c.brokers {
		st, total, rs := steps(t, c, clk, b.id)
		if math.Abs(sumOf(st)-total) > 1e-6 {
			t.Errorf("broker %d: steps %v make %v, the total is %v", b.id, st, sumOf(st), total)
		}
		if st[0] < 0.09 || st[0] > 0.5 || math.Abs(st[1]-0.2) > 1e-6 || st[2] < 0.6 || st[2] > 1.2 || math.Abs(st[3]+st[4]-0.1) > 1e-6 {
			t.Errorf("broker %d: steps %v", b.id, st)
		}
		if v, ok := rs.Values[brokermetrics.ProduceThrottleMean]; !ok || v != 0 {
			t.Errorf("broker %d: throttle %v %v", b.id, v, ok)
		}
	}
}

// waiters are the brokers that lead a partition with the broker slow in its ISR, as brokers that wait for it.
func waiters(c *Cluster, slow int32) map[int32]bool {
	out := map[int32]bool{}
	for _, tp := range c.topics {
		for i := range tp.parts {
			p := &tp.parts[i]
			if p.rate > 0 && p.leader != slow && p.leader > 0 && slices.Contains(p.isr, slow) {
				out[p.leader] = true
			}
		}
	}
	return out
}

func TestASlowDiskSlowsItsBrokerAndMakesItsPeersWait(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	const slow = int32(5)
	wait := waiters(c, slow)
	if len(wait) < 2 || wait[slow] {
		t.Fatalf("the slow broker shares its partitions with %v", wait)
	}
	before := map[int32][5]float64{}
	for _, b := range c.brokers {
		before[b.id], _, _ = steps(t, c, clk, b.id)
	}
	if c.SetSlowDisk(99, 1, 1) || !c.SetSlowDisk(slow, 25, 60) {
		t.Fatal("SetSlowDisk")
	}
	check := func(slowNow bool) {
		t.Helper()
		for _, b := range c.brokers {
			st, total, rs := steps(t, c, clk, b.id)
			if math.Abs(sumOf(st)-total) > 1e-6 {
				t.Errorf("broker %d: steps %v make %v, the total is %v", b.id, st, sumOf(st), total)
			}
			was := before[b.id]
			switch {
			case slowNow && b.id == slow:
				if d := st[1] - was[1]; math.Abs(d-25) > 0.01 {
					t.Errorf("broker %d: %v ms more at the leader", b.id, d)
				}
				if rs.Values[brokermetrics.ProduceP99] < 2.3*25 {
					t.Errorf("broker %d: p99 %v", b.id, rs.Values[brokermetrics.ProduceP99])
				}
			case slowNow && wait[b.id]:
				if st[2] < 5 || st[2] > 60.1 || math.Abs(st[1]-was[1]) > 0.01 {
					t.Errorf("broker %d waits: %v", b.id, st)
				}
				if rs.Values[brokermetrics.ProduceP99] < 1.8*60*0.99 {
					t.Errorf("broker %d: p99 %v", b.id, rs.Values[brokermetrics.ProduceP99])
				}
			default:
				if math.Abs(st[1]-was[1]) > 0.01 || math.Abs(st[2]-was[2]) > 0.1 {
					t.Errorf("broker %d should not change (slow %v): %v, was %v", b.id, slowNow, st, was)
				}
			}
		}
	}
	check(true)
	// the slow broker's disk is busy; its threads are busier
	var m string
	for _, x := range c.machines {
		if slices.Contains(x.brokers, c.byID[slow]) {
			m = x.name
		}
	}
	io := func() float64 {
		a, _ := c.HostAgents().Read(context.Background(), hostmetrics.Endpoint{Host: m})
		clk.Advance(time.Minute)
		b, _ := c.HostAgents().Read(context.Background(), hostmetrics.Endpoint{Host: m})
		return (b.Counters[hostmetrics.Key{Metric: hostmetrics.DiskIOTime, Item: "nvme0n1"}] - a.Counters[hostmetrics.Key{Metric: hostmetrics.DiskIOTime, Item: "nvme0n1"}]) / 60
	}
	if v := io(); math.Abs(v-0.95) > 0.01 {
		t.Errorf("disk busy %v", v)
	}
	// a broker that is down, or out of the ISR, makes nobody wait
	for id := range wait {
		for _, tp := range c.topics {
			for i := range tp.parts {
				if p := &tp.parts[i]; p.leader == id {
					p.isr = slices.DeleteFunc(slices.Clone(p.isr), func(b int32) bool { return b == slow })
				}
			}
		}
	}
	if len(waiters(c, slow)) != 0 {
		t.Fatal("still in the ISR")
	}
	for id := range wait {
		if st, _, _ := steps(t, c, clk, id); st[2] > 2 {
			t.Errorf("broker %d waits for a broker out of its ISR: %v", id, st)
		}
	}
	// back to normal
	c.SetSlowDisk(slow, 0, 0)
	slowNowOff := func() {
		st, _, _ := steps(t, c, clk, slow)
		if math.Abs(st[1]-before[slow][1]) > 0.01 {
			t.Errorf("leader step %v", st)
		}
	}
	slowNowOff()
	if len(c.slowDisks) != 0 {
		t.Error("still slow")
	}
}

func TestABrokerThatIsDownMakesNobodyWait(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	const slow = int32(5)
	wait := waiters(c, slow)
	c.SetSlowDisk(slow, 25, 60)
	if err := c.BrokerDown(slow); err != nil {
		t.Fatal(err)
	}
	for id := range c.byID {
		if id == slow {
			continue
		}
		if st, _, _ := steps(t, c, clk, id); st[2] > 2 {
			t.Errorf("broker %d (waiter %v) waits for a broker that is down: %v", id, wait[id], st)
		}
	}
}

func batchSpec(per float64) Spec {
	return Spec{Seed: 3, Topics: []TopicSpec{
		{Name: "t", Partitions: 6, RF: 3, RateMsgsPerSec: 120, Age: time.Hour, Even: true, MsgBytes: 700, PerBatch: per},
		{Name: "d", Partitions: 4, RF: 3, RateMsgsPerSec: 40, Age: time.Hour, Even: true, MsgBytes: 300},
		{Name: "shaped", Partitions: 2, RF: 3, RateMsgsPerSec: 20, Age: time.Hour, Even: true, MsgBytes: 300, PerBatch: 8,
			Batches: map[int]BatchShape{0: {PerBatch: 2}}},
	}}
}

// topicsOf reads the topics of every broker twice a minute apart, and gives what each of the topics and the broker received.
func topicsOf(t *testing.T, c *Cluster, clk *clock.Manual, names []string) (perTopic map[string]brokermetrics.TopicCount, totals map[int32]brokermetrics.TopicCount) {
	t.Helper()
	read := func() map[int32]brokermetrics.Sample {
		out := map[int32]brokermetrics.Sample{}
		for _, b := range c.brokers {
			s, err := c.BrokerAgents().(brokermetrics.TopicReader).ReadTopics(context.Background(), brokerEndpoint(c, b.id), names)
			if err != nil {
				t.Fatal(err)
			}
			out[b.id] = s
		}
		return out
	}
	a := read()
	clk.Advance(time.Minute)
	z := read()
	perTopic, totals = map[string]brokermetrics.TopicCount{}, map[int32]brokermetrics.TopicCount{}
	for id := range z {
		var sum brokermetrics.TopicCount
		for name, n := range z[id].Topics {
			d := brokermetrics.TopicCount{Messages: n.Messages - a[id].Topics[name].Messages, Bytes: n.Bytes - a[id].Topics[name].Bytes, Lots: n.Lots - a[id].Topics[name].Lots}
			p := perTopic[name]
			perTopic[name] = brokermetrics.TopicCount{Messages: p.Messages + d.Messages, Bytes: p.Bytes + d.Bytes, Lots: p.Lots + d.Lots}
			sum = brokermetrics.TopicCount{Messages: sum.Messages + d.Messages, Bytes: sum.Bytes + d.Bytes, Lots: sum.Lots + d.Lots}
		}
		// the broker's own counters: the messages, and the batches above the floor of two a second
		dm := z[id].Counters[brokermetrics.MessagesIn] - a[id].Counters[brokermetrics.MessagesIn]
		dl := z[id].Counters[brokermetrics.ProduceRequests] - a[id].Counters[brokermetrics.ProduceRequests] - 2*60
		if math.Abs(dm-sum.Messages) > 1e-6*(1+dm) || math.Abs(dl-sum.Lots) > 1e-6*(1+dl) {
			t.Errorf("broker %d: %v messages and %v batches, the topics make %+v", id, dm, dl, sum)
		}
		totals[id] = sum
	}
	return perTopic, totals
}

func TestTheBatchesAreTheSameWhenReadAndWhenCounted(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c := NewSpec(batchSpec(4.3), clk)
	names := []string{"t", "d", "shaped", "nope"}
	meanRead := func(topic string, parts ...int32) float64 {
		from := map[int32]int64{}
		for _, p := range parts {
			from[p] = 0
		}
		got, err := c.BatchesOf(context.Background(), topic, from)
		if err != nil {
			t.Fatal(err)
		}
		var recs, batches int64
		for _, g := range got {
			recs, batches = recs+g.Records, batches+g.Batches
		}
		return float64(recs) / float64(batches)
	}
	counted := func() map[string]float64 {
		per, _ := topicsOf(t, c, clk, names)
		if _, ok := per["nope"]; ok {
			t.Error("an unknown topic has counters")
		}
		out := map[string]float64{}
		for n, v := range per {
			out[n] = v.Messages / v.Lots
		}
		return out
	}
	got := counted()
	for topic, want := range map[string]float64{"t": 4.3, "d": defaultPerBatch} {
		if r := meanRead(topic, 0, 1, 2, 3); math.Abs(r-want) > 0.05 {
			t.Errorf("%s: %v messages per batch read", topic, r)
		}
		if math.Abs(got[topic]-want) > 1e-6 {
			t.Errorf("%s: %v messages per batch counted", topic, got[topic])
		}
	}
	// a partition with a shape keeps it, in the two; the other follows the topic
	if r := meanRead("shaped", 0); r != 2 {
		t.Errorf("shaped 0: %v", r)
	}
	if r := meanRead("shaped", 1); math.Abs(r-8) > 0.05 {
		t.Errorf("shaped 1: %v", r)
	}
	if r := got["shaped"]; r <= 2 || r >= 8 {
		t.Errorf("shaped counted %v", r)
	}
	if c.SetPerBatch("nope", 1) || c.SetPerBatch("t", -1) || !c.SetPerBatch("t", 1) {
		t.Fatal("SetPerBatch")
	}
	if g := counted()["t"]; math.Abs(g-1) > 1e-6 {
		t.Errorf("one message per batch: %v counted", g)
	}
	if r := meanRead("t", 0, 1, 2); r != 1 {
		t.Errorf("one message per batch: %v read", r)
	}
}

func TestTheCountersOfTheTopicsOfABrokerAreThoseOfItsPartitions(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c := NewSpec(batchSpec(4.3), clk)
	_, totals := topicsOf(t, c, clk, []string{"t", "d", "shaped"})
	var in float64
	for _, n := range totals {
		in += n.Messages
	}
	if math.Abs(in-180*60) > 180*60*0.12 { // 180 messages per second in all, with the swell of the brokers
		t.Errorf("%v messages in a minute", in)
	}
	// a topic that a broker leads nothing of is not given; a broker that stops starts again from zero
	s, err := c.BrokerAgents().(brokermetrics.TopicReader).ReadTopics(context.Background(), brokerEndpoint(c, 1), []string{"t"})
	if err != nil {
		t.Fatal(err)
	}
	led := false
	for _, p := range c.byName["t"].parts {
		led = led || p.leader == 1
	}
	if _, ok := s.Topics["t"]; ok != led {
		t.Errorf("broker 1 leads %v, counters %v", led, s.Topics)
	}
	for id := range totals {
		if s, _ := c.BrokerAgents().(brokermetrics.TopicReader).ReadTopics(context.Background(), brokerEndpoint(c, id), []string{"t", "d"}); len(s.Topics) > 0 {
			_ = c.BrokerDown(id)
			if _, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, id)); err == nil {
				t.Fatal("a broker that is down answers")
			}
			_ = c.BrokerUp(id)
			clk.Advance(time.Minute)
			again, err := c.BrokerAgents().(brokermetrics.TopicReader).ReadTopics(context.Background(), brokerEndpoint(c, id), []string{"t", "d"})
			if err != nil {
				t.Fatal(err)
			}
			for name, n := range again.Topics {
				if n.Messages > 1e-9 && n.Messages >= s.Topics[name].Messages {
					t.Errorf("broker %d, %s: counters %v did not start again (%v)", id, name, n, s.Topics[name])
				}
			}
			break
		}
	}
}

func TestLateAnswersDelayTheSendingOfTheResponsesOfOneBrokerOnly(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	const late = int32(7)
	type snap struct {
		st                [5]float64
		net, handler, cpu float64
		p99               float64
	}
	take := func(id int32) snap {
		t.Helper()
		st, total, rs := steps(t, c, clk, id)
		if math.Abs(sumOf(st)-total) > 1e-6 {
			t.Errorf("broker %d: steps %v make %v, the total is %v", id, st, sumOf(st), total)
		}
		_, z := readTwice(t, c, clk, id)
		return snap{st, rs.Values[brokermetrics.NetworkIdle], rs.Values[brokermetrics.RequestHandlerIdle], z.Gauges[brokermetrics.ProcessCPU], rs.Values[brokermetrics.ProduceP99]}
	}
	before := map[int32]snap{}
	for _, b := range c.brokers {
		before[b.id] = take(b.id)
	}
	if c.SetLateAnswers(99, 1) || c.SetLateAnswers(late, -1) || !c.SetLateAnswers(late, 45) {
		t.Fatal("SetLateAnswers")
	}
	// the copies step and the p99 follow the swell of the traffic, which moves from one reading to the next
	same := func(id int32, now, was snap, sending float64) {
		t.Helper()
		for i, tol := range [5]float64{1e-6, 1e-6, 0.1, 1e-6, 1e-6} {
			want := was.st[i]
			if i == 4 {
				want += sending
			}
			if math.Abs(now.st[i]-want) > tol+1e-9 && !(i == 4 && sending > 0 && math.Abs(now.st[i]-want) < 0.01) {
				t.Errorf("broker %d: step %d is %v, wanted %v", id, i, now.st[i], want)
			}
		}
		if math.Abs(now.net-was.net) > 1e-6 || math.Abs(now.handler-was.handler) > 1e-6 || math.Abs(now.cpu-was.cpu) > 1e-6 {
			t.Errorf("broker %d: threads or processor moved: %+v, was %+v", id, now, was)
		}
	}
	for _, b := range c.brokers {
		was, now := before[b.id], take(b.id)
		if b.id == late {
			same(b.id, now, was, 45)
			if now.p99 < was.p99+2.3*45*0.99 {
				t.Errorf("broker %d: p99 %v, was %v", b.id, now.p99, was.p99)
			}
		} else {
			same(b.id, now, was, 0)
			if math.Abs(now.p99-was.p99) > 0.5 {
				t.Errorf("broker %d: p99 %v, was %v", b.id, now.p99, was.p99)
			}
		}
	}
	c.SetLateAnswers(late, 0)
	if len(c.lateAnswers) != 0 {
		t.Error("still late")
	}
	same(late, take(late), before[late], 0)
}
