package source

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/kafkaclient"
)

// lateBroker makes a broker answer the metadata as a broker that is late would: it lists only the topics of keep
// (name: partitions) and answers UNKNOWN_TOPIC_OR_PARTITION for any other asked by name, while the others answer for
// the cluster as it is. kfake has one state for all its brokers and no way to make one of them diverge, so the
// answer of that broker is written by hand, in a control function that tells which broker received the request
// (CurrentNode); the requests to the other brokers are not touched. It counts the requests that it took.
func lateBroker(fc *kfake.Cluster, node int32, keep map[string]int, took *atomic.Int64, clusterID ...string) {
	var brokers []kmsg.MetadataResponseBroker
	for i, addr := range fc.ListenAddrs() {
		host, port, _ := net.SplitHostPort(addr)
		p, _ := strconv.Atoi(port)
		b := kmsg.NewMetadataResponseBroker()
		b.NodeID, b.Host, b.Port = int32(i), host, int32(p)
		brokers = append(brokers, b)
	}
	fc.ControlKey(int16(kmsg.Metadata), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		req := kreq.(*kmsg.MetadataRequest)
		// Only the readings of Koncierge: the client's own refreshes ask for no topic at all.
		if fc.CurrentNode() != node || (req.Topics != nil && len(req.Topics) == 0) {
			return nil, nil, false
		}
		took.Add(1)
		resp := req.ResponseKind().(*kmsg.MetadataResponse)
		resp.Brokers = brokers
		if len(clusterID) > 0 {
			resp.ClusterID = &clusterID[0]
		}
		add := func(name string, partitions int) {
			t := kmsg.NewMetadataResponseTopic()
			t.Topic = kmsg.StringPtr(name)
			if info := fc.TopicInfo(name); info != nil {
				t.TopicID = info.TopicID
			}
			for p := range partitions {
				mp := kmsg.NewMetadataResponseTopicPartition()
				mp.Partition = int32(p)
				// what this broker alone says: a copy of it is told from that of another
				mp.Leader, mp.LeaderEpoch = node, 100+node
				mp.Replicas, mp.ISR = []int32{node, (node + 1) % int32(len(brokers))}, []int32{node}
				t.Partitions = append(t.Partitions, mp)
			}
			resp.Topics = append(resp.Topics, t)
		}
		if req.Topics == nil { // every topic: the table
			for name, n := range keep {
				add(name, n)
			}
			return resp, nil, true
		}
		for _, rt := range req.Topics {
			if rt.Topic == nil {
				continue
			}
			if n, ok := keep[*rt.Topic]; ok {
				add(*rt.Topic, n)
				continue
			}
			t := kmsg.NewMetadataResponseTopic()
			t.Topic = rt.Topic
			t.ErrorCode = 3 // UNKNOWN_TOPIC_OR_PARTITION
			resp.Topics = append(resp.Topics, t)
		}
		return resp, nil, true
	})
}

// The first reading says which broker answered it, and the second opinion goes to others than that one, in a cycle
// as out of one: the broker that is late and the one that knows give two different answers for one topic
// and for the total of the partitions, and the first broker is not asked again.
func TestSecondOpinionOfOtherBrokersDiffers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		ctx  func() context.Context
	}{
		{"in a cycle", func() context.Context { return kafkaclient.Cycle(context.Background()) }},
		{"out of a cycle", context.Background},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(3), kfake.SeedTopics(4, "orders"), kfake.SeedTopics(2, "billing"))
			ctx := tc.ctx()
			if _, err := k.Topology(ctx); err != nil { // the first reading of a client is served by a seed
				t.Fatal(err)
			}
			topo, err := k.Topology(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if topo.ReadBy == nil {
				t.Fatal("the reading does not say which broker answered it")
			}
			first := *topo.ReadBy
			others := k.cl.OtherBrokers(ctx, topo.ReadBy, 2)
			if len(others) != 2 {
				t.Fatalf("others than %d: %v", first, others)
			}
			late, knows := others[0], others[1]
			var lateAsked, firstAsked atomic.Int64
			lateBroker(fc, late, map[string]int{"billing": 2}, &lateAsked)
			lateBroker(fc, first, nil, &firstAsked) // counts: it must not be asked

			got, err := k.TopicsOpinions(ctx, topo, []string{"orders", "billing"}, 2, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 || got[0].Broker != late || got[1].Broker != knows {
				t.Fatalf("opinions %+v, want those of brokers %d then %d", got, late, knows)
			}
			if v := got[0].Topics["orders"]; v.Known || v.Partitions != 0 || v.Err != nil {
				t.Errorf("the late broker %d says %+v of orders", late, v)
			}
			if v := got[1].Topics["orders"]; !v.Known || v.Partitions != 4 || v.ID == "" {
				t.Errorf("the broker %d says %+v of orders", knows, v)
			}
			if v := got[0].Topics["billing"]; !v.Known || v.Partitions != 2 {
				t.Errorf("the late broker %d says %+v of billing", late, v)
			}

			// The total is asked of both others, though the broker of the reading is known: the greater stands.
			n, from, ok, err := k.TotalOpinion(ctx, topo)
			if err != nil || !ok || from != knows || n != 6 {
				t.Errorf("total of the two others: %d partitions from %d (ok %v, err %v), want 6 from %d", n, from, ok, err, knows)
			}
			if firstAsked.Load() != 0 {
				t.Errorf("the broker of the first reading was asked %d times", firstAsked.Load())
			}
			if lateAsked.Load() != 2 { // one by name, one for the total
				t.Errorf("the late broker took %d requests, want 2", lateAsked.Load())
			}
		})
	}
}

// With a broker only there is no second opinion: no answer, no error, nothing asked.
func TestSecondOpinionAloneIsNoOpinion(t *testing.T) {
	t.Parallel()
	for _, cycle := range []bool{true, false} {
		_, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(1), kfake.SeedTopics(2, "orders"))
		ctx := context.Background()
		if cycle {
			ctx = kafkaclient.Cycle(ctx)
		}
		k.Topology(ctx) // the first reading of a client is served by a seed
		topo, err := k.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got, err := k.TopicsOpinions(ctx, topo, []string{"orders"}, 2, nil)
		if err != nil || len(got) != 0 {
			t.Errorf("cycle %v: opinions %+v, err %v, want none and no error", cycle, got, err)
		}
		if n, from, ok, err := k.TotalOpinion(ctx, topo); ok || err != nil {
			t.Errorf("cycle %v: total %d from %d (ok %v, err %v), want no opinion and no error", cycle, n, from, ok, err)
		}
	}
}

// A broker that is asked and fails is not an opinion: the others are, and when none answers the error is said.
func TestSecondOpinionSkipsABrokerThatFails(t *testing.T) {
	t.Parallel()
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(3), kfake.SeedTopics(2, "orders"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	others := k.cl.OtherBrokers(ctx, topo.ReadBy, 2)
	fc.ControlKey(int16(kmsg.Metadata), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if fc.CurrentNode() == others[0] {
			return nil, context.DeadlineExceeded, true
		}
		return nil, nil, false
	})
	got, err := k.TopicsOpinions(ctx, topo, []string{"orders"}, 2, nil)
	if err != nil || len(got) != 1 || got[0].Broker != others[1] || !got[0].Topics["orders"].Known {
		t.Errorf("opinions %+v, err %v, want that of broker %d only", got, err, others[1])
	}
	fc.ControlKey(int16(kmsg.Metadata), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if fc.CurrentNode() == others[1] {
			return nil, context.DeadlineExceeded, true
		}
		return nil, nil, false
	})
	if got, err := k.TopicsOpinions(ctx, topo, []string{"orders"}, 2, nil); err == nil || len(got) != 0 {
		t.Errorf("no broker answers: opinions %+v, err %v, want the error", got, err)
	}
	if _, _, ok, err := k.TotalOpinion(ctx, topo); ok || err == nil {
		t.Errorf("no broker answers the total: ok %v, err %v, want the error", ok, err)
	}
}

// When the first reading does not say which broker served it (a seed did), the first of the others may be that
// one: two brokers are asked and the greater total is the opinion, whichever of them is late.
func TestTotalOpinionOfAFirstReadingTakesTheGreaterOfTwo(t *testing.T) {
	t.Parallel()
	for _, lateNode := range []int32{0, 1} {
		fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(3), kfake.SeedTopics(4, "orders"), kfake.SeedTopics(2, "billing"))
		ctx := context.Background()
		topo, err := k.Topology(ctx) // the first reading of a client is served by a seed
		if err != nil {
			t.Fatal(err)
		}
		if topo.ReadBy != nil {
			t.Fatalf("the first reading says it was served by %d", *topo.ReadBy)
		}
		var took atomic.Int64
		lateBroker(fc, lateNode, map[string]int{"billing": 2}, &took)
		n, from, ok, err := k.TotalOpinion(ctx, topo)
		if err != nil || !ok || n != 6 || from == lateNode {
			t.Errorf("late broker %d: total %d from %d (ok %v, err %v), want 6 from the other one", lateNode, n, from, ok, err)
		}
		if took.Load() != 1 {
			t.Errorf("late broker %d took %d requests, want 1 (both brokers are asked)", lateNode, took.Load())
		}
	}
}

// onFourBrokers gives a client on four brokers that has taken two readings (the first is served by a seed), the
// reading that says who served it, and the three other brokers in the order they are asked.
func onFourBrokers(t *testing.T) (*kfake.Cluster, *Kafka, *Topology, []int32) {
	t.Helper()
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(4), kfake.SeedTopics(4, "orders"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if topo.ReadBy == nil {
		t.Fatal("the reading does not say which broker answered it")
	}
	others := k.cl.OtherBrokers(ctx, topo.ReadBy, 16)
	if len(others) != 3 {
		t.Fatalf("others than %d: %v", *topo.ReadBy, others)
	}
	return fc, k, topo, others
}

func knowsOrders(o TopicsOpinion) bool { v := o.Topics["orders"]; return v.Known && v.Partitions > 0 }

// The brokers are asked one after the other, all of the others if need be: two that lag (the case of the bench) do
// not end the question, the third that knows does, and the answers of the ones that lag are given with it.
func TestSecondOpinionGoesOnPastTheBrokersThatLag(t *testing.T) {
	t.Parallel()
	fc, k, topo, others := onFourBrokers(t)
	var took [3]atomic.Int64
	lateBroker(fc, others[0], nil, &took[0])
	lateBroker(fc, others[1], nil, &took[1])
	lateBroker(fc, others[2], map[string]int{"orders": 4}, &took[2])
	got, err := k.TopicsOpinions(context.Background(), topo, []string{"orders"}, 16, knowsOrders)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Broker != others[0] || got[1].Broker != others[1] || got[2].Broker != others[2] {
		t.Fatalf("opinions %+v, want those of brokers %v in that order", got, others)
	}
	if got[0].Topics["orders"].Known || got[1].Topics["orders"].Known || !got[2].Topics["orders"].Known {
		t.Errorf("the two first lag and the third knows: %+v", got)
	}
}

// The questions stop at the first broker that knows more than the reading: the ones after it are not asked.
func TestSecondOpinionStopsAtTheFirstBrokerThatKnowsMore(t *testing.T) {
	t.Parallel()
	fc, k, topo, others := onFourBrokers(t)
	var took [3]atomic.Int64
	lateBroker(fc, others[0], nil, &took[0])
	lateBroker(fc, others[1], map[string]int{"orders": 4}, &took[1])
	lateBroker(fc, others[2], map[string]int{"orders": 4}, &took[2])
	got, err := k.TopicsOpinions(context.Background(), topo, []string{"orders"}, 16, knowsOrders)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Broker != others[1] || !got[1].Topics["orders"].Known {
		t.Fatalf("opinions %+v, want the broker %d that lags then the broker %d that knows", got, others[0], others[1])
	}
	if took[0].Load() != 1 || took[1].Load() != 1 || took[2].Load() != 0 {
		t.Errorf("requests taken %d, %d, %d: the broker after the one that knows must not be asked", took[0].Load(), took[1].Load(), took[2].Load())
	}
}

// n bounds the brokers asked: with none that knows, only n are asked, the others are not.
func TestSecondOpinionAsksNoMoreBrokersThanTheCap(t *testing.T) {
	t.Parallel()
	fc, k, topo, others := onFourBrokers(t)
	var took [3]atomic.Int64
	for i := range others {
		lateBroker(fc, others[i], nil, &took[i])
	}
	got, err := k.TopicsOpinions(context.Background(), topo, []string{"orders"}, 2, knowsOrders)
	if err != nil || len(got) != 2 {
		t.Fatalf("opinions %+v, err %v, want two", got, err)
	}
	if took[0].Load() != 1 || took[1].Load() != 1 || took[2].Load() != 0 {
		t.Errorf("requests taken %d, %d, %d, want 1, 1, 0", took[0].Load(), took[1].Load(), took[2].Load())
	}
}

// The total of a first reading is asked of two other brokers, and the greater is kept, though the broker of the
// reading is known (the first of the others may be the one that lags): a third is not asked.
func TestTotalOpinionIsAskedOfTwoOthersEvenWhenTheReadingBrokerIsKnown(t *testing.T) {
	t.Parallel()
	fc, k, topo, others := onFourBrokers(t)
	var took [3]atomic.Int64
	lateBroker(fc, others[0], nil, &took[0]) // lists nothing
	lateBroker(fc, others[1], map[string]int{"orders": 4}, &took[1])
	lateBroker(fc, others[2], map[string]int{"orders": 4}, &took[2])
	n, from, ok, err := k.TotalOpinion(context.Background(), topo)
	if err != nil || !ok || n != 4 || from != others[1] {
		t.Errorf("total %d from %d (ok %v, err %v), want 4 from %d", n, from, ok, err, others[1])
	}
	if took[0].Load() != 1 || took[1].Load() != 1 || took[2].Load() != 0 {
		t.Errorf("requests taken %d, %d, %d, want 1, 1, 0", took[0].Load(), took[1].Load(), took[2].Load())
	}
}

// muteTheOthers leaves unanswered, until the test ends, the metadata of every topic that reaches one of the nodes
// (the requests that the client makes for itself, which name no topic, are not touched): the brokers stay listed
// and connected, like ones that are stuck.
func muteTheOthers(t *testing.T, fc *kfake.Cluster, nodes ...int32) {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if req.(*kmsg.MetadataRequest).Topics != nil || !slices.Contains(nodes, fc.CurrentNode()) {
			return nil, nil, false
		}
		fc.SleepControl(func() { <-release })
		return nil, fmt.Errorf("muted"), true
	})
}

// previewRead is the bound that a preview puts on each read of a broker (collector.previewReadTimeout).
const previewRead = 5 * time.Second

// The read timeout is carried by the context, and only a context that carries it is bounded: the reads of a cycle
// keep the step of the client.
func TestAReadIsBoundedOnlyByAContextThatCarriesATimeout(t *testing.T) {
	ctx, cancel := readContext(context.Background())
	defer cancel()
	if _, ok := ctx.Deadline(); ok || ReadTimeout(ctx) != 0 {
		t.Errorf("a context with no read timeout was bounded: %v", ctx.Err())
	}
	ctx, cancel = readContext(WithReadTimeout(context.Background(), previewRead))
	defer cancel()
	if end, ok := ctx.Deadline(); !ok || time.Until(end) > previewRead {
		t.Errorf("a context with a read timeout of %s has deadline %v (%v)", previewRead, end, ok)
	}
}

// The two brokers asked for the total are asked at once, and, under a preview, each for 5 s at most: two that are
// mute cost one delay, not two steps of 15 s, and the doubt is said at the end of it.
func TestTotalOpinionOfTwoMuteBrokersCostsOneDelay(t *testing.T) {
	slowTest(t)
	fc, k, topo, others := onFourBrokers(t)
	muteTheOthers(t, fc, others[0], others[1])
	start := time.Now()
	_, _, ok, err := k.TotalOpinion(WithReadTimeout(context.Background(), previewRead), topo)
	took := time.Since(start)
	if ok || err == nil {
		t.Errorf("no broker answers: ok %v, err %v, want the error", ok, err)
	}
	if took > previewRead+slack {
		t.Errorf("the total took %s for two mute brokers, want about %s", took.Round(time.Millisecond), previewRead)
	}
}

// One that is mute and one that answers: the answer stands (its total, no doubt).
func TestTotalOpinionOfOneMuteBrokerKeepsTheOther(t *testing.T) {
	slowTest(t)
	fc, k, topo, others := onFourBrokers(t)
	muteTheOthers(t, fc, others[0])
	n, from, ok, err := k.TotalOpinion(context.Background(), topo)
	if err != nil || !ok || n != 4 || from != others[1] {
		t.Errorf("total %d from %d (ok %v, err %v), want 4 from %d", n, from, ok, err, others[1])
	}
}

// Under a preview, the brokers asked by name are asked one after the other, each within the read timeout: a first that
// is mute is left after it, and the next is asked.
func TestTopicsOpinionsOfAPreviewLeavesAMuteBrokerAfterTheReadTimeout(t *testing.T) {
	fc, k, topo, others := onFourBrokers(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if r := req.(*kmsg.MetadataRequest); len(r.Topics) == 0 || fc.CurrentNode() != others[0] {
			return nil, nil, false
		}
		fc.SleepControl(func() { <-release })
		return nil, fmt.Errorf("muted"), true
	})
	ctx := WithReadTimeout(context.Background(), time.Second)
	start := time.Now()
	got, err := k.TopicsOpinions(ctx, topo, []string{"orders"}, 2, nil)
	took := time.Since(start)
	if err != nil || len(got) != 1 || got[0].Broker == others[0] {
		t.Fatalf("opinions %+v (err %v), want the one of a broker that answers", got, err)
	}
	if took > 5*time.Second {
		t.Errorf("a mute broker cost %s, want about the read timeout of 1 s", took.Round(time.Millisecond))
	}
}

// ReadAgain asks the other brokers one after the other, three at most, never the one that served the reading, and stops
// at the first that is not behind; the moves of the reading are kept.
func TestReadAgainStopsAtTheFirstBrokerThatIsNotBehind(t *testing.T) {
	t.Parallel()
	fc, k, topo, others := onFourBrokers(t)
	var took [3]atomic.Int64
	for i, id := range others {
		cluster := topo.ClusterID
		if i == 0 {
			cluster = "another-cluster" // the first one asked is of another cluster: it is left out, not judged
		}
		lateBroker(fc, id, map[string]int{"orders": 4}, &took[i], cluster)
	}
	ordersOf := func(tp *Topology) []Partition {
		i := slices.IndexFunc(tp.Topics, func(x Topic) bool { return x.Name == "orders" })
		return tp.Topics[i].Partitions
	}
	ordersOf(topo)[0].Adding = []int32{9}
	// what each broker says of the partitions, as the client reads it
	said := func(id int32) []kafkaclient.PartitionMeta {
		md, err := k.cl.MetadataAt(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return md.Topics["orders"].Partitions
	}
	same := func(ps []Partition, ms []kafkaclient.PartitionMeta) bool {
		if len(ps) != len(ms) {
			return false
		}
		for i, p := range ps {
			m := ms[i]
			if p.ID != m.ID || p.Leader != m.Leader || p.LeaderEpoch != m.LeaderEpoch || !slices.Equal(p.Replicas, m.Replicas) || !slices.Equal(p.ISR, m.ISR) {
				return false
			}
		}
		return true
	}
	if same(ordersOf(topo), said(others[1])) || said(others[1])[0].Leader == said(others[2])[0].Leader {
		t.Fatal("two brokers say the same thing: the copy proves nothing")
	}
	reset := func() {
		for i := range took {
			took[i].Store(0)
		}
	}
	reset()
	var judged [][]Partition
	broker, ok, err := k.ReadAgain(context.Background(), topo, func(cp *Topology) (bool, error) {
		judged = append(judged, slices.Clone(ordersOf(cp)))
		return true, nil // the first broker of the cluster is not behind
	})
	if err != nil || !ok || broker != others[1] {
		t.Fatalf("broker %d ok %v err %v, want broker %d", broker, ok, err, others[1])
	}
	if took[0].Load() != 1 || took[1].Load() != 1 || took[2].Load() != 0 || len(judged) != 1 {
		t.Errorf("requests taken %d, %d, %d, judged %d: the broker of another cluster is not judged, and none comes after the one that is not behind", took[0].Load(), took[1].Load(), took[2].Load(), len(judged))
	}
	if !same(judged[0], said(others[1])) || !same(ordersOf(topo), said(others[1])) {
		t.Errorf("the copy judged and the reading do not hold what broker %d says (leader, epoch, replicas, ISR)", others[1])
	}
	if !slices.Equal(ordersOf(topo)[0].Adding, []int32{9}) {
		t.Errorf("Adding %v: it comes from the controller and stays", ordersOf(topo)[0].Adding)
	}
	// none better: the three brokers are asked, and the reading stays though the last one says something else
	reset()
	asked := 0
	if _, ok, err := k.ReadAgain(context.Background(), topo, func(*Topology) (bool, error) { asked++; return false, nil }); ok || err != nil || asked != 2 {
		t.Errorf("ok %v err %v judged %d, want not ok, no error, two judged (the third broker is of another cluster)", ok, err, asked)
	}
	if took[0].Load() != 1 || took[1].Load() != 1 || took[2].Load() != 1 {
		t.Errorf("requests taken %d, %d, %d, want 1 each", took[0].Load(), took[1].Load(), took[2].Load())
	}
	if !same(ordersOf(topo), said(others[1])) {
		t.Error("a reading that is not better changed the topology")
	}
}

// Three other brokers at most are asked, though the cluster has more, and the error of one is not said when another has
// answered without doing better.
func TestReadAgainAsksThreeBrokersAtMostAndSaysNoErrorWhenAnotherAnswered(t *testing.T) {
	t.Parallel()
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(6), kfake.SeedTopics(4, "orders"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	topo, err := k.Topology(ctx)
	if err != nil || topo.ReadBy == nil {
		t.Fatalf("topology: %v", err)
	}
	others := k.cl.OtherBrokers(ctx, topo.ReadBy, 16)
	if len(others) != 5 {
		t.Fatalf("others than %d: %v", *topo.ReadBy, others)
	}
	fc.ControlKey(int16(kmsg.Metadata), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if fc.CurrentNode() == others[0] {
			return nil, context.DeadlineExceeded, true
		}
		return nil, nil, false
	})
	var took [5]atomic.Int64
	for i, id := range others[1:] {
		lateBroker(fc, id, map[string]int{"orders": 4}, &took[i+1], topo.ClusterID)
	}
	var judged int
	if _, ok, err := k.ReadAgain(ctx, topo, func(*Topology) (bool, error) { judged++; return false, nil }); ok || err != nil {
		t.Errorf("the first broker failed and the next two answered: ok %v err %v, want not ok and no error", ok, err)
	}
	if judged != 2 || took[1].Load() != 1 || took[2].Load() != 1 || took[3].Load() != 0 || took[4].Load() != 0 {
		t.Errorf("judged %d, requests taken %d, %d, %d, %d, want two judged and no broker past the third asked", judged, took[1].Load(), took[2].Load(), took[3].Load(), took[4].Load())
	}
}
