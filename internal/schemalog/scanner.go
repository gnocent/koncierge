package schemalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/source"
)

// ErrAbsent is the answer of a cluster that says the topic does not exist (it could be asked: the account may describe it).
var ErrAbsent = errors.New("the topic does not exist")

// SourceScanner reads the topic through a source of the collector (Kafka or the simulator).
type SourceScanner struct{ S source.Source }

// Bounds gives where the partition 0 of the topic begins and ends. A refusal is the error of the listing; a topic that the
// cluster says it does not have is ErrAbsent.
func (s SourceScanner) Bounds(ctx context.Context, topic string) (int64, int64, error) {
	start, stable, err := s.S.StableOffsets(ctx, topic)
	if errors.Is(err, kerr.UnknownTopicOrPartition) {
		return 0, 0, fmt.Errorf("%w: %s", ErrAbsent, topic)
	}
	if err != nil {
		return 0, 0, err
	}
	end, ok := stable[0]
	if !ok {
		return 0, 0, fmt.Errorf("%w: %s has no partition 0", ErrAbsent, topic)
	}
	return start[0], end, nil
}

// Scan reads from an offset to the end of the partition.
func (s SourceScanner) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	return s.S.Scan(ctx, topic, partition, from, fn)
}
