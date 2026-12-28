package clusters

import (
	"slices"
	"testing"
)

func costIn(mode string) estimateIn {
	return estimateIn{
		Mode: mode, Partitions: []int32{0, 1, 2, 3},
		Start: map[int32]int64{0: 0, 1: 0, 2: 0, 3: 0}, End: map[int32]int64{0: 1000, 1: 1000, 2: 1000, 3: 1000},
		Rate: 40, RateKnown: true, Mean: 500, Limit: 100, N: 100,
	}
}

func TestEstimateLast(t *testing.T) {
	in := costIn(modeLast)
	e := estimateRead(in)
	if e.Messages == nil || *e.Messages != 100 || e.Bytes == nil || *e.Bytes != 50_000 || e.Partitions != 4 || e.Held != 4000 {
		t.Errorf("last 100: %+v", e)
	}
	if e.DurationMS != 5000 || !slices.Contains(e.Notes, noteMeanFromDisk) || slices.Contains(e.Notes, noteHoles) {
		t.Errorf("duration and notes: %d %v", e.DurationMS, e.Notes)
	}
	// One partition: what it holds, at most N.
	one := int32(2)
	in.Partition = &one
	in.End[2] = 30
	if e := estimateRead(in); *e.Messages != 30 || e.Partitions != 1 || !slices.Contains(e.Notes, noteApproxRate) || *e.Rate != 10 {
		t.Errorf("one partition: %+v rate %v", e, *e.Rate)
	}
	// A compacted topic: no mean, the size is not told, and the offsets may hold fewer messages.
	in = costIn(modeLast)
	in.Mean, in.Compacted = 0, true
	e = estimateRead(in)
	if e.Bytes != nil || e.MeanSize != nil || !slices.Contains(e.Notes, noteMeanUnknown) || !slices.Contains(e.Notes, noteHoles) || *e.Messages != 100 {
		t.Errorf("compacted: %+v", e)
	}
	// More partitions that hold something than N.
	in = costIn(modeLast)
	in.N = 3
	if e := estimateRead(in); !slices.Contains(e.Notes, noteOnePer) || *e.Messages != 4 {
		t.Errorf("one per partition: %+v", e)
	}
	// More than 1,000 partitions.
	in = costIn(modeLast)
	in.Partitions, in.Start, in.End = nil, map[int32]int64{}, map[int32]int64{}
	for i := int32(0); i < 1001; i++ {
		in.Partitions = append(in.Partitions, i)
		in.End[i] = 10
	}
	if e := estimateRead(in); e.Refusal != "too_many_partitions" || e.Messages != nil {
		t.Errorf("1001 partitions: %+v", e)
	}
	// The reading counts the partitions of the topic, not those that hold something: 1,001 partitions of which
	// only a few have offsets are refused too, and one partition of such a topic is not.
	for i := int32(5); i < 1001; i++ {
		delete(in.End, i)
	}
	if e := estimateRead(in); e.Refusal != "too_many_partitions" || e.Messages != nil {
		t.Errorf("1001 partitions, five that hold something: %+v", e)
	}
	one = int32(2)
	in.Partition = &one
	if e := estimateRead(in); e.Refusal != "" || e.Messages == nil {
		t.Errorf("one partition of 1001: %+v", e)
	}
}

// The brokers are the leaders that the collection knows for the partitions the reading goes over.
func TestEstimateBrokers(t *testing.T) {
	in := costIn(modeLast)
	in.Leaders = map[int32]int32{0: 1, 1: 1, 2: 2, 3: -1}
	if e := estimateRead(in); e.Brokers != 2 || e.Partitions != 4 {
		t.Errorf("every partition: %d brokers, %d partitions", e.Brokers, e.Partitions)
	}
	one := int32(0)
	in.Partition = &one
	if e := estimateRead(in); e.Brokers != 1 {
		t.Errorf("one partition: %d brokers", e.Brokers)
	}
	// The last N of a topic where only two partitions hold something goes to the leaders of those two.
	in = costIn(modeLast)
	in.Leaders = map[int32]int32{0: 1, 1: 1, 2: 2, 3: 3}
	in.End = map[int32]int64{0: 5, 1: 5, 2: 0, 3: 0}
	if e := estimateRead(in); e.Brokers != 1 || e.Partitions != 2 {
		t.Errorf("last, two partitions that hold something: %d brokers, %d partitions", e.Brokers, e.Partitions)
	}
	// A collection that knows no leader says none.
	if e := estimateRead(costIn(modeDate)); e.Brokers != 0 {
		t.Errorf("no leader known: %d brokers", e.Brokers)
	}
}

func TestEstimateOtherModes(t *testing.T) {
	// By dates: the rate over the window, bounded by what is held; a filter reads the whole window.
	in := costIn(modeDate)
	in.FromMS, in.UntilMS = 0, 60_000 // a minute at 40 a second
	e := estimateRead(in)
	if e.Messages == nil || *e.Messages != 400 { // not filtered: the first round, a page of each of the 4 partitions
		t.Errorf("dates: %+v", e)
	}
	in.Filtered = true
	e = estimateRead(in)
	if *e.Messages != 2400 || !slices.Contains(e.Notes, noteNoBrokerFilter) || *e.Bytes != 1_200_000 || !e.Filtered {
		t.Errorf("dates, filtered: %+v", e)
	}
	in.UntilMS = 86_400_000 * 1000 // far more than the logs hold
	if e := estimateRead(in); *e.Messages != 4000 {
		t.Errorf("dates, bounded by what is held: %d", *e.Messages)
	}
	// No rate measured: the window cannot be told, and the answer says so.
	in.RateKnown = false
	if e := estimateRead(in); e.Messages != nil || !slices.Contains(e.Notes, noteRateUnknown) {
		t.Errorf("no rate: %+v", e)
	}
	// A big window with a filter stops on the budget of messages.
	in = costIn(modeOffset)
	in.End[0], in.Filtered = 5_000_000, true
	p := int32(0)
	in.Partition = &p
	if e := estimateRead(in); *e.Messages != maxScanned || !slices.Contains(e.StopsOn, "scan") {
		t.Errorf("big window: %+v", e)
	}
	// Around: the window, bounded by the log.
	in = costIn(modeAround)
	in.Partition, in.Around, in.Before, in.After = &p, 500, 10, 40
	if e := estimateRead(in); *e.Messages != 51 || *e.Bytes != 25_500 {
		t.Errorf("around: %+v", e)
	}
	in.Around = 995
	if e := estimateRead(in); *e.Messages != 15 {
		t.Errorf("around near the end: %d", *e.Messages)
	}
	// A tail has no window: the rate and the duration of a tail.
	in = costIn(modeTail)
	if e := estimateRead(in); e.Messages != nil || e.DurationMS != tailFor.Milliseconds() || *e.Rate != 40 {
		t.Errorf("tail: %+v", e)
	}
	// Around with no partition is refused.
	in = costIn(modeAround)
	if e := estimateRead(in); e.Refusal == "" {
		t.Errorf("around without a partition: %+v", e)
	}
}

func TestEstimateRoute(t *testing.T) {
	r := newRig(t)
	r.run(6)
	var e readEstimate
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages/estimate?mode=last&last=100", &e); status != 200 {
		t.Fatalf("estimate: %d", status)
	}
	if e.Mode != "last" || e.Partitions != 6 || e.Messages == nil || *e.Messages != 100 || e.DurationMS != 5000 {
		t.Errorf("last: %+v", e)
	}
	if e.Brokers < 1 || e.Brokers > 6 {
		t.Errorf("the brokers that lead the 6 partitions of the collection: %d", e.Brokers)
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages/estimate?mode=date&from=0&partition=2", &e); status != 200 || e.Partitions != 1 || e.Rate == nil {
		t.Errorf("date: %d %+v", status, e)
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages/estimate?mode=last&last=100&where="+`%7B%22and%22:%5B%7B%22on%22:%22key%22,%22op%22:%22null%22%7D%5D%7D`, &e); status != 200 || !e.Filtered {
		t.Errorf("filtered: %d %+v", status, e)
	}
	for _, bad := range []string{"", "?mode=x", "?mode=around&around=3", "?mode=last&last=0", "?mode=last&partition=99", "?mode=last&where=%5B%5D", "?mode=date", "?mode=around&partition=1&around=-1"} {
		want := 400
		if bad == "?mode=last&partition=99" {
			want = 404
		}
		if status := r.get("/api/v1/clusters/demo/topics/orders/messages/estimate"+bad, nil); status != want {
			t.Errorf("%q: %d, want %d", bad, status, want)
		}
	}
	if status := r.get("/api/v1/clusters/nope/topics/orders/messages/estimate?mode=last", nil); status != 404 {
		t.Errorf("unknown cluster: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/topics/nope/messages/estimate?mode=last", nil); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}
