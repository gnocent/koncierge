package main

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The seed of the preset split31 leaves a series of the ends for every partition of every topic of its plan, over the day.
func TestTheSeedOfSplit31WritesADayOfEndsForEveryPartition(t *testing.T) {
	data := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	if err := seedSplit(context.Background(), data, "split31", now); err != nil {
		t.Fatal(err)
	}
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	h, err := store.OpenHistory(context.Background(), data, "split31", clock.NewManual(now), ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	keys, err := h.SeriesKeys(context.Background(), collector.KindEnd, now.Add(-24*time.Hour).Unix(), now.Unix())
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
	}
	for _, k := range []string{source.PartitionKey("clics.web", 0), source.PartitionKey("clics.web", 5), source.PartitionKey("audit.connexions", 239), source.PartitionKey("fraude.alertes", 0), source.PartitionKey("gros.volume", 399)} {
		if !have[k] {
			t.Errorf("no series for %s (%d keys)", k, len(keys))
		}
	}
}

// The seed of the preset topics32 leaves fifteen days of ends and sizes for each topic that grows.
func TestTheSeedOfTopics32WritesFifteenDays(t *testing.T) {
	data := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	if err := seedTopics32(context.Background(), data, "topics32", now); err != nil {
		t.Fatal(err)
	}
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	h, err := store.OpenHistory(context.Background(), data, "topics32", clock.NewManual(now), ret)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	for _, kind := range []string{collector.KindTopicEnd, collector.KindTopicBytes} {
		keys, err := h.SeriesKeys(context.Background(), kind, now.Add(-14*24*time.Hour).Unix(), now.Unix())
		if err != nil || len(keys) != 3 {
			t.Errorf("%s: %v %v", kind, keys, err)
		}
	}
}

// The three topics that grow hold, at the end of now, more messages than they write in fifteen days: the series of the seed is nowhere null.
func TestTheTopicsThatGrowHoldMoreThanFifteenDaysOfWriting(t *testing.T) {
	sc, err := sim.New("topics32", clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	for topic, g := range topics32Rate {
		sample, err := sc.Offsets(context.Background(), []string{topic}, nil)
		if err != nil {
			t.Fatal(err)
		}
		var end int64
		for _, e := range sample.End[topic] {
			end += e
		}
		if want := int64(g.rate * 15 * 86400); end < want {
			t.Errorf("%s: end %d, fifteen days of writing %d", topic, end, want)
		}
	}
}
