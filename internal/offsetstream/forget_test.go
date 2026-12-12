package offsetstream

import (
	"fmt"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

func nullOf(group, topic string, p int32, at time.Time) *kgo.Record {
	return commitRecord(group, topic, p, -1, at, 1)
}

// The null values of a group on a topic at one instant are one aggregate: the positions held, the last
// validation read before they were forgotten, and those never held.
func TestNullValuesAreOneAggregateByGroupTopicAndInstant(t *testing.T) {
	st, _ := newTestState()
	st.positioned = true
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	st.feed(at(0), commitRecord("g", "t", 0, 10, at(0), 1), commitRecord("g", "t", 1, 10, at(time.Minute), 1))
	st.feed(at(time.Hour), nullOf("g", "t", 0, at(time.Hour)), nullOf("g", "t", 1, at(time.Hour)), nullOf("g", "t", 2, at(time.Hour))) // 2: never held
	got, dropped := st.forgetsSince(0)
	if len(got) != 1 || dropped != 0 {
		t.Fatalf("aggregates: %+v %d", got, dropped)
	}
	f := got[0]
	if f.Seq != 1 || f.Group != "g" || f.Topic != "t" || f.Partitions != 3 || f.Held != 2 || !f.LastCommit.Equal(at(time.Minute)) || f.Whole {
		t.Fatalf("aggregate: %+v", f)
	}
	if st.entries != 0 {
		t.Fatalf("entries: %d", st.entries)
	}
	// Another instant, another topic, another group: three more.
	st.feed(at(2*time.Hour), nullOf("g", "t", 0, at(2*time.Hour)), nullOf("g", "u", 0, at(2*time.Hour)), nullOf("h", "t", 0, at(2*time.Hour)))
	got, _ = st.forgetsSince(1)
	if len(got) != 3 || got[0].Seq != 2 || got[0].Held != 0 || !got[0].LastCommit.IsZero() {
		t.Fatalf("after the first: %+v", got)
	}
}

// Nothing is counted before the stream is positioned (the end of the log is not reached: history). A gap cuts the
// open instant, and the null value of the group closes into the aggregates of its instant, or stands alone.
func TestNullValuesBeforePositionedAreHistoryAndAGroupValueClosesIn(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	st.feed(at(0), nullOf("g", "t", 0, at(0)))
	if got, _ := st.forgetsSince(0); len(got) != 0 {
		t.Fatalf("not positioned: %+v", got)
	}
	st.positioned = true
	st.feed(at(time.Hour), commitRecord("g", "t", 0, 5, at(time.Hour), 1))
	st.feed(at(2*time.Hour), nullOf("g", "t", 0, at(2*time.Hour)), groupRecord("g", -1, at(2*time.Hour), 3))
	got, _ := st.forgetsSince(0)
	if len(got) != 1 || !got[0].Whole || got[0].Partitions != 1 {
		t.Fatalf("whole: %+v", got)
	}
	st.feed(at(3*time.Hour), groupRecord("lone", -1, at(3*time.Hour), 3))
	got, _ = st.forgetsSince(1)
	if len(got) != 1 || got[0].Topic != "" || !got[0].Whole || got[0].Partitions != 0 || got[0].Group != "lone" {
		t.Fatalf("alone: %+v", got)
	}
	// A gap cuts the instant: the same second, two aggregates.
	st.feed(at(4*time.Hour), nullOf("g", "t", 1, at(4*time.Hour)))
	st.gap()
	st.feed(at(4*time.Hour), nullOf("g", "t", 2, at(4*time.Hour)))
	if got, _ = st.forgetsSince(2); len(got) != 2 {
		t.Fatalf("gap: %+v", got)
	}
}

// A hundred thousand partitions of one topic are one aggregate; the list is bounded and says what it lost.
func TestAHundredThousandNullValuesAreOneAggregateAndTheListIsBounded(t *testing.T) {
	st, _ := newTestState()
	st.positioned = true
	recs := make([]*kgo.Record, 0, 100_000)
	for p := range int32(100_000) {
		recs = append(recs, nullOf("big", "t", p, t0))
	}
	for i := 0; i < len(recs); i += 5000 {
		st.feed(t0, recs[i:i+5000]...)
	}
	got, _ := st.forgetsSince(0)
	if len(got) != 1 || got[0].Partitions != 100_000 {
		t.Fatalf("aggregate: %d %+v", len(got), got)
	}
	for i := range maxForgets + 10 {
		st.forgot("many", "t", t0.Add(time.Duration(i+1)*time.Minute).UnixMilli(), false, 0, false)
	}
	got, dropped := st.forgetsSince(0)
	if len(got) > maxForgets || len(got) < maxForgets-maxForgets/10-1 || dropped != uint64(maxForgets+11-len(got)) {
		t.Fatalf("bounded: %d dropped %d", len(got), dropped)
	}
	// A caller that took the last of the lost is not told of them for ever, and the list is not moved at each aggregate.
	last := got[0].Seq
	if _, late := st.forgetsSince(last - 1); late != 0 {
		t.Errorf("still told of %d lost after taking them", late)
	}
	if _, late := st.forgetsSince(last - 3); late != 2 {
		t.Errorf("lost above the seq taken: %d, want 2", late)
	}
	n := len(got)
	st.forgot("many", "t", t0.Add(time.Duration(maxForgets+20)*time.Minute).UnixMilli(), false, 0, false)
	if more, _ := st.forgetsSince(0); len(more) != n+1 {
		t.Errorf("moved at each aggregate: %d then %d", n, len(more))
	}
}

// The commit of a position and its null value after a group capped: the position is not held, the aggregate counts it.
func TestACappedStreamCountsNullValuesWithoutHeldPositions(t *testing.T) {
	st, _ := newTestState()
	st.positioned = true
	st.feed(t0, commitRecord("c", "t", 0, 7, t0, 6)) // an unknown value version: the commits of the group are untracked
	st.feed(t0.Add(time.Hour), nullOf("c", "t", 0, t0.Add(time.Hour)))
	got, _ := st.forgetsSince(0)
	if len(got) != 1 || got[0].Held != 0 || got[0].Partitions != 1 {
		t.Fatalf("untracked: %+v", got)
	}
}

// The null value of a group looks at the aggregates open of that group only, and closes those past the gap.
func TestTheNullValueOfAGroupClosesItsOwnOpenAggregatesOnly(t *testing.T) {
	st, _ := newTestState()
	for i := range 500 {
		st.forgot(fmt.Sprintf("other-%d", i), "t", t0.UnixMilli(), false, 0, false)
	}
	st.forgot("g", "old", t0.UnixMilli(), false, 0, false)
	late := t0.Add(forgetGap + time.Minute).UnixMilli()
	st.forgot("g", "new", late, false, 0, false)
	n := st.forgetOpenN
	st.forgotWhole("g", late)
	got, _ := st.forgetsSince(0)
	for _, f := range got {
		if f.Whole != (f.Group == "g" && f.Topic == "new") {
			t.Errorf("%s/%s whole = %v", f.Group, f.Topic, f.Whole)
		}
	}
	if _, open := st.forgetOpen["g"]["old"]; open || st.forgetOpenN != n-1 {
		t.Errorf("the aggregate past the gap stays open (%d open, %d before)", st.forgetOpenN, n)
	}
}
