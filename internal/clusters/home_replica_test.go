package clusters

import (
	"fmt"
	"testing"
	"time"
)

// The replicas of the page of a broker carry the rate of their partition, live only, as the page of a topic has it.
func TestBrokerReplicasCarryTheRateOfTheirPartition(t *testing.T) {
	r := newRig(t)
	r.run(13) // at least two readings of the offsets
	type replicas struct {
		Live  bool `json:"live"`
		Items []struct {
			Topic     string   `json:"topic"`
			Partition int32    `json:"partition"`
			Rate      *float64 `json:"rate"`
		} `json:"items"`
	}
	var live replicas
	if status := r.get("/api/v1/clusters/demo/brokers/1", &live); status != 200 || !live.Live || len(live.Items) == 0 {
		t.Fatalf("broker 1: %d %+v", status, live)
	}
	moving := 0
	for _, it := range live.Items {
		if it.Rate != nil && *it.Rate < 0 {
			t.Errorf("%s/%d: a negative rate %v", it.Topic, it.Partition, *it.Rate)
		}
		if it.Rate != nil && *it.Rate > 0 {
			moving++
		}
	}
	if moving == 0 {
		t.Errorf("no replica of the broker has a rate: %+v", live.Items)
	}
	// The rate is the one of the partition, whichever copy asks: the page of the topic says the same.
	var topic struct {
		Partitions []struct {
			ID   int32    `json:"id"`
			Rate *float64 `json:"rate"`
		} `json:"partitions"`
	}
	compared := 0
	for _, it := range live.Items {
		if it.Rate == nil {
			continue
		}
		if status := r.get("/api/v1/clusters/demo/topics/"+it.Topic, &topic); status != 200 {
			t.Fatalf("topic %s: %d", it.Topic, status)
		}
		for _, p := range topic.Partitions {
			if p.ID == it.Partition {
				compared++
			}
			if p.ID == it.Partition && (p.Rate == nil || *p.Rate != *it.Rate) {
				t.Errorf("%s/%d: broker page says %v, topic page %v", it.Topic, it.Partition, *it.Rate, p.Rate)
			}
		}
		break
	}
	if compared == 0 {
		t.Error("the partition of a replica was not found on the page of its topic")
	}
	// A date in the past has no rate to say.
	at := r.clk.Now().Add(-15 * time.Second).UnixMilli()
	var past replicas
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1?at=%d", at), &past); status != 200 || past.Live || len(past.Items) == 0 {
		t.Fatalf("broker 1 at a past date: %d %+v", status, past)
	}
	for _, it := range past.Items {
		if it.Rate != nil {
			t.Errorf("%s/%d: a rate at a past date: %v", it.Topic, it.Partition, *it.Rate)
		}
	}
}
