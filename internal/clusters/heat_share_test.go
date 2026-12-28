package clusters

import (
	"fmt"
	"math"
	"net/url"
	"reflect"
	"testing"
	"time"
)

type shareGridAnswer struct {
	By         string                          `json:"by"`
	Partitions int                             `json:"partitions"`
	Topics     int                             `json:"topics"`
	Read       int                             `json:"read"`
	Measured   int                             `json:"measured"`
	Complete   bool                            `json:"complete"`
	Total      lagByRowAnswer                  `json:"total"`
	Hosts      struct{ Rows []lagByRowAnswer } `json:"hosts"`
	Members    struct{ Rows []lagByRowAnswer } `json:"members"`
	Lines      struct {
		By   string           `json:"by"`
		Rows []lagByRowAnswer `json:"rows"`
	} `json:"lines"`
}

// last is the last column of a series of a grid that has a value, nil when none has.
func last[T any](cells []*T) *T {
	for i := len(cells) - 1; i >= 0; i-- {
		if cells[i] != nil {
			return cells[i]
		}
	}
	return nil
}

func (r *rig) shareGrid(query string) shareGridAnswer {
	r.t.Helper()
	var out shareGridAnswer
	if status := r.get("/api/v1/clusters/demo/groups/share-g/lag-grid?by=all"+query, &out); status != 200 {
		r.t.Fatalf("%s: status %d", query, status)
	}
	return out
}

// The grid of a share group has one line a topic, from the series by topic: its lag, the age of its
// oldest message, what is produced and, as acknowledged, what is produced less the growth of the lag.
// No machine nor member has a line, as several read the same partition.
func TestTheGridOfAShareGroupIsByTopic(t *testing.T) {
	r := newRig(t)
	fake := &shareFake{state: "Stable", members: 1, lags: map[int32]int64{0: 1000, 1: 10, 2: 0, 3: 0}, topic: "clickstream"}
	r.shareGroup(fake)
	r.run(80)
	out := r.shareGrid("")
	n := out.Partitions
	if out.By != "all" || out.Topics != 1 || n == 0 || out.Read != n || out.Measured != n || !out.Complete {
		t.Fatalf("%+v", out)
	}
	if out.Lines.By != "topic" || len(out.Lines.Rows) != 1 || out.Lines.Rows[0].Key != "clickstream" || out.Lines.Rows[0].Partitions != n || len(out.Hosts.Rows) != 0 || len(out.Members.Rows) != 0 {
		t.Fatalf("lines %+v, hosts %+v, members %+v", out.Lines, out.Hosts, out.Members)
	}
	tot := out.Total
	lag, age, produced, read := last(tot.Lag), last(tot.Behind), last(tot.Produced), last(tot.Read)
	if lag == nil || *lag != 1010 || tot.Now == nil || *tot.Now != 1010 || age == nil || *age <= 0 {
		t.Errorf("lag %v, now %v, age %v", lag, tot.Now, age)
	}
	if produced == nil || *produced <= 0 || read == nil || math.Abs(*read-*produced) > 0.01 {
		t.Errorf("a lag that holds is acknowledged as fast as it is produced: %.3f, %.3f", *produced, *read)
	}
	if tot.Lag[0] != nil || tot.Behind[0] != nil || tot.Produced[0] != nil || tot.Read[0] != nil {
		t.Errorf("an hour with no measure is null: %+v", tot)
	}

	// At a date, the same from the series of the date.
	past := r.shareGrid(fmt.Sprintf("&at=%d", r.clk.Now().Add(-5*time.Minute).UnixMilli()))
	if lag := last(past.Total.Lag); past.Topics != 1 || lag == nil || *lag != 1010 {
		t.Errorf("at a date: %d topics, lag %v", past.Topics, lag)
	}

	// A lag that grows says less is acknowledged than produced.
	for i := range 80 {
		fake.lags = map[int32]int64{0: 1000 + 100*int64(i), 1: 10, 2: 0, 3: 0}
		r.run(1)
	}
	tot = r.shareGrid("").Total
	if produced, read := last(tot.Produced), last(tot.Read); produced == nil || read == nil || *read >= *produced {
		t.Errorf("a lag that grows: %.3f read, %.3f produced", *read, *produced)
	}

	// The filter keeps the whole topics that have a partition it keeps.
	for q, kept := range map[string]int{"clickstream": 1, "p1": 1, "c · m": 1, "nothing": 0} {
		if got := r.shareGrid("&q=" + url.QueryEscape(q)); got.Topics != kept || len(got.Lines.Rows) != kept || (kept == 0 && got.Partitions != 0) {
			t.Errorf("q=%s: %d topics, %d lines", q, got.Topics, len(got.Lines.Rows))
		}
	}
}

// At a date in the slice in progress, that slice is not read: it holds what was measured after the date, and moves at every cycle.
func TestTheGridOfAShareGroupInTheSliceInProgressDoesNotMove(t *testing.T) {
	r := newRig(t)
	fake := &shareFake{state: "Stable", members: 1, lags: map[int32]int64{0: 1000, 1: 10, 2: 0, 3: 0}, topic: "clickstream"}
	r.shareGroup(fake)
	for r.clk.Now().Before(t0.Add(16*time.Minute + 30*time.Second)) { // the minute of the date is over, its slice (12:15 - 12:20) is not
		r.run(1)
	}
	query := fmt.Sprintf("&at=%d", t0.Add(15*time.Minute+40*time.Second).UnixMilli())
	before := r.shareGrid(query).Total
	if lag := last(before.Lag); lag == nil || *lag != 1010 {
		t.Fatalf("lag %v", lag)
	}
	fake.lags = map[int32]int64{0: 9000, 1: 10, 2: 0, 3: 0}
	r.run(8) // two minutes later, still in the slice
	if after := r.shareGrid(query).Total; !reflect.DeepEqual(before, after) {
		t.Errorf("two reads of the same past date differ: %+v then %+v", before, after)
	}
}

// A topic whose lag was never read measures nothing: null, not 0.
func TestTheGridOfAShareGroupNotReadIsEmpty(t *testing.T) {
	r := newRig(t)
	r.shareGroup(&shareFake{state: "Stable", members: 1, cause: "GROUP_AUTHORIZATION_FAILED"})
	out := r.shareGrid("")
	if out.Topics != 0 || out.Partitions != 0 || len(out.Lines.Rows) != 0 || last(out.Total.Lag) != nil {
		t.Errorf("%+v", out)
	}
}
