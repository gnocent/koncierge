package clusters

import (
	"context"
	"slices"
	"testing"

	"koncierge/internal/source"
)

// spentSource lets the reading of the first partition spend the whole budget of messages, so that the others are
// never read.
type spentSource struct {
	source.Source
}

func (s spentSource) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	if partition != 0 {
		<-ctx.Done()
		return ctx.Err()
	}
	return s.Source.Scan(ctx, topic, partition, from, fn)
}

// A partition that the reading did not get to is not counted as read, and is named.
func TestReadAllPartitionsNamesTheOnesItDidNotRead(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = spentSource{r.c.src}
	var p struct {
		PartitionsRead int     `json:"partitions_read"`
		Incomplete     []int32 `json:"incomplete"`
		Stopped        string  `json:"stopped"`
	}
	for _, query := range []string{"?from=0", "?last=100"} {
		if status := r.get("/api/v1/clusters/demo/topics/hot-events/messages"+query, &p); status != 200 {
			t.Fatalf("%s: %d", query, status)
		}
		if p.Stopped != "time" || p.PartitionsRead != 1 || !slices.Equal(p.Incomplete, []int32{1, 2}) {
			t.Errorf("%s: stopped %q, read %d, incomplete %v", query, p.Stopped, p.PartitionsRead, p.Incomplete)
		}
	}
}
