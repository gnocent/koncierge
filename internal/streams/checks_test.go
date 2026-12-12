package streams

import "testing"

func TestChecksThreeFindingsAndSilence(t *testing.T) {
	topics := []TopicFacts{
		{Topic: "a-s-changelog", Replicas: 1, CleanupPolicy: "compact"},
		{Topic: "a-w-changelog", Replicas: 3, CleanupPolicy: "delete"},
		{Topic: "a-ok-changelog", Replicas: 3, CleanupPolicy: "compact,delete"},
		{Topic: "a-unk-changelog", Replicas: 3},
		{Topic: "a-r-repartition", Repartition: true, StartStillMs: 30 * hourMs, GrowthBytes: 2 << 30},
		{Topic: "a-q-repartition", Repartition: true, StartStillMs: 30 * hourMs, GrowthBytes: 1 << 20},
		{Topic: "a-p-repartition", Repartition: true, StartStillMs: hourMs, GrowthBytes: 2 << 30},
	}
	got := ChecksOf(true, topics)
	want := []Finding{{CheckOneCopy, "a-s-changelog", true}, {CheckNotCompacted, "a-w-changelog", false}, {CheckRepartStuck, "a-r-repartition", false}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %+v", i, got[i])
		}
	}
	if len(ChecksOf(false, topics)) != 0 {
		t.Fatal("an application that is not certain is not checked")
	}
}
