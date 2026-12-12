package schemalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// memTopic is a partition in memory.
type memTopic struct {
	mu    sync.Mutex
	recs  []source.Record
	start int64
	err   error
	scans []int64 // the offsets the scans began at
}

func (m *memTopic) add(key, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := source.Record{Offset: m.start + int64(len(m.recs)), Timestamp: 1_700_000_000_000 + int64(len(m.recs))*1000, Key: []byte(key)}
	if value != "" {
		r.Value = []byte(value)
	}
	m.recs = append(m.recs, r)
}

func (m *memTopic) Bounds(context.Context, string) (int64, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, 0, m.err
	}
	return m.start, m.start + int64(len(m.recs)), nil
}

func (m *memTopic) Scan(_ context.Context, _ string, _ int32, from int64, fn func(source.Record) bool) error {
	m.mu.Lock()
	recs := append([]source.Record(nil), m.recs...)
	m.scans = append(m.scans, from)
	m.mu.Unlock()
	for _, r := range recs {
		if r.Offset >= from && !fn(r) {
			return nil
		}
	}
	return nil
}

func schemaKey(subject string, v int) string {
	return fmt.Sprintf(`{"keytype":"SCHEMA","subject":%q,"version":%d,"magic":1}`, subject, v)
}

func schemaValue(subject string, v, id int, text string) string {
	return fmt.Sprintf(`{"subject":%q,"version":%d,"id":%d,"schema":%q,"deleted":false}`, subject, v, id, text)
}

type collected struct {
	mu      sync.Mutex
	changes []Change
	next    int64
	batches int
}

func (c *collected) sink(_ context.Context, b Batch) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changes = append(c.changes, b.Changes...)
	c.next, c.batches = b.Next, c.batches+1
	return nil
}

func (c *collected) n() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.changes) }

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("not reached: %s", what)
}

func start(t *testing.T, sc Scanner, next int64, clk clock.Clock, c *collected) *Reader {
	t.Helper()
	r := NewReader(sc, "_schemas", next, clk, c.sink)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return r
}

// The topic is read to its end, then looked at again after the pause, and what was written meanwhile is read from the offset kept.
func TestReaderReadsToTheEndThenFollows(t *testing.T) {
	m := &memTopic{}
	m.add(`{"keytype":"NOOP","magic":0}`, "")
	m.add(schemaKey("orders", 1), schemaValue("orders", 1, 1, "{}"))
	m.add(schemaKey("orders", 2), schemaValue("orders", 2, 2, "{}"))
	clk := clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC))
	c := &collected{}
	r := start(t, m, 0, clk, c)
	eventually(t, "live", func() bool { return r.Status().State == Live })
	st := r.Status()
	if c.n() != 2 || st.Next != 3 || st.End != 3 || st.Skipped[SkipNoop] != 1 || st.Records != 3 || c.next != 3 {
		t.Errorf("%+v %d %d", st, c.n(), c.next)
	}
	if c.changes[1].Prev == nil || c.changes[1].Prev.Version != 1 || c.changes[0].Prev != nil {
		t.Errorf("the version before: %+v", c.changes)
	}
	m.add(schemaKey("orders", 3), schemaValue("orders", 3, 3, "{}"))
	clk.Advance(pollEvery)
	eventually(t, "the third version", func() bool { return c.n() == 3 })
	if got := m.scans; len(got) != 2 || got[1] != 3 {
		t.Errorf("the second scan began at %v, want 3", got)
	}
	clk.Advance(pollEvery) // nothing new: no scan at all
	eventually(t, "a pass", func() bool { return r.Status().State == Live })
	time.Sleep(50 * time.Millisecond)
	if len(m.scans) != 2 {
		t.Errorf("a scan with nothing new: %v", m.scans)
	}
}

// A reading that resumes at the offset kept does not read what lies before it; a log start past it begins again at the start.
func TestReaderResumesAtTheOffsetKept(t *testing.T) {
	m := &memTopic{}
	for v := 1; v <= 5; v++ {
		m.add(schemaKey("s", v), schemaValue("s", v, v, "{}"))
	}
	c := &collected{}
	r := start(t, m, 3, clock.NewManual(time.Now()), c)
	eventually(t, "live", func() bool { return r.Status().State == Live })
	if c.n() != 2 || c.changes[0].Version != 4 {
		t.Errorf("%+v", c.changes)
	}
	m2 := &memTopic{start: 100}
	m2.add(schemaKey("s", 9), schemaValue("s", 9, 9, "{}"))
	c2 := &collected{}
	r2 := start(t, m2, 3, clock.NewManual(time.Now()), c2)
	eventually(t, "live", func() bool { return r2.Status().State == Live })
	if c2.n() != 1 || r2.Status().Next != 101 {
		t.Errorf("%+v", r2.Status())
	}
}

// 50,000 records of a hundred subjects: the reader keeps the last text of each subject and no more.
func TestReaderKeepsNoMoreThanTheLastTextOfEachSubject(t *testing.T) {
	text := strings.Repeat("x", 2000)
	m := &memTopic{}
	for i := 0; i < 50_000; i++ {
		s := fmt.Sprintf("s%d", i%100)
		m.add(schemaKey(s, i/100+1), schemaValue(s, i/100+1, i, text))
	}
	c := &collected{}
	r := start(t, m, 0, clock.NewManual(time.Now()), c)
	for deadline := time.Now().Add(90 * time.Second); r.Status().State != Live && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
	}
	if c.n() != 50_000 || c.batches < 100 {
		t.Errorf("%d changes in %d batches", c.n(), c.batches)
	}
	if got := r.Retained(); got != 100*len(text) {
		t.Errorf("retained %d, want %d", got, 100*len(text))
	}
	if p := c.changes[49_999].Prev; p == nil || p.Version != 499 {
		t.Errorf("%+v", p)
	}
}

// A refusal is asked again after its long pause only, and a right given in between is found by that retry.
func TestReaderDeniedThenAllowed(t *testing.T) {
	m := &memTopic{err: kerr.TopicAuthorizationFailed}
	m.add(schemaKey("s", 1), schemaValue("s", 1, 1, "{}"))
	clk := clock.NewManual(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC))
	c := &collected{}
	r := start(t, m, 0, clk, c)
	eventually(t, "denied", func() bool { return r.Status().State == Denied })
	if st := r.Status(); st.DeniedAt.IsZero() || st.Error == "" {
		t.Errorf("%+v", st)
	}
	clk.Advance(errorRetry + pollEvery) // not the pause of a refusal
	time.Sleep(50 * time.Millisecond)
	if r.Status().State != Denied {
		t.Errorf("%+v", r.Status())
	}
	m.mu.Lock()
	m.err = nil
	m.mu.Unlock()
	clk.Advance(deniedRetry)
	eventually(t, "live", func() bool { return r.Status().State == Live })
	if c.n() != 1 || r.Status().Error != "" {
		t.Errorf("%+v", r.Status())
	}
}

// Another error is tried again at 30 s, and a sink that fails leaves the offset where it was.
func TestReaderOtherErrorAndFailingSink(t *testing.T) {
	m := &memTopic{err: errors.New("connection refused")}
	m.add(schemaKey("s", 1), schemaValue("s", 1, 1, "{}"))
	clk := clock.NewManual(time.Now())
	c := &collected{}
	fail := true
	var mu sync.Mutex
	r := NewReader(m, "_schemas", 0, clk, func(ctx context.Context, b Batch) error {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return errors.New("disk full")
		}
		return c.sink(ctx, b)
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	eventually(t, "failing", func() bool { return r.Status().State == Failing })
	m.mu.Lock()
	m.err = nil
	m.mu.Unlock()
	clk.Advance(errorRetry)
	eventually(t, "failing on the sink", func() bool { return r.Status().Error == "disk full" })
	if r.Status().Next != 0 {
		t.Errorf("moved past what the sink refused: %+v", r.Status())
	}
	mu.Lock()
	fail = false
	mu.Unlock()
	clk.Advance(errorRetry)
	eventually(t, "live", func() bool { return r.Status().State == Live })
	if c.n() != 1 {
		t.Errorf("%d", c.n())
	}
}

// A topic that the cluster says it does not have is said so, not as a cluster that did not answer; it is read when it appears. A
// cluster that does not answer is failing since the first failure, not the last.
func TestReaderTopicAbsentThenThereAndTheDateOfAFailure(t *testing.T) {
	m := &memTopic{err: fmt.Errorf("%w: _schemas", ErrAbsent)}
	clk := clock.NewManual(time.Now())
	c := &collected{}
	r := start(t, m, 0, clk, c)
	eventually(t, "absent", func() bool { return r.Status().State == Absent })
	m.mu.Lock()
	m.err = errors.New("connection refused")
	m.mu.Unlock()
	clk.Advance(errorRetry)
	eventually(t, "failing", func() bool { return r.Status().State == Failing })
	first := r.Status().FailedAt
	if first.IsZero() {
		t.Fatal("no date for the failure")
	}
	clk.Advance(errorRetry)
	eventually(t, "failing again", func() bool { return !r.Status().ErrorAt.Equal(first) })
	if got := r.Status().FailedAt; !got.Equal(first) {
		t.Errorf("the failure moved from %v to %v", first, got)
	}
	m.mu.Lock()
	m.err = nil
	m.mu.Unlock()
	m.add(schemaKey("s", 1), schemaValue("s", 1, 1, "{}"))
	clk.Advance(errorRetry)
	eventually(t, "live", func() bool { return r.Status().State == Live })
}

// On a cluster that has no such topic the error of the listing is the absence, which the screen says.
func TestScannerSaysAnAbsentTopic(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "other"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := source.NewKafka(cl, source.KafkaOptions{})
	t.Cleanup(k.Close)
	if _, _, err := (SourceScanner{S: k}).Bounds(context.Background(), "_schemas"); !errors.Is(err, ErrAbsent) {
		t.Errorf("%v", err)
	}
}

func TestReaderWithNoTopicIsOff(t *testing.T) {
	r := NewReader(&memTopic{}, "", 0, clock.Real{}, func(context.Context, Batch) error { t.Error("read"); return nil })
	r.Run(context.Background())
	if r.Status().State != Off {
		t.Error(r.Status())
	}
}

// On a cluster with ACLs: without the right the reader is denied and asks again by itself; once the right is given it reads.
func TestReaderOnKfakeWithAnACL(t *testing.T) {
	oldD, oldE, oldP := deniedRetry, errorRetry, pollEvery
	deniedRetry, errorRetry, pollEvery = 400*time.Millisecond, 400*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { deniedRetry, errorRetry, pollEvery = oldD, oldE, oldP })
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "_schemas"), kfake.EnableACLs(), kfake.EnableSASL(),
		kfake.Superuser("PLAIN", "root", "root"), kfake.User("PLAIN", "app", "pw"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	root, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.SASL(plain.Auth{User: "root", Pass: "root"}.AsMechanism()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	write := func(v int) {
		t.Helper()
		rec := &kgo.Record{Topic: "_schemas", Partition: 0, Key: []byte(schemaKey("orders", v)), Value: []byte(schemaValue("orders", v, v, "{}"))}
		if err := root.ProduceSync(context.Background(), rec).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	write(1)
	write(2)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs(), SASL: config.SASL{Mechanism: "PLAIN", Username: "app", Password: "pw"}})
	if err != nil {
		t.Fatal(err)
	}
	k := source.NewKafka(cl, source.KafkaOptions{})
	t.Cleanup(k.Close)
	c := &collected{}
	r := start(t, SourceScanner{S: k}, 0, clock.Real{}, c)
	eventually(t, "the refusal", func() bool { return r.Status().State == Denied })
	b := kadm.NewACLs().Allow("User:app").ResourcePatternType(kadm.ACLPatternLiteral).Topics("_schemas").Operations(kadm.OpRead, kadm.OpDescribe)
	if _, err := kadm.NewClient(root).CreateACLs(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	eventually(t, "live", func() bool { return r.Status().State == Live })
	if c.n() != 2 || r.Status().Next != 2 {
		t.Errorf("%d %+v", c.n(), r.Status())
	}
	write(3)
	eventually(t, "the record written after", func() bool { return c.n() == 3 })
}
