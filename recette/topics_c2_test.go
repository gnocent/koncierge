//go:build bench

package recette

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
)

// Step 13 of the lot C2a of the v30: the effective retention on a real Kafka (recette/pass-topics.sh plays 3.9.2 and
// 4.4.0, with KC_PASS_RUN='^TestTopicsC2Retention$'). The oracles are Kafka itself, asked without Koncierge:
//   - a topic limited by size (retention.bytes of 6 MiB a partition, segments of 1 MiB) is written faster than it can
//     keep: its verdict is "size" and the fill of each partition is the biggest replica that DescribeLogDirs gives over
//     the limit;
//   - the start of its log, and that of a topic limited by time (retention.ms of 20 s), advances at Kafka, and the
//     topic limited by time is judged "time".
//
// Koncierge reads the series of the day (the starts and the ends) once and again every half hour: as in the test of the
// v16, it is stopped and started again on the same data once the topics have been written to for a while.

const (
	c2Size    = "c2-size"
	c2Time    = "c2-time"
	c2Limit   = 6 << 20 // retention.bytes, by partition
	c2Parts   = 3
	c2Warmup  = 4 * time.Minute
	c2Verdict = 3 * time.Minute
)

// c2Retention is what the detail of a topic says of its retention.
type c2Retention struct {
	Retention *struct {
		Verdict    string `json:"verdict"`
		SetBytes   int64  `json:"set_bytes"`
		Partitions []struct {
			Partition int32    `json:"partition"`
			Verdict   string   `json:"verdict"`
			Size      int64    `json:"size"`
			Fill      *float64 `json:"fill"`
			KeptMs    *int64   `json:"kept_ms"`
		} `json:"partitions"`
	} `json:"retention"`
}

func TestTopicsC2Retention(t *testing.T) {
	b := tvUp(t)
	b.tvTopicWith(c2Size, c2Parts, map[string]string{"retention.bytes": fmt.Sprint(c2Limit), "segment.bytes": "1048576"})
	b.tvTopicWith(c2Time, c2Parts, map[string]string{"retention.ms": "20000", "segment.ms": "5000"})
	s := tvKoncierge(t, func(string) {})
	c := s.client()
	waitFor(t, "the first reading", 90*time.Second, func() bool {
		var sum struct{ Counts struct{ Brokers int } }
		return c.get("/api/v1/clusters/"+tvCluster+"/summary", &sum) == 200
	})
	waitFor(t, "the topics in the list", 60*time.Second, func() bool { l := tvList(c); _, a := l[c2Size]; _, d := l[c2Time]; return a && d })
	time.Sleep(8 * time.Second) // four readings

	stopSize := b.tvFeed(c2Size, 100, c2Parts, 10000, false) // 1 MB/s over three partitions: the 6 MiB are reached in about 20 s
	b.tvFeed(c2Time, 20, c2Parts, 100, false)
	fed := time.Now()
	time.Sleep(c2Warmup)
	stopSize()
	time.Sleep(30 * time.Second) // Kafka's last checks (every 5 s) and the reading of the sizes
	s = s.tvRestart()
	c = s.client()

	// A server that has just started answers 503 until its first reading: that is "not yet", not a failure.
	read := func(topic string) (c2Retention, bool) {
		var d c2Retention
		return d, c.get("/api/v1/clusters/"+tvCluster+"/topics/"+topic, &d) == 200
	}
	var size c2Retention
	waitDump(t, c2Size+" to be judged by size", c2Verdict, func() bool {
		var ok bool
		size, ok = read(c2Size)
		return ok && size.Retention != nil && size.Retention.Verdict == "size"
	}, func() { t.Logf("dump: %+v", size.Retention) })
	waitDump(t, c2Time+" to be judged by time", c2Verdict, func() bool {
		d, ok := read(c2Time)
		return ok && d.Retention != nil && d.Retention.Verdict == "time"
	}, func() { d, _ := read(c2Time); t.Logf("dump: %+v", d.Retention) })

	// The fill of each partition against the biggest replica of DescribeLogDirs.
	dirs, err := b.adm.DescribeAllLogDirs(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	biggest := map[int32]int64{}
	dirs.Each(func(d kadm.DescribedLogDir) {
		for p, dp := range d.Topics[c2Size] {
			biggest[p] = max(biggest[p], dp.Size)
		}
	})
	size, _ = read(c2Size)
	if len(size.Retention.Partitions) != c2Parts || size.Retention.SetBytes != c2Limit {
		t.Fatalf("%s: %+v", c2Size, size.Retention)
	}
	for _, p := range size.Retention.Partitions {
		oracle := float64(biggest[p.Partition]) / c2Limit
		t.Logf("fact: %s p%d: verdict %s, size %d (Kafka %d), fill %.3f (Kafka %.3f), kept %d ms", c2Size, p.Partition, p.Verdict, p.Size, biggest[p.Partition], orZeroF(p.Fill), oracle, keptOf(p.KeptMs))
		if p.Verdict != "size" || p.Fill == nil || math.Abs(*p.Fill-oracle) > 0.02 || oracle < 1 {
			t.Errorf("%s p%d: verdict %q, fill %v, Kafka's %.3f (the log of a partition that is cut by size weighs the limit and up to a segment more)", c2Size, p.Partition, p.Verdict, p.Fill, oracle)
		}
		if p.KeptMs == nil || *p.KeptMs <= 0 {
			t.Errorf("%s p%d: no duration kept (%v)", c2Size, p.Partition, p.KeptMs)
		}
	}
	// The start of the log advances at Kafka: that is what the time verdict rests on.
	for _, topic := range []string{c2Size, c2Time} {
		st, err := b.adm.ListStartOffsets(context.Background(), topic)
		if err != nil {
			t.Fatal(err)
		}
		var moved int
		st.Each(func(o kadm.ListedOffset) {
			if o.Offset > 0 {
				moved++
			}
		})
		t.Logf("fact: %s: the start of %d of %d partitions advanced at Kafka after %s of writing", topic, moved, c2Parts, time.Since(fed).Round(time.Second))
		if moved != c2Parts {
			t.Errorf("%s: the start advanced on %d of %d partitions", topic, moved, c2Parts)
		}
	}
}

func orZeroF(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}

func keptOf(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}
