package clusters

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/source"
)

// Two consumer groups late on one partition: the one that waits the longest is named, the other counted. A delay that
// is not dated, or under a minute, lists nothing.
func TestDistributionLateNamesTheOldestUnread(t *testing.T) {
	ages := map[string]map[int32]int64{
		"billing": {0: 120_000, 1: 59_000},
		"audit":   {0: 400_000, 2: 90_000},
	}
	behind := func(g, _ string, p int32) (int64, bool) {
		age, ok := ages[g][p]
		return age, ok
	}
	lag := func(g, _ string, _ int32) (int64, bool) { return int64(len(g)), true }
	tp := &source.Topic{Name: "orders", Partitions: []source.Partition{{ID: 0}, {ID: 1}, {ID: 2}, {ID: 3}}}
	got := latePartitions(tp, []string{"billing", "audit"}, lag, behind)
	want := []distLate{
		{Partition: 0, Group: "audit", Lag: 5, BehindMs: 400_000, Level: "bad", Others: 1},
		{Partition: 2, Group: "audit", Lag: 5, BehindMs: 90_000, Level: "warn"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if none := latePartitions(tp, nil, lag, behind); none == nil || len(none) != 0 {
		t.Errorf("nobody late is an empty list: %#v", none)
	}
}

// The route says late live, even when nobody is, and says nothing of it at a past date.
func TestDistributionLateIsLiveOnly(t *testing.T) {
	r := newRig(t)
	r.run(4)
	at := r.c.coll.Latest().Topology.At
	old := at - 600_000
	r.c.commitDates = func(string, string) map[int32]collector.Bracket {
		out := map[int32]collector.Bracket{}
		for p := int32(0); p < 64; p++ {
			out[p] = collector.Bracket{Since: old, Until: old, At: old}
		}
		return out
	}
	// The demo has nobody late among the living: without members, its stopped readers are the ones charged.
	topo := r.c.coll.Latest().Topology
	for i := range topo.Groups {
		topo.Groups[i].Members = nil
	}
	listed := 0
	for _, tp := range r.c.coll.Latest().Topology.Topics {
		path := "/api/v1/clusters/demo/topics/" + url.PathEscape(tp.Name) + "/distribution"
		var live, past map[string]json.RawMessage
		if status := r.get(path, &live); status != 200 {
			t.Fatalf("%s: status %d", tp.Name, status)
		}
		var late []distLate
		if err := json.Unmarshal(live["late"], &late); err != nil {
			t.Fatalf("%s: late %q: %v", tp.Name, live["late"], err)
		}
		listed += len(late)
		if status := r.get(path+fmt.Sprintf("?at=%d", at), &past); status != 200 {
			t.Fatalf("%s at a date: status %d", tp.Name, status)
		}
		if v, ok := past["late"]; ok {
			t.Errorf("%s: late at a past date: %s", tp.Name, v)
		}
	}
	if listed == 0 {
		t.Error("no partition listed late, with every message not read ten minutes old")
	}
}
