package clusters

import (
	"math"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/source"
)

const (
	gib   = int64(1) << 30
	week  = int64(7 * 24 * time.Hour / time.Millisecond)
	dayMs = int64(24 * time.Hour / time.Millisecond)
)

// effective builds the input of a topic of n partitions, 3 replicas each, with the same figures on all of them:
// the log holds 1,000,000 messages, so a message weighs size/1e6 bytes; writeGiBPerDay is what is written.
func effective(retMs, retBytes int64, size int64, writeGiBPerDay float64, purge *float64, n int) *EffectiveRetention {
	tp := &source.Topic{Name: "t", RetentionMs: retMs, RetentionBytes: retBytes}
	in := retentionInput{Topic: tp, Now: 1_800_000_000_000,
		Sizes: map[int32]int64{}, Start: map[int32]int64{}, End: map[int32]int64{}, PurgeRate: map[int32]float64{}, WriteRate: map[int32]float64{}}
	for i := 0; i < n; i++ {
		id := int32(i)
		tp.Partitions = append(tp.Partitions, source.Partition{ID: id, Replicas: []int32{1, 2, 3}})
		if size >= 0 {
			in.Sizes[id] = size
		}
		in.Start[id], in.End[id] = 0, 1_000_000
		if writeGiBPerDay > 0 {
			bytesPerSec := writeGiBPerDay * float64(gib) / 86400
			in.WriteRate[id] = bytesPerSec / (float64(size) / 1e6) // messages per second
		}
		if purge != nil {
			in.PurgeRate[id] = *purge
		}
	}
	return effectiveRetention(in)
}

func f(v float64) *float64 { return &v }

func TestEffectiveRetentionVerdicts(t *testing.T) {
	// The example: 7 days set, 50 GiB, 20 GiB a day: the size decides and a message stays 2.5 days.
	got := effective(week, 50*gib, 50*gib, 20, f(0), 3)
	if got.Verdict != RetSize || got.ShortestMs == nil || math.Abs(float64(*got.ShortestMs-5*dayMs/2)) > 1000 {
		t.Fatalf("the example: %+v kept %v", got, got.ShortestMs)
	}
	if got.Counts[RetSize] != 3 || got.FillMax == nil || *got.FillMax != 1 {
		t.Errorf("counts %v fill %v", got.Counts, got.FillMax)
	}
	// The proposal keeps the seven days: 20 GiB a day for 7 days = 140 GiB by partition, 90 GiB more than now, on 3 replicas of 3 partitions.
	if p := got.Proposal; p == nil || math.Abs(float64(p.RetentionBytes-140*gib)) > float64(gib)/100 || math.Abs(float64(p.ExtraBytes-90*gib*9)) > float64(gib) {
		t.Errorf("proposal %+v", p)
	}

	// time: the start moved and the size is under the limit; the duration is the one set.
	if got := effective(week, 100*gib, 20*gib, 5, f(3), 2); got.Verdict != RetTime || *got.MedianMs != week || got.Proposal != nil {
		t.Errorf("time: %+v", got)
	}
	// time with no size limit.
	if got := effective(week, -1, 20*gib, 5, f(3), 2); got.Verdict != RetTime || got.Partitions[0].Fill != nil {
		t.Errorf("time without a limit: %+v", got)
	}
	// size_soon: under the limit, the start did not move, and at 20 GiB a day 50 GiB are reached in 2.5 days, before 7.
	soon := effective(week, 50*gib, 30*gib, 20, f(0), 2)
	if soon.Verdict != RetSizeSoon || soon.Partitions[0].ReachedInMs == nil || math.Abs(float64(*soon.Partitions[0].ReachedInMs-dayMs)) > 1000 { // 20 GiB left at 20 GiB a day
		t.Errorf("size_soon: %+v", soon.Partitions[0])
	}
	// not_yet: the start did not move, the limit is far.
	if got := effective(week, 500*gib, 20*gib, 1, f(0), 2); got.Verdict != RetNotYet || *got.MedianMs != week {
		t.Errorf("not_yet: %+v", got)
	}
	// unlimited, compacted, from the configuration.
	if got := effective(-1, -1, 20*gib, 1, f(0), 2); got.Verdict != RetUnlimited || got.MedianMs != nil {
		t.Errorf("unlimited: %+v", got)
	}
	tp := &source.Topic{Name: "c", RetentionMs: week, Config: map[string]string{"cleanup.policy": "compact"}, Partitions: []source.Partition{{ID: 0}}}
	if got := effectiveRetention(retentionInput{Topic: tp}); got.Verdict != RetCompacted {
		t.Errorf("compacted: %+v", got)
	}
}

// Unknown, with its reason: no size, no history (fewer than two points of the start over 24 h), no write rate.
func TestEffectiveRetentionUnknownSaysWhy(t *testing.T) {
	if got := effective(week, 50*gib, -1, 5, f(0), 2); got.Verdict != RetUnknown || got.Unknown[ReasonNoSize] != 2 || len(got.Counts) != 0 {
		t.Errorf("no size: %+v", got)
	}
	if got := effective(week, 50*gib, 20*gib, 5, nil, 2); got.Verdict != RetUnknown || got.Unknown[ReasonNoHistory] != 2 {
		t.Errorf("no history: %+v", got)
	}
	// The size is reached but nothing is written: the limit is said, the duration is not.
	// It is an unknown with its reason (the OpenAPI and the guide say so), whose fill still says that the limit is reached.
	got := effective(week, 50*gib, 50*gib, 0, f(0), 2)
	if got.Verdict != RetUnknown || got.Unknown[ReasonNoRate] != 2 || got.Counts[RetSize] != 0 || got.Partitions[0].Verdict != RetUnknown || got.Partitions[0].Reason != ReasonNoRate ||
		got.Partitions[0].KeptMs != nil || got.ShortestMs != nil || got.Proposal != nil || got.Partitions[0].Fill == nil || *got.Partitions[0].Fill != 1 {
		t.Errorf("no rate: %+v", got)
	}
	// Some partitions unknown, the others decide; the unknown ones are counted apart.
	tp := &source.Topic{Name: "t", RetentionMs: week, RetentionBytes: 50 * gib, Partitions: []source.Partition{{ID: 0}, {ID: 1}, {ID: 2}}}
	in := retentionInput{Topic: tp, Sizes: map[int32]int64{0: 50 * gib, 1: 50 * gib}, Start: map[int32]int64{0: 0, 1: 0}, End: map[int32]int64{0: 1e6, 1: 1e6},
		PurgeRate: map[int32]float64{}, WriteRate: map[int32]float64{0: 10, 1: 10}}
	if got := effectiveRetention(in); got.Verdict != RetSize || got.Counts[RetSize] != 2 || got.Unknown[ReasonNoSize] != 1 {
		t.Errorf("mixed: %+v", got)
	}
}

// The tiered storage has no fill; the marks give the age of the oldest message only when they close it.
func TestEffectiveRetentionRemoteStorageAndControl(t *testing.T) {
	tp := &source.Topic{Name: "t", RetentionMs: week, RetentionBytes: 50 * gib, RemoteStorage: true, Partitions: []source.Partition{{ID: 0}, {ID: 1}}}
	in := retentionInput{Topic: tp, Now: 10_000_000, Sizes: map[int32]int64{0: 10 * gib, 1: 10 * gib}, Start: map[int32]int64{}, End: map[int32]int64{},
		PurgeRate: map[int32]float64{0: 1, 1: 1},
		Dates:     map[int32]collector.Bracket{0: {Since: 1_000_000, Until: 2_000_000}, 1: {Until: 2_000_000, Open: true}}}
	got := effectiveRetention(in)
	if got.FillMax != nil || got.Partitions[0].Fill != nil || !got.RemoteStorage {
		t.Errorf("tiered storage has no fill: %+v", got)
	}
	if p := got.Partitions[0]; p.AgeMinMs == nil || *p.AgeMinMs != 8_000_000 || *p.AgeMaxMs != 9_000_000 {
		t.Errorf("age of a closed bracket: %+v", p)
	}
	if got.Partitions[1].AgeMinMs != nil {
		t.Errorf("an open bracket gives no age: %+v", got.Partitions[1])
	}
}

// The detail of a topic carries the block of the effective retention, live, and the figures of its summary.
func TestTopicDetailCarriesTheEffectiveRetention(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	var d struct {
		Summary struct {
			MessagesApprox *int64 `json:"messages_approx"`
			Policy         string `json:"policy"`
			LastWrite      *int64 `json:"last_write"`
		} `json:"summary"`
		Retention *EffectiveRetention `json:"retention"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/clickstream", &d); status != 200 {
		t.Fatal(status)
	}
	if d.Retention == nil || len(d.Retention.Partitions) == 0 || d.Retention.SetMs != week || d.Retention.SetBytes != -1 {
		t.Fatalf("retention: %+v", d.Retention)
	}
	if d.Retention.Verdict == "" || d.Summary.MessagesApprox == nil || *d.Summary.MessagesApprox <= 0 || d.Summary.Policy != "delete" {
		t.Errorf("summary %+v, verdict %q", d.Summary, d.Retention.Verdict)
	}
}

// The list carries the verdict of each topic live and nothing at a past date; the new sorts and the filter on the
// mean size answer; a mean size that is not known is not kept by the filter.
func TestTopicListCarriesTheRetentionAndSortsOnIt(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	type row struct {
		Name      string   `json:"name"`
		By        string   `json:"retention_by"`
		Kept      *int64   `json:"retention_kept_ms"`
		Fill      *float64 `json:"retention_fill"`
		NearMax   bool     `json:"near_max"`
		MeanSize  *int64   `json:"mean_size"`
		Compacted bool     `json:"compacted"`
	}
	var page struct {
		Items []row `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics", &page); status != 200 || len(page.Items) == 0 {
		t.Fatalf("topics: %d, %d rows", status, len(page.Items))
	}
	byName := map[string]row{}
	for _, it := range page.Items {
		byName[it.Name] = it
		if it.By == "" {
			t.Errorf("%s: no verdict", it.Name)
		}
	}
	if c := byName["audit-log"]; c.By != RetCompacted {
		t.Errorf("audit-log: %+v", c)
	}
	// Sorted on the mean size: those that have one, then those that have not, ascending and descending.
	for _, desc := range []bool{false, true} {
		var s struct {
			Items []row `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/topics?sort=mean_size&desc="+strconv.FormatBool(desc), &s); status != 200 {
			t.Fatal(status)
		}
		seenUnknown, prev := false, int64(0)
		for i, it := range s.Items {
			if it.MeanSize == nil {
				seenUnknown = true
				continue
			}
			if seenUnknown {
				t.Fatalf("a topic with a mean size comes after one without: %v", s.Items)
			}
			if i > 0 && prev != 0 && ((!desc && *it.MeanSize < prev) || (desc && *it.MeanSize > prev)) {
				t.Errorf("desc=%v: %d after %d", desc, *it.MeanSize, prev)
			}
			prev = *it.MeanSize
		}
	}
	for _, key := range []string{"fill", "kept"} {
		if status := r.get("/api/v1/clusters/demo/topics?sort="+key, &page); status != 200 {
			t.Errorf("sort=%s: %d", key, status)
		}
	}
	var big struct {
		Items []row `json:"items"`
	}
	r.get("/api/v1/clusters/demo/topics?min_mean_size=500", &big)
	if len(big.Items) == 0 {
		t.Fatal("min_mean_size=500 keeps nothing")
	}
	for _, it := range big.Items {
		if it.MeanSize == nil || *it.MeanSize < 500 {
			t.Errorf("min_mean_size=500 kept %+v", it)
		}
	}
	if status := r.get("/api/v1/clusters/demo/topics?min_mean_size=-1", &big); status != 400 {
		t.Errorf("min_mean_size=-1: %d", status)
	}
	// A past date: no retention field.
	var past struct {
		Live  bool  `json:"live"`
		Items []row `json:"items"`
	}
	at := r.clk.Now().Add(-5 * time.Minute).UnixMilli()
	if status := r.get("/api/v1/clusters/demo/topics?at="+strconv.FormatInt(at, 10), &past); status != 200 || past.Live || len(past.Items) == 0 {
		t.Fatalf("past: %d live %v", status, past.Live)
	}
	for _, it := range past.Items {
		if it.By != "" || it.Kept != nil || it.Fill != nil || it.NearMax {
			t.Errorf("past %s: %+v", it.Name, it)
		}
	}
}

// A configuration that did not come is not a configuration of zeros: nothing is said of the limits, whatever the sizes say.
func TestEffectiveRetentionOfAnUnreadConfigurationIsUnknown(t *testing.T) {
	tp := &source.Topic{Name: "t", ConfigUnread: true, Partitions: []source.Partition{{ID: 0}, {ID: 1}}}
	in := retentionInput{Topic: tp, Sizes: map[int32]int64{0: 10 * gib, 1: 10 * gib}, Start: map[int32]int64{}, End: map[int32]int64{}, PurgeRate: map[int32]float64{0: 1, 1: 1}, WriteRate: map[int32]float64{}}
	got := effectiveRetention(in)
	if got.Verdict != RetUnknown || got.Unknown[ReasonNoConfig] != 2 || len(got.Counts) != 0 || got.SetMs != -1 || got.SetBytes != -1 || got.FillMax != nil {
		t.Errorf("unread: %+v", got)
	}
	for _, p := range got.Partitions {
		if p.Verdict != RetUnknown || p.Reason != ReasonNoConfig || p.Fill != nil || p.Size != 10*gib {
			t.Errorf("partition %d: %+v", p.Partition, p)
		}
	}
	// Not a verdict of "unlimited" either when the topic would have been compacted: its policy is not known.
	tp.Config = map[string]string{"cleanup.policy": "compact"}
	if got := effectiveRetention(in); got.Verdict != RetUnknown {
		t.Errorf("unread and compacted: %+v", got)
	}
}

// A compacted topic has its own verdict whatever its limits say: no age or size decides, the zero or the absence of a limit
// does not make it « unlimited ».
func TestEffectiveRetentionOfACompactedTopicIsCompacted(t *testing.T) {
	for _, tp := range []*source.Topic{
		{Name: "a", RetentionMs: 0, RetentionRead: true},
		{Name: "b", RetentionMs: -1, RetentionBytes: -1},
		{Name: "c", RetentionMs: week, RetentionBytes: 50 * gib},
	} {
		tp.Config = map[string]string{"cleanup.policy": "compact"}
		tp.Partitions = []source.Partition{{ID: 0}, {ID: 1}}
		in := retentionInput{Topic: tp, Sizes: map[int32]int64{0: 60 * gib, 1: 1}, Start: map[int32]int64{}, End: map[int32]int64{}, PurgeRate: map[int32]float64{}, WriteRate: map[int32]float64{}}
		got := effectiveRetention(in)
		if got.Verdict != RetCompacted || got.Counts[RetCompacted] != 2 || len(got.Unknown) != 0 {
			t.Errorf("%s: %+v", tp.Name, got)
		}
	}
	// compact and delete is purged by age, like any other.
	tp := &source.Topic{Name: "d", RetentionMs: week, RetentionBytes: -1, Config: map[string]string{"cleanup.policy": "compact,delete"}, Partitions: []source.Partition{{ID: 0}}}
	in := retentionInput{Topic: tp, Sizes: map[int32]int64{0: gib}, Start: map[int32]int64{}, End: map[int32]int64{}, PurgeRate: map[int32]float64{0: 3}, WriteRate: map[int32]float64{}}
	if got := effectiveRetention(in); got.Verdict != RetTime {
		t.Errorf("compact,delete: %+v", got)
	}
}

// retention.ms=0 is a value, not "not read": it is a limit (nothing is kept), never « unlimited ». Only a source that does
// not resolve the retention (the simulator) leaves it to the key set on the topic, then Kafka's default.
func TestEffectiveRetentionOfAZeroRetention(t *testing.T) {
	got := effective(0, -1, 20*gib, 5, f(3), 2)
	if got.Verdict != RetTime || got.SetMs != 0 || got.MedianMs == nil || *got.MedianMs != 0 || got.Proposal != nil {
		t.Errorf("zero: %+v", got)
	}
	if got := effective(0, -1, 20*gib, 5, f(0), 2); got.Verdict != RetNotYet || got.Verdict == RetUnlimited || got.SetMs != 0 {
		t.Errorf("zero, the start not moved: %+v", got)
	}
	// Through the cluster: a zero that was read stays, a zero that was not (the simulator) takes the key, then the default.
	r := newRig(t)
	r.run(4)
	latest := r.c.coll.Latest()
	snap := &latest
	data := &retentionData{purge: map[string]float64{}, write: map[string]float64{}}
	topic := func(read bool, cfg map[string]string) *EffectiveRetention {
		tp := &source.Topic{Name: "orders", RetentionMs: 0, RetentionRead: read, RetentionBytes: -1, Config: cfg, Partitions: []source.Partition{{ID: 0}}}
		return r.c.effectiveRetentionWith(data, snap.Topology, tp, snap)
	}
	if got := topic(true, nil); got.SetMs != 0 {
		t.Errorf("a zero read: %+v", got)
	}
	if got := topic(false, nil); got.SetMs != week {
		t.Errorf("a zero not read: %+v", got)
	}
	if got := topic(false, map[string]string{"retention.ms": "3600000"}); got.SetMs != 3600000 {
		t.Errorf("a zero not read, the key set: %+v", got)
	}
}

// The sizes of a list are indexed by topic once, the biggest replica of each partition.
func TestReplicaSizesByTopic(t *testing.T) {
	topo := &source.Topology{ReplicaSizes: []source.ReplicaSize{
		{Topic: "a", Partition: 0, Broker: 1, Size: 5}, {Topic: "a", Partition: 0, Broker: 2, Size: 9}, {Topic: "a", Partition: 1, Broker: 1, Size: 2}, {Topic: "b", Partition: 0, Broker: 1, Size: 7},
	}}
	got := replicaSizesByTopic(topo)
	if len(got) != 2 || got["a"][0] != 9 || got["a"][1] != 2 || got["b"][0] != 7 || len(got["a"]) != 2 {
		t.Errorf("by topic: %v", got)
	}
}

func TestTopicFillMaxIsTheFillMaxOfTheRetention(t *testing.T) {
	const gb = int64(1 << 30)
	mk := func(mod func(*source.Topic)) *source.Topic {
		tp := &source.Topic{Name: "t", RetentionBytes: 50 * gb, RetentionMs: -1, Partitions: []source.Partition{{ID: 0}, {ID: 1}}}
		if mod != nil {
			mod(tp)
		}
		return tp
	}
	sizes := map[int32]int64{0: 20 * gb, 1: 48*gb + gb/10}
	got, ok := topicFillMax(mk(nil), sizes)
	if !ok || got < 0.961 || got > 0.963 {
		t.Fatalf("%v %v", got, ok)
	}
	if want := effectiveRetention(retentionInput{Topic: mk(nil), Sizes: sizes}).FillMax; want == nil || *want != got {
		t.Errorf("the retention says %v", want)
	}
	for name, tp := range map[string]*source.Topic{
		"no limit":  mk(func(t *source.Topic) { t.RetentionBytes = -1 }),
		"compacted": mk(func(t *source.Topic) { t.Config = map[string]string{"cleanup.policy": "compact"} }),
		"tiered":    mk(func(t *source.Topic) { t.RemoteStorage = true }),
		"not read":  mk(func(t *source.Topic) { t.ConfigUnread = true }),
	} {
		if _, ok := topicFillMax(tp, sizes); ok {
			t.Errorf("%s: a fill", name)
		}
	}
	if _, ok := topicFillMax(mk(nil), nil); ok {
		t.Error("no size: a fill")
	}
}

// Early are the partitions that the size erases before the time set: at their limit is not enough.
func TestEffectiveRetentionCountsTheEarly(t *testing.T) {
	// 20 GiB a day against 50 GiB: 2.5 days kept of the 7 set.
	if got := effective(week, 50*gib, 50*gib, 20, f(0), 3); got.Early != 3 {
		t.Errorf("before the time set: %+v", got)
	}
	// At the limit, but 50 days kept of the 7 set.
	if got := effective(week, 50*gib, 50*gib, 1, f(0), 3); got.Counts[RetSize] != 3 || got.Early != 0 {
		t.Errorf("kept longer than set: %+v", got)
	}
	// No time set: nothing is early.
	if got := effective(-1, 50*gib, 50*gib, 20, f(0), 3); got.Counts[RetSize] != 3 || got.Early != 0 {
		t.Errorf("no time: %+v", got)
	}
	// Not at the limit yet: nothing is erased early.
	if got := effective(week, 50*gib, 40*gib, 20, f(0), 3); got.Counts[RetSizeSoon] != 3 || got.Early != 0 {
		t.Errorf("size soon: %+v", got)
	}
}

// In the list, a topic that the size erases before the time set says its shortest duration, not the median of its partitions.
func TestTheListSaysTheShortestKeptTimeWhenTheSizeErasesEarly(t *testing.T) {
	short, med, long := int64(6*day), int64(7*day), int64(8*day)
	var o topicOut
	o.setRetention(&EffectiveRetention{Verdict: RetTime, SetMs: 7 * day, Early: 1, ShortestMs: &short, MedianMs: &med, LongestMs: &long})
	if o.RetentionKeptMs == nil || *o.RetentionKeptMs != short {
		t.Errorf("early: %v, want %d", o.RetentionKeptMs, short)
	}
	var p topicOut
	p.setRetention(&EffectiveRetention{Verdict: RetTime, SetMs: 7 * day, ShortestMs: &short, MedianMs: &med, LongestMs: &long})
	if p.RetentionKeptMs == nil || *p.RetentionKeptMs != med {
		t.Errorf("not early: %v, want %d", p.RetentionKeptMs, med)
	}
}
