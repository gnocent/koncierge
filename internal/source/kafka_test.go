package source

import (
	"testing"
	"time"
)

func TestTheAdviceFollowsTheSize(t *testing.T) {
	for _, tc := range []struct {
		topics, partitions int
		config, logDirs    time.Duration
	}{
		{10, 100, 30 * time.Second, 30 * time.Second},
		{2_500, 10_000, time.Minute, 30 * time.Second},
		{25_000, 100_000, 10 * time.Minute, 2 * time.Minute},
	} {
		if got := ConfigAdvice(tc.topics); got != tc.config {
			t.Errorf("%d topics: %s", tc.topics, got)
		}
		if got := LogDirAdvice(tc.partitions); got != tc.logDirs {
			t.Errorf("%d partitions: %s", tc.partitions, got)
		}
	}
}
