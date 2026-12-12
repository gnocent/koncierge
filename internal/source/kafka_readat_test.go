package source

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
)

// A configuration kept between two readings says when it was really read, so that a change
// found later is dated from that reading and not from the capture that took it out of the cache.
func TestConfigsSayWhenTheyWereReallyRead(t *testing.T) {
	begin := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	clk := clock.NewManual(begin)
	fc, k := onFake(t, KafkaOptions{Clock: clk, ConfigInterval: 5 * time.Minute}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	ctx := context.Background()
	at := func(d time.Duration) int64 { return begin.Add(d).UnixMilli() }
	read := func(d time.Duration) *Topology {
		t.Helper()
		clk.Set(begin.Add(d))
		topo, err := k.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return topo
	}
	check := func(topo *Topology, broker int64, topics map[string]int64) {
		t.Helper()
		if got := topo.Brokers[0].ConfigAt; got != broker {
			t.Errorf("broker read at %d, want %d", got, broker)
		}
		for name, want := range topics {
			if got := topo.Topic(name).ConfigAt; got != want {
				t.Errorf("topic %s read at %d, want %d", name, got, want)
			}
		}
	}

	check(read(0), at(0), map[string]int64{"t": at(0)})

	// A topic that appears is read at once, the others come from the cache.
	raw, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := kadm.NewClient(raw).CreateTopic(ctx, 1, 1, nil, "u"); err != nil {
		t.Fatal(err)
	}
	check(read(time.Minute), at(0), map[string]int64{"t": at(0), "u": at(time.Minute)})

	// A topic changed from here is read again alone.
	retention := "86400000"
	if err := k.TopicAlter(ctx, "t", map[string]*string{"retention.ms": &retention}); err != nil {
		t.Fatal(err)
	}
	check(read(2*time.Minute), at(0), map[string]int64{"t": at(2 * time.Minute), "u": at(time.Minute)})

	// The full reading takes everything again.
	check(read(6*time.Minute), at(6*time.Minute), map[string]int64{"t": at(6 * time.Minute), "u": at(6 * time.Minute)})
}

// A batch lost in a full reading is not read by it: it keeps the date of the reading that did
// read it, until the next capture asks it again.
func TestLostBatchKeepsTheDateOfItsLastReading(t *testing.T) {
	names := make([]string, 1200)
	for i := range names {
		names[i] = fmt.Sprintf("batch.%05d", i)
	}
	kept := names[1100] // in the second batch of 1000
	begin := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	clk := clock.NewManual(begin)
	fc, k := onFake(t, KafkaOptions{Clock: clk, ConfigInterval: time.Hour}, kfake.NumBrokers(1), kfake.SeedTopics(1, names...))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	var lose atomic.Bool
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resources := req.(*kmsg.DescribeConfigsRequest).Resources
		if lose.Load() && resources[0].ResourceType == kmsg.ConfigResourceTypeTopic &&
			slices.ContainsFunc(resources, func(r kmsg.DescribeConfigsRequestResource) bool { return r.ResourceName == kept }) {
			return nil, errors.New("past the read timeout"), true
		}
		return nil, nil, false
	})
	lose.Store(true)
	clk.Advance(time.Hour)
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	topo, err := k.Topology(short)
	if err != nil {
		t.Fatal(err)
	}
	now := clk.Now().UnixMilli()
	if got := topo.Topic(names[0]).ConfigAt; got != now {
		t.Errorf("a topic of the first batch read at %d, want %d", got, now)
	}
	if tp := topo.Topic(kept); tp.ConfigUnread || tp.ConfigAt != begin.UnixMilli() {
		t.Errorf("a topic of the lost batch, read at %d, want %d: %+v", tp.ConfigAt, begin.UnixMilli(), tp)
	}
	lose.Store(false)
	clk.Advance(time.Minute)
	topo, err = k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := topo.Topic(kept).ConfigAt, clk.Now().UnixMilli(); got != want {
		t.Errorf("asked again, read at %d, want %d", got, want)
	}
}
