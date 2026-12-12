package source

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
)

// Two captures without a new reading of the sizes carry the date of the reading that gave them, not their own; a reading of the
// sizes changes it.
func TestLogDirsAtIsTheDateOfTheReadingOfTheSizes(t *testing.T) {
	_, k := onFake(t, KafkaOptions{LogDirInterval: time.Hour}, kfake.NumBrokers(2), kfake.SeedTopics(2, "a"))
	first, err := k.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.LogDirsAt == 0 || len(first.ReplicaSizes) == 0 {
		t.Fatalf("the first capture reads the sizes: at %d, %d sizes", first.LogDirsAt, len(first.ReplicaSizes))
	}
	time.Sleep(20 * time.Millisecond)
	second, err := k.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second.At <= first.At {
		t.Fatalf("the captures are not in order: %d then %d", first.At, second.At)
	}
	if second.LogDirsAt != first.LogDirsAt {
		t.Errorf("a capture without a new reading of the sizes moved their date: %d then %d", first.LogDirsAt, second.LogDirsAt)
	}
}

func TestLogDirsAtMovesWhenTheSizesAreReadAgain(t *testing.T) {
	_, k := onFake(t, KafkaOptions{LogDirInterval: time.Nanosecond}, kfake.NumBrokers(2), kfake.SeedTopics(2, "a"))
	first, err := k.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	second, err := k.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second.LogDirsAt <= first.LogDirsAt || first.LogDirsAt == 0 {
		t.Errorf("a new reading of the sizes keeps their date: %d then %d", first.LogDirsAt, second.LogDirsAt)
	}
	if second.LogDirsAt != second.At && second.LogDirsAt < second.At-1000 {
		t.Errorf("the date of the sizes %d is far from the capture %d", second.LogDirsAt, second.At)
	}
}
