package cleanup

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func ago(days int) time.Time { return now.Add(-time.Duration(days) * day) }

func topic(name string) Topic {
	return Topic{Name: name, User: true, Partitions: 3, KeptKnown: true, Kept: 10, LastWrite: ago(1), BytesKnown: true, Bytes: 100, ReadersKnown: true}
}

func run(in Input) Report {
	in.Now = now
	if in.ObservedSince.IsZero() {
		in.ObservedSince = ago(90)
	}
	return Find(in, Options{IdleDays: 30})
}

func reasons(r Report) map[string]string {
	m := map[string]string{}
	for _, c := range r.Candidates {
		m[c.Name] = c.Reason
	}
	return m
}

func TestTopicReasons(t *testing.T) {
	never := topic("never")
	never.Never, never.LastWrite, never.Kept, never.FirstSeen = true, time.Time{}, 0, ago(60)
	empty := topic("empty")
	empty.Kept, empty.LastWrite = 0, ago(45)
	idle := topic("idle")
	idle.LastWrite = ago(41)
	noReader := topic("noreader") // still written: held
	fine := topic("fine")
	unseen := topic("unseen")
	unseen.LastWrite = time.Time{}
	got := reasons(run(Input{Topics: []Topic{never, empty, idle, noReader, fine, unseen}}))
	want := map[string]string{"never": ReasonNeverWritten, "empty": ReasonEmpty, "idle": ReasonIdle, "unseen": ReasonIdle}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q", k, got[k], v)
		}
	}
}

func TestTopicReasonOrder(t *testing.T) {
	tests := []struct {
		name string
		mod  func(*Topic)
		want string
	}{
		{"never beats empty", func(t *Topic) { t.Never, t.Kept, t.LastWrite, t.FirstSeen = true, 0, time.Time{}, ago(60) }, ReasonNeverWritten},
		{"empty beats idle", func(t *Topic) { t.Kept, t.LastWrite = 0, ago(60) }, ReasonEmpty},
		{"idle without reader", func(t *Topic) { t.LastWrite = ago(60) }, ReasonIdle},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tp := topic("x")
			tc.mod(&tp)
			r := run(Input{Topics: []Topic{tp}})
			if len(r.Candidates) != 1 || r.Candidates[0].Reason != tc.want {
				t.Fatalf("got %+v, want %s", r.Candidates, tc.want)
			}
		})
	}
}

func TestTopicUnknownIsNeverJudged(t *testing.T) {
	tests := []struct {
		name string
		mod  func(*Topic)
		in   func(*Input)
	}{
		{"offsets not read", func(t *Topic) { t.KeptKnown, t.Kept, t.Never = false, 0, true }, nil},
		{"write still open", func(t *Topic) { t.Open, t.LastWrite = true, ago(90) }, nil},
		{"not a user topic", func(t *Topic) { t.User, t.Never = false, true }, nil},
		{"observed too shortly", func(t *Topic) { t.LastWrite = time.Time{} }, func(in *Input) { in.ObservedSince = ago(10) }},
		{"observation unknown", func(t *Topic) { t.LastWrite = time.Time{} }, func(in *Input) { in.ObservedSince = time.Time{} }},
		{"written recently", func(t *Topic) { t.LastWrite = ago(29) }, nil},
		{"never written, first seen unknown", func(t *Topic) { t.Never, t.Kept, t.LastWrite = true, 0, time.Time{} }, nil},
		{"never written, first seen recently", func(t *Topic) { t.Never, t.Kept, t.LastWrite, t.FirstSeen = true, 0, time.Time{}, ago(5) }, nil},
		{"emptied a moment ago", func(t *Topic) { t.Kept, t.LastWrite = 0, ago(5) }, nil},
		{"empty, last write unknown", func(t *Topic) { t.Kept, t.LastWrite = 0, time.Time{} }, nil},
		{"compacted and old", func(t *Topic) { t.Compacted, t.LastWrite = true, ago(90) }, nil},
		{"compacted and empty", func(t *Topic) { t.Compacted, t.Kept, t.LastWrite = true, 0, ago(90) }, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tp := topic("x")
			tc.mod(&tp)
			in := Input{Topics: []Topic{tp}}
			if tc.in != nil {
				tc.in(&in)
			}
			in.Now = now
			if in.ObservedSince.IsZero() && tc.name != "observation unknown" {
				in.ObservedSince = ago(90)
			}
			if r := Find(in, Options{IdleDays: 30}); len(r.Candidates) != 0 {
				t.Fatalf("got %+v, want none", r.Candidates)
			}
		})
	}
}

func TestSinceFields(t *testing.T) {
	idle := topic("idle")
	idle.LastWrite = ago(41)
	never := topic("never")
	never.Never, never.LastWrite, never.Kept, never.FirstSeen = true, time.Time{}, 0, ago(60)
	r := run(Input{ObservedSince: ago(60), Topics: []Topic{idle, never}})
	by := map[string]Candidate{}
	for _, c := range r.Candidates {
		by[c.Name] = c
	}
	if c := by["idle"]; c.Since == nil || !c.Since.Equal(ago(41)) || c.SinceAtLeastDays != nil {
		t.Errorf("idle: %+v", c)
	}
	if c := by["never"]; c.Since != nil || c.SinceAtLeastDays == nil || *c.SinceAtLeastDays != 60 {
		t.Errorf("never: %+v", c)
	}
	if r.Context.ObservedDays == nil || *r.Context.ObservedDays != 60 {
		t.Errorf("observed days %v", r.Context.ObservedDays)
	}
}

func TestGroups(t *testing.T) {
	g := func(name string) Group {
		return Group{Name: name, Judged: true, Partitions: 4, LastMember: ago(50), LastCommit: ago(40)}
	}
	old := g("old")
	recentCommit := g("recent-commit")
	recentCommit.LastCommit = ago(2)
	running := g("running")
	running.Members = 2
	undescribed := g("undescribed")
	undescribed.Judged = false
	never := Group{Name: "never-seen", Judged: true}
	got := reasons(run(Input{Groups: []Group{old, recentCommit, running, undescribed, never}}))
	want := map[string]string{"old": ReasonNoMembers, "never-seen": ReasonNoMembers}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q", k, got[k], v)
		}
	}
	short := run(Input{ObservedSince: ago(10), Groups: []Group{never}})
	if len(short.Candidates) != 0 {
		t.Errorf("a group never seen and watched 10 days: %+v", short.Candidates)
	}
}

func TestSortAndTotals(t *testing.T) {
	a, b, c, d := topic("b"), topic("a"), topic("c"), topic("d")
	a.Bytes, b.Bytes, c.Bytes = 500, 500, 900
	d.BytesKnown = false
	for _, tp := range []*Topic{&a, &b, &c, &d} {
		tp.LastWrite = ago(60)
	}
	held := topic("held") // still written: in no total
	held.Bytes = 1000
	d.Never, d.LastWrite, d.Kept, d.FirstSeen = true, time.Time{}, 0, ago(60)
	gr := Group{Name: "a", Judged: true, Partitions: 2, LastMember: ago(40), LastCommit: ago(40)}
	r := run(Input{OffsetsRetentionMinutes: 10080, Topics: []Topic{a, b, c, d, held}, Groups: []Group{gr}})
	var names []string
	for _, x := range r.Candidates {
		names = append(names, x.Kind+":"+x.Name)
	}
	if got := strings.Join(names, ","); got != "topic:c,topic:a,topic:b,group:a,topic:d" {
		t.Errorf("order %s", got)
	}
	nr := r.Totals.ByReason[ReasonIdle]
	if nr.Candidates != 3 || nr.Partitions != 9 || nr.Bytes != 1900 {
		t.Errorf("idle total %+v", nr)
	}
	if nw := r.Totals.ByReason[ReasonNeverWritten]; nw.Candidates != 1 || nw.Bytes != 0 {
		t.Errorf("never_written total %+v", nw)
	}
	if r.Totals.Candidates != 5 || r.Totals.Partitions != 14 || r.Totals.Bytes != 1900 {
		t.Errorf("totals %+v", r.Totals)
	}
	if r.Totals.TopicPartitions != 12 { // the 2 partitions of the group are offsets, not freed
		t.Errorf("topic partitions %d", r.Totals.TopicPartitions)
	}
	if r.Context.OffsetsRetentionMinutes != 10080 || !r.Context.CollectedAt.Equal(now) {
		t.Errorf("context %+v", r.Context)
	}
}

func TestJSONContract(t *testing.T) {
	never := topic("n")
	never.Never, never.LastWrite, never.Kept, never.BytesKnown, never.FirstSeen = true, time.Time{}, 0, false, ago(90)
	raw, err := json.Marshal(run(Input{Topics: []Topic{never}}))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	c := m["candidates"].([]any)[0].(map[string]any)
	if _, ok := c["since"]; ok {
		t.Error("since must be absent")
	}
	if _, ok := c["bytes"]; ok {
		t.Error("bytes must be absent when unknown")
	}
	if c["since_at_least_days"] != float64(90) || c["kind"] != "topic" || c["reason"] != "never_written" {
		t.Errorf("candidate %v", c)
	}
	for _, k := range []string{"candidates", "totals", "context"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing %s", k)
		}
	}
	if empty := run(Input{}); empty.Candidates == nil {
		t.Error("candidates must marshal as [] not null")
	}
}

func TestContextCountsAndKept(t *testing.T) {
	idle := topic("idle")
	idle.LastWrite = ago(41)
	internal := topic("__internal")
	internal.User = false
	unsized := topic("unsized")
	unsized.BytesKnown = false
	big, small, tie := topic("big"), topic("small"), topic("a-tie")
	big.Bytes, small.Bytes, tie.Bytes = 900, 5, 5
	// Those that serve are read; a topic that nobody reads is held, not kept.
	for _, p := range []*Topic{&unsized, &big, &small, &tie} {
		p.Readers = []string{"g1"}
	}
	g1 := Group{Name: "g1", Judged: true, Members: 2}
	g2 := Group{Name: "g2", Judged: false}
	r := run(Input{GroupsIncomplete: true, Topics: []Topic{idle, internal, unsized, big, small, tie}, Groups: []Group{g1, g2}})
	c := r.Context
	if c.TopicsTotal != 5 || c.TopicsPartitions != 15 || c.ClusterBytes != 100+900+5+5 || c.GroupsTotal != 1 || !c.GroupsIncomplete {
		t.Errorf("context %+v", c)
	}
	var names []string
	for _, k := range r.Kept {
		names = append(names, k.Name)
	}
	if got := strings.Join(names, ","); got != "big,a-tie,small,unsized" || r.KeptTotal != 4 {
		t.Errorf("kept %s total %d", got, r.KeptTotal)
	}
	if r.Kept[3].Bytes != nil || r.Kept[0].Partitions != 3 {
		t.Errorf("kept %+v", r.Kept)
	}
}

func TestKeptIsCapped(t *testing.T) {
	var ts []Topic
	for i := 0; i < 60; i++ {
		tp := topic("t" + string(rune('A'+i/26)) + string(rune('a'+i%26)))
		tp.Bytes, tp.Readers = int64(i), []string{"live"}
		ts = append(ts, tp)
	}
	r := run(Input{Topics: ts, Groups: []Group{alive("live")}})
	if len(r.Kept) != MaxKept || r.KeptTotal != 60 || r.Kept[0].Bytes == nil || *r.Kept[0].Bytes != 59 {
		t.Errorf("kept %d total %d", len(r.Kept), r.KeptTotal)
	}
}

func TestObservedDaysAbsentWhenUnknown(t *testing.T) {
	in := Input{Now: now, Topics: []Topic{topic("x")}}
	raw, _ := json.Marshal(Find(in, Options{}))
	var m map[string]map[string]any
	_ = json.Unmarshal(raw, &m)
	if _, ok := m["context"]["observed_days"]; ok {
		t.Error("observed_days must be absent when the start is unknown")
	}
	in.ObservedSince = now
	raw, _ = json.Marshal(Find(in, Options{}))
	_ = json.Unmarshal(raw, &m)
	if v, ok := m["context"]["observed_days"]; !ok || v != float64(0) {
		t.Errorf("observed_days %v", v)
	}
}

// gateOf gives one gate of the topic "x" as mod leaves it.
func gateOf(mod func(*Topic), in Input, pick func(Gates) *Gate) Gate {
	tp := topic("x")
	mod(&tp)
	in.Now = now
	if in.ObservedSince.IsZero() {
		in.ObservedSince = ago(90)
	}
	f := newFinder(in, 30*day)
	return *pick(f.topic(tp).Gates)
}

func read(g Gates) *Gate     { return g.Read }
func usedGate(g Gates) *Gate { return g.Used }
func idleTopic(t *Topic)     { t.LastWrite = ago(60) }
func readBy(t *Topic)        { idleTopic(t); t.Readers = []string{"g"} }
func dead(name string) Group {
	return Group{Name: name, Judged: true, LastMember: ago(50), LastCommit: ago(40)}
}
func alive(name string) Group { return Group{Name: name, Judged: true, Members: 1} }

func TestALiveReaderHoldsAnIdleTopic(t *testing.T) {
	recent := dead("g")
	recent.LastCommit = ago(2)
	manual := Group{Name: "g", Reads: true}
	for name, g := range map[string]Group{"members": alive("g"), "a recent commit": recent, "a manual assignment that moves": manual} {
		if got := gateOf(readBy, Input{Groups: []Group{g}}, read); got.State != Held || got.Code != CodeReader || got.Name != "g" {
			t.Errorf("%s: %+v", name, got)
		}
		tp := topic("x")
		readBy(&tp)
		if r := run(Input{Topics: []Topic{tp}, Groups: []Group{g}}); reasons(r)["x"] != "" {
			t.Errorf("%s: a candidate %v", name, r.Candidates)
		}
	}
}

func TestADeadReaderLetsItsTopicGo(t *testing.T) {
	tp := topic("x")
	readBy(&tp)
	if got := reasons(run(Input{Topics: []Topic{tp}, Groups: []Group{dead("g")}})); got["x"] != ReasonIdle {
		t.Errorf("got %v", got)
	}
}

func TestReadersNotKnownHold(t *testing.T) {
	undescribed := Group{Name: "g"}
	for name, tc := range map[string]struct {
		mod    func(*Topic)
		groups []Group
		code   string
	}{
		"the readers are not all known":         {func(t *Topic) { idleTopic(t); t.ReadersKnown = false }, nil, CodeReaders},
		"a reader not described":                {readBy, []Group{undescribed}, CodeReader},
		"a reader that no list holds":           {readBy, nil, CodeReader},
		"a reader never seen, watched a moment": {readBy, []Group{{Name: "g", Judged: true}}, CodeReader},
	} {
		in := Input{Groups: tc.groups, ObservedSince: ago(90)}
		if name == "a reader never seen, watched a moment" {
			in.ObservedSince = ago(10)
		}
		if got := gateOf(tc.mod, in, read); got.State != Unknown || got.Code != tc.code {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Each use holds a topic and a group, and what did not say what it uses holds too.
func TestUses(t *testing.T) {
	for _, u := range []Use{{Code: UseConnector, Name: "s"}, {Code: UseReplay, Name: "7"}, {Code: UseCritical}} {
		tp := topic("x")
		idleTopic(&tp)
		tp.Uses = []Use{u}
		g := dead("g")
		g.Uses = []Use{u}
		if r := run(Input{Topics: []Topic{tp}, Groups: []Group{g}}); len(r.Candidates) != 0 {
			t.Errorf("%s: %+v", u.Code, r.Candidates)
		}
		if got := gateOf(func(t *Topic) { t.Uses = []Use{u} }, Input{}, usedGate); got.State != Held || got.Code != u.Code || got.Name != u.Name {
			t.Errorf("%s: %+v", u.Code, got)
		}
	}
	for _, u := range []Use{{Code: UseConnect, Name: "c"}, {Code: UseConnector, Name: "blind"}, {Code: UseReplay}, {Code: UseCritical}} {
		tp := topic("x")
		idleTopic(&tp)
		r := run(Input{Topics: []Topic{tp}, Groups: []Group{dead("g")}, UsesUnknown: []Use{u}})
		want := 0
		if u.Code == UseConnector { // the group of a sink is told by its settings
			want = 1
		}
		if len(r.Candidates) != want {
			t.Errorf("%s unknown: %+v", u.Code, r.Candidates)
		}
		if got := gateOf(idleTopic, Input{UsesUnknown: []Use{u}}, usedGate); got.State != Unknown || got.Name != u.Name {
			t.Errorf("%s unknown: %+v", u.Code, got)
		}
	}
}

func TestUnreadPolicyHolds(t *testing.T) {
	never := func(t *Topic) { t.Never, t.Kept, t.LastWrite, t.FirstSeen = true, 0, time.Time{}, ago(60) }
	for name, mod := range map[string]func(*Topic){"idle": idleTopic, "never written": never} {
		tp := topic("x")
		mod(&tp)
		tp.PolicyUnread = true
		if r := run(Input{Topics: []Topic{tp}}); len(r.Candidates) != 0 {
			t.Errorf("%s: %+v", name, r.Candidates)
		}
	}
}

func TestTooShortHoldsEverything(t *testing.T) {
	old := topic("old")
	old.LastWrite = ago(45)
	g := dead("g")
	r := run(Input{ObservedSince: ago(10), Topics: []Topic{old}, Groups: []Group{g}})
	if len(r.Candidates) != 0 || !r.Context.TooShort || r.KeptTotal != 1 {
		t.Errorf("got %+v, too short %v", r.Candidates, r.Context.TooShort)
	}
}

func TestHeldAndWhatItSays(t *testing.T) {
	written := topic("written") // nobody reads it, still written
	written.Family, written.Bytes = "orders", 500
	read := topic("read") // idle, but read
	readBy(&read)
	served := topic("served") // read and written: it serves
	served.Readers = []string{"live"}
	gone := topic("gone")
	idleTopic(&gone)
	gone.Readers = []string{"g", "older"}
	older := dead("older")
	older.LastMember, older.LastCommit = ago(80), ago(70)
	used := dead("used")
	used.Uses = []Use{{Code: UseCritical}}
	r := run(Input{Topics: []Topic{written, read, served, gone}, Groups: []Group{dead("g"), older, alive("live"), used}})
	held := map[string]Candidate{}
	for _, c := range r.Held {
		held[c.Name] = c
	}
	// read is read by g, which is dead: it goes; served passes no gate.
	if len(held) != 2 || r.HeldTotal != 2 || r.Held[0].Name != "written" {
		t.Fatalf("held %+v", r.Held)
	}
	if c := held["written"]; c.Reason != ReasonNoReader || c.Gates.Written.Code != CodeWritten || c.Gates.Written.At != ago(1).UnixMilli() || c.Family != "orders" || c.Messages == nil || *c.Messages != 10 {
		t.Errorf("written: %+v %+v", c, c.Gates.Written)
	}
	if c := held["used"]; c.Gates.Used.Code != UseCritical {
		t.Errorf("used: %+v", c)
	}
	for _, c := range r.Candidates {
		if c.Name == "gone" && (c.LastReader == nil || c.LastReader.Group != "g" || c.LastReader.At != ago(40).UnixMilli()) {
			t.Errorf("last reader %+v", c.LastReader)
		}
	}
	kept := map[string]Kept{}
	for _, k := range r.Kept {
		kept[k.Name] = k
	}
	if k := kept["served"]; k.Reader != "live" || k.Written != ago(1).UnixMilli() {
		t.Errorf("kept %+v", k)
	}
}

func TestHeldIsCapped(t *testing.T) {
	var ts []Topic
	for i := range MaxHeld + 5 {
		ts = append(ts, topic(fmt.Sprintf("t%03d", i)))
	}
	if r := run(Input{Topics: ts}); len(r.Held) != MaxHeld || r.HeldTotal != MaxHeld+5 {
		t.Errorf("held %d total %d", len(r.Held), r.HeldTotal)
	}
}

// The families count everything, past the objects that are listed.
func TestFamilies(t *testing.T) {
	var ts []Topic
	for i := range MaxHeld + 5 {
		tp := topic(fmt.Sprintf("t%03d", i))
		tp.Family = "a"
		ts = append(ts, tp)
	}
	gone := topic("gone")
	idleTopic(&gone)
	gone.Family = "a"
	g := dead("g")
	g.Family, g.Uses = "a", []Use{{Code: UseCritical}}
	r := run(Input{Topics: append(ts, gone), Groups: []Group{g}})
	want := []Family{
		{Kind: KindTopic, Name: "a", Count: MaxHeld + 6, Ready: 1, Held: [3]int{0, MaxHeld + 5, 0}, Bytes: int64(MaxHeld+6) * 100, ReadyBytes: 100, Partitions: (MaxHeld + 6) * 3},
		{Kind: KindGroup, Name: "a", Count: 1, Held: [3]int{0, 0, 1}},
	}
	if !slices.Equal(r.Families, want) || r.Context.JudgeableFrom != 0 {
		t.Errorf("families %+v, want %+v", r.Families, want)
	}
	short := run(Input{ObservedSince: ago(10), Topics: []Topic{gone}})
	if short.Context.JudgeableFrom != now.Add(20*day).UnixMilli() {
		t.Errorf("judgeable from %d", short.Context.JudgeableFrom)
	}
}

// A topic seen for less than the delay is new, whatever a date says: one deleted and made again keeps the old write date.
func TestAYoungTopicIsNew(t *testing.T) {
	tp := topic("again")
	tp.LastWrite, tp.FirstSeen = ago(60), ago(1)
	r := run(Input{Topics: []Topic{tp}})
	if len(r.Candidates) != 0 || len(r.Held) != 1 || r.Held[0].Gates.Written.Code != CodeNew {
		t.Fatalf("candidates %+v, held %+v", r.Candidates, r.Held)
	}
}

// A stop of the collection within the delay hides what ran during it: a group without a sign is not said gone.
func TestAGapInTheCollectionIsNotKnown(t *testing.T) {
	g := Group{Name: "g", Judged: true, LastCommit: ago(40)}
	for name, tc := range map[string]struct {
		gap  [2]time.Time
		want int
	}{
		"a long stop":    {[2]time.Time{ago(36), ago(1)}, 0},
		"a short stop":   {[2]time.Time{ago(3), ago(3).Add(2 * time.Hour)}, 1},
		"before a delay": {[2]time.Time{ago(80), ago(31)}, 1},
	} {
		if r := run(Input{Groups: []Group{g}, Gaps: [][2]time.Time{tc.gap}}); len(r.Candidates) != tc.want {
			t.Errorf("%s: %+v", name, r.Candidates)
		}
	}
	if r := run(Input{Groups: []Group{g}, GapsUnread: true}); len(r.Candidates) != 0 {
		t.Errorf("gaps not read: %+v", r.Candidates)
	}
}

// The history keeps its topology 15 days by default: the oldest capture kept is not the creation of a topic, which would
// then be new for every delay longer than that. It still keeps a topic without a write from being said never written.
func TestTheOldestCaptureKeptDoesNotMakeATopicNew(t *testing.T) {
	old, never := topic("old"), topic("never")
	old.LastWrite, old.FirstSeen, old.SinceHistory = ago(60), ago(15), true
	never.LastWrite, never.Never, never.FirstSeen, never.SinceHistory = time.Time{}, true, ago(15), true
	r := run(Input{Topics: []Topic{old, never}})
	if len(r.Candidates) != 1 || r.Candidates[0].Name != "old" || len(r.Held) != 1 || r.Held[0].Gates.Written.Code != CodeNew {
		t.Fatalf("candidates %+v, held %+v", r.Candidates, r.Held)
	}
}

// A topic held by a gate is not one that serves: candidates, held and kept together are the topics.
func TestKeptDoesNotCountTheHeld(t *testing.T) {
	written := topic("written") // nobody reads it, still written: held
	served := topic("served")
	served.Readers = []string{"live"}
	gone := topic("gone")
	idleTopic(&gone)
	r := run(Input{Topics: []Topic{written, served, gone}, Groups: []Group{alive("live")}})
	cands := 0
	for _, c := range r.Candidates {
		if c.Kind == KindTopic {
			cands++
		}
	}
	if r.HeldTotal != 1 || r.KeptTotal != 1 || cands+r.HeldTotal+r.KeptTotal != r.Context.TopicsTotal {
		t.Errorf("candidates %d, held %d, kept %d, topics %d", cands, r.HeldTotal, r.KeptTotal, r.Context.TopicsTotal)
	}
}
