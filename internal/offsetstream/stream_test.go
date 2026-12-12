package offsetstream

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// Every commit written in the topic after the start is counted, in the right
// group, whatever the value version.
func TestEveryCommitWrittenInTheTopicIsCounted(t *testing.T) {
	f := newFakeCluster(t)
	s := f.start(Options{})
	ready(t, s)

	const groups, perGroup = 8, 150
	at := time.Now().Add(-time.Minute)
	var recs []*kgo.Record
	for i := 0; i < perGroup; i++ {
		for g := 0; g < groups; g++ {
			recs = append(recs, commitRecord(fmt.Sprintf("group-%d", g), fmt.Sprintf("topic-%d", i%3), int32(i%4), int64(i), at.Add(time.Duration(i)*time.Millisecond), int16(i%5)))
		}
	}
	f.write(recs...)
	eventually(t, "the commits read", func() bool { return s.Status().Commits == groups*perGroup })

	snap := s.Snapshot()
	if len(snap.Groups) != groups {
		t.Fatalf("%d groups", len(snap.Groups))
	}
	for _, g := range snap.Groups {
		var minute uint32
		for _, n := range g.PerMinute {
			minute += n
		}
		if g.CommitsTotal != perGroup || g.Partitions != 12 || minute != perGroup {
			t.Errorf("%s: %d commits, %d in the window, %d partitions", g.Name, g.CommitsTotal, minute, g.Partitions)
		}
		commits, ok := s.Commits(g.Name)
		if !ok || len(commits) != 12 {
			t.Fatalf("%s: %v %+v", g.Name, ok, commits)
		}
	}
	// the last commit of topic-2, partition 1 is the one of i = 149 (149 % 3 = 2, 149 % 4 = 1)
	commits, _ := s.Commits("group-0")
	for _, c := range commits {
		if c.Topic == "topic-2" && c.Partition == 1 && c.Offset != 149 {
			t.Errorf("last offset %d, want 149", c.Offset)
		}
	}
	if st := s.Status(); st.State != Live || st.Records != groups*perGroup || st.Lag != 0 || st.LastRecordAt.IsZero() {
		t.Errorf("status: %+v", st)
	}
}

// The stream starts from the end: what was written before it started belongs to
// the other sources, what comes after is its.
func TestTheStreamStartsFromTheEndOfTheTopic(t *testing.T) {
	f := newFakeCluster(t)
	f.write(commitRecord("before", "t", 0, 1, time.Now(), 3), groupRecord("before", 1, time.Now(), 3, testMember{id: "m1", topic: "t"}))
	s := f.start(Options{})
	ready(t, s)
	f.write(commitRecord("after", "t", 0, 2, time.Now(), 3))
	eventually(t, "the commit read", func() bool { return s.Status().Commits == 1 })
	time.Sleep(200 * time.Millisecond)
	if snap := s.Snapshot(); len(snap.Groups) != 1 || snap.Groups[0].Name != "after" || snap.Status.Records != 1 {
		t.Errorf("snapshot: %+v", snap)
	}
}

// A rebalance provoked in the topic comes out whole: generation, the members
// who came and went, the previous generation, the duration from the states the
// caller saw; and the reference given by Seed is compared, not replaced.
func TestARebalanceWrittenInTheTopicIsReadInTheStream(t *testing.T) {
	f := newFakeCluster(t)
	s := f.start(Options{})
	ready(t, s)
	now := time.Now()
	m1, m2 := testMember{id: "m1", topic: "t", partitions: []int32{0, 1}}, testMember{id: "m2", topic: "t", partitions: []int32{2}}

	s.Seed("g", Membership{Generation: -1, ProtocolType: "consumer", Members: []Member{{ID: "m1"}}}, now.Add(-time.Second))
	s.ObserveState("g", "PreparingRebalance")
	time.Sleep(50 * time.Millisecond)
	f.write(groupRecord("g", 5, time.Now(), 3, m1, m2))
	eventually(t, "the first generation", func() bool { return len(s.RebalancesSince(0)) == 1 })
	f.write(groupRecord("g", 6, time.Now(), 3, m1), commitRecord("g", "t", 0, 10, time.Now(), 3))
	eventually(t, "the second generation", func() bool { return len(s.RebalancesSince(0)) == 2 })

	rb := s.RebalancesSince(0)
	if r := rb[0]; r.Generation != 5 || r.PreviousGeneration != -1 || r.Baseline || ids(r.Joined) != "[m2]" || ids(r.Left) != "[]" ||
		r.Duration < 40*time.Millisecond || r.Duration > 5*time.Second || r.Seq != 1 {
		t.Errorf("first: %+v", r)
	}
	if r := rb[1]; r.Generation != 6 || r.PreviousGeneration != 5 || ids(r.Joined) != "[]" || ids(r.Left) != "[m2]" || r.Duration != 0 || r.Seq != 2 {
		t.Errorf("second: %+v", r)
	}
	if got := s.RebalancesSince(1); len(got) != 1 || got[0].Seq != 2 {
		t.Errorf("since 1: %+v", got)
	}
	g, ok := s.Group("g")
	if !ok || !g.FromStream || g.Generation != 6 || ids(g.Members) != "[m1]" {
		t.Errorf("group: %+v", g)
	}
	if s.Seed("g", Membership{Generation: -1}, time.Now()) {
		t.Error("the stream view was replaced by a seed")
	}
}

// Everything the topic can hold goes through Kafka and the client into the
// counters: commits, keys of other versions, values of unknown versions; the
// tombstones and what cannot be decoded are read and counted among the records.
func TestWhatTheTopicHoldsIsCountedWhateverItIs(t *testing.T) {
	f := newFakeCluster(t)
	s := f.start(Options{})
	ready(t, s)
	now := time.Now()
	bad := groupRecord("bad", 1, now, 3, testMember{id: "m", topic: "t"})
	bad.Value[1] = 8
	good := commitRecord("g", "t", 0, 1, now, 3)
	recs := []*kgo.Record{
		good,
		commitRecord("g", "t", 1, 2, now, 3),
		commitRecord("g", "t", 1, -1, now, 3), // tombstone
		commitRecord("future", "t", 0, 3, now, 7),
		groupRecord("g", 1, now, 4, testMember{id: "m", topic: "t"}),
		bad,
		groupRecord("gone", -1, now, 3),
		{Key: []byte{0, 24, 0, 1, 'g'}, Value: []byte{0, 0, 1}}, // a type of a later Kafka
		{Key: good.Key[:5], Value: good.Value},                  // cut key
	}
	recs[7].Key = append(recs[7].Key, 0, 0, 0, 0)
	// the topic is partitioned by group: the unreadable ones go to the partition of "g"
	f.write(recs...)
	eventually(t, "every record read", func() bool { return s.Status().Records == uint64(len(recs)) })

	st := s.Status()
	if st.Records != 9 || st.Commits != 3 ||
		st.UnknownKeys[24] != 1 || st.UnknownCommitValues[7] != 1 || st.UnknownGroupValues[8] != 1 {
		t.Errorf("status: %+v", st)
	}
	if g, _ := s.Group("future"); !g.CommitsUntracked {
		t.Errorf("future: %+v", g)
	}
	if g, _ := s.Group("bad"); !g.MembersUntracked {
		t.Errorf("bad: %+v", g)
	}
}

// grants gives an account the right to read the topic, as an administrator
// would; root writes the records.
type acls struct {
	f    *fakeCluster
	root *kgo.Client
}

// newACLs makes a cluster where the account app may do nothing, or only describe
// the topic.
func newACLs(t *testing.T, describe bool) *acls {
	t.Helper()
	return newACLsOn(t, describe)
}

// newACLsOn is newACLs with other options of the cluster (more brokers).
func newACLsOn(t *testing.T, describe bool, extra ...kfake.Opt) *acls {
	t.Helper()
	var rights []kfake.ACL
	if describe {
		rights = append(rights, kfake.ACL{Resource: kmsg.ACLResourceTypeTopic, Name: Topic, Pattern: kmsg.ACLResourcePatternTypeLiteral,
			Operation: kmsg.ACLOperationDescribe, Allow: true})
	}
	f := newFakeCluster(t, append([]kfake.Opt{kfake.EnableACLs(), kfake.EnableSASL(), kfake.Superuser("PLAIN", "root", "root"),
		kfake.User("PLAIN", "app", "pw", rights...)}, extra...)...)
	root := f.client(kgo.SASL(plain.Auth{User: "root", Pass: "root"}.AsMechanism()))
	f.writer = root
	return &acls{f: f, root: root}
}

func (a *acls) grantRead(t *testing.T) {
	t.Helper()
	b := kadm.NewACLs().Allow("User:app").ResourcePatternType(kadm.ACLPatternLiteral).Topics(Topic).Operations(kadm.OpRead, kadm.OpDescribe)
	if _, err := kadm.NewClient(a.root).CreateACLs(context.Background(), b); err != nil {
		t.Fatal(err)
	}
}

func fastRetries(t *testing.T) {
	t.Helper()
	oldDenied, oldError, oldProbe := deniedRetry, errorRetry, probeWait
	deniedRetry, errorRetry, probeWait = 400*time.Millisecond, 400*time.Millisecond, 700*time.Millisecond
	t.Cleanup(func() { deniedRetry, errorRetry, probeWait = oldDenied, oldError, oldProbe })
}

// Without Read on the topic Kafka refuses, and the stream says so, without
// hammering the broker; once the right is given, it reads again by itself.
func TestWithoutTheRightToReadTheStateIsDeniedAndComesBackWhenItIsGiven(t *testing.T) {
	fastRetries(t)
	a := newACLs(t, true)
	s := a.f.start(Options{}, kgo.SASL(plain.Auth{User: "app", Pass: "pw"}.AsMechanism()))

	eventually(t, "the refusal", func() bool { return s.Status().State == Denied })
	st := s.Status()
	if st.Error == "" || st.ErrorAt.IsZero() || st.Errors == 0 {
		t.Errorf("status: %+v", st)
	}
	time.Sleep(1200 * time.Millisecond)
	// one refusal per retry (each carries the 50 partitions), not thousands a second
	if st = s.Status(); st.State != Denied || st.Errors > 10 {
		t.Errorf("after 1.2 s: %s, %d errors", st.State, st.Errors)
	}
	if _, ok := s.Commits("g"); ok {
		t.Error("commits of a group nothing was read for")
	}

	a.grantRead(t)
	eventually(t, "the stream live again", func() bool { return s.Status().State == Live })
	a.f.write(commitRecord("g", "t", 0, 5, time.Now(), 3))
	eventually(t, "the commit read", func() bool { return s.Status().Commits == 1 })
	if st = s.Status(); st.State != Live || st.Error == "" {
		t.Errorf("status: %+v", st) // the last error stays as a trace
	}
}

// An account that cannot even describe the topic is refused at the metadata,
// which is the same refusal.
func TestAnAccountThatCannotSeeTheTopicIsDeniedToo(t *testing.T) {
	fastRetries(t)
	a := newACLs(t, false)
	s := a.f.start(Options{}, kgo.SASL(plain.Auth{User: "app", Pass: "pw"}.AsMechanism()))
	eventually(t, "the refusal", func() bool { return s.Status().State == Denied })
	if e := s.Status().Error; !strings.Contains(e, "TOPIC_AUTHORIZATION_FAILED") {
		t.Errorf("error: %q", e)
	}
	a.grantRead(t)
	eventually(t, "the stream live", func() bool { return s.Status().State == Live })
}

// closes calls Close and fails if it does not return: KafkaBeat's stream hung
// at its end.
func closes(t *testing.T, what string, s *Stream) {
	t.Helper()
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: Close did not return", what)
	}
	if st := s.Status().State; st != Closed {
		t.Errorf("%s: state %s after Close", what, st)
	}
}

func TestClosingTheStreamNeverHangs(t *testing.T) {
	t.Run("at once", func(t *testing.T) {
		f := newFakeCluster(t)
		closes(t, "at once", f.start(Options{}))
	})
	t.Run("idle", func(t *testing.T) {
		f := newFakeCluster(t)
		s := f.start(Options{})
		ready(t, s)
		time.Sleep(700 * time.Millisecond) // waiting in a fetch
		closes(t, "idle", s)
	})
	t.Run("twice, from several goroutines", func(t *testing.T) {
		f := newFakeCluster(t)
		s := f.start(Options{})
		ready(t, s)
		var wg sync.WaitGroup
		for i := 0; i < 5; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); s.Close() }()
		}
		wg.Wait()
		closes(t, "twice", s)
	})
	t.Run("records flowing", func(t *testing.T) {
		f := newFakeCluster(t)
		s := f.start(Options{})
		ready(t, s)
		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { // the stream's readers
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					s.Snapshot()
					s.Commits("g0")
				}
			}
		}()
		go func() { // the writer
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
					var recs []*kgo.Record
					for j := 0; j < 500; j++ {
						recs = append(recs, commitRecord(fmt.Sprintf("g%d", j%10), "t", int32(j%5), int64(i*500+j), time.Now(), 3))
						recs[j].Topic, recs[j].Partition = Topic, partitionOf(fmt.Sprintf("g%d", j%10))
					}
					f.writer.ProduceSync(context.Background(), recs...)
				}
			}
		}()
		eventually(t, "records read", func() bool { return s.Status().Commits > 1000 })
		closes(t, "records flowing", s)
		close(stop)
		wg.Wait()
	})
	t.Run("during the wait after a refusal", func(t *testing.T) {
		a := newACLs(t, true) // the wait is 30 s: Close must not sit it out
		s := a.f.start(Options{}, kgo.SASL(plain.Auth{User: "app", Pass: "pw"}.AsMechanism()))
		eventually(t, "the refusal", func() bool { return s.Status().State == Denied })
		closes(t, "refusal", s)
	})
	t.Run("the cluster gone", func(t *testing.T) {
		f := newFakeCluster(t)
		s := f.start(Options{})
		ready(t, s)
		f.fc.Close()
		time.Sleep(300 * time.Millisecond)
		closes(t, "cluster gone", s)
	})
	t.Run("the context ended", func(t *testing.T) {
		f := newFakeCluster(t)
		ctx, cancel := context.WithCancel(context.Background())
		s, err := Start(ctx, []kgo.Opt{kgo.SeedBrokers(f.fc.ListenAddrs()...)}, Options{})
		if err != nil {
			t.Fatal(err)
		}
		ready(t, s)
		cancel()
		eventually(t, "the stream closed", func() bool { return s.Status().State == Closed })
		closes(t, "context ended", s)
	})
}

// Readers of every kind, while the stream reads: the race detector's test.
func TestReadersWorkWhileTheStreamReads(t *testing.T) {
	set(t, &maxGroups, 20)
	f := newFakeCluster(t)
	s := f.start(Options{})
	ready(t, s)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, g := range s.Snapshot().Groups {
					s.Commits(g.Name)
					s.Group(g.Name)
				}
				s.RebalancesSince(0)
				s.Status()
				s.ObserveState("g1", "PreparingRebalance")
				s.Seed("seeded", Membership{Generation: -1}, time.Now())
			}
		}()
	}
	for i := 0; i < 20; i++ {
		var recs []*kgo.Record
		for j := 0; j < 100; j++ {
			g := fmt.Sprintf("g%d", j%25)
			recs = append(recs, commitRecord(g, "t", int32(j%7), int64(j), time.Now(), 3))
			if j%20 == 0 {
				recs = append(recs, groupRecord(g, int32(i*10+j/20+1), time.Now(), 3, testMember{id: "m", topic: "t"}))
			}
		}
		f.write(recs...)
	}
	eventually(t, "records read", func() bool { return s.Status().Commits == 2000 })
	close(stop)
	wg.Wait()
	if st := s.Status(); st.Groups > 20 || st.Dropped.Groups == 0 {
		t.Errorf("status: %+v", st)
	}
}

// On a cluster of several brokers the stream goes live once each broker that
// leads a partition of the topic has answered.
func TestTheStreamOfSeveralBrokersIsLiveWhenEveryLeaderAnswered(t *testing.T) {
	f := newFakeCluster(t, kfake.NumBrokers(3))
	s := f.start(Options{})
	ready(t, s)
	s.st.mu.RLock()
	defer s.st.mu.RUnlock()
	if len(s.st.leaders) != 3 || len(s.st.answered) != 3 || !s.st.positioned {
		t.Errorf("leaders %v, answered %v, positioned %v", s.st.leaders, s.st.answered, s.st.positioned)
	}
}
