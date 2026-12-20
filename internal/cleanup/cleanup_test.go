package cleanup

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func ago(days int) time.Time { return now.Add(-time.Duration(days) * day) }

func topic(name string) Topic {
	return Topic{Name: name, User: true, Partitions: 3, KeptKnown: true, Kept: 10, LastWrite: ago(1), BytesKnown: true, Bytes: 100}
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
	noReader := topic("noreader")
	noReader.NoReader = true
	fine := topic("fine")
	unseen := topic("unseen")
	unseen.LastWrite = time.Time{}
	got := reasons(run(Input{Topics: []Topic{never, empty, idle, noReader, fine, unseen}}))
	want := map[string]string{"never": ReasonNeverWritten, "empty": ReasonEmpty, "idle": ReasonIdle, "noreader": ReasonNoReader, "unseen": ReasonIdle}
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
		{"idle beats no_reader", func(t *Topic) { t.LastWrite, t.NoReader = ago(60), true }, ReasonIdle},
		{"no_reader last", func(t *Topic) { t.NoReader = true }, ReasonNoReader},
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
		tp.NoReader = true
	}
	d.Never, d.LastWrite, d.Kept, d.FirstSeen = true, time.Time{}, 0, ago(60)
	gr := Group{Name: "a", Judged: true, Partitions: 2, LastMember: ago(40), LastCommit: ago(40)}
	r := run(Input{OffsetsRetentionMinutes: 10080, Topics: []Topic{a, b, c, d}, Groups: []Group{gr}})
	var names []string
	for _, x := range r.Candidates {
		names = append(names, x.Kind+":"+x.Name)
	}
	if got := strings.Join(names, ","); got != "topic:c,topic:a,topic:b,group:a,topic:d" {
		t.Errorf("order %s", got)
	}
	nr := r.Totals.ByReason[ReasonNoReader]
	if nr.Candidates != 3 || nr.Partitions != 9 || nr.Bytes != 1900 {
		t.Errorf("no_reader total %+v", nr)
	}
	if nw := r.Totals.ByReason[ReasonNeverWritten]; nw.Candidates != 1 || nw.Bytes != 0 {
		t.Errorf("never_written total %+v", nw)
	}
	if r.Totals.Candidates != 5 || r.Totals.Partitions != 14 || r.Totals.Bytes != 1900 {
		t.Errorf("totals %+v", r.Totals)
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
		tp.Bytes = int64(i)
		ts = append(ts, tp)
	}
	r := run(Input{Topics: ts})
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
