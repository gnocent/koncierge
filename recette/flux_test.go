//go:build bench

package recette

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/diag"
)

type flowOut struct {
	Live bool `json:"live"`
	diag.Flow
}

// oracleProducers lists the producers of a topic that wrote within the last
// 15 minutes, as kafka-transactions.sh describe-producers reads them from the
// leaders, partition by partition.
func oracleProducers(t *testing.T, topic string, partitions int) map[int64]bool {
	t.Helper()
	since := time.Now().Add(-15 * time.Minute).UnixMilli()
	out := map[int64]bool{}
	for p := 0; p < partitions; p++ {
		text := mustTool(t, "kafka-transactions.sh", "describe-producers", "--topic", topic, "--partition", strconv.Itoa(p))
		for _, line := range strings.Split(text, "\n") {
			f := strings.Fields(line)
			if len(f) < 5 {
				continue
			}
			id, err := strconv.ParseInt(f[0], 10, 64)
			last, err2 := strconv.ParseInt(f[4], 10, 64)
			if err != nil || err2 != nil {
				continue
			}
			if last >= since {
				out[id] = true
			}
		}
	}
	return out
}

// TestRealFlow is the flow of criterion 4 of the v4 on the bench: an
// idempotent producer writing to orders is counted as kafka-transactions.sh
// describe-producers sees it; a consumer that declares its rack shows it in
// its group and in the physical view, where its read copy is deduced.
func TestRealFlow(t *testing.T) {
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc"))
	c := s.client()
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/flow?topic=orders", nil) == 200
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	seeds := strings.Split(bootstrap, ",")

	// An idempotent producer: franz-go's default, as the Java client's since Kafka 3.0.
	p, err := kgo.NewClient(kgo.SeedBrokers(seeds...), kgo.DefaultProduceTopic("orders"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	for i := range 30 {
		if err := p.ProduceSync(ctx, &kgo.Record{Key: []byte(strconv.Itoa(i)), Value: []byte("recette-flux")}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	var f flowOut
	var want map[int64]bool
	// Koncierge asks the leaders again after a minute at most, and then a cycle of reading goes by; each turn of the wait also
	// asks the oracle, one describe-producers per partition. The wait is 150 s (it was 90 s and ran out once), and what it ran out
	// on is told.
	var status, turns int
	var oracle int
	deadline := time.Now().Add(150 * time.Second)
	for {
		turns++
		status = c.get("/api/v1/clusters/banc/flow?topic=orders", &f)
		if status == 200 && len(f.Producers) == 1 && len(f.Topics) == 1 {
			want = oracleProducers(t, "orders", f.Topics[0].Partitions)
			oracle = len(want)
			if !f.Producers[0].Uncounted && f.Producers[0].Count == oracle {
				break
			}
		}
		if !time.Now().Before(deadline) {
			seen := fmt.Sprintf("HTTP %d, %d producer rows, %d topics", status, len(f.Producers), len(f.Topics))
			if len(f.Producers) == 1 {
				seen += fmt.Sprintf(", count %d (uncounted: %v), the oracle counts %d", f.Producers[0].Count, f.Producers[0].Uncounted, oracle)
			}
			t.Fatalf("after 150 s (%d turns) the producers of orders are not what the oracle counts; last seen: %s", turns, seen)
		}
		time.Sleep(500 * time.Millisecond)
	}
	if len(want) == 0 {
		t.Errorf("the oracle saw no producer on orders")
	}
	t.Logf("producers of orders: %d, oracle %d", f.Producers[0].Count, len(want))

	// A consumer that declares its rack.
	group := fmt.Sprintf("recette-flux-%d", time.Now().UnixMilli())
	t.Cleanup(func() { tool(t, "kafka-consumer-groups.sh", "--delete", "--group", group) })
	cons, err := kgo.NewClient(kgo.SeedBrokers(seeds...), kgo.ConsumerGroup(group), kgo.ConsumeTopics("orders"), kgo.Rack("dc-b"))
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for ctx.Err() == nil {
			cons.PollFetches(ctx)
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
		cons.Close()
	})
	var detail struct {
		Group struct {
			Members []struct {
				Rack string `json:"rack"`
			} `json:"members"`
		} `json:"group"`
	}
	waitFor(t, "the rack of the member", 60*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/groups/"+group, &detail) == 200 && len(detail.Group.Members) == 1 && detail.Group.Members[0].Rack == "dc-b"
	})
	var phys flowOut
	waitFor(t, "the member in the physical view", 30*time.Second, func() bool {
		// The members have their own column since v28 lot 3, on members=1; groups stays the groups.
		if c.get("/api/v1/clusters/banc/flow?group="+group+"&view=physical&members=1", &phys) != 200 {
			return false
		}
		for _, n := range phys.Members {
			if n.Kind == diag.NodeMember && n.Rack == "dc-b" && n.Copies != nil && n.Copies.Leader+n.Copies.Rack+n.Copies.RackAny == n.Partitions && n.Partitions > 0 {
				return true
			}
		}
		return false
	})
	t.Logf("rack aware: %v, copies %+v", phys.RackAware, phys.Copies)
	if !phys.RackAware && phys.Copies.Rack+phys.Copies.RackAny != 0 {
		t.Errorf("without the selector, every read is from the leader: %+v", phys.Copies)
	}
}
