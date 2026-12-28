package offsetstream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// commitsOf gives the commits of a group, sorted by topic and partition: the state gives them in no order.
func commitsOf(t *testing.T, st *state, group string) []PartitionCommit {
	t.Helper()
	c, ok := st.commitsOf(group)
	if !ok {
		t.Fatalf("no commits held for %q", group)
	}
	sort.Slice(c, func(i, j int) bool {
		if c[i].Topic != c[j].Topic {
			return c[i].Topic < c[j].Topic
		}
		return c[i].Partition < c[j].Partition
	})
	return c
}

func groupOf(t *testing.T, st *state, group string, now time.Time) GroupInfo {
	t.Helper()
	g, ok := st.group(group, now)
	if !ok {
		t.Fatalf("group %q not held", group)
	}
	return g
}

// The last offset of every commit and the time of the commit are kept, whichever
// version of the value carries them; the time is the one the coordinator wrote
// in the value, the time of the record when the value has none.
func TestTheLastCommitOfEachPartitionIsKeptWhateverTheValueVersion(t *testing.T) {
	st, _ := newTestState()
	at := t0.Add(-time.Minute)
	for v := int16(0); v <= 4; v++ {
		st.feed(t0, commitRecord("g", "t", int32(v), 100+int64(v), at, v))
	}
	// the same partition committed again: the last one wins, even a lower offset (a reset)
	st.feed(t0, commitRecord("g", "t", 0, 90, at.Add(10*time.Second), 3))
	// a value without a time of its own takes the time of its record
	bare := commitRecord("g", "u", 0, 7, at.Add(20*time.Second), 3)
	bare.Value = (&kmsg.OffsetCommitValue{Version: 3, Offset: 7, LeaderEpoch: -1}).AppendTo(nil)
	st.feed(t0, bare)

	want := []PartitionCommit{
		{"t", 0, 90, at.Add(10 * time.Second)}, {"t", 1, 101, at}, {"t", 2, 102, at}, {"t", 3, 103, at}, {"t", 4, 104, at},
		{"u", 0, 7, at.Add(20 * time.Second)},
	}
	got := commitsOf(t, st, "g")
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i].Topic != want[i].Topic || got[i].Partition != want[i].Partition || got[i].Offset != want[i].Offset || !got[i].At.Equal(want[i].At) {
			t.Errorf("commit %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if g := groupOf(t, st, "g", t0); g.CommitsTotal != 7 || g.Partitions != 6 || !g.LastCommit.Equal(at.Add(20*time.Second)) {
		t.Errorf("group: %+v", g)
	}
}

func TestATombstoneRemovesTheOffsetOfThePartitionAndNothingElse(t *testing.T) {
	st, _ := newTestState()
	st.feed(t0, commitRecord("g", "t", 0, 1, t0, 3), commitRecord("g", "t", 1, 2, t0, 3), commitRecord("h", "t", 0, 3, t0, 3))
	st.feed(t0, commitRecord("g", "t", 1, -1, t0, 3), commitRecord("nobody", "t", 0, -1, t0, 3))
	if got := commitsOf(t, st, "g"); len(got) != 1 || got[0].Partition != 0 {
		t.Errorf("g: %+v", got)
	}
	if got := commitsOf(t, st, "h"); len(got) != 1 {
		t.Errorf("h: %+v", got)
	}
	s := st.status(t0)
	if s.Partitions != 2 || s.Commits != 3 || s.Records != 5 {
		t.Errorf("status: %+v", s)
	}
}

// countLog is a slog handler that keeps what it is given.
type countLog struct {
	mu   sync.Mutex
	msgs []string
}

func (l *countLog) Enabled(context.Context, slog.Level) bool { return true }
func (l *countLog) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *countLog) WithGroup(string) slog.Handler            { return l }
func (l *countLog) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	l.msgs = append(l.msgs, r.Message)
	l.mu.Unlock()
	return nil
}

// A value of a version the package does not know makes that group alone
// untracked: its offsets go, its commits are still counted and dated, and the
// version is counted and logged once.
func TestAGroupWithAnUnknownCommitVersionIsLeftToTheOtherSources(t *testing.T) {
	log := &countLog{}
	st, _ := newTestState()
	st.log = slog.New(log)
	st.feed(t0, commitRecord("u", "t", 0, 1, t0, 3), commitRecord("ok", "t", 0, 1, t0, 3))
	st.feed(t0, commitRecord("u", "t", 0, 2, t0.Add(time.Second), 9), commitRecord("u", "t", 1, 2, t0.Add(2*time.Second), 9))
	st.feed(t0, commitRecord("ok", "t", 0, 5, t0.Add(3*time.Second), 3))

	if _, ok := st.commitsOf("u"); ok {
		t.Error("offsets of an untracked group are given")
	}
	u := groupOf(t, st, "u", t0)
	if !u.CommitsUntracked || u.MembersUntracked || u.Partitions != 0 || u.CommitsTotal != 3 || !u.LastCommit.Equal(t0.Add(2*time.Second)) {
		t.Errorf("u: %+v", u)
	}
	if got := commitsOf(t, st, "ok"); len(got) != 1 || got[0].Offset != 5 {
		t.Errorf("ok: %+v", got)
	}
	s := st.status(t0)
	if s.UnknownCommitValues[9] != 2 || s.Partitions != 1 || len(log.msgs) != 1 {
		t.Errorf("status: %+v, %d logs", s, len(log.msgs))
	}
	// a later commit of a known version does not bring it back: the stream missed some
	st.feed(t0, commitRecord("u", "t", 0, 3, t0.Add(4*time.Second), 3))
	if _, ok := st.commitsOf("u"); ok {
		t.Error("an untracked group came back")
	}
	// the end of the group is the end of its untracked state
	st.feed(t0, groupRecord("u", -1, t0.Add(5*time.Second), 3))
	st.feed(t0, commitRecord("u", "t", 0, 4, t0.Add(6*time.Second), 3))
	if got := commitsOf(t, st, "u"); len(got) != 1 || got[0].Offset != 4 {
		t.Errorf("u after its removal: %+v", got)
	}
}

func TestKeysOfOtherVersionsAndRecordsNotDecodableAreCountedAndLeft(t *testing.T) {
	st, _ := newTestState()
	good := commitRecord("g", "t", 0, 1, t0, 3)
	st.feed(t0,
		&kgo.Record{Key: []byte{0, 9, 0, 1, 'g'}, Value: []byte{0, 0, 1}},  // a type that Kafka 4.4 does not have
		&kgo.Record{Key: []byte{0, 24, 0, 1, 'g'}, Value: []byte{0, 0, 1}}, // one that a later Kafka adds
		&kgo.Record{Key: []byte{0xff, 0xff, 0, 0}, Value: []byte{0, 0}},    // a negative version
		&kgo.Record{Key: []byte{1}, Value: []byte{0}},                      // too short for a version
		&kgo.Record{Key: good.Key[:5], Value: good.Value},                  // key cut
		&kgo.Record{Key: good.Key, Value: good.Value[:5]},                  // value cut
		&kgo.Record{Key: good.Key, Value: []byte{0}},                       // too short for a version
		&kgo.Record{Key: []byte{0, 2, 0}, Value: []byte{0, 1}},             // group key cut
		good,
	)
	s := st.status(t0)
	if s.UnknownKeys[9] != 1 || s.UnknownKeys[24] != 1 || s.UnknownKeys[-1] != 1 || s.Commits != 1 || s.Records != 9 {
		t.Errorf("status: %+v", s)
	}
	if got := commitsOf(t, st, "g"); len(got) != 1 {
		t.Errorf("g: %+v", got)
	}
}

// Whatever the versions are, the memory of the counters of versions is bounded.
func TestTheCountersOfUnknownVersionsAreBounded(t *testing.T) {
	st, _ := newTestState()
	for v := 24; v < 24+5*maxVersions; v++ {
		st.feed(t0, &kgo.Record{Key: []byte{byte(v >> 8), byte(v), 0, 0}, Value: []byte{0, 0}})
	}
	s := st.status(t0)
	var total uint64
	for _, n := range s.UnknownKeys {
		total += n
	}
	if len(s.UnknownKeys) > maxVersions+1 || total != 5*maxVersions {
		t.Errorf("%d versions kept, %d records counted", len(s.UnknownKeys), total)
	}
}

func TestEveryCommitIsCountedByMinuteOverTheWindow(t *testing.T) {
	st, _ := newTestState()
	at := func(s string) time.Time {
		ts, err := time.Parse(time.RFC3339, "2026-11-08T"+s+"Z")
		if err != nil {
			t.Fatal(err)
		}
		return ts
	}
	// 20 minutes old (out of the window), then two at 09:58, three at 10:00, and
	// one that claims to be an hour ahead (the broker's clock): dated now
	recs := []*kgo.Record{commitRecord("g", "t", 0, 1, at("09:40:00"), 3)}
	for i := int64(0); i < 2; i++ {
		recs = append(recs, commitRecord("g", "t", 0, 2+i, at("09:58:30"), 3))
	}
	for i := int64(0); i < 3; i++ {
		recs = append(recs, commitRecord("g", "t", 0, 4+i, at("10:00:10"), 3))
	}
	recs = append(recs, commitRecord("g", "t", 0, 7, at("11:00:00"), 3))
	st.feed(t0, recs...)

	g := groupOf(t, st, "g", t0)
	if len(g.PerMinute) != 15 || g.CommitsTotal != 7 {
		t.Fatalf("%d minutes, %d commits: %+v", len(g.PerMinute), g.CommitsTotal, g)
	}
	want := make([]uint32, 15)
	want[12], want[14] = 2, 4 // 09:58 and 10:00
	if fmt.Sprint(g.PerMinute) != fmt.Sprint(want) {
		t.Errorf("per minute: %v, want %v", g.PerMinute, want)
	}
	if !g.LastCommit.Equal(at("10:00:10")) {
		t.Errorf("last commit %s", g.LastCommit)
	}
	// the window slides with the clock, and is empty once it has gone past
	g = groupOf(t, st, "g", t0.Add(5*time.Minute))
	want = make([]uint32, 15)
	want[7], want[9] = 2, 4
	if fmt.Sprint(g.PerMinute) != fmt.Sprint(want) {
		t.Errorf("5 minutes later: %v, want %v", g.PerMinute, want)
	}
	g = groupOf(t, st, "g", t0.Add(20*time.Minute))
	if fmt.Sprint(g.PerMinute) != fmt.Sprint(make([]uint32, 15)) || g.CommitsTotal != 7 {
		t.Errorf("20 minutes later: %v, total %d", g.PerMinute, g.CommitsTotal)
	}
}

func TestTheRateWindowRollsOverAndFollowsTheLimit(t *testing.T) {
	set(t, &rateWindow, 5*time.Minute)
	st, _ := newTestState()
	for i := 0; i < 40; i++ {
		at := t0.Add(time.Duration(i-39) * time.Minute)
		st.feed(t0, commitRecord("g", "t", 0, int64(i), at, 3), commitRecord("g", "t", 0, int64(i), at.Add(time.Second), 3))
	}
	g := groupOf(t, st, "g", t0)
	if fmt.Sprint(g.PerMinute) != "[2 2 2 2 2]" || g.CommitsTotal != 80 {
		t.Errorf("per minute %v, total %d", g.PerMinute, g.CommitsTotal)
	}
}

// The list of a group holds every rebalance of its last hour, and always its last 20; no more than
// MaxRebalances of them.
func TestTheRebalancesOfAnHourAreAllCounted(t *testing.T) {
	for _, tc := range []struct {
		name  string
		made  int
		every time.Duration
		want  int
	}{
		{"60 in an hour", 60, time.Minute, 60},
		{"30 over 30 hours", 30, time.Hour, 20},
		{"over the ceiling in an hour", 250, 10 * time.Second, 200},
	} {
		st, _ := newTestState()
		for i := 1; i <= tc.made; i++ {
			at := t0.Add(-time.Duration(tc.made-i) * tc.every)
			st.feed(t0, groupRecord("g", int32(i), at, 3, testMember{id: "m1", topic: "t", partitions: []int32{0}}))
		}
		got := groupOf(t, st, "g", t0).Rebalances
		if len(got) != tc.want {
			t.Errorf("%s: %d rebalances, want %d", tc.name, len(got), tc.want)
			continue
		}
		if got[0].Generation != int32(tc.made-tc.want+1) || got[len(got)-1].Generation != int32(tc.made) {
			t.Errorf("%s: from generation %d to %d, the oldest first", tc.name, got[0].Generation, got[len(got)-1].Generation)
		}
		if n := st.status(t0).Dropped.Rebalances; n != uint64(tc.made-tc.want) {
			t.Errorf("%s: %d dropped, want %d", tc.name, n, tc.made-tc.want)
		}
	}
}

// What goes over a limit is not followed and is counted; the commits are
// counted all the same.
func TestWhatGoesOverALimitIsCountedAndNotFollowed(t *testing.T) {
	set(t, &maxGroups, 2)
	set(t, &maxPartitions, 3)
	set(t, &maxRebalances, 2)
	st, _ := newTestState()
	for p := int32(0); p < 5; p++ {
		st.feed(t0, commitRecord("a", "t", p, 1, t0, 3))
	}
	st.feed(t0, commitRecord("b", "t", 0, 1, t0, 3), commitRecord("c", "t", 0, 1, t0, 3), commitRecord("c", "t", 1, 1, t0, 3))
	s := st.status(t0)
	if s.Groups != 2 || s.Partitions != 3 || s.Dropped.Groups != 2 || s.Dropped.Partitions != 3 || s.Commits != 8 {
		t.Errorf("status: %+v", s)
	}
	if a := groupOf(t, st, "a", t0); a.CommitsTotal != 5 || a.Partitions != 3 {
		t.Errorf("a: %+v", a)
	}
	// an offset already held is updated at the limit; a tombstone makes room
	st.feed(t0, commitRecord("a", "t", 0, 9, t0, 3))
	if got := commitsOf(t, st, "a"); got[0].Offset != 9 {
		t.Errorf("a: %+v", got)
	}
	st.feed(t0, commitRecord("a", "t", 2, -1, t0, 3), commitRecord("b", "t", 7, 1, t0, 3))
	if b := commitsOf(t, st, "b"); len(b) != 1 || b[0].Partition != 7 {
		t.Errorf("b: %+v", b)
	}

	// the list of rebalances keeps the last ones
	for gen := int32(1); gen <= 5; gen++ {
		st.feed(t0, groupRecord("a", gen, t0.Add(time.Duration(gen)*time.Second), 3, testMember{id: "m1", topic: "t"}))
	}
	a := groupOf(t, st, "a", t0)
	if len(a.Rebalances) != 2 || a.Rebalances[0].Generation != 4 || a.Rebalances[1].Generation != 5 || st.status(t0).Dropped.Rebalances != 3 {
		t.Errorf("rebalances: %+v, dropped %+v", a.Rebalances, st.status(t0).Dropped)
	}
}

func TestAGroupThatHoldsNothingAndIsIdleForAWindowIsForgotten(t *testing.T) {
	st, _ := newTestState()
	st.feed(t0, commitRecord("gone", "t", 0, 1, t0, 3), commitRecord("kept", "t", 0, 1, t0, 3), commitRecord("empty", "t", 0, 1, t0, 3))
	st.feed(t0, commitRecord("gone", "t", 0, -1, t0, 3), commitRecord("empty", "t", 0, -1, t0, 3))
	st.feed(t0, groupRecord("members", 1, t0, 3, testMember{id: "m1", topic: "t"}))
	later := t0.Add(20 * time.Minute)
	st.feed(later, commitRecord("kept", "t", 1, 1, later, 3))
	names := map[string]bool{}
	for _, g := range st.snapshot(later).Groups {
		names[g.Name] = true
	}
	if names["gone"] || names["empty"] || !names["kept"] || !names["members"] || len(names) != 2 {
		t.Errorf("groups held: %v", names)
	}
}

func TestMetadataOfAGroupIsReadOnEveryValueVersion(t *testing.T) {
	for v := int16(0); v <= groupValueMax; v++ {
		st, _ := newTestState()
		members := []testMember{{id: "m1", topic: "orders", partitions: []int32{0, 1}}, {id: "m2", topic: "orders", partitions: []int32{2}}}
		if v >= 3 {
			members[1].instance = "pod-2"
		}
		st.feed(t0, groupRecord("g", 4, t0, v, members...))
		g := groupOf(t, st, "g", t0)
		if !g.FromStream || g.Generation != 4 || g.Protocol != "range" || g.ProtocolType != "consumer" || len(g.Members) != 2 {
			t.Fatalf("v%d: %+v", v, g)
		}
		if m := g.Members[1]; m.ID != "m2" || m.InstanceID != members[1].instance {
			t.Errorf("v%d: member %+v", v, m)
		}
		if len(g.Rebalances) != 1 || g.Rebalances[0].Generation != 4 {
			t.Errorf("v%d: rebalances %+v", v, g.Rebalances)
		}
	}
}

// Metadata of an unknown version leaves that group untracked for its members and
// touches nothing else; the group removal ends it.
func TestAGroupWithMetadataOfAnUnknownVersionIsLeftToTheOtherSources(t *testing.T) {
	st, _ := newTestState()
	bad := groupRecord("u", 1, t0, 3, testMember{id: "m1", topic: "t"})
	bad.Value[0], bad.Value[1] = 0, 9
	st.feed(t0, groupRecord("ok", 1, t0, 3, testMember{id: "m1", topic: "t"}), bad, commitRecord("u", "t", 0, 5, t0, 3))
	u := groupOf(t, st, "u", t0)
	if !u.MembersUntracked || u.CommitsUntracked || u.FromStream || len(u.Members) != 0 {
		t.Errorf("u: %+v", u)
	}
	if got := commitsOf(t, st, "u"); len(got) != 1 {
		t.Errorf("its offsets are still held: %+v", got)
	}
	if st.seed("u", Membership{Generation: -1}, t0, t0) {
		t.Error("a seed was taken for an untracked group")
	}
	if ok := groupOf(t, st, "ok", t0); !ok.FromStream || ok.MembersUntracked {
		t.Errorf("ok: %+v", ok)
	}
	if s := st.status(t0); s.UnknownGroupValues[9] != 1 {
		t.Errorf("status: %+v", s)
	}
	st.feed(t0, groupRecord("u", -1, t0, 3))
	st.feed(t0, groupRecord("u", 2, t0, 3, testMember{id: "m1", topic: "t"}))
	if u := groupOf(t, st, "u", t0); u.MembersUntracked || !u.FromStream || u.Generation != 2 {
		t.Errorf("u after its removal: %+v", u)
	}
}

func ids(ms []Member) string {
	s := make([]string, len(ms))
	for i, m := range ms {
		s[i] = m.ID
	}
	return fmt.Sprint(s)
}

// A new generation is a rebalance, with who came and who went; the same
// generation again is no rebalance (a static member replaced); a static member
// that restarts under a new member id has not left.
func TestANewGenerationIsARebalanceAndTheSameGenerationIsNot(t *testing.T) {
	st, _ := newTestState()
	m1 := testMember{id: "m1", topic: "t", partitions: []int32{0, 1}}
	m2 := testMember{id: "m2", instance: "pod-2", topic: "t", partitions: []int32{2}}
	m2b := testMember{id: "m2-restarted", instance: "pod-2", topic: "t", partitions: []int32{2}}
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

	st.feed(t0, groupRecord("g", 1, at(1), 3, m1))
	st.feed(t0, groupRecord("g", 2, at(10), 3, m1, m2))
	st.feed(t0, groupRecord("g", 2, at(20), 3, m1, m2b)) // static member replaced: no rebalance
	st.feed(t0, groupRecord("g", 3, at(30), 3, m1, m2b)) // new generation, same members
	st.feed(t0, groupRecord("g", 4, at(40), 3, m1))
	st.feed(t0, groupRecord("g", 1, at(50), 3, m2)) // removed and made again

	g := groupOf(t, st, "g", t0)
	if len(g.Rebalances) != 5 {
		t.Fatalf("rebalances %d", len(g.Rebalances))
	}
	type want struct {
		gen, prev    int32
		baseline     bool
		joined, left string
		members      int
	}
	for i, w := range []want{
		{1, -1, true, "[m1]", "[]", 1},
		{2, 1, false, "[m2]", "[]", 2},
		{3, 2, false, "[]", "[]", 2},
		{4, 3, false, "[]", "[m2-restarted]", 1},
		{1, 4, false, "[m2]", "[m1]", 1},
	} {
		r := g.Rebalances[i]
		if r.Generation != w.gen || r.PreviousGeneration != w.prev || r.Baseline != w.baseline || ids(r.Joined) != w.joined || ids(r.Left) != w.left || r.Members != w.members {
			t.Errorf("rebalance %d: %+v, want %+v", i, r, w)
		}
		if r.Seq != uint64(i+1) || r.Group != "g" || r.Protocol != "range" {
			t.Errorf("rebalance %d: seq %d group %q protocol %q", i, r.Seq, r.Group, r.Protocol)
		}
	}
	if r := g.Rebalances[1]; r.Joined[0].InstanceID != "pod-2" || !r.At.Equal(at(10)) {
		t.Errorf("who joined: %+v at %s", r.Joined[0], r.At)
	}
	// the membership is the last one written, rewrites included
	if g.Generation != 1 || ids(g.Members) != "[m2]" {
		t.Errorf("membership: %+v", g.Membership)
	}
}

func TestRebalancesSinceGivesWhatCameAfterTheLastOneTaken(t *testing.T) {
	st, _ := newTestState()
	for i := 0; i < 3; i++ {
		for _, g := range []string{"a", "b"} {
			st.feed(t0, groupRecord(g, int32(i+1), t0.Add(time.Duration(i)*time.Second), 3, testMember{id: "m", topic: "t"}))
		}
	}
	all := st.rebalancesSince(0)
	if len(all) != 6 {
		t.Fatalf("%d rebalances", len(all))
	}
	for i, r := range all {
		if r.Seq != uint64(i+1) {
			t.Errorf("rebalance %d has the seq %d", i, r.Seq)
		}
	}
	if got := st.rebalancesSince(4); len(got) != 2 || got[0].Seq != 5 || got[1].Seq != 6 {
		t.Errorf("since 4: %+v", got)
	}
	if got := st.rebalancesSince(6); len(got) != 0 {
		t.Errorf("since 6: %+v", got)
	}
}

// The duration of a rebalance is read from the states the caller saw: from the
// first time it saw the group under way to the record of the new generation. It
// is a lower bound, and absent when nothing was seen.
func TestTheDurationOfARebalanceComesFromTheStatesSeen(t *testing.T) {
	st, _ := newTestState()
	m := testMember{id: "m1", topic: "t"}
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

	st.observe("g", "Stable", at(0))
	st.feed(t0, groupRecord("g", 1, at(1), 3, m))
	st.observe("g", "PreparingRebalance", at(10))
	st.observe("g", "CompletingRebalance", at(15))
	st.feed(t0, groupRecord("g", 2, at(18), 3, m))
	st.observe("g", "Stable", at(20))
	st.feed(t0, groupRecord("g", 3, at(30), 3, m)) // nobody saw this one under way

	// a rebalance seen under way, then not seen for longer than the grace: forgotten
	st.observe("g", "PreparingRebalance", at(100))
	st.observe("g", "Stable", at(100+int(stateGrace/time.Second)+1))
	st.feed(at(400), groupRecord("g", 4, at(400), 3, m))

	// seen under way after the record that ends it was written: not its duration
	st.observe("g", "PreparingRebalance", at(500))
	st.feed(at(500), groupRecord("g", 5, at(499), 3, m))

	// a group the stream has not read yet can be seen under way
	st.observe("new", "PreparingRebalance", at(600))
	st.feed(at(609), groupRecord("new", 1, at(609), 3, m))

	g := groupOf(t, st, "g", t0)
	var got []time.Duration
	for _, r := range g.Rebalances {
		got = append(got, r.Duration)
	}
	if fmt.Sprint(got) != fmt.Sprint([]time.Duration{0, 8 * time.Second, 0, 0, 0}) {
		t.Errorf("durations: %v", got)
	}
	if n := groupOf(t, st, "new", t0).Rebalances[0]; n.Duration != 9*time.Second {
		t.Errorf("new: %+v", n)
	}
}

// A group described by another source before the stream read it is a reference:
// the next generation is compared with it. What the stream read is never
// replaced by a seed, and a record written before the seed is already in it.
func TestASeedIsTheReferenceUntilTheStreamHasReadTheGroup(t *testing.T) {
	st, _ := newTestState()
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	m1, m2 := testMember{id: "m1", topic: "t"}, testMember{id: "m2", topic: "t"}
	seed := func(g string, s int, ids ...string) bool {
		m := Membership{Generation: -1, ProtocolType: "consumer", Protocol: "range"}
		for _, id := range ids {
			m.Members = append(m.Members, Member{ID: id})
		}
		return st.seed(g, m, at(s), at(s))
	}

	if !seed("a", 0, "m1") {
		t.Fatal("seed refused")
	}
	a := groupOf(t, st, "a", t0)
	if !a.Seeded || a.FromStream || ids(a.Members) != "[m1]" || len(a.Rebalances) != 0 {
		t.Errorf("a seeded: %+v", a)
	}
	st.feed(t0, groupRecord("a", 7, at(5), 3, m1, m2))
	a = groupOf(t, st, "a", t0)
	if a.Seeded || !a.FromStream || len(a.Rebalances) != 1 {
		t.Fatalf("a after the record: %+v", a)
	}
	if r := a.Rebalances[0]; r.Baseline || r.PreviousGeneration != -1 || ids(r.Joined) != "[m2]" || ids(r.Left) != "[]" || r.Generation != 7 {
		t.Errorf("a rebalance: %+v", r)
	}
	if seed("a", 10, "other") {
		t.Error("a seed replaced what the stream read")
	}
	if a = groupOf(t, st, "a", t0); ids(a.Members) != "[m1 m2]" {
		t.Errorf("a members: %v", a.Members)
	}

	// a record written before the seed was taken is already in the seed
	seed("b", 10, "m1")
	st.feed(t0, groupRecord("b", 3, at(5), 3, m1, m2))
	b := groupOf(t, st, "b", t0)
	if len(b.Rebalances) != 0 || !b.FromStream || b.Generation != 3 || b.Seeded {
		t.Errorf("b: %+v", b)
	}
	// seeded again before the stream read anything: the new reference replaces the old
	seed("c", 0, "m1")
	seed("c", 4, "m1", "m2")
	st.feed(t0, groupRecord("c", 2, at(9), 3, m1))
	if c := groupOf(t, st, "c", t0); len(c.Rebalances) != 1 || ids(c.Rebalances[0].Left) != "[m2]" {
		t.Errorf("c: %+v", c.Rebalances)
	}
}

func TestTheLagIsWhatIsLeftToReadAgainstTheLastStableOffset(t *testing.T) {
	st, _ := newTestState()
	rec := func(o int64) *kgo.Record {
		r := commitRecord("g", "t", 0, 1, t0, 3)
		r.Offset = o
		return r
	}
	st.apply(3, []*kgo.Record{rec(10), rec(11)}, 20, t0) // 8 left to read
	st.apply(4, []*kgo.Record{rec(5)}, 6, t0)            // caught up
	if s := st.status(t0); s.Lag != 8 {
		t.Errorf("lag %d", s.Lag)
	}
	st.apply(3, []*kgo.Record{rec(12), rec(19)}, 20, t0)
	if s := st.status(t0); s.Lag != 0 {
		t.Errorf("lag %d", s.Lag)
	}
	if s := st.status(t0.Add(time.Minute)); !s.LastRecordAt.Equal(t0) {
		t.Errorf("last record at %s", s.LastRecordAt)
	}
}

func TestIsDeniedTellsTheRefusalToReadAndNothingElse(t *testing.T) {
	for err, want := range map[error]bool{
		kerr.TopicAuthorizationFailed:                                         true,
		kerr.ClusterAuthorizationFailed:                                       true,
		fmt.Errorf("__consumer_offsets/3: %w", kerr.TopicAuthorizationFailed): true,
		errors.Join(errors.New("x"), kerr.TopicAuthorizationFailed):           true,
		kerr.GroupAuthorizationFailed:                                         false,
		kerr.UnknownTopicOrPartition:                                          false,
		kerr.SaslAuthenticationFailed:                                         false,
		context.DeadlineExceeded:                                              false,
		errors.New("TOPIC_AUTHORIZATION_FAILED"):                              false,
	} {
		if isDenied(err) != want {
			t.Errorf("isDenied(%v) = %v", err, !want)
		}
	}
}

// The state of the stream follows what it received: starting until the first
// answer, refused or failing after an error until a retry has gone a whole probe
// without one, failing when the answers stop.
func TestTheStateFollowsTheAnswersAndTheErrors(t *testing.T) {
	st, clk := newTestState()
	at := func() State { return st.stateAt(clk.Now()) }
	check := func(what string, want State) {
		t.Helper()
		if got := at(); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	denied := []kgo.FetchError{{Topic: Topic, Partition: 3, Err: kerr.TopicAuthorizationFailed}}
	other := []kgo.FetchError{{Topic: Topic, Partition: 3, Err: kerr.OffsetOutOfRange}}

	check("at start", Starting)
	clk.Advance(stallAfter + time.Second)
	check("never answered", Failing)

	st.setLeaders(nil)
	st.fetched(clk.Now(), 1)
	check("answered", Live)
	clk.Advance(stallAfter + time.Second)
	check("answers stopped", Failing)

	st.fetched(clk.Now(), 1)
	if !st.fail(denied, clk.Now()) {
		t.Error("the refusal was not told")
	}
	check("refused", Denied)
	clk.Advance(deniedRetry)
	st.probe(clk.Now())
	check("retrying", Denied)
	st.fetched(clk.Now().Add(time.Millisecond), 1)
	clk.Advance(probeWait - time.Millisecond)
	check("a probe not over", Denied)
	clk.Advance(2 * time.Millisecond)
	check("a probe without error", Live)

	st.fail(other, clk.Now())
	check("another error", Failing)
	clk.Advance(errorRetry)
	st.probe(clk.Now())
	clk.Advance(time.Millisecond)
	st.fetched(clk.Now(), 1)
	st.fail(denied, clk.Now()) // the retry fails again, and it is a refusal now
	clk.Advance(probeWait + time.Second)
	check("retry failed again", Denied)

	if s := st.status(clk.Now()); s.Errors != 3 || s.Error == "" || s.ErrorAt.IsZero() {
		t.Errorf("status: %+v", s)
	}
	st.close()
	check("closed", Closed)
}

// The number of allocations of a commit that updates a partition already held
// is zero: the stream reads every commit of a large estate.
func TestReadingACommitOfAKnownPartitionAllocatesNothing(t *testing.T) {
	st, _ := newTestState()
	rec := commitRecord("payments-consumer", "payments.events", 17, 12345, t0, 3)
	st.feed(t0, rec)
	nowMs := t0.UnixMilli()
	if n := testing.AllocsPerRun(1000, func() { st.applyOne(rec, nowMs) }); n != 0 {
		t.Errorf("%v allocations per commit", n)
	}
	if g := groupOf(t, st, "payments-consumer", t0); g.CommitsTotal < 1000 {
		t.Errorf("the commits were not applied: %d", g.CommitsTotal)
	}
}

// Readers never wait for a whole fetch and never see a half-applied one; the race
// detector checks the rest.
func TestReadersAndTheReadingLoopCanRunTogether(t *testing.T) {
	set(t, &maxGroups, 50)
	set(t, &maxPartitions, 400)
	set(t, &maxRebalances, 3)
	st, _ := newTestState()
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				snap := st.snapshot(t0)
				for _, g := range snap.Groups {
					st.commitsOf(g.Name)
					st.group(g.Name, t0)
				}
				st.rebalancesSince(0)
				st.observe("g3", "PreparingRebalance", t0)
				st.seed("seeded", Membership{Generation: -1}, t0, t0)
			}
		}()
	}
	var recs []*kgo.Record
	for i := 0; i < 3000; i++ {
		g := fmt.Sprintf("g%d", i%60)
		recs = append(recs, commitRecord(g, "t", int32(i%9), int64(i), t0, 3))
		if i%50 == 0 {
			recs = append(recs, groupRecord(g, int32(i/50+1), t0, 3, testMember{id: "m", topic: "t"}))
		}
	}
	for len(recs) > 0 {
		n := min(700, len(recs))
		st.feed(t0, recs[:n]...)
		recs = recs[n:]
	}
	close(stop)
	wg.Wait()
	if s := st.status(t0); s.Commits != 3000 || s.Groups > 50 || s.Partitions > 400 {
		t.Errorf("status: %+v", s)
	}
}

// Kafka 4 writes the group when it is made, at the generation 0 and without a
// member: that is no rebalance, and the first member then joins a known group.
func TestAGroupJustMadeIsNoRebalance(t *testing.T) {
	st, _ := newTestState()
	m1 := testMember{id: "m1", topic: "t"}
	st.feed(t0, groupRecord("g", 0, t0, 3))
	g := groupOf(t, st, "g", t0)
	if len(g.Rebalances) != 0 || !g.FromStream || g.Generation != 0 {
		t.Errorf("made: %+v", g)
	}
	st.feed(t0, groupRecord("g", 1, t0.Add(time.Second), 3, m1))
	g = groupOf(t, st, "g", t0)
	if len(g.Rebalances) != 1 {
		t.Fatalf("joined: %+v", g.Rebalances)
	}
	if r := g.Rebalances[0]; r.Baseline || r.PreviousGeneration != 0 || ids(r.Joined) != "[m1]" {
		t.Errorf("joined: %+v", r)
	}
	// the same record on a group the stream had not read, with a member, is a rebalance
	st.feed(t0, groupRecord("other", 1, t0, 3, m1))
	if r := groupOf(t, st, "other", t0).Rebalances; len(r) != 1 || !r[0].Baseline {
		t.Errorf("other: %+v", r)
	}
}

// The stream is positioned, so live, when every broker that leads a partition of
// the topic has answered a fetch: from the end of the topic, a broker that has not
// answered yet may still have records to miss.
func TestTheStreamIsLiveOnceEveryLeaderHasAnswered(t *testing.T) {
	st, clk := newTestState()
	at := func() State { return st.stateAt(clk.Now()) }

	st.fetched(clk.Now(), 1)
	if at() != Starting {
		t.Errorf("a fetch answered before the leaders are known: %s", at())
	}
	st.setLeaders([]int32{1, 2, 3})
	st.fetched(clk.Now(), 2)
	if at() != Starting {
		t.Errorf("2 of 3 leaders: %s", at())
	}
	st.fetched(clk.Now(), 2)
	st.fetched(clk.Now(), 3)
	if at() != Live {
		t.Errorf("3 of 3 leaders: %s", at())
	}
	st.setLeaders([]int32{4})
	if at() != Live {
		t.Errorf("a leader that comes later: %s", at())
	}

	// leaders that could not be told: the first answer is enough
	other, _ := newTestState()
	other.setLeaders(nil)
	if other.stateAt(clk.Now()) != Starting {
		t.Error("live before any answer")
	}
	other.fetched(clk.Now(), 7)
	if other.stateAt(clk.Now()) != Live {
		t.Errorf("one answer: %s", other.stateAt(clk.Now()))
	}
}
