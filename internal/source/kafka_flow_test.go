package source

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// On a fake broker: DescribeProducers counts a producer, beside topics refused,
// and a member's rack is read from the group, for both protocols. The fake
// broker only tells the producers inside a transaction, where Kafka tells every
// idempotent one.
func TestProducersAndRacksOnAFakeBroker(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(3, "orders", "audit", "hidden"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	byPart, err := k.Producers(ctx, []string{"orders"})
	none := ProducerIDs(byPart)
	if err != nil || len(none["orders"]) != 0 {
		t.Fatalf("before any write: %v %v", none, err)
	}
	if _, ok := none["orders"]; !ok {
		t.Errorf("a topic that answered is in the answer: %v", none)
	}
	p, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.TransactionalID("koncierge-flow"), kgo.DefaultProduceTopic("orders"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.BeginTransaction(); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if err := p.ProduceSync(ctx, &kgo.Record{Value: []byte("x")}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	byPart, err = k.Producers(ctx, []string{"orders", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	got := ProducerIDs(byPart)
	if len(got["orders"]) != 1 {
		t.Errorf("one producer on orders: %v", got)
	}
	if _, ok := got["nope"]; ok {
		t.Errorf("an unknown topic is not counted: %v", got)
	}

	// A topic refused, by the metadata or by the leader of a partition, stays out;
	// the others are counted.
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.Metadata}, Topic: "hidden", Err: kerr.TopicAuthorizationFailed, Count: -1})
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.DescribeProducers}, Topic: "audit", Err: kerr.TopicAuthorizationFailed, Count: -1})
	byPart, err = k.Producers(ctx, []string{"audit", "hidden", "orders"})
	if err != nil {
		t.Fatalf("one refused topic fails the others: %v", err)
	}
	got = ProducerIDs(byPart)
	if _, ok := got["audit"]; ok || len(got["orders"]) != 1 {
		t.Errorf("beside refused topics: %v", got)
	}
	if _, ok := got["hidden"]; ok {
		t.Errorf("a refused topic is not counted: %v", got)
	}

	classic, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.ConsumerGroup("racked"), kgo.ConsumeTopics("orders"), kgo.Rack("dc-b"))
	if err != nil {
		t.Fatal(err)
	}
	defer classic.Close()
	next, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.ConsumerGroup("racked-848"), kgo.ConsumeTopics("orders"), kgo.Rack("dc-c"),
		kgo.ServerSideBalancer(), kgo.Balancers(kgo.RangeBalancer()))
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	racks := map[string]string{}
	for i := 0; i < 50 && (racks["racked"] == "" || racks["racked-848"] == ""); i++ {
		for _, c := range []*kgo.Client{classic, next} {
			poll, stop := context.WithTimeout(ctx, 100*time.Millisecond)
			c.PollFetches(poll)
			stop()
		}
		topo, err := k.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range topo.Groups {
			for _, m := range g.Members {
				racks[g.Name] = m.Rack
			}
		}
	}
	if racks["racked"] != "dc-b" || racks["racked-848"] != "dc-c" {
		t.Errorf("racks: %v", racks)
	}
}

// On a fake broker: a partition whose leader answers with an error is the only one unknown,
// and the start of an open transaction is given by partition.
func TestProducersByPartitionOnAFakeBroker(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "orders"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	p, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.TransactionalID("koncierge-parts"), kgo.DefaultProduceTopic("orders"), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.BeginTransaction(); err != nil {
		t.Fatal(err)
	}
	for part := range int32(3) {
		if err := p.ProduceSync(ctx, &kgo.Record{Value: []byte("x"), Partition: part}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.DescribeProducers}, Topic: "orders", Partitions: []int32{1}, Err: kerr.LeaderNotAvailable, Count: -1})
	got, err := k.Producers(ctx, []string{"orders"})
	if err != nil {
		t.Fatal(err)
	}
	parts := got["orders"]
	if len(parts) != 3 || !parts[1].Unknown {
		t.Fatalf("the partition in error is unknown: %+v", parts)
	}
	for _, id := range []int32{0, 2} {
		if parts[id].Unknown || len(parts[id].Active) != 1 || parts[id].OpenTxn != 0 {
			t.Errorf("partition %d: %+v", id, parts[id])
		}
	}
	if _, counted := ProducerIDs(got)["orders"]; counted {
		t.Errorf("a topic with a partition unknown is not counted by the flow")
	}
}
