package clusters

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// scriptedProducers answers the producers of the topics it was given, what
// Kafka tells of idempotent and transactional producers, and counts the requests.
type scriptedProducers struct {
	source.Source
	mu     sync.Mutex
	answer map[string]map[int32]source.PartitionProducers
	asks   int
}

func (s *scriptedProducers) Producers(ctx context.Context, topics []string) (map[string]map[int32]source.PartitionProducers, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asks++
	out := map[string]map[int32]source.PartitionProducers{}
	for _, t := range topics {
		if a, ok := s.answer[t]; ok {
			out[t] = a
		}
	}
	return out, nil
}

func (s *scriptedProducers) set(a map[string]map[int32]source.PartitionProducers) {
	s.mu.Lock()
	s.answer = a
	s.mu.Unlock()
}

func (s *scriptedProducers) requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asks
}

type producersOut struct {
	Live       bool `json:"live"`
	Partitions []struct {
		ID            int32  `json:"id"`
		Producers     *int   `json:"producers"`
		OpenTxnOffset *int64 `json:"open_txn_offset"`
	} `json:"partitions"`
}

// The partitions of a topic carry their active producers (absent when the leader did
// not answer) and the start of the oldest open transaction, whatever its age; the page
// goes through the cache of the flow.
func TestAPartitionCarriesItsProducersAndOpenTransaction(t *testing.T) {
	r := newRig(t)
	r.run(4)
	src := &scriptedProducers{Source: r.c.src}
	r.c.src = src
	src.set(map[string]map[int32]source.PartitionProducers{"orders": {
		0: {Active: []int64{4}, OpenTxn: -1}, // idempotent on three partitions: one each
		1: {Active: []int64{4}, OpenTxn: -1},
		2: {Active: []int64{4}, OpenTxn: -1},
		3: {OpenTxn: 10}, // a transaction open for 20 minutes: no active producer left, the offset stays
		4: {Unknown: true, OpenTxn: -1},
		5: {OpenTxn: 0}, // a transaction that began at offset 0 is open
	}})
	var page producersOut
	if status := r.get("/api/v1/clusters/demo/topics/orders", &page); status != 200 || len(page.Partitions) != 6 {
		t.Fatalf("topic: %d, %d partitions", status, len(page.Partitions))
	}
	for _, p := range page.Partitions {
		switch {
		case p.ID <= 2:
			if p.Producers == nil || *p.Producers != 1 || p.OpenTxnOffset != nil {
				t.Errorf("partition %d: %v %v", p.ID, p.Producers, p.OpenTxnOffset)
			}
		case p.ID == 3:
			if p.Producers == nil || *p.Producers != 0 || p.OpenTxnOffset == nil || *p.OpenTxnOffset != 10 {
				t.Errorf("partition 3: %v %v", p.Producers, p.OpenTxnOffset)
			}
		case p.ID == 4:
			if p.Producers != nil || p.OpenTxnOffset != nil {
				t.Errorf("an unknown partition shows nothing: %v %v", p.Producers, p.OpenTxnOffset)
			}
		case p.ID == 5:
			if p.OpenTxnOffset == nil || *p.OpenTxnOffset != 0 {
				t.Errorf("partition 5: %v", p.OpenTxnOffset)
			}
		}
	}
	// Within the minute, the page asks no more, and the flow shares the cache.
	r.get("/api/v1/clusters/demo/topics/orders", &page)
	if n := src.requests(); n != 1 {
		t.Errorf("%d requests for two pages within a minute", n)
	}
	// At a date nothing is asked and nothing shown.
	var past producersOut
	r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders?at=%d", t0.UnixMilli()), &past)
	for _, p := range past.Partitions {
		if p.Producers != nil || p.OpenTxnOffset != nil {
			t.Errorf("partition %d at a date: %v %v", p.ID, p.Producers, p.OpenTxnOffset)
		}
	}
}

// The count of the flow is the distinct producers of the topic over its partitions, as
// before the partitions were told apart; a topic with a partition unknown stays uncounted.
func TestTheFlowCountStaysTheDistinctProducersOfTheTopic(t *testing.T) {
	r := newRig(t)
	r.run(4)
	src := &scriptedProducers{Source: r.c.src}
	r.c.src = src
	answer := func(fifth source.PartitionProducers) map[string]map[int32]source.PartitionProducers {
		return map[string]map[int32]source.PartitionProducers{"orders": {
			0: {Active: []int64{4, 9}, OpenTxn: -1},
			1: {Active: []int64{4}, OpenTxn: -1},
			2: {Active: []int64{4}, OpenTxn: 7},
			3: {OpenTxn: -1},
			4: fifth,
			5: {OpenTxn: -1},
		}}
	}
	src.set(answer(source.PartitionProducers{Unknown: true, OpenTxn: -1}))
	flow := func() diag.FlowNode {
		t.Helper()
		var f diag.Flow // a fresh one: an absent field leaves the last value
		if status := r.get("/api/v1/clusters/demo/flow?topic=orders", &f); status != 200 || len(f.Producers) != 1 {
			t.Fatalf("flow: %d, %d producer nodes", status, len(f.Producers))
		}
		return f.Producers[0]
	}
	if n := flow(); !n.Uncounted {
		t.Errorf("a partition unknown: %+v", n)
	}
	r.clk.Advance(time.Minute)
	src.set(answer(source.PartitionProducers{OpenTxn: -1}))
	if n := flow(); n.Uncounted || n.Count != 2 {
		t.Errorf("two distinct producers over six partitions: %+v", n)
	}
}
