package metalog_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
	"koncierge/internal/metalog/metalogtest"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// The delays of the tests: the real ones are a second of wait for a fetch, 15 s
// for a step, 5 s and a minute between two tries.
const (
	testStep  = 400 * time.Millisecond
	testWait  = 40 * time.Millisecond
	testRetry = 40 * time.Millisecond
	testDeny  = 120 * time.Millisecond
)

// capture is a gesture of the bench: a log with about forty records before the
// high watermark of its start.
const capture = "testdata/3.9.2/topic_create.batches"

// rig is a reader on a fake controller, with what it handed to its sink.
type rig struct {
	t *testing.T
	c *metalogtest.Controller
	r *metalog.Reader

	mu      sync.Mutex
	changes []metalog.Change
}

// clusterOf is the configuration of the cluster whose bootstrap is the
// controller, in SASL PLAIN as the bench is.
func clusterOf(addrs ...string) config.Cluster {
	return config.Cluster{
		Bootstrap: addrs,
		ClientID:  "koncierge-test",
		SASL:      config.SASL{Mechanism: "PLAIN", Username: "reader", Password: "secret"},
	}
}

func newController(t *testing.T) *metalogtest.Controller {
	t.Helper()
	c := metalogtest.New(t, metalogtest.Config{User: "reader", Password: "secret"})
	if err := c.Log().LoadCapture(capture); err != nil {
		t.Fatal(err)
	}
	return c
}

// start follows the log with the addresses of cs as bootstrap, in order; the rig
// speaks of the first.
func start(t *testing.T, cs ...*metalogtest.Controller) *rig {
	t.Helper()
	return startTuned(t, nil, cs...)
}

// startTuned is start with the options of the reader changed by tune.
func startTuned(t *testing.T, tune func(*metalog.Options), cs ...*metalogtest.Controller) *rig {
	t.Helper()
	var addrs []string
	for _, c := range cs {
		addrs = append(addrs, c.Addr())
	}
	g := begin(t, clusterOf(addrs...), tune)
	g.c = cs[0]
	return g
}

// begin follows the log of the cluster cl, which need not be a fake controller.
func begin(t *testing.T, cl config.Cluster, tune func(*metalog.Options)) *rig {
	t.Helper()
	g := &rig{t: t}
	opts, err := kafkaclient.Options(cl)
	if err != nil {
		t.Fatal(err)
	}
	o := metalog.Options{
		Sink: func(cs []metalog.Change) {
			g.mu.Lock()
			g.changes = append(g.changes, cs...)
			g.mu.Unlock()
		},
		Step: testStep, MaxWait: testWait, ErrorRetry: testRetry, DeniedRetry: testDeny,
	}
	if tune != nil {
		tune(&o)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	g.r, err = metalog.Start(ctx, opts, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.r.Close)
	return g
}

func (g *rig) got() []metalog.Change {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.changes)
}

// until waits for cond, for a long time: the cores of the VM are slow.
func (g *rig) until(what string, cond func() bool) {
	g.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			g.t.Fatalf("waited for %s: status %+v", what, g.r.Status())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// caughtUp waits for the reader to stand at the high watermark of the log, after
// the call.
func (g *rig) caughtUp() metalog.Status {
	g.t.Helper()
	since := time.Now()
	g.until("the reader to reach the high watermark", func() bool {
		st := g.r.Status()
		return st.State == metalog.Live && st.Next == g.c.Log().HighWatermark() && st.CaughtUpAt.After(since)
	})
	return g.r.Status()
}

func TestNothingBeforeTheStartIsRead(t *testing.T) {
	t.Parallel()
	c := newController(t)
	end := c.Log().End()
	if end < 40 {
		t.Fatalf("the capture ends at %d: it should hold records before the start", end)
	}
	g := start(t, c)
	st := g.caughtUp()
	if st.Next != end || st.HW != end {
		t.Errorf("reader at %d, high watermark %d, the log ends at %d", st.Next, st.HW, end)
	}
	time.Sleep(10 * testWait) // a few more fetches
	if got := g.got(); len(got) != 0 {
		t.Fatalf("%d changes from before the start, the first at offset %d", len(got), got[0].Offset)
	}
}

func TestATopicCreatedAfterTheStartIsDatedByItsRecord(t *testing.T) {
	t.Parallel()
	c := newController(t)
	g := start(t, c)
	g.caughtUp()

	id := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9}
	const at = int64(1_794_479_200_123)
	first := c.Log().Append(at, metalogtest.TopicRecord("orders", id))
	st := g.caughtUp()

	got := g.got()
	if len(got) != 1 {
		t.Fatalf("%d changes: %+v", len(got), got)
	}
	ch := got[0]
	if ch.Type != metalog.TypeTopic || ch.TopicName != "orders" || ch.TopicID != id || ch.TimeMs != at || ch.Offset != first {
		t.Errorf("change %+v, want topic orders %v at %d, offset %d", ch, id, at, first)
	}
	if st.Next != first+1 || st.Error != "" || st.Errors != 0 || st.Gaps != 0 || st.StartedAt.IsZero() {
		t.Errorf("status %+v", st)
	}

	// The seven types go through, in order, one batch or several.
	c.Log().Append(at+10,
		metalogtest.ConfigRecord(2, "orders", "retention.ms", ptr("60000")),
		metalogtest.BrokerRegistrationChangeRecord(4, 1),
		metalogtest.PartitionChangeRecord(id, 0, metalogtest.PartitionChange{ISR: []int32{1, 2}, Leader: metalogtest.Leader(1)}),
	)
	c.Log().Append(at+20, metalogtest.RemoveTopicRecord(id), metalogtest.RegisterBrokerRecord(5), metalogtest.UnregisterBrokerRecord(5))
	g.caughtUp()
	var types []metalog.RecordType
	for _, ch := range g.got()[1:] {
		types = append(types, ch.Type)
	}
	want := []metalog.RecordType{metalog.TypeConfig, metalog.TypeBrokerRegistrationChange, metalog.TypePartitionChange,
		metalog.TypeRemoveTopic, metalog.TypeRegisterBroker, metalog.TypeUnregisterBroker}
	if !slices.Equal(types, want) {
		t.Errorf("types %v, want %v", types, want)
	}
}

func ptr(s string) *string { return &s }

func TestOnlyTheReadRequestsAreSent(t *testing.T) {
	t.Parallel()
	c := newController(t)
	g := start(t, c)
	g.caughtUp()
	c.Log().Append(1, metalogtest.TopicRecord("t", [16]byte{1}))
	g.caughtUp()

	seen := map[int16]bool{}
	for _, k := range c.Received() {
		seen[k] = true
	}
	// ApiVersions, SaslHandshake, SaslAuthenticate, Fetch, DescribeQuorum
	want := map[int16]bool{18: true, 17: true, 36: true, 1: true, 55: true}
	if len(seen) != len(want) {
		t.Errorf("keys received: %v, want only %v", seen, want)
	}
	for k := range want {
		if !seen[k] {
			t.Errorf("key %d never received: %v", k, seen)
		}
	}
}

func TestAMuteControllerCostsOneStep(t *testing.T) {
	t.Parallel()
	c := newController(t)
	c.Mute(true)
	began := time.Now()
	g := start(t, c)
	g.until("the reader to fail", func() bool { return g.r.Status().State == metalog.Failing })
	cost := time.Since(began)
	if cost < testStep || cost > 3*testStep+time.Second {
		t.Errorf("failed after %v, a step is %v", cost, testStep)
	}
	if st := g.r.Status(); st.Error == "" || st.Errors == 0 {
		t.Errorf("failing without an error: %+v", st)
	}
	for _, k := range c.Received() {
		if k != 18 && k != 17 {
			t.Errorf("key %d reached a controller that went mute after ApiVersions", k)
		}
	}
	if got := g.got(); len(got) != 0 {
		t.Errorf("changes from a mute controller: %+v", got)
	}

	// it is tried again, and answers
	c.Mute(false)
	g.caughtUp()
	c.Log().Append(7, metalogtest.TopicRecord("late", [16]byte{9}))
	g.caughtUp()
	if got := g.got(); len(got) != 1 || got[0].TopicName != "late" {
		t.Errorf("after the controller answers again: %+v", got)
	}
}

func TestARefusalIsDeniedUntilTheRightIsGiven(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fetch, describe bool
		in, right       string
	}{
		"fetch":           {true, false, "fetch", metalog.RightFetch},
		"describe quorum": {false, true, "describe quorum", metalog.RightDescribe},
		"both":            {true, true, "describe quorum", metalog.RightDescribe},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newController(t)
			c.Refuse(tc.fetch, tc.describe)
			g := start(t, c)
			g.until("the reader to be denied", func() bool { return g.r.Status().State == metalog.Denied })
			st := g.r.Status()
			if !strings.Contains(st.Error, "CLUSTER_AUTHORIZATION_FAILED") || !strings.Contains(st.Error, tc.in) {
				t.Errorf("error %q, want CLUSTER_AUTHORIZATION_FAILED in %s", st.Error, tc.in)
			}
			if st.ErrorAt.IsZero() || st.Errors == 0 {
				t.Errorf("status %+v", st)
			}
			if st.Right != tc.right {
				t.Errorf("right %q, want %q", st.Right, tc.right)
			}
			// the right is given: the next try reads
			c.Refuse(false, false)
			g.caughtUp()
			c.Log().Append(7, metalogtest.TopicRecord("granted", [16]byte{9}))
			g.caughtUp()
			if got := g.got(); len(got) != 1 || got[0].TopicName != "granted" {
				t.Errorf("after the right is given: %+v", got)
			}
			if st := g.r.Status(); st.Error == "" || st.Right != "" {
				t.Errorf("the last error is kept once live again, the missing right is not: %+v", st)
			}
		})
	}
}

// A batch that the high watermark cuts is read once it is whole below it.
func TestABatchAcrossTheHighWatermarkIsReadLater(t *testing.T) {
	t.Parallel()
	c := newController(t)
	end := c.Log().End()
	c.Log().SetHighWatermark(end) // the start
	g := start(t, c)
	g.caughtUp()

	c.Log().Append(5, metalogtest.TopicRecord("a", [16]byte{1}), metalogtest.TopicRecord("b", [16]byte{2}), metalogtest.TopicRecord("c", [16]byte{3}))
	c.Log().SetHighWatermark(end + 1) // the high watermark falls inside the batch
	g.until("the reader to learn the high watermark", func() bool { return g.r.Status().HW == end+1 })
	behind := g.r.Status().CaughtUpAt
	time.Sleep(10 * testWait)
	if at := g.r.Status().CaughtUpAt; !at.Equal(behind) {
		t.Errorf("caught up at %v, then at %v, with the high watermark out of reach", behind, at)
	}
	if got := g.got(); len(got) != 0 {
		t.Fatalf("records at or above the high watermark were read: %+v", got)
	}
	if st := g.r.Status(); st.Next != end {
		t.Errorf("reader at %d, want %d", st.Next, end)
	}
	c.Log().SetHighWatermark(end + 3)
	g.caughtUp()
	var names []string
	for _, ch := range g.got() {
		names = append(names, ch.TopicName)
	}
	if !slices.Equal(names, []string{"a", "b", "c"}) {
		t.Errorf("read %v", names)
	}
}

// The reader starts with the epoch of the quorum. A log that says it diverges (it has
// not got that epoch) is an error to try again, not something the reader works around.
func TestADivergingLogIsAnError(t *testing.T) {
	t.Parallel()
	c := newController(t)
	c.Log().SetEpoch(c.Log().Epoch() + 3)
	g := start(t, c)
	g.until("the reader to fail", func() bool { return g.r.Status().State == metalog.Failing })
	if st := g.r.Status(); !strings.Contains(st.Error, "diverges") || len(g.got()) != 0 {
		t.Errorf("status %+v", st)
	}
}

// A batch that cannot be read is an error to try again, not a crash, and what
// came before it is kept.
func TestAnUnreadableBatchFailsAndIsTriedAgain(t *testing.T) {
	t.Parallel()
	c := newController(t)
	g := start(t, c)
	g.caughtUp()

	first := c.Log().Append(5, metalogtest.TopicRecord("good", [16]byte{1}))
	bad := metalogtest.Batch(first+1, c.Log().Epoch(), 6, metalogtest.TopicRecord("bad", [16]byte{2}))
	bad[16] = 1 // magic
	if err := c.Log().AppendBatches(bad); err != nil {
		t.Fatal(err)
	}
	g.until("the reader to fail", func() bool { return g.r.Status().State == metalog.Failing })
	st := g.r.Status()
	if !strings.Contains(st.Error, "unreadable") || st.Next != first+1 {
		t.Errorf("status %+v, want an unreadable batch at %d", st, first+1)
	}
	if got := g.got(); len(got) != 1 || got[0].TopicName != "good" {
		t.Errorf("%+v", got)
	}
	n := st.Errors
	g.until("another try", func() bool { return g.r.Status().Errors > n })
}

func TestCloseEndsAReaderWaitingForAFetch(t *testing.T) {
	t.Parallel()
	c := newController(t)
	g := start(t, c)
	g.caughtUp()
	began := time.Now()
	g.r.Close()
	if d := time.Since(began); d > 2*time.Second {
		t.Errorf("Close took %v", d)
	}
	if st := g.r.Status(); st.State != metalog.Closed {
		t.Errorf("status %+v", st)
	}
	g.r.Close() // twice is fine
}

// What the decoder does not know is counted in the status and does not stop the
// reading.
func TestWhatTheDecoderSetsAsideIsCounted(t *testing.T) {
	t.Parallel()
	c := newController(t)
	g := start(t, c)
	g.caughtUp()
	c.Log().Append(5, metalogtest.UnknownRecord(250, 0), metalogtest.TopicRecord("after", [16]byte{1}), metalogtest.UnknownRecord(2, 99))
	g.caughtUp()
	st := g.r.Status()
	if st.State != metalog.Live || st.Counts.N(metalog.UnknownType, 250, 0) != 1 || st.Counts.N(metalog.FutureVersion, 2, 99) != 1 {
		t.Errorf("status %+v", st)
	}
	if got := g.got(); len(got) != 1 || got[0].TopicName != "after" {
		t.Errorf("%+v", got)
	}
}

// A burst of records, as the loss of a rack makes, comes through in several
// fetches, whole and in order.
func TestABurstOfRecordsIsReadWholeAndInOrder(t *testing.T) {
	t.Parallel()
	c := newController(t)
	g := start(t, c)
	g.caughtUp()
	id := [16]byte{1}
	const batches, per = 30, 1000
	first := c.Log().End()
	for b := 0; b < batches; b++ {
		var vs [][]byte
		for i := 0; i < per; i++ {
			vs = append(vs, metalogtest.PartitionChangeRecord(id, int32(b*per+i), metalogtest.PartitionChange{ISR: []int32{1, 2}, Leader: metalogtest.Leader(1)}))
		}
		c.Log().Append(int64(1000+b), vs...)
	}
	g.caughtUp()
	got := g.got()
	if len(got) != batches*per {
		t.Fatalf("%d changes, want %d", len(got), batches*per)
	}
	for i, ch := range got {
		if ch.Offset != first+int64(i) || ch.Partition != int32(i) || ch.TimeMs != int64(1000+i/per) {
			t.Fatalf("change %d: offset %d partition %d at %d", i, ch.Offset, ch.Partition, ch.TimeMs)
		}
	}
}

// ------------------------------------------------------- a leader that changes

// quorum is three controllers on one log, as a cluster of three voters has; the
// first leads.
func quorum(t *testing.T) (cs [3]*metalogtest.Controller, log *metalogtest.Log) {
	t.Helper()
	log = metalogtest.NewLog()
	if err := log.LoadCapture(capture); err != nil {
		t.Fatal(err)
	}
	for i := range cs {
		cs[i] = metalogtest.Start(t, log, metalogtest.Config{User: "reader", Password: "secret", NodeID: int32(i + 1)})
	}
	log.Elect(1)
	return cs, log
}

// appendNamed writes one topic per name, a batch each, and returns the names.
func appendNamed(log *metalogtest.Log, prefix string, n int) (names []string) {
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("%s%d", prefix, i)
		log.Append(int64(100+i), metalogtest.TopicRecord(name, [16]byte{byte(len(prefix)), byte(i)}))
		names = append(names, name)
	}
	return names
}

func (g *rig) names() (out []string) {
	for _, ch := range g.got() {
		out = append(out, ch.TopicName)
	}
	return out
}

// The leader changes while the log is read, three ways: the old leader answers as a
// follower, or its connection falls (it was killed), or the same node leads again
// in a new epoch. No record is lost or read twice, no gap is told, no error is
// raised: moving to another address is not one.
func TestTheLeaderChangesAndNothingIsLostOrReadTwice(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(cs [3]*metalogtest.Controller, log *metalogtest.Log){
		"the old leader becomes a follower": func(cs [3]*metalogtest.Controller, log *metalogtest.Log) { log.Elect(2) },
		"the old leader is killed": func(cs [3]*metalogtest.Controller, log *metalogtest.Log) {
			cs[0].Close()
			log.Elect(3)
		},
		"the same leader, a new epoch": func(cs [3]*metalogtest.Controller, log *metalogtest.Log) { log.Elect(1) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cs, log := quorum(t)
			g := start(t, cs[0], cs[1], cs[2])
			g.caughtUp()
			want := appendNamed(log, "a", 5)
			g.caughtUp()

			change(cs, log)
			want = append(want, appendNamed(log, "b", 5)...)
			g.caughtUp()
			// and once more, with the reader on its new leader
			want = append(want, appendNamed(log, "c", 5)...)
			st := g.caughtUp()

			if got := g.names(); !slices.Equal(got, want) {
				t.Errorf("read %v, want %v", got, want)
			}
			if st.Gaps != 0 || st.Errors != 0 || st.State != metalog.Live {
				t.Errorf("status %+v", st)
			}
			offsets := map[int64]bool{}
			for _, ch := range g.got() {
				if offsets[ch.Offset] {
					t.Errorf("offset %d twice", ch.Offset)
				}
				offsets[ch.Offset] = true
			}
		})
	}
}

// A new leader answers without a high watermark for a moment. The reader waits:
// it reads nothing, concludes nothing, and does not fail for a short while; then it
// reads what it waited for.
func TestAMissingHighWatermarkIsWaitedFor(t *testing.T) {
	t.Parallel()
	t.Run("in the course of the reading", func(t *testing.T) {
		t.Parallel()
		cs, log := quorum(t)
		g := start(t, cs[0], cs[1], cs[2])
		g.caughtUp()
		want := appendNamed(log, "a", 3)
		g.caughtUp()

		cs[1].NoHighWatermark(true)
		log.Elect(2)
		want = append(want, appendNamed(log, "b", 3)...)
		g.waitFetches(cs[1], 3) // it asks again and again
		st := g.r.Status()
		if st.Errors != 0 || st.State == metalog.Failing || st.Gaps != 0 || st.HW < 0 {
			t.Errorf("status while the high watermark is missing (the last one known stays): %+v", st)
		}
		if got := g.names(); !slices.Equal(got, want[:3]) {
			t.Errorf("read %v while the high watermark is missing, want %v", got, want[:3])
		}
		cs[1].NoHighWatermark(false)
		st = g.caughtUp()
		if got := g.names(); !slices.Equal(got, want) {
			t.Errorf("read %v, want %v", got, want)
		}
		if st.Errors != 0 || st.Gaps != 0 {
			t.Errorf("status %+v", st)
		}
	})
	t.Run("at the start", func(t *testing.T) {
		t.Parallel()
		c := newController(t)
		c.NoHighWatermark(true)
		g := start(t, c)
		g.until("the reader to ask again", func() bool { return c.Count(kmsg.DescribeQuorum) >= 3 })
		if st := g.r.Status(); st.State != metalog.Starting || st.Errors != 0 || st.Next != -1 {
			t.Errorf("status %+v", st)
		}
		c.NoHighWatermark(false)
		end := c.Log().End()
		st := g.caughtUp()
		if st.Next != end || st.Errors != 0 {
			t.Errorf("status %+v, the log ends at %d", st, end)
		}
		if got := g.got(); len(got) != 0 {
			t.Errorf("records from before the start: %+v", got)
		}
	})
	// past Step the reader fails, and recovers when the high watermark is back
	t.Run("for long", func(t *testing.T) {
		t.Parallel()
		cs, log := quorum(t)
		g := start(t, cs[0], cs[1], cs[2])
		g.caughtUp()
		cs[1].NoHighWatermark(true)
		log.Elect(2)
		g.until("the reader to fail", func() bool { return g.r.Status().State == metalog.Failing })
		cs[1].NoHighWatermark(false)
		appendNamed(log, "z", 1)
		g.caughtUp()
		if got := g.names(); !slices.Equal(got, []string{"z0"}) {
			t.Errorf("read %v", got)
		}
	})
}

// waitFetches waits until the controller has received n Fetch more.
func (g *rig) waitFetches(c *metalogtest.Controller, n int) {
	g.t.Helper()
	from := c.Count(kmsg.Fetch)
	g.until("fetches", func() bool { return c.Count(kmsg.Fetch) >= from+n })
}

// The records the controller no longer has are a gap: told, dated, and the reading
// resumes at the high watermark, with the records that follow.
func TestARecordGoneFromTheLogIsAGap(t *testing.T) {
	t.Parallel()
	c := newController(t)
	g := start(t, c)
	before := g.caughtUp()
	if before.Gaps != 0 || !before.LastGap.From.IsZero() {
		t.Fatalf("a gap before any loss: %+v", before)
	}

	// The reader is cut off while the log moves on and its start goes past the
	// reader.
	c.Mute(true)
	g.until("the reader to fail", func() bool { return g.r.Status().State == metalog.Failing })
	lost := appendNamed(c.Log(), "lost", 3)
	_ = lost
	cutAt := time.Now()
	c.Log().TrimBefore(c.Log().End())
	hw := c.Log().HighWatermark()
	if c.Log().End() != hw {
		t.Fatalf("end %d, high watermark %d", c.Log().End(), hw)
	}
	c.Mute(false)
	resumed := time.Now()
	g.until("the gap", func() bool { return g.r.Status().Gaps == 1 })
	st := g.caughtUp()
	late := time.Now()

	gap := st.LastGap
	if st.Gaps != 1 || gap.FromOffset != before.Next || gap.ToOffset != hw {
		t.Errorf("gap %+v (%d gaps), want offsets %d to %d", gap, st.Gaps, before.Next, hw)
	}
	if gap.From.Before(before.CaughtUpAt) || gap.From.After(cutAt) {
		t.Errorf("the gap starts at %v, the reader was last up to date between %v and %v", gap.From, before.CaughtUpAt, cutAt)
	}
	if gap.To.Before(resumed) || gap.To.After(late) {
		t.Errorf("the gap ends at %v, the reader resumed between %v and %v", gap.To, resumed, late)
	}
	if got := g.got(); len(got) != 0 {
		t.Errorf("records of the lost stretch were handed over: %+v", got)
	}
	if st.State != metalog.Live || st.Next != hw {
		t.Errorf("status %+v", st)
	}

	// and it goes on
	appendNamed(c.Log(), "after", 2)
	g.caughtUp()
	if got := g.names(); !slices.Equal(got, []string{"after0", "after1"}) {
		t.Errorf("read %v after the gap", got)
	}
	if g.r.Status().Gaps != 1 {
		t.Errorf("status %+v", g.r.Status())
	}
}

// ------------------------------------------------- a controller that is not what Kafka is

// A refused authentication is not a cut: the reader does not go round the addresses, it
// does not try again every step, it waits the delay of a refusal, as the account of a
// directory that locks after a few failures asks. It is Failing, not Denied: no right
// is missing.
func TestAFailedAuthenticationWaitsTheDelayOfARefusal(t *testing.T) {
	t.Parallel()
	log := metalogtest.NewLog()
	if err := log.LoadCapture(capture); err != nil {
		t.Fatal(err)
	}
	var cs [3]*metalogtest.Controller
	for i := range cs {
		cs[i] = metalogtest.Start(t, log, metalogtest.Config{User: "reader", Password: "other", NodeID: int32(i + 1)})
	}
	log.Elect(1)
	const deny = 1500 * time.Millisecond
	g := startTuned(t, func(o *metalog.Options) { o.DeniedRetry = deny }, cs[0], cs[1], cs[2]) // the password is "secret"
	g.until("the reader to fail", func() bool { return g.r.Status().State == metalog.Failing })
	st := g.r.Status()
	if !strings.Contains(st.Error, "SASL_AUTHENTICATION_FAILED") || st.Right != "" || st.Errors != 1 {
		t.Errorf("status %+v, want Failing with SASL_AUTHENTICATION_FAILED and no right", st)
	}
	began := time.Now()
	time.Sleep(deny / 3)
	for i, c := range cs {
		want := 0
		if i == 0 {
			want = 1
		}
		if n := c.Count(kmsg.SASLAuthenticate); n != want {
			t.Errorf("controller %d: %d authentications in a third of the delay of a refusal, want %d", i, n, want)
		}
	}
	if s := g.r.Status(); s.State != metalog.Failing || s.Errors != 1 {
		t.Errorf("status %+v while waiting", s)
	}
	// and it tries again once the delay is over, on the same address
	g.until("the second authentication", func() bool { return cs[0].Count(kmsg.SASLAuthenticate) == 2 })
	if d := time.Since(began); d < deny/2 {
		t.Errorf("second authentication %v after a third of the delay was spent: too soon", d)
	}
	if n := cs[1].Count(kmsg.SASLAuthenticate) + cs[2].Count(kmsg.SASLAuthenticate); n != 0 {
		t.Errorf("%d authentications on the other controllers", n)
	}
}

// A certificate that nobody trusts is the same: one try per delay of a refusal.
func TestAFailedTLSHandshakeWaitsTheDelayOfARefusal(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	conns := 0
	var at []time.Time // when the server saw each connection, for the message of a failure
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			mu.Lock()
			conns++
			at = append(at, time.Now())
			mu.Unlock()
		}
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	cl := clusterOf(strings.TrimPrefix(srv.URL, "https://"))
	cl.TLS = config.TLS{Enabled: true} // the certificate of the server is signed by nobody it knows
	const deny = 1500 * time.Millisecond
	// A handshake that a starved machine (race detector, many tests at once) does not finish
	// within a step is a silent controller, not a refused certificate: the reader asks again
	// at once, and the second connection is the right behavior. The step is long enough for
	// the handshake to end, so that the certificate is what fails (measured: describe quorum:
	// context deadline exceeded after 860 ms, one connection seen, with the step at 400 ms).
	g := begin(t, cl, func(o *metalog.Options) { o.DeniedRetry = deny; o.Step = 10 * time.Second })
	g.until("the reader to fail", func() bool { return g.r.Status().State == metalog.Failing })
	st := g.r.Status()
	if !strings.Contains(st.Error, "x509") || st.Right != "" || st.Errors != 1 {
		t.Errorf("status %+v, want Failing with an x509 error", st)
	}
	time.Sleep(deny / 3)
	mu.Lock()
	n := conns
	var seen []time.Duration
	for _, a := range at {
		seen = append(seen, a.Sub(st.ErrorAt).Round(time.Millisecond))
	}
	mu.Unlock()
	if n != 1 {
		t.Errorf("%d connections in a third of the delay of a refusal, want 1 (the server saw them at %v from the error)", n, seen)
	}
	g.until("the second try", func() bool { mu.Lock(); defer mu.Unlock(); return conns == 2 })
}

// The wait of a controller is held for MaxWait. One that answers at once with nothing is
// not asked again at once: the fetches of a second are in tens, not in thousands.
func TestAnEmptyAnswerThatComesAtOnceIsNotFetchedInALoop(t *testing.T) {
	t.Parallel()
	c := newController(t)
	c.Instant(true)
	g := start(t, c)
	g.caughtUp()
	from := c.Count(kmsg.Fetch)
	time.Sleep(time.Second)
	if n := c.Count(kmsg.Fetch) - from; n > 15 {
		t.Errorf("%d fetches in a second, an empty answer is waited for at least 100 ms", n)
	}
	// and a record that comes is still read at once
	c.Log().Append(5, metalogtest.TopicRecord("x", [16]byte{1}))
	g.caughtUp()
	if got := g.names(); !slices.Equal(got, []string{"x"}) {
		t.Errorf("read %v", got)
	}
}

// The same for a controller that says every time that the offset is under its start: the
// reader loses it and asks again, with a pause.
func TestASnapshotAtEveryFetchIsNotFetchedInALoop(t *testing.T) {
	t.Parallel()
	c := newController(t)
	g := start(t, c)
	g.caughtUp()
	c.Snapshot(true)
	from := c.Count(kmsg.Fetch)
	time.Sleep(time.Second)
	if n := c.Count(kmsg.Fetch) - from; n > 15 {
		t.Errorf("%d fetches in a second after a snapshot id each time", n)
	}
	if g.r.Status().Gaps == 0 {
		t.Errorf("status %+v, the loss was not counted", g.r.Status())
	}
}

// A batch that the high watermark cuts is waited for a few tens of ms, not for MaxWait: the
// high watermark moves as soon as the majority has it, and the capture waits 1.1 s.
func TestABatchCutByTheHighWatermarkIsNotWaitedForAWholeMaxWait(t *testing.T) {
	t.Parallel()
	c := newController(t)
	end := c.Log().End()
	c.Log().SetHighWatermark(end)
	g := startTuned(t, func(o *metalog.Options) { o.MaxWait, o.Step = 3*time.Second, 6*time.Second }, c)
	g.caughtUp()
	c.Log().Append(5, metalogtest.TopicRecord("a", [16]byte{1}), metalogtest.TopicRecord("b", [16]byte{2}))
	c.Log().SetHighWatermark(end + 1)
	g.until("the reader to see the cut", func() bool { return g.r.Status().HW == end+1 })
	// the controller held the first answer of the new records for nothing: the reader is
	// in its pause now
	began := time.Now()
	c.Log().SetHighWatermark(end + 2)
	g.caughtUp()
	if d := time.Since(began); d > time.Second {
		t.Errorf("read %v after the high watermark moved, with a MaxWait of 3 s", d)
	}
	if got := g.names(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("read %v", got)
	}
}

// ------------------------------------------------- a reader that resumes where it was

// resumeAt starts a reader on c at the position given (as a restart of Koncierge does), the capture
// of the last position being at `at`.
func resumeAt(t *testing.T, c *metalogtest.Controller, pos metalog.Position, at time.Time) *rig {
	t.Helper()
	return startTuned(t, func(o *metalog.Options) { o.From, o.FromAt = &pos, at }, c)
}

// A reader given a position reads the log from there to its end: what was written while nobody
// read comes through, in order, once, and nothing before the position is read again.
func TestAReaderResumesWhereItWasGiven(t *testing.T) {
	t.Parallel()
	c := newController(t)
	pos := metalog.Position{Offset: c.Log().End(), Epoch: c.Log().Epoch()}
	appendNamed(c.Log(), "down", 3)
	g := resumeAt(t, c, pos, time.Now())
	st := g.caughtUp()
	if got := g.names(); !slices.Equal(got, []string{"down0", "down1", "down2"}) {
		t.Errorf("read %v, want what was written after the position", got)
	}
	if st.Gaps != 0 || st.Next != c.Log().End() || st.Delivered.Offset != st.Next {
		t.Errorf("status %+v", st)
	}
	appendNamed(c.Log(), "up", 1)
	g.caughtUp()
	if got := g.names(); !slices.Equal(got, []string{"down0", "down1", "down2", "up0"}) {
		t.Errorf("read %v", got)
	}
}

// A position in the middle of what was written is read from there, and the changes it hands
// over start at it, never before.
func TestAReaderResumedInTheMiddleReadsTheRestOnce(t *testing.T) {
	t.Parallel()
	c := newController(t)
	appendNamed(c.Log(), "a", 4)
	pos := metalog.Position{Offset: c.Log().End() - 2, Epoch: c.Log().Epoch()}
	g := resumeAt(t, c, pos, time.Now())
	g.caughtUp()
	if got := g.names(); !slices.Equal(got, []string{"a2", "a3"}) {
		t.Errorf("read %v, want a2 and a3", got)
	}
	if got := g.got(); got[0].Offset != pos.Offset {
		t.Errorf("first change at %d, want %d", got[0].Offset, pos.Offset)
	}
}

// What the Sink has not returned from is not delivered: the position that a restart reads
// never stands past a record that the caller did not receive.
func TestTheDeliveredPositionWaitsForTheSink(t *testing.T) {
	t.Parallel()
	c := newController(t)
	pos := metalog.Position{Offset: c.Log().End(), Epoch: c.Log().Epoch()}
	appendNamed(c.Log(), "held", 2)
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	g := startTuned(t, func(o *metalog.Options) {
		o.From = &pos
		sink := o.Sink
		o.Sink = func(cs []metalog.Change) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
			sink(cs)
		}
	}, c)
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatalf("the sink was never called: %+v", g.r.Status())
	}
	st := g.r.Status()
	if st.Next != pos.Offset+2 || st.Delivered.Offset != pos.Offset {
		t.Errorf("status %+v: the reader has read to %d, and has delivered nothing since %d", st, pos.Offset+2, pos.Offset)
	}
	close(release)
	g.caughtUp()
	if st := g.r.Status(); st.Delivered.Offset != pos.Offset+2 || st.Delivered.Epoch != c.Log().Epoch() {
		t.Errorf("status %+v", st)
	}
}

// A position that a snapshot has purged is a loss, by the path of any other: one gap, told from the
// instant the position was kept, the reading goes on from the high watermark with what follows.
func TestAPurgedPositionIsAGapFromTheLastCapture(t *testing.T) {
	t.Parallel()
	c := newController(t)
	pos := metalog.Position{Offset: c.Log().End(), Epoch: c.Log().Epoch()}
	appendNamed(c.Log(), "purged", 3)
	c.Log().TrimBefore(c.Log().End())
	at := time.Now().Add(-time.Minute)
	g := resumeAt(t, c, pos, at)
	st := g.caughtUp()
	if st.Gaps != 1 || st.LastGap.FromOffset != pos.Offset || st.LastGap.ToOffset != c.Log().End() || !st.LastGap.From.Equal(at) {
		t.Errorf("gap %+v (%d), want offsets %d to %d from %v", st.LastGap, st.Gaps, pos.Offset, c.Log().End(), at)
	}
	if got := g.got(); len(got) != 0 {
		t.Errorf("records of the purged stretch were handed over: %+v", got)
	}
	appendNamed(c.Log(), "after", 1)
	g.caughtUp()
	if got := g.names(); !slices.Equal(got, []string{"after0"}) {
		t.Errorf("read %v after the gap", got)
	}
}

// A position that the log does not know (it ends before it, or it knows no such epoch: another
// cluster at the address, a log formatted again) is a loss too, not an error tried again for ever.
func TestAPositionTheLogDoesNotKnowIsAGap(t *testing.T) {
	t.Parallel()
	for name, mk := range map[string]func(*metalogtest.Log) metalog.Position{
		"beyond the end": func(l *metalogtest.Log) metalog.Position {
			return metalog.Position{Offset: l.End() + 50, Epoch: l.Epoch()}
		},
		"an epoch above the one of the quorum": func(l *metalogtest.Log) metalog.Position {
			return metalog.Position{Offset: l.End(), Epoch: l.Epoch() + 3}
		},
		"an epoch the log never had": func(l *metalogtest.Log) metalog.Position {
			return metalog.Position{Offset: l.End(), Epoch: 0} // below every epoch of the log
		},
		"an epoch that Kafka refuses": func(l *metalogtest.Log) metalog.Position {
			return metalog.Position{Offset: l.End(), Epoch: -1} // INVALID_REQUEST from the Fetch, whatever the quorum says
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newController(t)
			pos := mk(c.Log())
			g := resumeAt(t, c, pos, time.Now())
			st := g.caughtUp()
			if st.Gaps != 1 || st.LastGap.FromOffset != pos.Offset || st.LastGap.ToOffset != c.Log().End() || st.Errors != 0 {
				t.Errorf("status %+v, want one gap from %d to %d and no error", st, pos.Offset, c.Log().End())
			}
			appendNamed(c.Log(), "after", 1)
			g.caughtUp()
			if got := g.names(); !slices.Equal(got, []string{"after0"}) {
				t.Errorf("read %v after the gap", got)
			}
		})
	}
}

// A leader just elected has no high watermark yet: a position of a log formatted again under the same identifier (an
// epoch above that of the quorum) is judged when it has one, not left to INVALID_REQUEST tried again for ever.
func TestAPositionAboveTheQuorumIsAGapEvenIfTheLeaderHadNoHighWatermarkAtFirst(t *testing.T) {
	t.Parallel()
	c := newController(t)
	pos := metalog.Position{Offset: c.Log().End(), Epoch: c.Log().Epoch() + 3}
	c.NoHighWatermark(true)
	g := resumeAt(t, c, pos, time.Now())
	g.until("a Fetch to be answered", func() bool { return c.Count(kmsg.Fetch) > 0 })
	time.Sleep(3 * testRetry) // a few tries with no high watermark
	c.NoHighWatermark(false)
	st := g.caughtUp()
	if st.Gaps != 1 || st.LastGap.FromOffset != pos.Offset || st.LastGap.ToOffset != c.Log().End() {
		t.Errorf("status %+v, want one gap from %d to %d", st, pos.Offset, c.Log().End())
	}
	appendNamed(c.Log(), "after", 1)
	g.caughtUp()
	if got := g.names(); !slices.Equal(got, []string{"after0"}) {
		t.Errorf("read %v after the gap", got)
	}
}
