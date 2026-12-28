package clusters

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// someOf reads clickstream (12 partitions, 60 msg/s) from the last seconds, so that a page holds the whole window.
func (r *rig) someOf() string {
	return "/api/v1/clusters/demo/topics/clickstream/messages?from=" + strconv.FormatInt(r.clk.Now().Add(-20*time.Second).UnixMilli(), 10)
}

func (r *rig) somePage(query string) allPageOut {
	r.t.Helper()
	var p allPageOut
	if status := r.get(r.someOf()+query, &p); status != 200 {
		r.t.Fatalf("GET %s: %d", r.someOf()+query, status)
	}
	return p
}

func partitionsOfPage(p allPageOut) []int32 {
	var out []int32
	for _, m := range p.Items {
		out = append(out, m.Partition)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// A list of partitions is read merged by date, and these partitions only.
func TestReadSomePartitions(t *testing.T) {
	r := newRig(t)
	r.run(2)
	p := r.somePage("&partition=8-9,5,8&limit=1000")
	if got := partitionsOfPage(p); !slices.Equal(got, []int32{5, 8, 9}) || p.PartitionsRead != 3 || p.Stopped != "end" {
		t.Fatalf("partitions %v, read %d, stopped %q", got, p.PartitionsRead, p.Stopped)
	}
	for i := 1; i < len(p.Items); i++ {
		if !earlier(p.Items[i-1], p.Items[i]) {
			t.Fatalf("%d: not merged by date", i)
		}
	}
	want := 0
	for _, id := range []int32{5, 8, 9} {
		_, from, _ := strings.Cut(r.someOf(), "?")
		want += len(r.page("clickstream", id, from+"&limit=1000").Items)
	}
	if len(p.Items) != want {
		t.Errorf("%d messages, %d when each is read alone", len(p.Items), want)
	}
	for _, e := range r.audits() {
		if e.Action == "messages.read" && strings.Contains(string(e.Details), `"partitions":"5,8-9"`) {
			return
		}
	}
	t.Error("the audit trail does not name the partitions read")
}

// placesOf is where each message of a page stands, in the order of the page.
func placesOf(items []messageOut) []string {
	out := make([]string, len(items))
	for i, m := range items {
		out[i] = strconv.Itoa(int(m.Partition)) + ":" + strconv.FormatInt(m.Offset, 10)
	}
	return out
}

// A cursor keeps the partitions it was given for.
func TestReadSomeCursorKeepsItsPartitions(t *testing.T) {
	r := newRig(t)
	r.run(2)
	first := r.somePage("&partition=5,8-9&limit=5")
	if first.Cursor == "" {
		t.Fatalf("no cursor: %+v", first.Stopped)
	}
	next := r.somePage("&partition=9,8,5&limit=5&cursor=" + first.Cursor)
	if len(next.Items) != 5 || slices.ContainsFunc(partitionsOfPage(next), func(id int32) bool { return id != 5 && id != 8 && id != 9 }) {
		t.Errorf("next page: %v", partitionsOfPage(next))
	}
	// The two pages are the reading of one block: nothing twice, nothing missed.
	block := r.somePage("&partition=5,8-9&limit=10")
	if got, want := placesOf(append(first.Items, next.Items...)), placesOf(block.Items); !slices.Equal(got, want) {
		t.Errorf("two pages: %v, one block: %v", got, want)
	}
	for _, other := range []string{"&partition=5,8", "&partition=5,8-10", ""} {
		if status := r.get(r.someOf()+other+"&limit=5&cursor="+first.Cursor, nil); status != 400 {
			t.Errorf("%q with the cursor of 5,8-9: %d", other, status)
		}
	}
	all := r.somePage("&limit=5")
	if status := r.get(r.someOf()+"&partition=5,8&cursor="+all.Cursor, nil); status != 400 {
		t.Errorf("the cursor of every partition with a subset: %d", status)
	}
}

// The bounds are compared to the topic before anything is unrolled.
func TestReadSomeRangeIsBounded(t *testing.T) {
	r := newRig(t)
	r.run(2)
	for list, want := range map[string]int{
		"0-2147483647": 404, "5,12": 404, "20-30": 404,
		"5-3": 400, "5,": 400, "-3": 400, "1-2-3": 400, "1,a": 400, "0-99999999999": 400,
		"0-11": 200, "3-3": 200,
	} {
		if status := r.get(r.someOf()+"&partition="+list, nil); status != want {
			t.Errorf("partition=%s: %d, want %d", list, status, want)
		}
	}
}

// The cost of a subset counts its partitions alone.
func TestCostOfSomePartitions(t *testing.T) {
	r := newRig(t)
	r.run(10)
	const cost = "/api/v1/clusters/demo/topics/clickstream/messages/estimate?mode=date&from=-PT1M&partition="
	var one, some, all readEstimate
	for list, out := range map[string]*readEstimate{"5": &one, "5,8-9": &some, "all": &all} {
		if status := r.get(cost+list, out); status != 200 {
			t.Fatalf("%s: %d", list, status)
		}
	}
	if some.Partitions != 3 || all.Partitions != 12 || some.Held <= one.Held || some.Held >= all.Held || some.Rate == nil || *some.Rate <= *one.Rate || *some.Rate >= *all.Rate || !slices.Contains(some.Notes, noteApproxRate) {
		t.Errorf("one %+v\nsome %+v\nall %+v", one, some, all)
	}
	for list, want := range map[string]int{"5,12": 404, "5-3": 400, "0-2147483647": 404} {
		if status := r.get(cost+list, nil); status != want {
			t.Errorf("%s: %d, want %d", list, status, want)
		}
	}
	var around readEstimate
	if status := r.get("/api/v1/clusters/demo/topics/clickstream/messages/estimate?mode=around&around=1&partition=5,8", &around); status != 400 {
		t.Errorf("around an offset on a subset: %d", status)
	}
}

func TestSavedReadingOfSomePartitions(t *testing.T) {
	for spec, ok := range map[string]bool{
		`{"mode":"date","partition":"5,8-15"}`: true, `{"partition":"all"}`: true, `{"partition":5}`: true,
		`{"partition":"5"}`: false, `{"partition":"8-5"}`: false, `{"partition":"5,"}`: false, `{"partition":"a-b"}`: false,
	} {
		if _, _, err := parseReadingSpec([]byte(spec)); (err == nil) != ok {
			t.Errorf("%s: %v", spec, err)
		}
	}
}

// A reading that no screen can open is neither costed nor saved: a tail and an offset take one partition, or all.
func TestSubsetHasNoTailNorOffset(t *testing.T) {
	r := newRig(t)
	r.run(2)
	const cost = "/api/v1/clusters/demo/topics/clickstream/messages/estimate?partition=5,8&mode="
	for _, q := range []string{"tail", "from_offset&offset=1"} {
		if status := r.get(cost+q, nil); status != 400 {
			t.Errorf("cost of %s: %d", q, status)
		}
	}
	for _, mode := range []string{"tail", "offset"} {
		if _, _, err := parseReadingSpec([]byte(`{"mode":"` + mode + `","partition":"5,8"}`)); err == nil {
			t.Errorf("%s saved on a list", mode)
		}
		if _, _, err := parseReadingSpec([]byte(`{"mode":"` + mode + `","partition":"all"}`)); mode == "tail" && err != nil {
			t.Errorf("%s on all: %v", mode, err)
		}
	}
}

// Without a filter the first round of several partitions judges more than a page: the cost says it.
func TestCostSaysTheFirstRound(t *testing.T) {
	r := newRig(t)
	r.run(10)
	const cost = "/api/v1/clusters/demo/topics/clickstream/messages/estimate?mode=date&from=-PT1M&limit=100&partition="
	for list, want := range map[string]int64{"all": 12 * 33, "5,8-9": 3 * 100, "5": 100} {
		var e readEstimate
		if status := r.get(cost+list, &e); status != 200 || e.Messages == nil || *e.Messages != want {
			t.Errorf("%s: %d %+v, want %d messages", list, status, e.Messages, want)
		}
	}
}
