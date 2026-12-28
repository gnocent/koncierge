package store

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

func partitionOf(t *source.Topology, topic string, id int32) *source.Partition {
	for i := range t.Topics {
		if t.Topics[i].Name == topic {
			return &t.Topics[i].Partitions[id]
		}
	}
	panic("no topic " + topic)
}

// The events of the journal that had none in the v1.
func TestNewEvents(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	types := func(evs []Event) []string {
		var out []string
		for _, ev := range evs {
			out = append(out, ev.Type)
		}
		return out
	}

	cur = next(cur, 30*time.Second)
	cur.Brokers[0].Config = map[string]string{"log.dirs": "/data", "log.retention.hours": "24"}
	cur.Quorum.Voters = []int32{1, 3, 6}
	cur.Groups = append(cur.Groups, source.Group{Name: "new-group", State: "Stable", Type: "classic", ProtocolType: "consumer", Coordinator: 1})
	_, evs := e.ingest(cur, CaptureOK)
	for _, want := range []string{EvBrokerConfigChanged, EvQuorumVotersChanged, EvGroupCreated} {
		if !slices.Contains(types(evs), want) {
			t.Errorf("no %s in %v", want, types(evs))
		}
	}

	cur = next(cur, 30*time.Second)
	cur.Groups = cur.Groups[:len(cur.Groups)-1]
	p := partitionOf(cur, "orders", 0)
	p.Adding, p.Removing = []int32{6}, []int32{p.Replicas[0]}
	_, evs = e.ingest(cur, CaptureOK)
	for _, want := range []string{EvGroupDeleted, EvReassignStarted} {
		if !slices.Contains(types(evs), want) {
			t.Errorf("no %s in %v", want, types(evs))
		}
	}

	cur = next(cur, 30*time.Second)
	p = partitionOf(cur, "orders", 0)
	p.Replicas = []int32{6, p.Replicas[1], p.Replicas[2]}
	p.Adding, p.Removing = nil, nil
	_, evs = e.ingest(cur, CaptureOK)
	for _, want := range []string{EvReassignFinished, EvReplicasChanged} {
		if !slices.Contains(types(evs), want) {
			t.Errorf("no %s in %v", want, types(evs))
		}
	}

	// A cluster that stays partial says it once.
	cur = next(cur, 30*time.Second)
	cur.Errors = []string{"denied"}
	_, evs = e.ingest(cur, CapturePartial)
	if !slices.Contains(types(evs), EvCapturePartial) {
		t.Errorf("no partial event: %v", types(evs))
	}
	cur = next(cur, 30*time.Second)
	if _, evs = e.ingest(cur, CapturePartial); slices.Contains(types(evs), EvCapturePartial) {
		t.Errorf("partial said twice: %v", types(evs))
	}
	cur = next(cur, 30*time.Second)
	cur.Errors = nil
	e.ingest(cur, CaptureOK)
	cur = next(cur, 30*time.Second)
	cur.Errors = []string{"denied"}
	if _, evs = e.ingest(cur, CapturePartial); !slices.Contains(types(evs), EvCapturePartial) {
		t.Errorf("partial again not said: %v", types(evs))
	}
}

func TestEventFilters(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	first := cur.At
	cur = next(cur, 30*time.Second)
	for i := range cur.Topics {
		if cur.Topics[i].Name == "orders" {
			for j := range cur.Topics[i].Partitions {
				p := &cur.Topics[i].Partitions[j]
				p.ISR = p.ISR[:2]
			}
		}
	}
	addTopic(cur, "orders-archive", "id-arch", 1, nil)
	e.ingest(cur, CaptureOK)
	search := func(f EventFilter) []Event {
		t.Helper()
		out, _, err := e.h.SearchEvents(e.ctx, first, cur.At, f, 100, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := search(EventFilter{Severities: []string{SevWarn}}); len(got) != 3 {
		t.Errorf("warnings: %+v", got)
	}
	if got := search(EventFilter{Severities: []string{SevSevere}}); len(got) != 0 {
		t.Errorf("severe: %+v", got)
	}
	// A topic with its partitions, not the topic whose name starts the same.
	if got := search(EventFilter{Subject: "orders"}); len(got) != 3 {
		t.Errorf("subject: %+v", got)
	}
	if got := search(EventFilter{Search: "ARCHIVE"}); len(got) != 1 || got[0].Subject != "orders-archive" {
		t.Errorf("search: %+v", got)
	}
	if got := search(EventFilter{Search: "orders", Types: []string{EvTopicCreated}}); len(got) != 1 {
		t.Errorf("both: %+v", got)
	}
}

func TestEventGroups(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(hist0.UnixMilli())
	e.ingest(cur, CaptureOK)
	flip := func() {
		for i := range cur.Topics {
			for j := range cur.Topics[i].Partitions {
				p := &cur.Topics[i].Partitions[j]
				p.Leader = p.ISR[(slices.Index(p.ISR, p.Leader)+1)%len(p.ISR)]
				p.LeaderEpoch++
			}
		}
		e.ingest(cur, CaptureOK)
	}
	var dates []int64
	for range 3 {
		cur = next(cur, 30*time.Second)
		dates = append(dates, cur.At)
		flip()
	}
	got, nxt, err := e.h.EventGroups(e.ctx, 0, cur.At, EventFilter{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].TsHi != dates[2] || got[1].TsHi != dates[1] {
		t.Fatalf("groups: %+v", got)
	}
	if nxt != dates[1]-1 {
		t.Fatalf("next: %d", nxt)
	}
	want := 2 + 4 + 3 + 1 // the partitions of every topic
	if got[0].Type != EvLeaderChanged || got[0].Count != want || got[0].Subject == "" {
		t.Errorf("group: %+v, want %d", got[0], want)
	}
	rest, nxt, err := e.h.EventGroups(e.ctx, 0, nxt, EventFilter{}, 2)
	if err != nil || len(rest) != 1 || rest[0].TsHi != dates[0] || nxt != 0 {
		t.Fatalf("rest: %+v %d %v", rest, nxt, err)
	}
}

// The events that carry their own date (ts_lo = ts_hi) are one group a second and a type, told by the first of
// them; one that the log did not date stays in the group of its capture, even in the same second; and a page cuts
// between two seconds, never inside one.
func TestExactEventsAreGroupedBySecond(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	second := next(first, 30*time.Second)
	var subjects []string
	for i := range second.Topics {
		tp := &second.Topics[i]
		if tp.Internal {
			continue
		}
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			p.Leader = p.ISR[(slices.Index(p.ISR, p.Leader)+1)%len(p.ISR)]
			subjects = append(subjects, fmt.Sprintf("%s/%d", tp.Name, p.ID))
		}
	}
	if len(subjects) != 9 {
		t.Fatalf("subjects: %v", subjects)
	}
	// Eight partitions are dated by the log, three to a second but the last, at their millisecond; the ninth is not.
	s := first.At + 10_000
	meta := newFakeMeta()
	for i, subject := range subjects[:8] {
		meta.set(EvLeaderChanged, subject, s+int64(i/3)*1000+int64(i%3)*300+50)
	}
	e.ingestWith(second, &Exact{Meta: meta})

	got, nxt, err := e.h.EventGroups(e.ctx, 0, second.At, EventFilter{}, 2)
	if err != nil || nxt != s+2000-1 || len(got) != 2 {
		t.Fatalf("first page: %+v next %d %v", got, nxt, err)
	}
	if g := got[0]; g.Type != EvLeaderChanged || g.Count != 1 || g.TsHi != second.At || g.TsLo != first.At {
		t.Errorf("the event the log did not date: %+v", g)
	}
	if g := got[1]; g.Count != 2 || g.TsLo != g.TsHi || g.TsHi != s+2000+50 || g.Subject != subjects[6] {
		t.Errorf("a second of two events: %+v", g)
	}
	rest, nxt, err := e.h.EventGroups(e.ctx, 0, nxt, EventFilter{}, 5)
	if err != nil || nxt != 0 || len(rest) != 2 {
		t.Fatalf("second page: %+v next %d %v", rest, nxt, err)
	}
	for i, g := range rest { // newest first: the second of 1 s, then the first
		if want := s + int64(1-i)*1000 + 50; g.Count != 3 || g.TsLo != want || g.TsHi != want {
			t.Errorf("group %d: %+v, want 3 events from %d", i, g, want)
		}
	}
}

// A keyframe copies an open interval into the next week with its date: the
// chronology shows it once, and ends it where the next state begins.
func TestPartitionHistoryAcrossWeeks(t *testing.T) {
	e := newHEnv(t)
	begin := time.Date(2026, 11, 1, 23, 0, 0, 0, time.UTC) // a Sunday, 2026-W44
	e.clk.Set(begin)
	cur := baseTopo(begin.UnixMilli())
	e.ingest(cur, CaptureOK)
	// Before the end of the week, a change; the state after it is copied to
	// the next file by the keyframe.
	cur = next(cur, 30*time.Minute)
	p := partitionOf(cur, "orders", 1)
	changedAt := cur.At
	p.Leader, p.LeaderEpoch = p.Replicas[1], p.LeaderEpoch+1
	e.ingest(cur, CaptureOK)
	// Monday: a keyframe, then a second change.
	cur = next(cur, 2*time.Hour)
	e.ingest(cur, CaptureOK)
	cur = next(cur, time.Hour)
	movedAt := cur.At
	p = partitionOf(cur, "orders", 1)
	p.ISR = p.ISR[:2]
	e.ingest(cur, CaptureOK)

	got, err := e.h.PartitionHistory(e.ctx, "orders", 1, begin.UnixMilli(), cur.At)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("states: %+v", got)
	}
	if got[0].From != begin.UnixMilli() || got[0].To != changedAt {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].From != changedAt || got[1].To != movedAt || got[1].Leader == got[0].Leader {
		t.Errorf("second: %+v", got[1])
	}
	if got[2].From != movedAt || got[2].To != 0 || len(got[2].ISR) != 2 {
		t.Errorf("third: %+v", got[2])
	}
	// A window that starts after the change keeps what was open then.
	got, err = e.h.PartitionHistory(e.ctx, "orders", 1, changedAt+1000, cur.At)
	if err != nil || len(got) != 2 {
		t.Fatalf("window: %+v %v", got, err)
	}
	if got, err := e.h.PartitionHistory(e.ctx, "orders", 99, begin.UnixMilli(), cur.At); err != nil || got == nil || len(got) != 0 {
		t.Errorf("unknown partition: %+v %v", got, err)
	}
}

// Across two weeks: a partition that changed, one left degraded and one
// leaderless are told, a calm one is not.
func TestTopicPartitionHistoryAcrossWeeks(t *testing.T) {
	e := newHEnv(t)
	begin := time.Date(2026, 11, 1, 23, 0, 0, 0, time.UTC) // a Sunday, 2026-W44
	e.clk.Set(begin)
	cur := baseTopo(begin.UnixMilli())
	p := partitionOf(cur, "orders", 2)
	p.ISR = p.ISR[:2]
	partitionOf(cur, "clickstream", 3).Leader = -1
	e.ingest(cur, CaptureOK)
	cur = next(cur, 30*time.Minute)
	changedAt := cur.At
	p = partitionOf(cur, "orders", 1)
	p.Leader, p.LeaderEpoch = p.Replicas[1], p.LeaderEpoch+1
	e.ingest(cur, CaptureOK)
	cur = next(cur, 2*time.Hour) // Monday: a keyframe
	e.ingest(cur, CaptureOK)

	got, truncated, err := e.h.TopicPartitionHistory(e.ctx, "orders", begin.UnixMilli(), cur.At)
	if err != nil || truncated {
		t.Fatalf("truncated %v, %v", truncated, err)
	}
	if len(got) != 2 || got[0].Partition != 1 || got[1].Partition != 2 {
		t.Fatalf("partitions: %+v", got)
	}
	if s := got[0].States; len(s) != 2 || s[0].To != changedAt || s[1].From != changedAt || s[1].To != 0 {
		t.Errorf("changed: %+v", s)
	}
	if s := got[1].States; len(s) != 1 || s[0].From != begin.UnixMilli() || len(s[0].ISR) != 2 {
		t.Errorf("degraded: %+v", s)
	}
	got, _, err = e.h.TopicPartitionHistory(e.ctx, "clickstream", begin.UnixMilli(), cur.At)
	if err != nil || len(got) != 1 || got[0].Partition != 3 || got[0].States[0].Leader != -1 {
		t.Errorf("leaderless: %+v %v", got, err)
	}
	if got, _, err := e.h.TopicPartitionHistory(e.ctx, "audit-log", begin.UnixMilli(), cur.At); err != nil || got == nil || len(got) != 0 {
		t.Errorf("calm topic: %+v %v", got, err)
	}
}

func TestTopicPartitionHistoryKeepsTheLatestStates(t *testing.T) {
	e := newHEnv(t)
	cur := baseTopo(e.clk.Now().UnixMilli())
	addTopic(cur, "big", "id-big", 100, nil)
	cur.Sort()
	const captures = 52 // 5 200 states, 200 more than are kept
	var third int64
	for i := range captures {
		cur = next(cur, 30*time.Second)
		for id := range int32(100) {
			p := partitionOf(cur, "big", id)
			p.ISR = p.Replicas[:2+i%2]
		}
		if i == 2 {
			third = cur.At
		}
		e.ingest(cur, CaptureOK)
	}
	got, truncated, err := e.h.TopicPartitionHistory(e.ctx, "big", 0, cur.At)
	if err != nil || !truncated || len(got) != 100 {
		t.Fatalf("truncated %v, %d partitions, %v", truncated, len(got), err)
	}
	n := 0
	for _, it := range got {
		n += len(it.States)
		if it.States[0].From != third {
			t.Fatalf("partition %d starts at %d, want %d", it.Partition, it.States[0].From, third)
		}
	}
	if n != maxPartitionStates {
		t.Errorf("%d states", n)
	}
}
