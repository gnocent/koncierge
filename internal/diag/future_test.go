package diag

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestFutureTopicsJudgesWithTheThresholdAndTheRetention(t *testing.T) {
	day := int64(24 * time.Hour / time.Millisecond)
	read := int64(1_000_000_000_000)
	del := func(name string) source.Topic {
		return source.Topic{Name: name, CleanupPolicy: "delete", RetentionRead: true, RetentionMs: 7 * day}
	}
	compact := del("compacte")
	compact.CleanupPolicy = "compact"
	unlimited := del("sans-limite")
	unlimited.RetentionMs = -1
	unread := del("non-lue")
	unread.RetentionRead = false
	topics := []source.Topic{del("b"), compact, unlimited, unread, del("a")}
	st := func(topic string, p int32, ahead time.Duration) FutureStamp {
		return FutureStamp{Topic: topic, Partition: p, At: read + ahead.Milliseconds(), ReadAt: read}
	}
	stamps := []FutureStamp{st("b", 2, 4*time.Hour), st("b", 1, 3*time.Hour), st("a", 0, 30*time.Minute), st("compacte", 0, 4*time.Hour),
		st("sans-limite", 0, 4*time.Hour), st("non-lue", 0, 4*time.Hour), {Topic: "a", Partition: 1, At: -1, ReadAt: read}}
	got := FutureTopics(topics, stamps, time.Hour)
	if len(got) != 1 || got[0].Name != "b" || len(got[0].Partitions) != 2 || got[0].Partitions[0] != 1 || got[0].Until != read+(4*time.Hour).Milliseconds()+7*day {
		t.Fatalf("%+v", got)
	}
	// A lower threshold makes the 30 minutes a future one: the setting in force decides.
	if got = FutureTopics(topics, stamps, 10*time.Minute); len(got) != 2 || got[0].Name != "a" {
		t.Errorf("%+v", got)
	}
}

func TestFutureIssueIsOneWarningWithTheTopics(t *testing.T) {
	read := int64(1_000_000_000_000)
	tp := source.Topic{Name: "t", CleanupPolicy: "delete", RetentionRead: true, RetentionMs: 1000}
	in := Input{Topology: &source.Topology{Topics: []source.Topic{tp}}, FutureAhead: time.Hour,
		Future: []FutureStamp{{Topic: "t", Partition: 0, At: read + 7200_000, ReadAt: read}, {Topic: "t", Partition: 3, At: read + 9000_000, ReadAt: read}}}
	var got *Issue
	for _, i := range Issues(in) {
		if i.Kind == KindFutureTimestamp {
			got = &i
		}
	}
	if got == nil || got.Severity != Warn || got.Total != 1 || got.Items[0].Of != 2 || got.Items[0].Value != read+9001_000 || got.Counts.Partitions != 2 || got.Items[0].Latest != read+9000_000 || len(*got.Items[0].Parts) != 2 || (*got.Items[0].Parts)[1] != 3 || ItemsOf(got.Kind) != ItemsTopics {
		t.Fatalf("%+v", got)
	}
	in.Future = nil
	for _, i := range Issues(in) {
		if i.Kind == KindFutureTimestamp {
			t.Fatal("an issue without a stamp")
		}
	}
}
