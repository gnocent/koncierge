package clusters

import (
	"fmt"
	"math"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// The bytes per second of a topic are the messages per second it shows times its mean size: absent for a topic
// that is compacted or whose mean size is unknown, 0 for a topic that is not written to.
func TestTheTopicsListGivesTheBytesRate(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	r.run(12)
	var page struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?internal=true", &page); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	byName := map[string]topicOut{}
	for _, it := range page.Items {
		byName[it.Name] = it
	}
	b := byName["big"]
	if b.Rate == nil || b.MeanSize == nil || b.BytesRate == nil {
		t.Fatalf("big: rate %v, mean size %v, bytes rate %v", b.Rate, b.MeanSize, b.BytesRate)
	}
	if want := *b.Rate * float64(*b.MeanSize); math.Abs(*b.BytesRate-want) > 0.001*want || *b.BytesRate < 20_000 {
		t.Errorf("big: %v bytes/s, want %v (about 40,000)", *b.BytesRate, want)
	}
	if c := byName["audit-log"]; c.BytesRate != nil {
		t.Errorf("audit-log is compacted: %v bytes/s", *c.BytesRate)
	}
	for _, it := range page.Items {
		if (it.Rate == nil || it.MeanSize == nil) && it.BytesRate != nil {
			t.Errorf("%s: no rate or no mean size, and %v bytes/s", it.Name, *it.BytesRate)
		}
	}
}

// Sorted by bytes per second, the topic of big messages passes the one that is written to faster; the topics
// without a value come last, whatever the direction.
func TestTheTopicsSortOnTheBytesRate(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	r.run(12)
	for _, dir := range []string{"false", "true"} {
		var page struct {
			Items []topicOut `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/topics?internal=true&sort=bytes_rate&desc="+dir, &page); status != 200 {
			t.Fatalf("sorted: %d", status)
		}
		last, unknown := -1.0, false
		for _, it := range page.Items {
			switch {
			case it.BytesRate == nil:
				unknown = true
			case unknown:
				t.Errorf("desc=%s: %s has a value after a topic without one", dir, it.Name)
			case dir == "false" && *it.BytesRate < last, dir == "true" && last >= 0 && *it.BytesRate > last:
				t.Errorf("desc=%s: %s at %v after %v", dir, it.Name, *it.BytesRate, last)
			default:
				last = *it.BytesRate
			}
		}
		if last < 0 || !unknown {
			t.Errorf("desc=%s: expected topics with and without a value", dir)
		}
	}
}

// The head of a topic says the same.
func TestTheTopicGivesTheBytesRate(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	r.run(12)
	var head struct {
		Summary topicOut `json:"summary"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/big", &head); status != 200 {
		t.Fatalf("topic: %d", status)
	}
	s := head.Summary
	if s.Rate == nil || s.BytesRate == nil || math.Abs(*s.BytesRate-*s.Rate*4000) > 0.15**s.BytesRate {
		t.Errorf("big: rate %v, bytes rate %v, want about rate × 4000", orZero(s.Rate), orZero(s.BytesRate))
	}
	var compacted struct {
		Summary topicOut `json:"summary"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/audit-log", &compacted); status != 200 || compacted.Summary.BytesRate != nil || !compacted.Summary.Compacted {
		t.Errorf("audit-log is compacted, and says so: %d, %v, %v", status, compacted.Summary.BytesRate, compacted.Summary.Compacted)
	}
}

// The families and the nodes of the flow carry bytes per second from the mean sizes of the reading, and the
// families sort on them.
func TestTheFamiliesAndTheFlowGiveTheBytesRate(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big.events", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	r.run(12)
	var fam struct {
		Items []diag.FamilyView `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/families?sort=bytes_rate&desc=true", &fam); status != 200 || len(fam.Items) < 3 {
		t.Fatalf("families: %d, %d items", status, len(fam.Items))
	}
	if f := fam.Items[0]; f.Name != "big.events" || f.BytesRate == nil || *f.BytesRate < 20_000 {
		t.Errorf("the family of big messages comes first: %+v", f)
	}
	unknown := false
	for _, f := range fam.Items {
		if f.BytesRate == nil {
			unknown = true
		} else if unknown {
			t.Errorf("%s has a value after a family without one", f.Name)
		}
	}
	var flow diag.Flow
	if status := r.get("/api/v1/clusters/demo/flow?topic=big.events", &flow); status != 200 {
		t.Fatalf("flow: %d", status)
	}
	var topic *diag.FlowNode
	for i := range flow.Topics {
		if flow.Topics[i].ID == "t:big.events" {
			topic = &flow.Topics[i]
		}
	}
	if topic == nil || topic.BytesRate == nil || math.Abs(*topic.BytesRate-topic.Rate*4000) > 0.15**topic.BytesRate {
		t.Errorf("the topic node: %+v", topic)
	}
}

type volumeRow struct {
	ID        int32    `json:"id"`
	Source    string   `json:"source"`
	In        *float64 `json:"bytes_in"`
	Estimated bool     `json:"bytes_in_estimated"`
	Out       *float64 `json:"bytes_out"`
	Since     int64    `json:"since"`
}

type volumeAnswer struct {
	Live   bool        `json:"live"`
	Volume []volumeRow `json:"volume"`
}

func (a volumeAnswer) row(id int32) *volumeRow {
	for i := range a.Volume {
		if a.Volume[i].ID == id {
			return &a.Volume[i]
		}
	}
	return nil
}

// A broker with an agent that answers gives the exact bytes in and out of the agent; one whose agent is silent, and
// one with none, give an estimate for the bytes in (the sum of its partitions as their leader) and nothing for the
// bytes out, which no estimate can tell.
func TestABrokerGivesTheBytesOfItsAgentOrAnEstimate(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(12)
	var got volumeAnswer
	if status := r.get("/api/v1/clusters/demo/brokers", &got); status != 200 || !got.Live || len(got.Volume) < 4 {
		t.Fatalf("brokers: %d, %+v", status, got)
	}
	var metrics metricsAnswer
	r.get("/api/v1/clusters/demo/brokers/1/metrics", &metrics)
	one := got.row(1)
	if one == nil || one.Source != "agent" || one.Estimated || one.In == nil || one.Out == nil ||
		math.Abs(*one.In-*metrics.row("bytes_in", "").Value) > 0.01 || math.Abs(*one.Out-*metrics.row("bytes_out", "").Value) > 0.01 {
		t.Errorf("broker 1: in %v out %v, agent %v %v", orZero(one.In), orZero(one.Out), orZero(metrics.row("bytes_in", "").Value), orZero(metrics.row("bytes_out", "").Value))
	}
	// Broker 3 has an agent that does not answer.
	three := got.row(3)
	if three == nil || three.Source != "agent_down" || !three.Estimated || three.In == nil || *three.In <= 0 || three.Out != nil || three.Since == 0 {
		t.Errorf("broker 3: %+v", three)
	}
	// At a date in the past nothing is said.
	var past volumeAnswer
	if status := r.get("/api/v1/clusters/demo/brokers?at="+fmt.Sprint(r.clk.Now().Add(-5*time.Minute).UnixMilli()), &past); status != 200 || len(past.Volume) != 0 {
		t.Errorf("past: %d, %+v", status, past)
	}

	// No agent at all: every broker is estimated, and the estimates add up to what the topics are written.
	plain := newRig(t)
	if err := plain.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 6, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	plain.run(12)
	var none volumeAnswer
	if status := plain.get("/api/v1/clusters/demo/brokers", &none); status != 200 || len(none.Volume) == 0 {
		t.Fatalf("brokers without agents: %d", status)
	}
	sum := 0.0
	for _, b := range none.Volume {
		if b.Source != "none" || !b.Estimated || b.In == nil || b.Out != nil {
			t.Errorf("broker %d: %+v", b.ID, b)
			continue
		}
		sum += *b.In
	}
	if sum < 30_000 {
		t.Errorf("the estimates add up to %v bytes/s, big alone is written about 40,000", sum)
	}
}

type messagesRow struct {
	ID        int32    `json:"id"`
	Source    string   `json:"source"`
	Msgs      *float64 `json:"msgs_in"`
	Estimated bool     `json:"msgs_in_estimated"`
}

// The messages per second a broker takes in are those of its agent when it answers, else the sum of the rates of the
// partitions it leads, said estimated: the bytes by rack of the assistant need both units.
func TestABrokerGivesTheMessagesOfItsAgentOrAnEstimate(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(12)
	var got struct {
		Volume []messagesRow `json:"volume"`
	}
	if status := r.get("/api/v1/clusters/demo/brokers", &got); status != 200 || len(got.Volume) < 4 {
		t.Fatalf("brokers: %d, %+v", status, got)
	}
	var metrics metricsAnswer
	r.get("/api/v1/clusters/demo/brokers/1/metrics", &metrics)
	for _, b := range got.Volume {
		switch b.ID {
		case 1: // the agent answers
			if b.Msgs == nil || b.Estimated || math.Abs(*b.Msgs-*metrics.row("messages_in", "").Value) > 0.01 {
				t.Errorf("broker 1: %+v, agent %v", b, metrics.row("messages_in", "").Value)
			}
		case 3: // the agent is silent
			if b.Msgs == nil || !b.Estimated || *b.Msgs <= 0 {
				t.Errorf("broker 3: %+v", b)
			}
		}
	}

	plain := newRig(t)
	if err := plain.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 6, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	plain.run(12)
	var none struct {
		Volume []messagesRow `json:"volume"`
	}
	if status := plain.get("/api/v1/clusters/demo/brokers", &none); status != 200 || len(none.Volume) == 0 {
		t.Fatalf("brokers without agents: %d", status)
	}
	sum := 0.0
	for _, b := range none.Volume {
		if b.Msgs == nil || !b.Estimated {
			t.Errorf("broker %d: %+v", b.ID, b)
			continue
		}
		sum += *b.Msgs
	}
	if sum < 9 {
		t.Errorf("the estimates add up to %v messages/s, big alone is written 10", sum)
	}
}

// Until the collector has two readings of a topic, its rate is a 0 that means nothing: bytes_rate is absent (not 0, which
// would say that nothing is written), on the list, on the families and on the nodes of the flow, and the sort puts those
// topics with the unknown. Once the rate is measured, the bytes are there.
func TestNoBytesRateBeforeTheRateIsMeasured(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	var page struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?internal=true", &page); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	sized := 0
	for _, it := range page.Items {
		if it.MeanSize != nil {
			sized++
		}
		if it.BytesRate != nil {
			t.Errorf("%s: %v bytes/s after one reading", it.Name, *it.BytesRate)
		}
	}
	if sized == 0 {
		t.Fatal("no topic has a mean size after one reading: the test proves nothing")
	}
	var fam struct {
		Items []diag.FamilyView `json:"items"`
	}
	r.get("/api/v1/clusters/demo/families", &fam)
	for _, f := range fam.Items {
		if f.BytesRate != nil {
			t.Errorf("family %s: %v bytes/s after one reading", f.Name, *f.BytesRate)
		}
	}
	var flow diag.Flow
	r.get("/api/v1/clusters/demo/flow?level=topics", &flow)
	for _, n := range flow.Topics {
		if n.BytesRate != nil {
			t.Errorf("node %s: %v bytes/s after one reading", n.ID, *n.BytesRate)
		}
	}
	// Measured: the bytes are there, and the sort ranks them.
	r.run(12)
	var after struct {
		Items []topicOut `json:"items"`
	}
	r.get("/api/v1/clusters/demo/topics?internal=true", &after)
	for _, it := range after.Items {
		if it.Name == "big" && it.BytesRate == nil {
			t.Errorf("big: no bytes/s once its rate is measured")
		}
	}
}
