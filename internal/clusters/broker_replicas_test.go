package clusters

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestBrokerReplicasRoute(t *testing.T) {
	r := newRig(t)
	r.run(8)
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	var got brokerReplicasOut
	if status := r.get(path, &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	var detail struct {
		Items   []struct{ Size int64 }
		LogDirs []struct{ Dir string } `json:"log_dirs"`
	}
	r.get("/api/v1/clusters/demo/brokers/1", &detail)
	var total int64
	for _, it := range detail.Items {
		total += it.Size
	}
	s := got.Summary
	if !got.Live || got.State != brokerUp || s.Replicas != len(detail.Items) || s.Bytes == nil || *s.Bytes != total || s.BytesUnknown != 0 || s.Rate == nil {
		t.Fatalf("live: %+v", got)
	}
	if got.Disk == nil || got.Disk.Total <= 0 || got.Disk.UsedRatio <= 0 || got.Groups == nil || *got.Groups == 0 || len(got.Brokers) != 12 || len(got.Topics) != s.Topics {
		t.Errorf("disk, groups, brokers, topics: %+v %v %d %d", got.Disk, got.Groups, len(got.Brokers), len(got.Topics))
	}
	sizes := 0
	for _, top := range s.Top {
		if top.By == diag.ByDisk {
			sizes++
		}
	}
	if sizes != 3 {
		t.Errorf("top: %+v", s.Top)
	}
	dir := detail.LogDirs[0].Dir
	var one brokerReplicasOut
	if status := r.get(path+"?dir="+dir, &one); status != 200 || one.Summary.Replicas == 0 || one.Summary.Replicas > s.Replicas {
		t.Errorf("dir %q: %d %+v", dir, status, one.Summary)
	}
	var brief brokerReplicasOut
	if status := r.get(path+"?brief=true", &brief); status != 200 || brief.Brokers != nil || brief.Topics != nil || brief.Summary.Replicas != s.Replicas {
		t.Errorf("brief: %d %+v", status, brief)
	}
	if status := r.get(path+"?dir=/nope", nil); status != 400 {
		t.Errorf("unknown dir: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/99/replicas", nil); status != 404 {
		t.Errorf("unknown broker: %d", status)
	}
}

func TestBrokerReplicasGrowth(t *testing.T) {
	r := newRig(t)
	r.run(4 * 150) // two hours and a half: the sizes of 12:00, 13:00 and 14:00 are written
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	var got brokerReplicasOut
	if status := r.get(path+"?cmp=hour", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	var total int64
	for _, s := range r.c.coll.Latest().Topology.ReplicaSizes {
		if s.Broker == 1 {
			total += s.Size
		}
	}
	s := got.Summary
	if got.Estimated || got.ThenMissing || got.Then != got.At-time.Hour.Milliseconds() || s.Bytes == nil || *s.Bytes != total || s.Growth == nil || *s.Growth <= 0 {
		t.Fatalf("hour: %+v", got)
	}
	var day brokerReplicasOut
	if status := r.get(path, &day); status != 200 || !day.ThenMissing || day.OldestAt == 0 || day.Summary.Growth != nil || day.Then != day.At-24*time.Hour.Milliseconds() {
		t.Errorf("the day before is not kept: %d %+v", status, day)
	}
	var oldest brokerReplicasOut
	if status := r.get(fmt.Sprintf("%s?then=%d", path, day.OldestAt), &oldest); status != 200 || oldest.ThenMissing || oldest.Then != day.OldestAt {
		t.Errorf("the oldest: %d %+v", status, oldest)
	}
	for _, bad := range []string{"?cmp=year", "?then=0", fmt.Sprintf("?then=%d", got.At)} {
		if status := r.get(path+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
}

func TestBrokerReplicasPast(t *testing.T) {
	r := newRig(t)
	r.run(4 * 150)
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	var now, got, bytes brokerReplicasOut
	r.get(path, &now)
	at := now.At - (20 * time.Minute).Milliseconds()
	if status := r.get(fmt.Sprintf("%s?at=%d", path, at), &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	s := got.Summary
	if got.Live || !got.Estimated || got.Groups != nil || s.Bytes == nil || s.Rate == nil || *s.Rate <= 0 {
		t.Fatalf("past: %+v", got)
	}
	r.get(fmt.Sprintf("%s?at=%d&unit=bytes", path, at), &bytes)
	if bytes.Summary.Rate == nil || *bytes.Summary.Rate <= *s.Rate {
		t.Errorf("bytes: %v, %v messages", bytes.Summary.Rate, *s.Rate)
	}
	if status := r.get(path+"?unit=msgs", nil); status != 400 {
		t.Errorf("unit: %d", status)
	}
}

// A broker gone, then a second one: the list is the one before the first left, leaders and copies are today's.
func TestBrokerReplicasLost(t *testing.T) {
	r := newRig(t)
	r.run(4 * 150)
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	var before brokerReplicasOut
	r.get(path, &before)
	if err := r.sim.BrokerDown(1); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	var one, two brokerReplicasOut
	r.get(path, &one)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	if status := r.get(path, &two); status != 200 {
		t.Fatalf("status %d", status)
	}
	s := one.Summary
	if one.State != brokerLost || !one.Estimated || one.BeforeMissing || s.Leaders != before.Summary.Leaders || s.Replicas != before.Summary.Replicas || s.Bytes == nil || s.Growth != nil {
		t.Fatalf("lost: %+v %+v", one, s.ReplicaRoles)
	}
	gets := 0
	for _, b := range one.Brokers {
		gets += b.Gets
	}
	// The partitions of factor 1 are led by nobody.
	// What is produced now to the partitions it led goes to others.
	if s.Rate != nil || slices.ContainsFunc(s.Top, func(x diag.ReplicaTop) bool { return x.By == diag.ByProduced }) {
		t.Errorf("produced by a broker that is gone: %v %+v", s.Rate, s.Top)
	}
	if gets == 0 || gets > s.Leaders {
		t.Errorf("taken over: %d of %d", gets, s.Leaders)
	}
	if two.Summary.Closed+two.Summary.Offline <= s.Closed+s.Offline {
		t.Errorf("the second loss is not seen: %+v then %+v", s, two.Summary)
	}
}

func TestBrokerReplicasOutSince(t *testing.T) {
	r := newRig(t)
	r.run(8)
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	// The source is the leader of the first partition that broker 1 only copies.
	var now, got brokerReplicasOut
	r.get(path, &now)
	var from int32
	for _, tp := range now.Topics {
		for _, p := range tp.Replicas {
			if from == 0 && p.Role == diag.RoleFollower {
				from = *p.Leader
			}
		}
	}
	if err := r.sim.StallFrom(from, 1); err != nil {
		t.Fatal(err)
	}
	stalled := r.clk.Now().UnixMilli()
	r.run(8)
	dated := func() map[string]int64 {
		got = brokerReplicasOut{}
		if status := r.get(path, &got); status != 200 {
			t.Fatalf("status %d", status)
		}
		out := map[string]int64{}
		for _, tp := range got.Topics {
			for _, p := range tp.Replicas {
				if p.Role == diag.RoleOutOfISR {
					out[source.PartitionKey(tp.Topic, p.ID)] = p.OutSince
				}
			}
		}
		return out
	}
	first := dated()
	s := got.Summary
	if len(first) == 0 || s.LateSource == nil || *s.LateSource != from || s.LateSince < stalled || !slices.Contains(s.Keep, from) {
		t.Fatalf("late: %v %+v", first, s)
	}
	keys := slices.Sorted(maps.Keys(first))
	for _, k := range keys {
		if first[k] < stalled {
			t.Fatalf("not dated: %v", first)
		}
	}
	write := func(evs ...store.NewEvent) {
		r.run(2)
		if ok, err := r.c.hist.RecordEvents(context.Background(), 0, evs); err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
	}
	ev := func(typ, key string, details map[string]any) store.NewEvent {
		return store.NewEvent{Type: typ, Severity: store.SevWarn, Subject: key, Details: details}
	}
	// A round trip does not move the date.
	write(ev(store.EvISRShrunk, keys[0], map[string]any{"removed": []int32{1}, "returned_after_ms": 10}))
	if again := dated(); again[keys[0]] != first[keys[0]] {
		t.Errorf("round trip: %d, %d", again[keys[0]], first[keys[0]])
	}
	// A partition that flaps does not push the others out of the events read.
	defer func(n int) { eventsPage = n }(eventsPage)
	eventsPage = 50
	var loop []store.NewEvent
	for range 250 {
		loop = append(loop, ev(store.EvISRShrunk, keys[0], map[string]any{"removed": []int32{1}}))
	}
	write(loop...)
	after := dated()
	for _, k := range keys[1:] {
		if after[k] != first[k] {
			t.Errorf("%s: %d, %d", k, after[k], first[k])
		}
	}
	if after[keys[0]] <= first[keys[0]] {
		t.Errorf("the last exit: %d, %d", after[keys[0]], first[keys[0]])
	}
	// A return after the last exit read: the exit that left it out is not known.
	write(ev(store.EvISRExpanded, keys[0], map[string]any{"added": []int32{1}}))
	if back := dated(); back[keys[0]] != 0 {
		t.Errorf("returned: %d", back[keys[0]])
	}
	if s := got.Summary; s.LateUndated != 1 {
		t.Errorf("undated: %d", s.LateUndated)
	}
	// More events than are read: the tab is served, the copies not dated.
	eventsPage = 1
	r.run(2)
	for k, at := range dated() {
		if at != 0 {
			t.Errorf("%s dated with too many events: %d", k, at)
		}
	}
}

func TestBrokerReplicasTime(t *testing.T) {
	r := newRig(t)
	r.run(4 * 150) // two hours and a half: the start of the day has no measure
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	var now brokerReplicasOut
	r.get(path, &now)
	read := func(query string) replicaTimeOut {
		var out replicaTimeOut
		if status := r.get(path+"/time"+query, &out); status != 200 {
			t.Fatalf("%s: status %d", query, status)
		}
		return out
	}
	size := read("?cols=24&cmp=hour")
	var total float64
	replicas, before := 0, false
	for _, row := range size.Rows {
		if len(row.Values) != 24 || row.Values[0] != nil || row.Kind != timeTopic && now.Summary.Topics <= timeCrowd {
			t.Fatalf("row: %+v", row)
		}
		if row.Now != nil {
			total += *row.Now
		}
		replicas += row.Replicas
		before = before || row.Before != nil
	}
	if want := float64(*now.Summary.Bytes); replicas != now.Summary.Replicas || total < 0.8*want || total > 1.2*want || !before {
		t.Errorf("size: %d replicas, %v bytes for %v, before %v", replicas, total, want, before)
	}
	produced, led := read("?by=produced&cols=24"), 0.0
	for _, row := range produced.Rows {
		if row.Now != nil {
			led += *row.Now
		}
	}
	if led <= 0 {
		t.Errorf("produced: %+v", produced.Rows)
	}
	for _, row := range read("?by=growth&cols=24").Rows {
		for _, v := range row.Values {
			if v != nil {
				if *v != 0 {
					t.Errorf("growth starts at %v", *v)
				}
				break
			}
		}
	}
	topic := now.Topics[0].Topic
	if rows := read("?q=" + topic + "/").Rows; len(rows) == 0 || rows[0].Replicas > len(now.Topics[0].Replicas) && len(rows) == 1 {
		t.Errorf("q: %+v", rows)
	}
	if rows := read("?family=" + now.Topics[0].Family).Rows; len(rows) == 0 || rows[0].Kind != timeTopic {
		t.Errorf("family: %+v", rows)
	}
	past := read(fmt.Sprintf("?at=%d", now.At-(20*time.Minute).Milliseconds()))
	if past.To != (now.At-(20*time.Minute).Milliseconds())/1000*1000 || len(past.Rows) == 0 {
		t.Errorf("past: %d", past.To)
	}
	for _, bad := range []string{"?by=msgs", "?cmp=year", "?unit=msgs", "?cols=0", "?dir=/nope"} {
		if status := r.get(path+"/time"+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}

	v := func(x float64) *float64 { return &x }
	var parts []timePart
	for i := range 41 {
		name := fmt.Sprintf("t%02d", i)
		parts = append(parts, timePart{topic: name, leader: true, leads: true, values: []*float64{nil, v(float64(100 - i))}, now: v(float64(100 - i))})
	}
	parts = append(parts, timePart{topic: "copy", values: []*float64{v(7), v(7)}, late: true, outFrom: 5})
	rows := timeRowsOf(parts, false, true, true, 2)
	if len(rows) != timeRowsKept+1 || rows[0].Key != "copy" || rows[0].Values != nil || rows[0].Now != nil || rows[0].OutFrom != 5 {
		t.Fatalf("first: %d %+v", len(rows), rows[0])
	}
	last := rows[timeRowsKept]
	// t39 and t40 are left over once the copy and the 39 largest are kept.
	if last.Kind != timeOthers || last.Topics != 2 || *last.Now != 61+60 || last.Values[0] != nil || *last.Values[1] != 121 {
		t.Errorf("others: %+v", last)
	}
}

// Each end of a growth is shared by the replicas of its date; a broker not listed, or a move, leaves it unknown.
func TestBrokerReplicasGrowthFactor(t *testing.T) {
	r := newRig(t)
	r.run(4 * 150)
	ctx := context.Background()
	topo := r.c.coll.Latest().Topology
	now := r.clk.Now().UnixMilli()
	then := now - time.Hour.Milliseconds()
	old, _, err := r.c.hist.StateAt(ctx, then)
	if err != nil || old == nil {
		t.Fatal(err)
	}
	b, err := r.c.estimatedSizes(ctx, old, 1, then)
	if err != nil {
		t.Fatal(err)
	}
	// Today one more replica on the first partition of broker 1, and the second one moves.
	changed := *topo
	changed.Topics = slices.Clone(topo.Topics)
	var refs []source.PartitionRef
	for i := range changed.Topics {
		changed.Topics[i].Partitions = slices.Clone(changed.Topics[i].Partitions)
		for j := range changed.Topics[i].Partitions {
			p := &changed.Topics[i].Partitions[j]
			if len(refs) == 2 || !slices.Contains(p.Replicas, 1) || len(p.Replicas) != 3 {
				continue
			}
			if len(refs) == 0 {
				if size, _, _ := b(changed.Topics[i].Name, p.ID); size == 0 {
					continue
				}
				p.Replicas = append(slices.Clone(p.Replicas), p.Replicas[0])
			} else {
				p.Removing = []int32{1}
			}
			refs = append(refs, source.PartitionRef{Topic: changed.Topics[i].Name, Partition: p.ID})
		}
	}
	got, err := r.c.comparisonOf(ctx, &changed, 1, then, now, true)
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.c.estimatedSizes(ctx, &changed, 1, got.now)
	if err != nil {
		t.Fatal(err)
	}
	x, _, _ := a(refs[0].Topic, refs[0].Partition)
	y, known, _ := b(refs[0].Topic, refs[0].Partition)
	if !known || got.growth[refs[0]] != x-y {
		t.Errorf("factor: %d, %d - %d", got.growth[refs[0]], x, y)
	}
	if n, ok := got.growth[refs[1]]; ok {
		t.Errorf("moving: %d", n)
	}
	// Broker 2 not listed: the bytes of its replicas are in no sum.
	without := *topo
	without.Brokers = slices.DeleteFunc(slices.Clone(topo.Brokers), func(b source.Broker) bool { return b.ID == 2 })
	sizes, err := r.c.estimatedSizes(ctx, &without, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	unknown, kept := 0, 0
	for i := range topo.Topics {
		for _, p := range topo.Topics[i].Partitions {
			if !slices.Contains(p.Replicas, 1) {
				continue
			}
			_, ok, _ := sizes(topo.Topics[i].Name, p.ID)
			if shared := slices.Contains(p.Replicas, 2); shared && ok {
				t.Fatalf("shared with broker 2: %s/%d", topo.Topics[i].Name, p.ID)
			} else if shared {
				unknown++
			} else if ok {
				kept++
			}
		}
	}
	if unknown == 0 || kept == 0 {
		t.Errorf("unknown %d, kept %d", unknown, kept)
	}
}

// A read is shared by those who ask for the same key, holds nobody else, and the oldest keys leave.
func TestBrokerReplicasSharedMemo(t *testing.T) {
	var m sharedMemo[int, int]
	ctx := context.Background()
	release, started := make(chan struct{}), make(chan struct{})
	slow := func(context.Context) (int, error) { close(started); <-release; return 1, nil }
	got := make(chan int, 2)
	go func() { v, _ := m.get(ctx, 1, 2, slow); got <- v }()
	<-started
	if v, err := m.get(ctx, 2, 2, func(context.Context) (int, error) { return 2, nil }); v != 2 || err != nil {
		t.Fatal("another key waits")
	}
	go func() {
		v, _ := m.get(ctx, 1, 2, func(context.Context) (int, error) { return 9, nil })
		got <- v
	}()
	close(release)
	if a, b := <-got, <-got; a != 1 || b != 1 || m.reads != 2 {
		t.Errorf("shared: %d %d, %d reads", a, b, m.reads)
	}
	fail := func(context.Context) (int, error) { return 0, errors.New("no") }
	if _, err := m.get(ctx, 3, 2, fail); err == nil {
		t.Fatal("error lost")
	}
	if v, err := m.get(ctx, 3, 2, func(context.Context) (int, error) { return 3, nil }); v != 3 || err != nil {
		t.Errorf("an error is kept: %d %v", v, err)
	}
	if len(m.entries) != 2 {
		t.Errorf("kept: %d", len(m.entries))
	}
}

// A change of the number of replicas does not rewrite the sizes of before it.
func TestReplicaSizesAfterFactorChange(t *testing.T) {
	r := newRig(t)
	r.run(4 * 150)
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	var now brokerReplicasOut
	r.get(path, &now)
	var topic string
	var row diag.ReplicaRow
	for _, tp := range now.Topics {
		for _, x := range tp.Replicas {
			if len(x.Others) == 2 && topic == "" {
				topic, row = tp.Topic, x
			}
		}
	}
	key := source.PartitionKey(topic, row.ID)
	to := r.clk.Now().UnixMilli()
	window := fmt.Sprintf("from=%d&to=%d&cols=12", to-(3*time.Hour).Milliseconds(), to)
	read := func() (time, grid []*float64) {
		var out replicaTimeOut
		r.get(path+"/time?q="+key+"&"+window, &out)
		var g struct{ Rows []GridRow }
		if status := r.get("/api/v1/clusters/demo/grid?kind=part_bytes&per=replica&key="+key+"&"+window, &g); status != 200 || len(out.Rows) == 0 {
			t.Fatalf("status %d, %d rows", status, len(out.Rows))
		}
		return out.Rows[0].Values, g.Rows[0].Cells
	}
	before, _ := read()
	if err := r.sim.Reassign(topic, row.ID, []int32{1, row.Others[0]}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 150)
	after, grid := read()
	// The last columns gain the points of the hour that was in progress.
	seen := 0
	for i := range 8 {
		if before[i] == nil {
			continue
		}
		seen++
		if after[i] == nil || grid[i] == nil || math.Abs(*after[i]-*before[i]) > 1 || math.Abs(*grid[i]-*before[i]) > 1 {
			t.Fatalf("column %d: %v, then %v and %v", i, *before[i], after[i], grid[i])
		}
	}
	if seen == 0 {
		t.Fatal("nothing measured before the change")
	}
	if status := r.get("/api/v1/clusters/demo/grid?kind=end&per=replica&cols=2&key="+key, nil); status != 400 {
		t.Errorf("per of end: %d", status)
	}
}

// top= and by= bound the heaviest partitions of the summary.
func TestBrokerReplicasTop(t *testing.T) {
	r := newRig(t)
	r.run(8)
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	count := func(query string) map[string]int {
		var got brokerReplicasOut
		if status := r.get(path+query, &got); status != 200 {
			t.Fatalf("%s: %d", query, status)
		}
		n := map[string]int{}
		for _, top := range got.Summary.Top {
			n[top.By]++
		}
		return n
	}
	for query, want := range map[string]map[string]int{
		"?top=5&by=size": {diag.ByDisk: 5},
		"?by=rate":       {diag.ByProduced: 1},
		"?top=1":         {diag.ByDisk: 1, diag.ByProduced: 1},
	} {
		if got := count(query); !maps.Equal(got, want) {
			t.Errorf("%s: %v, want %v", query, got, want)
		}
	}
	for _, bad := range []string{"?top=0", "?top=21", "?by=cpu"} {
		if status := r.get(path+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
}

// Under dir the stop of the broker is still judged on all of it; a comparison weighs each topic at both dates.
func TestBrokerReplicasWholeAndCompared(t *testing.T) {
	r := newRig(t)
	r.run(8)
	const path = "/api/v1/clusters/demo/brokers/1/replicas"
	var detail struct {
		LogDirs []struct{ Dir string } `json:"log_dirs"`
	}
	r.get("/api/v1/clusters/demo/brokers/1", &detail)
	var all, one brokerReplicasOut
	r.get(path, &all)
	if status := r.get(path+"?dir="+detail.LogDirs[0].Dir, &one); status != 200 {
		t.Fatalf("status %d", status)
	}
	if all.Whole != nil || one.Whole == nil || one.Whole.Replicas != all.Summary.Replicas || one.Whole.Closed != all.Summary.Closed || one.Whole.Offline != all.Summary.Offline {
		t.Errorf("whole: %+v %+v", all.Whole, one.Whole)
	}
	var then brokerReplicasOut
	r.get(fmt.Sprintf("%s?then=%d", path, all.At-1), &then)
	if then.ThenMissing {
		t.Fatalf("no capture: %+v", then)
	}
	for _, tp := range then.Topics {
		if tp.BytesBefore == nil || tp.BytesNow == nil {
			t.Fatalf("%s is not weighed", tp.Topic)
		}
	}
	for _, tp := range one.Topics {
		if tp.BytesBefore != nil {
			t.Fatalf("%s: a directory has no past", tp.Topic)
		}
	}
}
