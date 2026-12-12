package store

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestInternalTopicLivesGivesTheIdentifiersOfTheInternalTopics(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 5*time.Minute)
	second.Topics = append(second.Topics,
		source.Topic{Name: "app-store-changelog", ID: "id-1", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}},
		source.Topic{Name: "plain", ID: "id-2", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}})
	e.ingest(second, CaptureOK)
	third := next(second, 5*time.Minute)
	third.Topics = third.Topics[:len(third.Topics)-2]
	e.ingest(third, CaptureOK)

	lives, err := e.h.InternalTopicLives(e.ctx, first.At, third.At+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(lives) != 1 || lives[0].Name != "app-store-changelog" || lives[0].ID != "id-1" || lives[0].From != second.At || lives[0].To != third.At {
		t.Fatalf("only the internal topic, closed where it was seen gone: %+v", lives)
	}
}
