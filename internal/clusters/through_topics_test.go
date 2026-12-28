package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

func TestThroughTopics(t *testing.T) {
	// A partition without a mean takes that of the others; nothing written, all weigh the same.
	topic := &source.Topic{Name: "a", Partitions: []source.Partition{{ID: 0}, {ID: 1}, {ID: 2}}}
	if got := partitionWeights(topic, map[string]float64{"a/0": 1, "a/1": 3}); !slices.Equal(got, []float64{1, 3, 2}) {
		t.Errorf("weights %v", got)
	}
	if got := partitionWeights(topic, map[string]float64{"a/0": 0}); !slices.Equal(got, []float64{1, 1, 1}) {
		t.Errorf("no weight %v", got)
	}

	r := newRig(t)
	r.run(160)
	out := r.through("scope=broker&name=1&cols=8&rows=2")
	tp := out.Topics
	if tp == nil || len(tp.Rows) == 0 || len(tp.Rows) > 2 || tp.Others == nil || tp.Families != 0 || tp.Leaders != "" || tp.Total != len(tp.Rows)+tp.Others.N || tp.Unsized == 0 {
		t.Fatalf("topics: %+v", tp)
	}
	first := tp.Rows[0]
	if first.Kind != "topic" || first.Led == 0 || first.Led > first.Partitions || first.Share == nil || *first.Share < *tp.Rows[len(tp.Rows)-1].Share || first.Written[7] == nil || *first.Written[7] <= 0 {
		t.Errorf("first line: %+v", first)
	}
	if !tp.Others.Partial || tp.Others.Written[7] == nil {
		t.Errorf("others: %+v", tp.Others)
	}
	// The topics add up to about what the broker takes in.
	sum := *tp.Others.Written[7]
	for _, row := range tp.Rows {
		sum += *row.Written[7]
	}
	if flow := *out.Flow.Written[7]; sum < flow/2 || sum > flow*2 {
		t.Errorf("topics %v, flow %v", sum, flow)
	}
	if found := r.through("scope=broker&name=1&q=" + first.Key).Topics; len(found.Rows) != 1 || found.Rows[0].Key != first.Key || found.Total != tp.Total {
		t.Errorf("search: %+v", found)
	}
	rack := r.c.coll.Latest().Topology.Broker(1).Rack
	if b := r.through("scope=rack&name=" + rack).Brokers[0]; b.Top == nil || b.Top.Share <= 0 || b.Top.Share > 1 {
		t.Errorf("top of broker 1: %+v", b.Top)
	}

	// Past timeCrowd topics a line is a family, and a family opens on its topics.
	led := []*ledTopic{}
	v := 10.0
	for i := range timeCrowd + 1 {
		family := []string{"x", "y"}[i%2]
		led = append(led, &ledTopic{name: family + "." + string(rune('a'+i)), family: family, size: 1, written: []*float64{&v}, now: v})
	}
	crowd := topicRows(led, "", "", 5, 1, 0, 3600_000)
	if crowd.Families != 2 || len(crowd.Rows) != 2 || crowd.Rows[0].Kind != "family" || crowd.Rows[0].Topics != 13 || crowd.Total != 25 {
		t.Errorf("families: %+v", crowd)
	}
	if one := topicRows(led, "y", "", 5, 1, 0, 3600_000); len(one.Rows) != 5 || one.Rows[0].Kind != "topic" || one.Others.N != 7 || one.Families != 0 {
		t.Errorf("one family: %+v", one)
	}
}
