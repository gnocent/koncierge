package clusters

import (
	"fmt"
	"slices"
	"testing"
)

func ptr[T any](v T) *T { return &v }

// The page keeps the positions the most behind, by lag, then topic, then
// partition, and gives them by topic then partition; q holds the topics before
// the page is cut, those without a lag come last.
func TestPageOfPositions(t *testing.T) {
	all := []positionOut{
		{Topic: "Alpha", Partition: 0, Lag: ptr(int64(5))},
		{Topic: "Alpha", Partition: 1, Lag: ptr(int64(50))},
		{Topic: "Alpha", Partition: 2}, // no end known: no lag
		{Topic: "beta", Partition: 0, Lag: ptr(int64(50))},
		{Topic: "beta", Partition: 1, Lag: ptr(int64(7))},
		{Topic: "gamma", Partition: 0, Lag: ptr(int64(7))},
		{Topic: "gamma", Partition: 1, Lag: ptr(int64(0))},
	}
	keys := func(rows []positionOut) []string {
		var out []string
		for _, po := range rows {
			out = append(out, fmt.Sprintf("%s/%d", po.Topic, po.Partition))
		}
		return out
	}
	cases := []struct {
		name          string
		q             string
		limit, offset int
		want          []string
	}{
		// The ties at 50 and at 7 are broken by topic: Alpha before beta, beta before gamma.
		{"the most behind, in order of topic", "", 3, 0, []string{"Alpha/1", "beta/0", "beta/1"}},
		{"the page after", "", 3, 3, []string{"Alpha/0", "gamma/0", "gamma/1"}},
		{"the last one has no lag", "", 3, 6, []string{"Alpha/2"}},
		{"beyond the end", "", 3, 7, nil},
		{"all of them", "", 100, 0, keys(all)},
		// q is lower case, as the route gives it, and holds the capitals of Alpha.
		{"q holds the topic whatever its case", "alp", 2, 0, []string{"Alpha/0", "Alpha/1"}},
		{"q before the cut", "gam", 1, 0, []string{"gamma/0"}},
		{"q and offset", "a", 2, 2, []string{"beta/1", "gamma/0"}},
		{"q matching nothing", "zzz", 10, 0, nil},
	}
	for _, c := range cases {
		got := keys(pageOfPositions(all, c.q, c.limit, c.offset))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// The positions given are left in their order.
	if first := all[0]; first.Topic != "Alpha" || first.Partition != 0 || all[1].Partition != 1 {
		t.Errorf("the positions were reordered: %+v", all[:2])
	}
}

// Each topic sums its positions: how many, their lag, and their rates when
// any is known.
func TestSumByTopic(t *testing.T) {
	got := sumByTopic([]positionOut{
		{Topic: "a", Partition: 0, Lag: ptr(int64(10)), Rate: ptr(1.5)},
		{Topic: "a", Partition: 1, Lag: ptr(int64(5)), Rate: ptr(2.0)},
		{Topic: "a", Partition: 2}, // without a lag or a rate: counted only
		{Topic: "b", Partition: 0, Lag: ptr(int64(1))},
	})
	if len(got) != 2 {
		t.Fatalf("topics: %+v", got)
	}
	if a := got[0]; a.Topic != "a" || a.Partitions != 3 || a.Lag != 15 || a.Rate == nil || *a.Rate != 3.5 {
		t.Errorf("a: %+v", a)
	}
	if b := got[1]; b.Topic != "b" || b.Partitions != 1 || b.Lag != 1 || b.Rate != nil {
		t.Errorf("b: %+v", b)
	}
	if none := sumByTopic(nil); none == nil || len(none) != 0 {
		t.Errorf("no position: %#v", none)
	}
}

// groupIn is what the page of a group says of its positions.
type groupIn struct {
	Summary        groupOut         `json:"summary"`
	Positions      []positionOut    `json:"positions"`
	PositionsTotal int              `json:"positions_total"`
	Topics         []topicPositions `json:"topics"`
}

// A group with more positions than the page: the page is bounded, the total
// and the sums by topic stay whole, offset moves through the positions and q
// narrows the page alone.
func TestGroupPositionsPage(t *testing.T) {
	r := newRig(t)
	r.run(9)
	const path = "/api/v1/clusters/demo/groups/clickstream-agg"
	var whole groupIn
	if status := r.get(path, &whole); status != 200 || len(whole.Positions) != 12 || whole.PositionsTotal != 12 {
		t.Fatalf("clickstream-agg: %d %+v", status, whole)
	}
	if len(whole.Topics) != 1 || whole.Topics[0].Topic != "clickstream" || whole.Topics[0].Partitions != 12 || whole.Topics[0].Rate == nil {
		t.Fatalf("topics: %+v", whole.Topics)
	}
	var lag int64
	for _, p := range whole.Positions {
		lag += *p.Lag
	}
	if whole.Topics[0].Lag != lag || whole.Summary.Lag == nil || *whole.Summary.Lag != lag {
		t.Errorf("lag of the topic %d, of the positions %d, of the summary %v", whole.Topics[0].Lag, lag, whole.Summary.Lag)
	}

	// 5 of 12: the most behind, in the order of the partitions; the total and the sums are whole.
	var page groupIn
	if status := r.get(path+"?limit=5", &page); status != 200 || len(page.Positions) != 5 || page.PositionsTotal != 12 {
		t.Fatalf("limit=5: %d %+v", status, page)
	}
	if a, b := page.Topics, whole.Topics; len(a) != 1 || a[0].Topic != b[0].Topic || a[0].Partitions != b[0].Partitions || a[0].Lag != b[0].Lag || a[0].Rate == nil || *a[0].Rate != *b[0].Rate {
		t.Errorf("topics of the page %+v, of the whole %+v", a, b)
	}
	for i, p := range page.Positions {
		if i > 0 && p.Partition <= page.Positions[i-1].Partition {
			t.Errorf("the page is not in the order of the partitions: %+v", page.Positions)
		}
	}
	// Every position kept is at least as behind as every one left out.
	var rest groupIn
	r.get(path+"?limit=5000&offset=5", &rest)
	if len(rest.Positions) != 7 {
		t.Fatalf("offset=5: %d positions", len(rest.Positions))
	}
	for _, in := range page.Positions {
		for _, out := range rest.Positions {
			if *in.Lag < *out.Lag {
				t.Errorf("partition %d (%d) kept, partition %d (%d) left out", in.Partition, *in.Lag, out.Partition, *out.Lag)
			}
		}
	}
	seen := map[int32]bool{}
	for _, p := range append(slices.Clone(page.Positions), rest.Positions...) {
		seen[p.Partition] = true
	}
	if len(seen) != 12 {
		t.Errorf("the page and the rest hold %d partitions of 12", len(seen))
	}
	var beyond groupIn
	if status := r.get(path+"?offset=12", &beyond); status != 200 || len(beyond.Positions) != 0 || beyond.PositionsTotal != 12 || len(beyond.Topics) != 1 {
		t.Errorf("offset=12: %d %+v", status, beyond)
	}

	// q narrows the positions, not the sums.
	var narrowed groupIn
	if status := r.get(path+"?q=CLICK&limit=4", &narrowed); status != 200 || len(narrowed.Positions) != 4 || narrowed.PositionsTotal != 12 {
		t.Errorf("q=CLICK: %d %+v", status, narrowed)
	}
	var none groupIn
	if status := r.get(path+"?q=orders", &none); status != 200 || len(none.Positions) != 0 || none.PositionsTotal != 12 || len(none.Topics) != 1 || none.Topics[0].Partitions != 12 {
		t.Errorf("q=orders: %d %+v", status, none)
	}

	for _, bad := range []string{"limit=0", "limit=5001", "limit=x", "offset=-1"} {
		if status := r.get(path+"?"+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
	// Under the limit, the page is the whole.
	var small groupIn
	if status := r.get("/api/v1/clusters/demo/groups/payments-svc", &small); status != 200 || len(small.Positions) != 3 || small.PositionsTotal != 3 || len(small.Topics) != 1 || small.Topics[0].Partitions != 3 {
		t.Errorf("payments-svc: %d %+v", status, small)
	}
}

// A group of thousands of partitions (wide: ingest holds 6,000 positions on
// 2,000 topics) gives 2,000 of them by default and 5,000 at most, its sums by
// topic whole.
func TestGroupPositionsPageOfAWideGroup(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: wide\n")
	r.run(3)
	const path = "/api/v1/clusters/demo/groups/archive"
	var page groupIn
	if status := r.get(path, &page); status != 200 {
		t.Fatalf("archive: %d", status)
	}
	if len(page.Positions) != defaultPositions || page.PositionsTotal != 6000 || len(page.Topics) != 2000 {
		t.Fatalf("archive: %d positions of %d, %d topics", len(page.Positions), page.PositionsTotal, len(page.Topics))
	}
	var partitions int
	var lag int64
	for i, tp := range page.Topics {
		if i > 0 && tp.Topic <= page.Topics[i-1].Topic {
			t.Fatalf("topics not sorted: %s after %s", tp.Topic, page.Topics[i-1].Topic)
		}
		partitions += tp.Partitions
		lag += tp.Lag
	}
	if partitions != 6000 || page.Summary.Lag == nil || lag != *page.Summary.Lag {
		t.Errorf("the topics hold %d partitions and %d messages behind; the summary says %v", partitions, lag, page.Summary.Lag)
	}

	var max groupIn
	if status := r.get(path+"?limit=5000", &max); status != 200 || len(max.Positions) != 5000 {
		t.Errorf("limit=5000: %d, %d positions", status, len(max.Positions))
	}
	var last groupIn
	r.get(path+"?limit=5000&offset=5000", &last)
	if len(last.Positions) != 1000 || last.PositionsTotal != 6000 {
		t.Errorf("offset=5000: %d positions of %d", len(last.Positions), last.PositionsTotal)
	}
	var one groupIn
	if status := r.get(path+"?q=audit.0042", &one); status != 200 || len(one.Positions) != 3 || one.PositionsTotal != 6000 || len(one.Topics) != 2000 {
		t.Errorf("q=audit.0042: %d %d positions of %d, %d topics", status, len(one.Positions), one.PositionsTotal, len(one.Topics))
	}
}
