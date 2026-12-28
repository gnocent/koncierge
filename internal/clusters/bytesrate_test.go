package clusters

import (
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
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
	// The detail carries the same mean size and bytes rate in its summary.
	var one struct {
		Summary topicOut `json:"summary"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/big", &one); status != 200 {
		t.Fatalf("detail: %d", status)
	}
	if one.Summary.MeanSize == nil || *one.Summary.MeanSize != *b.MeanSize || one.Summary.BytesRate == nil {
		t.Errorf("detail: mean size %v, bytes rate %v, want the list's %v", one.Summary.MeanSize, one.Summary.BytesRate, *b.MeanSize)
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

// A consumer group and the teams give the mean size of each topic they name, the one of the list of topics: the screens say the bytes of
// a partition, of a member or of a ribbon with it. Not known for a compacted topic, and not kept at a date.
func TestAGroupAndTheTeamsGiveTheMeanSizeOfTheirTopics(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "two-sizes", Topics: []string{"big", "clickstream", "audit-log"}, CommitEvery: 5 * time.Second}); err != nil {
		t.Fatal(err)
	}
	r.run(12)
	var list struct {
		At    int64      `json:"at"`
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?internal=true", &list); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	want := map[string]*int64{}
	for _, it := range list.Items {
		want[it.Name] = it.MeanSize
	}
	if want["big"] == nil || want["clickstream"] == nil || *want["big"] == *want["clickstream"] || want["audit-log"] != nil {
		t.Fatalf("the test needs two sizes and a compacted topic: %v", want)
	}
	same := func(where, topic string, got *int64) {
		t.Helper()
		if (got == nil) != (want[topic] == nil) || got != nil && *got != *want[topic] {
			t.Errorf("%s, %s: a mean size of %v, the list has %v", where, topic, got, want[topic])
		}
	}
	page := func(path string) map[string]*int64 {
		t.Helper()
		var out struct {
			Topics []topicPositions `json:"topics"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/two-sizes"+path, &out); status != 200 {
			t.Fatalf("group%s: %d", path, status)
		}
		by := map[string]*int64{}
		for _, p := range out.Topics {
			by[p.Topic] = p.MeanSize
		}
		return by
	}
	got := page("")
	if len(got) != 3 {
		t.Fatalf("the group reads three topics: %v", got)
	}
	for topic, mean := range got {
		same("group", topic, mean)
	}
	for topic, mean := range page(fmt.Sprintf("?at=%d", list.At-30_000)) {
		if mean != nil {
			t.Errorf("at a date, %s: a mean size of %d, which is not kept", topic, *mean)
		}
	}
	var teams struct {
		Topics []teamTopicFact `json:"topics"`
	}
	if status := r.get("/api/v1/clusters/demo/teams?objects=true", &teams); status != 200 || len(teams.Topics) == 0 {
		t.Fatalf("teams: %d, %d topics", status, len(teams.Topics))
	}
	for _, f := range teams.Topics {
		same("teams", f.Name, f.MeanSize)
	}
}

// The lag grid summed by=all gives the mean size of the messages that each row reads and that are produced on it: a member that reads two
// topics whose messages are not of one size has its own, a compacted topic is counted without being weighed, and nothing is said at a date.
func TestTheRowsOfTheLagGridGiveTheSizeOfTheirMessages(t *testing.T) {
	r := newRig(t)
	for _, spec := range []sim.TopicSpec{{Name: "big", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 4000, Retention: 7 * 24 * time.Hour},
		{Name: "profiles", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 400, Compact: true}} {
		if err := r.sim.CreateTopic(spec); err != nil {
			t.Fatal(err)
		}
	}
	for name, topics := range map[string][]string{"two-sizes": {"big", "clickstream"}, "with-compacted": {"big", "profiles"}} {
		if err := r.sim.CreateGroup(sim.GroupSpec{Name: name, Topics: topics, CommitEvery: 5 * time.Second}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(80)
	var list struct {
		At    int64      `json:"at"`
		Items []topicOut `json:"items"`
	}
	r.get("/api/v1/clusters/demo/topics?internal=true", &list)
	mean := map[string]float64{}
	for _, it := range list.Items {
		if it.MeanSize != nil {
			mean[it.Name] = float64(*it.MeanSize)
		}
	}
	type grid struct {
		Total   LagByRow `json:"total"`
		Members struct {
			Rows []LagByRow `json:"rows"`
		} `json:"members"`
		Lines struct {
			Rows []LagLine `json:"rows"`
		} `json:"lines"`
	}
	read := func(group, at string) grid {
		t.Helper()
		var g grid
		if status := r.get("/api/v1/clusters/demo/groups/"+group+"/lag-grid?by=all"+at, &g); status != 200 || len(g.Lines.Rows) != 2 || len(g.Members.Rows) == 0 {
			t.Fatalf("%s: %d, %d lines, %d members", group, status, len(g.Lines.Rows), len(g.Members.Rows))
		}
		return g
	}
	sum := func(cells []*float64) (s float64) {
		for _, v := range cells {
			if v != nil {
				s += *v
			}
		}
		return s
	}
	g := read("two-sizes", "")
	messages, bytes := 0.0, 0.0
	for _, l := range g.Lines.Rows {
		if l.ReadSize == nil || l.ProducedSize == nil || math.Abs(*l.ReadSize-mean[l.Key]) > 0.1 || math.Abs(*l.ProducedSize-mean[l.Key]) > 0.1 || l.ReadSizePartial || l.ProducedSizePartial {
			t.Errorf("line %s: sizes %v and %v, the topic has %v", l.Key, l.ReadSize, l.ProducedSize, mean[l.Key])
		}
		messages, bytes = messages+sum(l.Read), bytes+sum(l.Read)*mean[l.Key]
	}
	if g.Total.ReadSize == nil || math.Abs(*g.Total.ReadSize-bytes/messages) > 1 || g.Total.ReadSizePartial {
		t.Errorf("total: a size of %v, want %.1f", g.Total.ReadSize, bytes/messages)
	}
	// Its members share the two topics: together they make the total.
	of := 0.0
	for _, m := range g.Members.Rows {
		if m.ReadSize == nil {
			t.Fatalf("member %s has no size", m.Key)
		}
		of += sum(m.Read) * *m.ReadSize
	}
	if math.Abs(of/bytes-1) > 0.01 {
		t.Errorf("the members read %.0f bytes, the group %.0f", of, bytes)
	}
	// A compacted topic has no size: nothing for itself, a floor for the whole.
	g = read("with-compacted", "")
	for _, l := range g.Lines.Rows {
		if l.Key == "profiles" && (l.ReadSize != nil || l.ReadSizePartial) {
			t.Errorf("profiles is compacted: a size of %v", *l.ReadSize)
		}
	}
	if sum(g.Total.Read) == 0 || g.Total.ReadSize == nil || !g.Total.ReadSizePartial || *g.Total.ReadSize >= mean["big"] {
		t.Errorf("with a compacted topic: a size of %v (partial %v), under the %v of the other", g.Total.ReadSize, g.Total.ReadSizePartial, mean["big"])
	}
	if g = read("two-sizes", fmt.Sprintf("&at=%d", list.At-30_000)); g.Total.ReadSize != nil || g.Total.ProducedSize != nil {
		t.Errorf("at a date: sizes %v and %v, which are not kept", g.Total.ReadSize, g.Total.ProducedSize)
	}
}

// The board of the consumer groups says in bytes what they all read and what is produced for them: the sum of the lines of the list, each
// topic with the size of its own messages; a floor when one of them is compacted, and nothing at a date.
func TestTheBoardOfTheGroupsSaysItsRatesInBytes(t *testing.T) {
	r := newRig(t)
	r.run(12)
	board := func(at string) boardSummary {
		t.Helper()
		var b struct {
			Summary boardSummary `json:"summary"`
		}
		if status := r.get("/api/v1/clusters/demo/consumers/board"+at, &b); status != 200 || b.Summary.Total == 0 {
			t.Fatalf("board%s: %d, %+v", at, status, b.Summary)
		}
		return b.Summary
	}
	var list struct {
		At    int64      `json:"at"`
		Items []groupOut `json:"items"`
	}
	var topics struct {
		Items []topicOut `json:"items"`
	}
	r.get("/api/v1/clusters/demo/groups", &list)
	r.get("/api/v1/clusters/demo/topics?internal=true", &topics)
	of := map[string]topicOut{}
	for _, tp := range topics.Items {
		of[tp.Name] = tp
	}
	read, produced := 0.0, 0.0
	for _, g := range list.Items {
		read += orZero(g.ReadBytes)
		for _, name := range g.Topics {
			if tp := of[name]; tp.MeanSize != nil {
				produced += orZero(tp.Rate) * float64(*tp.MeanSize)
			}
		}
	}
	s := board("")
	if read == 0 || s.ReadBytes == nil || math.Abs(*s.ReadBytes-read) > 1 || s.ProducedBytes == nil || math.Abs(*s.ProducedBytes-produced) > 1 {
		t.Errorf("bytes %v read and %v produced, the lists add up to %.0f and %.0f", orZero(s.ReadBytes), orZero(s.ProducedBytes), read, produced)
	}
	if s.ReadBytesPartial || s.ProducedBytesPartial {
		t.Errorf("a floor, when every size is known: %+v", s)
	}
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "profiles", Partitions: 2, RF: 3, RateMsgsPerSec: 10, MsgBytes: 400, Compact: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "with-compacted", Topics: []string{"profiles"}, CommitEvery: 5 * time.Second}); err != nil {
		t.Fatal(err)
	}
	r.run(12)
	if s = board(""); s.ReadBytes == nil || !s.ReadBytesPartial || s.ProducedBytes == nil || !s.ProducedBytesPartial {
		t.Errorf("a compacted topic is read: %v (partial %v), %v (partial %v)", s.ReadBytes, s.ReadBytesPartial, s.ProducedBytes, s.ProducedBytesPartial)
	}
	if s = board(fmt.Sprintf("?at=%d", list.At-30_000)); s.ReadBytes != nil || s.ProducedBytes != nil {
		t.Errorf("at a date: %v and %v, whose sizes are not kept", s.ReadBytes, s.ProducedBytes)
	}
	// Nor 0, for the consumer groups of a topic that nobody reads any more.
	reads := map[string]float64{}
	for _, g := range list.Items {
		for _, name := range g.Topics {
			reads[name] += g.Rate
		}
	}
	names := slices.Sorted(maps.Keys(reads))
	still := slices.IndexFunc(names, func(name string) bool { return reads[name] == 0 })
	if still < 0 {
		t.Fatalf("a topic is read by every consumer group: %v", reads)
	}
	name := "?topic=" + url.QueryEscape(names[still])
	if s = board(name); s.ReadBytes == nil || *s.ReadBytes != 0 {
		t.Errorf("%s, that nobody reads: %v bytes, want 0", name, orZero(s.ReadBytes))
	}
	// The speeds of a date are those of the slices of five minutes that ended before it.
	r.run(80)
	if s = board(fmt.Sprintf("%s&at=%d", name, r.clk.Now().UnixMilli()-60_000)); s.Read == nil || *s.Read != 0 || s.ReadBytes != nil || s.ProducedBytes != nil {
		t.Errorf("%s at a date: %v msg/s read, %v and %v bytes", name, s.Read, orZero(s.ReadBytes), orZero(s.ProducedBytes))
	}
}

// What is measured to be 0 is 0 in bytes; what is not measured, or has no known size, is left out.
func TestTheBoardTellsZeroFromUnknown(t *testing.T) {
	at := func(v float64) *float64 { return &v }
	s := boardSummaryOf([]boardRow{{Name: "stopped", Read: at(0), Produced: at(2), made: sizeSum{messages: 2, bytes: 200}}})
	if s.ReadBytes == nil || *s.ReadBytes != 0 || s.ProducedBytes == nil || *s.ProducedBytes != 200 {
		t.Errorf("nothing is read: %v and %v", s.ReadBytes, s.ProducedBytes)
	}
	s = boardSummaryOf([]boardRow{{Name: "compacted", Read: at(5), reads: sizeSum{messages: 5, short: true}}})
	if s.ReadBytes != nil || s.ReadBytesPartial || s.ProducedBytes != nil {
		t.Errorf("no size, no rate: %v and %v", s.ReadBytes, s.ProducedBytes)
	}
}
