package clusters

import (
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestKeptUntil(t *testing.T) {
	since := int64(1_000_000)
	paused := store.ReplayJob{Source: "orders", State: store.ReplayPaused, LeftMessages: 5, Spec: store.ReplaySpec{Since: since}}
	topic := func(ms, size int64, policy string) *source.Topology {
		return &source.Topology{Topics: []source.Topic{{Name: "orders", RetentionMs: ms, RetentionRead: true, RetentionBytes: size, CleanupPolicy: policy}}}
	}
	noSince := paused
	noSince.Spec = store.ReplaySpec{}
	done := paused
	done.State = store.ReplayDone
	for name, c := range map[string]struct {
		topo *source.Topology
		job  store.ReplayJob
		want int64
	}{
		"by time":        {topic(5000, -1, "delete"), paused, since + 5000},
		"no limit":       {topic(-1, -1, "delete"), noSince, -1},
		"from the start": {topic(5000, -1, "delete"), noSince, 0},
		"a size limit":   {topic(5000, 1<<30, "delete"), paused, 0},
		"compacted":      {topic(5000, -1, "compact"), paused, 0},
		"not read":       {&source.Topology{Topics: []source.Topic{{Name: "orders"}}}, paused, 0},
		"no reading":     {nil, paused, 0},
		"ended":          {topic(5000, -1, "delete"), done, 0},
	} {
		if got := keptUntil(c.topo, c.job); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}
