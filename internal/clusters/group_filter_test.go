package clusters

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// The filter keeps what the page of a consumer group keeps: an exact topic, an exact family, a partition, else what a
// topic, a machine or a member holds.
func TestGroupFilter(t *testing.T) {
	topics := []string{"orders.eu", "orders.eu.dlq", "billing.x.c"}
	family := func(topic string) string {
		if strings.HasPrefix(topic, "orders") {
			return "orders"
		}
		return "billing.x"
	}
	members := map[int32]source.Member{
		0: {ID: "app-1-aaaa9f2c", ClientID: "app-3", ClientHost: "10.0.0.7", InstanceID: "static-7"},
		1: {ID: "app-2-bbbb1234", ClientID: "Worker", ClientHost: "node-b"},
	}
	for q, want := range map[string][]string{
		"":                nil, // no filter
		"  ":              nil,
		" orders.eu ":     {"orders.eu/0", "orders.eu/1", "orders.eu/2"},
		"orders":          {"orders.eu/0", "orders.eu/1", "orders.eu/2", "orders.eu.dlq/0", "orders.eu.dlq/1", "orders.eu.dlq/2"},
		"p1":              {"orders.eu/1", "orders.eu.dlq/1", "billing.x.c/1"},
		"2":               {"orders.eu/2", "orders.eu.dlq/2", "billing.x.c/2"},
		"DLQ":             {"orders.eu.dlq/0", "orders.eu.dlq/1", "orders.eu.dlq/2"},
		"10.0.0":          {"orders.eu/0", "orders.eu.dlq/0", "billing.x.c/0"},
		"worker":          {"orders.eu/1", "orders.eu.dlq/1", "billing.x.c/1"},
		"app-3 · 9F2C":    {"orders.eu/0", "orders.eu.dlq/0", "billing.x.c/0"},
		"static-7":        {"orders.eu/0", "orders.eu.dlq/0", "billing.x.c/0"},
		"nothing of that": {},
		" · ":             {"orders.eu/0", "orders.eu/1", "orders.eu.dlq/0", "orders.eu.dlq/1", "billing.x.c/0", "billing.x.c/1"},
	} {
		keep := groupFilter(q, topics, family, slices.Collect(maps.Values(members)))
		if want == nil {
			if keep != nil {
				t.Errorf("%q: a filter", q)
			}
			continue
		}
		got := []string{}
		for _, topic := range topics {
			for p := range int32(3) { // partition 2 is held by nobody
				if keep(topic, p, members[p]) {
					got = append(got, fmt.Sprintf("%s/%d", topic, p))
				}
			}
		}
		if q == " · " {
			// Trimmed, it is the middle dot alone: the names of the members.
			want = []string{"orders.eu/0", "orders.eu/1", "orders.eu.dlq/0", "orders.eu.dlq/1", "billing.x.c/0", "billing.x.c/1"}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
}

// A proposal of the field of the page keeps exactly its object: the exact name of a machine, then of a member (the
// cases of web/unit/groupFilter.test.ts).
func TestGroupFilterExactNames(t *testing.T) {
	members := []source.Member{
		{ID: "c-0001", ClientID: "app", ClientHost: "10.71.22.14"},
		{ID: "c-0002", ClientID: "app", ClientHost: "10.71.22.149"},
		{ID: "c-0001", ClientID: "webapp", ClientHost: "node-b"},
	}
	for q, want := range map[string][]int32{
		"10.71.22.14":  {0},
		"10.71.22.149": {1},
		"10.71.22.1":   {0, 1},
		"app · 0001":   {0},
		"APP · 0001":   {0, 2},
	} {
		keep := groupFilter(q, []string{"orders"}, func(string) string { return "" }, members)
		var got []int32
		for p, m := range members {
			if keep("orders", int32(p), m) {
				got = append(got, int32(p))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
}

// q filters what by= reads, before its ceiling, on every axis; nothing kept is an empty answer.
func TestLagGridByRouteFilters(t *testing.T) {
	r := allRig(t)
	var members lagByAnswer
	if status := r.get(severalGrid+"?by=member", &members); status != 200 || len(members.Rows) != 3 {
		t.Fatalf("by member: status %d, %+v", status, members)
	}
	one := members.Rows[0]
	var onHost int
	for _, row := range members.Rows {
		if row.Host == one.Host {
			onHost += row.Partitions
		}
	}
	for q, want := range map[string]struct{ partitions, topics int }{
		"orders.eu.b": {5, 1},
		"orders.eu":   {9, 2},
		"p3":          {3, 3},
		one.Host:      {onHost, 0},
		one.ClientID:  {0, 0},
		"no-such":     {0, 0},
	} {
		var out lagAllAnswer
		if status := r.get(severalGrid+"?by=all&q="+url.QueryEscape(q), &out); status != 200 {
			t.Fatalf("%q: status %d", q, status)
		}
		if q == one.ClientID { // the client.id may be that of several members
			if out.Partitions < one.Partitions || out.Partitions == 0 {
				t.Errorf("%q: %+v", q, out)
			}
			continue
		}
		if out.Partitions != want.partitions || (want.topics > 0 && out.Topics != want.topics) || out.Total.Partitions != want.partitions || !out.Complete {
			t.Errorf("%q: %d partitions of %d topics, want %+v", q, out.Partitions, out.Topics, want)
		}
	}
	var none lagByAnswer
	if status := r.get(severalGrid+"?by=topic&q=no-such", &none); status != 200 || none.Partitions != 0 || none.Rows == nil || len(none.Rows) != 0 {
		t.Errorf("nothing kept: status %d, %+v", status, none)
	}
	// An exact topic of the group stays exact beside topic=: nothing of another topic is kept.
	if status := r.get(severalGrid+"?by=topic&topic=orders.eu.a&q=orders.eu.b", &none); status != 200 || none.Partitions != 0 {
		t.Errorf("another topic than the one asked: status %d, %+v", status, none)
	}
	defer func(n int) { crowdMaxRead = n }(crowdMaxRead)
	crowdMaxRead = 5
	var capped lagAllAnswer
	if status := r.get(severalGrid+"?by=all&q=orders.eu.b", &capped); status != 200 || capped.Read != 5 || !capped.Complete || capped.Measured != 5 {
		t.Errorf("the filter comes before the ceiling: status %d, %+v", status, capped)
	}
	if status := r.get(severalGrid+"?topic=orders.eu.a&q=p1", nil); status != 400 {
		t.Errorf("q without by: %d", status)
	}
}
