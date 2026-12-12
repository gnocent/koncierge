package offsetstream

import (
	"context"
	"hash/fnv"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
)

// t0 is the instant of the tests that use a manual clock.
var t0 = time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)

// commitRecord is the record of a commit, in the value version asked for (0 to
// 4); an offset below zero makes the tombstone that removes it. A version above
// 4 gives a value that is not decodable, as a future format would.
func commitRecord(group, topic string, partition int32, offset int64, at time.Time, version int16) *kgo.Record {
	k := kmsg.OffsetCommitKey{Version: 1, Group: group, Topic: topic, Partition: partition}
	r := &kgo.Record{Key: k.AppendTo(nil), Timestamp: at}
	switch {
	case offset < 0:
	case version > 4:
		r.Value = []byte{byte(version >> 8), byte(version), 0xff, 0xfe, 0xfd}
	default:
		v := kmsg.OffsetCommitValue{Version: version, Offset: offset, LeaderEpoch: -1, Metadata: "m",
			CommitTimestamp: at.UnixMilli(), ExpireTimestamp: -1}
		r.Value = v.AppendTo(nil)
	}
	return r
}

// testMember is a member of a group in the records of the tests.
type testMember struct {
	id, instance string
	topic        string
	partitions   []int32
}

// groupRecord is the metadata of a classic group of the consumer protocol, in
// the value version asked for (0 to 4); no generation below zero: the tombstone.
func groupRecord(group string, generation int32, at time.Time, version int16, members ...testMember) *kgo.Record {
	k := kmsg.GroupMetadataKey{Version: 2, Group: group}
	r := &kgo.Record{Key: k.AppendTo(nil), Timestamp: at}
	if generation < 0 {
		return r
	}
	v := kmsg.NewGroupMetadataValue()
	v.Version = version
	v.ProtocolType = "consumer"
	v.Generation = generation
	protocol, leader := "range", "m1"
	v.Protocol, v.Leader = &protocol, &leader
	v.CurrentStateTimestamp = at.UnixMilli()
	for _, tm := range members {
		sub := kmsg.ConsumerMemberMetadata{Version: 1, Topics: []string{tm.topic}}
		asg := kmsg.ConsumerMemberAssignment{Version: 1, Topics: []kmsg.ConsumerMemberAssignmentTopic{{Topic: tm.topic, Partitions: tm.partitions}}}
		m := kmsg.NewGroupMetadataValueMember()
		m.MemberID = tm.id
		if tm.instance != "" {
			i := tm.instance
			m.InstanceID = &i
		}
		m.ClientID = "client-" + tm.id
		m.ClientHost = "/10.0.0.1"
		m.SessionTimeoutMillis = 45000
		m.RebalanceTimeoutMillis = 60000
		m.Subscription = sub.AppendTo(nil)
		m.Assignment = asg.AppendTo(nil)
		v.Members = append(v.Members, m)
	}
	r.Value = v.AppendTo(nil)
	return r
}

// feed gives records to a state, as one fetch of one partition would.
func (st *state) feed(now time.Time, recs ...*kgo.Record) {
	for i, r := range recs {
		r.Offset = int64(i)
	}
	st.apply(0, recs, int64(len(recs)), now)
}

func newTestState() (*state, *clock.Manual) {
	clk := clock.NewManual(t0)
	return newState(nil, clk.Now()), clk
}

// set changes a variable of the package (a limit) until the end of the test. It is called before
// the state or the stream is made, and before anything reads the variable.
func set[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

// fakeCluster is a kfake cluster with __consumer_offsets, 50 partitions as on a
// real one, and a client to write records into it.
type fakeCluster struct {
	t      *testing.T
	fc     *kfake.Cluster
	writer *kgo.Client
}

func newFakeCluster(t *testing.T, extra ...kfake.Opt) *fakeCluster {
	t.Helper()
	opts := append([]kfake.Opt{kfake.NumBrokers(1), kfake.SeedTopics(50, Topic)}, extra...)
	fc, err := kfake.NewCluster(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	f := &fakeCluster{t: t, fc: fc}
	f.writer = f.client()
	return f
}

// client opens a producer on the fake cluster, with options.
func (f *fakeCluster) client(opts ...kgo.Opt) *kgo.Client {
	f.t.Helper()
	opts = append([]kgo.Opt{kgo.SeedBrokers(f.fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()),
		kgo.MaxBufferedRecords(100_000)}, opts...)
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(cl.Close)
	return cl
}

// partitionOf is the partition of __consumer_offsets that holds a group (a
// real coordinator uses the hash of the name too; any fixed choice does here).
func partitionOf(group string) int32 {
	h := fnv.New32a()
	h.Write([]byte(group))
	return int32(h.Sum32() % 50)
}

// write produces records into the topic, each on the partition of its group,
// and waits for the brokers' answer.
func (f *fakeCluster) write(recs ...*kgo.Record) {
	f.t.Helper()
	for _, r := range recs {
		r.Topic = Topic
		r.Partition = partitionOf(groupOfKey(r.Key))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := f.writer.ProduceSync(ctx, recs...).FirstErr(); err != nil {
		f.t.Fatal(err)
	}
}

// groupOfKey is the group a key is for, whatever its version.
func groupOfKey(key []byte) string {
	g, _, _, ok := commitKey(key)
	if ok {
		return string(g)
	}
	var k kmsg.GroupMetadataKey
	if k.ReadFrom(key) == nil {
		return k.Group
	}
	return ""
}

// start opens a stream on the fake cluster and closes it with the test.
func (f *fakeCluster) start(o Options, opts ...kgo.Opt) *Stream {
	f.t.Helper()
	s, err := Start(context.Background(), append([]kgo.Opt{kgo.SeedBrokers(f.fc.ListenAddrs()...)}, opts...), o)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(s.Close)
	return s
}

// eventually waits for a condition, up to 10 s.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("not reached in 10 s: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ready waits for the stream to be positioned: its first fetch is answered. A
// record written before that would be missed, as the stream starts from the end.
func ready(t *testing.T, s *Stream) {
	t.Helper()
	eventually(t, "the first fetch answered", func() bool { return s.Status().State == Live })
}
