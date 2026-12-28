package diag

import (
	"fmt"
	"math"
	"testing"

	"koncierge/internal/source"
)

// flowOf builds a cluster of brokers 1, 2, 3 (racks a, b, c) and reads broker 1, every partition written at 10 msg/s of
// 100 bytes unless rate says otherwise (-1: not measured).
func flowOf(topics []source.Topic, rate func(string, int32) float64, mean func(string) (int64, bool)) BrokerFlow {
	t := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}, Topics: topics}
	if rate == nil {
		rate = func(string, int32) float64 { return 10 }
	}
	if mean == nil {
		mean = func(string) (int64, bool) { return 100, true }
	}
	return BuildBrokerFlow(BrokerFlowInput{
		Topology: t, Broker: 1,
		In: func(topic string, p int32) (float64, bool) { v := rate(topic, p); return v, v >= 0 }, Mean: mean,
		Size:   func(topic string, p int32) (int64, bool, bool) { return 1000, topic != "unsized", false },
		Rack:   map[int32]string{1: "a", 2: "b", 3: "c"},
		Racks:  []string{"a", "b", "c"},
		Family: func(topic string) string { return topic[:1] },
	})
}

func topicOf(name string, leader int32, replicas []int32, n int) source.Topic {
	tp := source.Topic{Name: name}
	for i := range n {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(i), Leader: leader, Replicas: replicas, ISR: replicas})
	}
	return tp
}

func sumOf(v ...*float64) float64 {
	var s float64
	for _, x := range v {
		if x != nil {
			s += *x
		}
	}
	return s
}

func TestBrokerFlowRowsAndRacks(t *testing.T) {
	f := flowOf([]source.Topic{
		topicOf("big", 1, []int32{1, 2, 3}, 2),
		topicOf("copy", 2, []int32{2, 1}, 1),
		topicOf("elsewhere", 2, []int32{2, 3}, 1),
	}, nil, nil)
	if f.By != "topic" || len(f.Rows) != 2 || f.Others != nil {
		t.Fatalf("rows: %+v", f)
	}
	big, cp := f.Rows[0], f.Rows[1]
	if big.Name != "big" || big.Leads != 2 || big.Copies != 0 || big.Of != 2 || *big.Size != 2000 || *big.Messages != 20 || *big.Bytes != 2000 ||
		*big.Share != 100 || *big.CopiedOut != 4000 || *big.CopiedIn != 0 || big.Partial || len(big.Parts) != 2 {
		t.Fatalf("big: %+v", big)
	}
	if cp.Leads != 0 || cp.Copies != 1 || *cp.Messages != 0 || *cp.CopiedIn != 1000 || math.Abs(*cp.DiskShare-100.0/3) > 0.01 {
		t.Fatalf("copy: %+v", cp)
	}
	if *f.Messages != 20 || f.MessagesPartial || f.SharesPartial {
		t.Fatalf("root: %+v", f)
	}
	var in, out []*float64
	for _, r := range f.CopiedIn {
		in = append(in, r.Bytes)
	}
	for _, r := range f.CopiedOut {
		out = append(out, r.Bytes)
	}
	if sumOf(in...) != sumOf(big.CopiedIn, cp.CopiedIn) || sumOf(out...) != sumOf(big.CopiedOut, cp.CopiedOut) {
		t.Fatalf("racks and rows disagree: %+v %+v", f.CopiedIn, f.CopiedOut)
	}
	if len(f.CopiedIn) != 1 || f.CopiedIn[0].Rack != "b" || *f.CopiedIn[0].First != 0 || len(f.CopiedOut) != 2 || *f.CopiedOut[0].First != 2000 {
		t.Fatalf("racks: %+v %+v", f.CopiedIn, f.CopiedOut)
	}
}

func TestBrokerFlowNotMeasured(t *testing.T) {
	f := flowOf([]source.Topic{topicOf("some", 1, []int32{1, 2}, 2), topicOf("none", 1, []int32{1, 2}, 1)},
		func(topic string, p int32) float64 {
			if topic == "none" || p == 1 {
				return -1
			}
			return 10
		}, nil)
	some, none := f.Rows[0], f.Rows[1]
	if *some.Messages != 10 || *some.Bytes != 1000 || !some.Partial || some.Share != nil {
		t.Fatalf("some: %+v", some)
	}
	if none.Messages != nil || none.Bytes != nil || none.CopiedOut != nil || none.Share != nil || none.Parts[0].Messages != nil {
		t.Fatalf("nothing measured: %+v", none)
	}
	if *f.Messages != 10 || !f.MessagesPartial || !f.SharesPartial || !f.CopiedOut[0].Partial {
		t.Fatalf("root: %+v", f)
	}
}

func TestBrokerFlowUnknownSizes(t *testing.T) {
	f := flowOf([]source.Topic{topicOf("compact", 1, []int32{1, 2}, 2), topicOf("unsized", 1, []int32{1, 2}, 1)},
		func(_ string, p int32) float64 { return float64(p) * 0.5 },
		func(topic string) (int64, bool) { return 100, topic != "compact" })
	var compact, unsized BrokerFlowRow
	for _, r := range f.Rows {
		if r.Name == "compact" {
			compact = r
		} else {
			unsized = r
		}
	}
	// A size of message unknown leaves the messages, never a count of bytes at 0.
	if compact.Bytes != nil || *compact.Messages != 0.5 || compact.Share != nil || !f.SharesPartial {
		t.Fatalf("compacted: %+v", compact)
	}
	if unsized.Size != nil || unsized.DiskShare != nil || compact.DiskShare != nil {
		t.Fatalf("sizes not read: %+v %+v", unsized, compact)
	}
}

func TestBrokerFlowOfflineCopy(t *testing.T) {
	tp := topicOf("a", 1, []int32{1, 2, 3}, 1)
	tp.Partitions[0].Offline = []int32{3}
	other := topicOf("b", 2, []int32{2, 1}, 1)
	other.Partitions[0].Offline = []int32{1}
	f := flowOf([]source.Topic{tp, other}, nil, nil)
	if *f.Rows[0].CopiedOut != 1000 || len(f.CopiedOut) != 1 || f.CopiedOut[0].Rack != "b" {
		t.Fatalf("out: %+v", f.CopiedOut)
	}
	if f.Rows[1].Copies != 1 || *f.Rows[1].CopiedIn != 0 || len(f.CopiedIn) != 0 {
		t.Fatalf("in: %+v %+v", f.Rows[1], f.CopiedIn)
	}
}

func TestBrokerFlowHot(t *testing.T) {
	rate := func(_ string, p int32) float64 { return []float64{5, 40, 6}[p] }
	f := flowOf([]source.Topic{topicOf("a", 1, []int32{1}, 3)}, rate, nil)
	if h := f.Rows[0].Hot; h == nil || h.Partition != 1 || h.Messages != 40 || math.Abs(h.Share-4000.0/51) > 0.01 {
		t.Fatalf("hot: %+v", h)
	}
	if ids := f.Rows[0].Parts; ids[0].ID != 1 || ids[1].ID != 2 || ids[2].ID != 0 {
		t.Fatalf("parts by rate: %+v", ids)
	}
	if h := flowOf([]source.Topic{topicOf("a", 1, []int32{1}, 2)}, rate, nil).Rows[0].Hot; h != nil {
		t.Fatalf("two partitions led: %+v", h)
	}
}

func TestBrokerFlowSortAndOthers(t *testing.T) {
	var topics []source.Topic
	for i := range 12 {
		topics = append(topics, topicOf(fmt.Sprintf("t%02d", i), 1, []int32{1}, 1))
	}
	f := flowOf(topics, func(topic string, _ int32) float64 {
		var i int
		fmt.Sscanf(topic, "t%d", &i)
		return float64(i)
	}, nil)
	if len(f.Rows) != 9 || f.Rows[0].Name != "t11" || f.Others == nil || f.Others.Count != 3 || f.Others.Leads != 3 || *f.Others.Messages != 3 || *f.Others.Size != 3000 {
		t.Fatalf("others: %+v %+v", f.Rows, f.Others)
	}
	if len(flowOf(topics[:10], nil, nil).Rows) != 10 {
		t.Fatal("ten topics stand one by one")
	}
	// Without any rate the biggest come first; many partitions are counted, not listed.
	f = flowOf([]source.Topic{topicOf("a", 1, []int32{1}, 1), topicOf("b", 1, []int32{1}, 61)}, func(string, int32) float64 { return -1 }, nil)
	if f.Rows[0].Name != "b" || f.Rows[0].Parts != nil || len(f.Rows[1].Parts) != 1 {
		t.Fatalf("by size: %+v", f.Rows)
	}
}

func TestBrokerFlowFamilies(t *testing.T) {
	var topics []source.Topic
	for i := range 41 {
		topics = append(topics, topicOf(fmt.Sprintf("%c-%02d", 'a'+i%10, i), 1, []int32{1, 2}, 1))
	}
	f := flowOf(topics, nil, nil)
	if f.By != "family" || len(f.Rows) != 8 || f.Others == nil || f.Others.Count != 2 {
		t.Fatalf("families: %s %d %+v", f.By, len(f.Rows), f.Others)
	}
	if r := f.Rows[0]; r.Name != "a" || r.Topics != 5 || r.Leads != 5 || r.Of != 0 || r.Parts != nil || r.Hot != nil {
		t.Fatalf("family: %+v", r)
	}
	if got := flowOf(topics[:40], nil, nil); got.By != "topic" {
		t.Fatalf("40 topics: %s", got.By)
	}
}

func TestBrokerFlowDisks(t *testing.T) {
	topo := &source.Topology{LogDirs: []source.LogDir{
		{Broker: 1, Dir: "/b", Total: 100, Usable: 4}, {Broker: 1, Dir: "/a", Total: 100, Usable: 20},
		{Broker: 1, Dir: "/c", Total: -1, Usable: -1, Offline: true}, {Broker: 1, Dir: "/d", Total: 100, Usable: 90},
		{Broker: 1, Dir: "/e", Total: 100, Usable: 90}, {Broker: 2, Dir: "/a", Total: 100, Usable: 1},
	}}
	got := BrokerFlowDisks(topo, 1, 80)
	if len(got) != 5 || got[0].Dir != "/a" || got[0].Level != LevelWarn || *got[0].Used != 80 || got[1].Level != LevelBad ||
		!got[2].Offline || got[2].Used != nil || got[2].Total != nil || got[3].Level != "" || !got[3].SameDisk || got[0].SameDisk {
		t.Fatalf("disks: %+v", got)
	}
	if l := BrokerFlowLimits(0); l != (DiskLimits{Warn: 85, Bad: 95}) {
		t.Fatalf("limits: %+v", l)
	}
}

func TestBrokerFlowGroupsOrderCutAndFrom(t *testing.T) {
	var topics []source.Topic
	for i := range 11 {
		topics = append(topics, topicOf(fmt.Sprintf("t%02d", i), 1, []int32{1}, 1))
	}
	ref := func(topic string) []source.PartitionRef { return []source.PartitionRef{{Topic: topic}} }
	in := BrokerFlowInput{
		Topology: &source.Topology{Brokers: []source.Broker{{ID: 1}}, Topics: topics}, Broker: 1,
		In: func(topic string, _ int32) (float64, bool) {
			var i int
			fmt.Sscanf(topic, "t%d", &i)
			return float64(i), true
		},
		Mean: func(string) (int64, bool) { return 100, true }, Size: func(string, int32) (int64, bool, bool) { return 1, true, false },
		Family:  func(string) string { return "t" },
		Consume: func(group, _ string, _ int32) (float64, bool) { return float64(len(group)), group != "mute" },
		Readers: []BrokerFlowReader{
			{Group: "mute", Partitions: ref("t01")},
			{Group: "young", Late: true, Behind: &Behind{Est: 10}, Partitions: ref("t01")},
			{Group: "old", Late: true, Behind: &Behind{Est: 90}, Partitions: ref("t01")},
			{Group: "halted", Verdict: VerdictStopped, Partitions: ref("t01")},
			{Group: "both", Partitions: []source.PartitionRef{{Topic: "t10"}, {Topic: "t00"}, {Topic: "t01"}}},
		},
	}
	for i := range 21 {
		in.Readers = append(in.Readers, BrokerFlowReader{Group: fmt.Sprintf("g%02d", i), Late: i == 0, Partitions: ref("t02")})
	}
	f := BuildBrokerFlow(in)
	if f.GroupsTotal != 26 || f.GroupsLate != 3 || len(f.Groups) != 24 || f.Groups[0].Name != "halted" || f.Groups[1].Name != "old" || f.Groups[2].Name != "young" {
		t.Fatalf("order: %d %d %+v", f.GroupsTotal, f.GroupsLate, f.Groups[:3])
	}
	if o := f.GroupsOthers; o == nil || o.Count != 2 || o.Bytes == nil || !o.Partial {
		t.Fatalf("others: %+v", f.GroupsOthers)
	}
	var both BrokerFlowGroup
	for _, g := range f.Groups {
		if g.Name == "both" {
			both = g
		}
	}
	// t10 is a row; t00 and t01 are folded into the others.
	if *both.Messages != 12 || *both.Bytes != 1200 || len(both.From) != 2 || both.From[0].Row != "t10" || both.From[0].Bytes != 400 || both.From[1].Row != "" || both.From[1].Bytes != 800 {
		t.Fatalf("from: %+v", both)
	}
	in.ReadUnknown = "rack_aware"
	f = BuildBrokerFlow(in)
	if f.ReadUnknown != "rack_aware" || f.Groups[0].Messages != nil || f.Groups[0].Bytes != nil || f.Groups[0].From != nil || f.GroupsTotal != 26 {
		t.Fatalf("read unknown: %+v", f.Groups[0])
	}
}

// With a null median and a positive sum, the 30 % alone decides.
func TestBrokerFlowHotAmongSilentPartitions(t *testing.T) {
	rate := func(_ string, p int32) float64 { return []float64{100, 0, 0}[p] }
	f := flowOf([]source.Topic{topicOf("a", 1, []int32{1}, 3)}, rate, nil)
	if h := f.Rows[0].Hot; h == nil || h.Partition != 0 || h.Share != 100 {
		t.Fatalf("hot: %+v", h)
	}
	if h := flowOf([]source.Topic{topicOf("a", 1, []int32{1}, 3)}, func(string, int32) float64 { return 0 }, nil).Rows[0].Hot; h != nil {
		t.Fatalf("nothing written: %+v", h)
	}
}
