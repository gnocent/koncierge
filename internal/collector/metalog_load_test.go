package collector

import (
	"context"
	"encoding/base64"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
	"koncierge/internal/metalog/metalogtest"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// ---------------------------------------------------------------- the bounds of the buffer

// partChange is a PartitionChangeRecord as the reader hands it over.
func partChange(id [16]byte, partition int32, at int64, leader int32, isr []int32) metalog.Change {
	return metalog.Change{Type: metalog.TypePartitionChange, TopicID: id, Partition: partition, TimeMs: at, Leader: leader, ISR: isr}
}

func lastISR(b *metaBuffer, id [16]byte, partition int32) *metaList {
	return b.isr[partKey{kafkaclient.TopicIDString(id), partition}]
}

// A subject keeps the newest records that can date it: a partition the newest metaKeepRun of ISR (and of leader), the
// other genres the newest metaKeepValues. A take leaves the last record of each list as its context.
func TestTheBufferKeepsTheNewestRecordsOfASubject(t *testing.T) {
	b := newMetaBuffer()
	id := [16]byte{1}
	var recs []metalog.Change
	for i := range 40 {
		recs = append(recs, partChange(id, 0, int64(1000+i), metalog.LeaderUnchanged, []int32{int32(i % 3)}))
	}
	for i := range 5 {
		v := string(rune('a' + i))
		recs = append(recs, metalog.Change{Type: metalog.TypeConfig, TimeMs: int64(2000 + i), ResourceType: resTopic, ResourceName: "t", ConfigKey: "k", ConfigValue: &v})
	}
	// A leader and an ISR in one record are two entries that share one copy; nothing else is of use here.
	recs = append(recs, partChange(id, 1, 3000, 4, []int32{4}),
		metalog.Change{Type: metalog.TypePartitionChange, TopicID: id, Partition: 2, TimeMs: 3001, Leader: metalog.LeaderUnchanged},
		metalog.Change{Type: metalog.TypeBrokerRegistrationChange, BrokerID: 3, TimeMs: 3002},
		metalog.Change{Type: metalog.TypeConfig, TimeMs: 3003, ResourceType: resTopic, ConfigKey: "cluster wide"})
	b.add(recs, 0)

	l := lastISR(b, id, 0)
	if len(l.recs) != metaKeepRun || !l.cut || l.recs[0].TimeMs != 1000+40-metaKeepRun || l.recs[metaKeepRun-1].TimeMs != 1039 {
		t.Fatalf("run of the ISR of a partition: %d records, cut %v", len(l.recs), l.cut)
	}
	if l := b.configs[cfgKey{resTopic, "t", "k"}]; len(l.recs) != metaKeepValues || !l.cut || *l.recs[metaKeepValues-1].ConfigValue != "e" {
		t.Errorf("a configuration key keeps its newest records: %+v", l.recs)
	}
	if lastISR(b, id, 1) == nil || b.leaders[partKey{kafkaclient.TopicIDString(id), 1}] == nil {
		t.Error("a record that tells an ISR and a leader is in both lists")
	}
	if len(b.isr) != 2 || len(b.leaders) != 1 || len(b.brokers) != 0 || len(b.configs) != 1 || len(b.replicas)+len(b.reassign) != 0 {
		t.Errorf("records that date nothing are kept: isr %d, leaders %d, brokers %d, configs %d", len(b.isr), len(b.leaders), len(b.brokers), len(b.configs))
	}
	if b.n != metaKeepRun+metaKeepValues+1+1 {
		t.Errorf("entries: %d, want %d", b.n, metaKeepRun+metaKeepValues+2)
	}
	m, lost := b.take(1<<40, 1<<40)
	// What is left is the context of each list: the last record it held.
	if lost || b.n != 4 || len(m.isr) != 2 || len(b.isr) != 2 {
		t.Errorf("a take gives everything and leaves a context per list: lost %v, n %d", lost, b.n)
	}
	for k, l := range b.isr {
		if len(l.recs) != 0 || l.ctx == nil {
			t.Errorf("list %v after the take: %+v", k, l)
		}
	}
}

// A run of the ISR that was cut never tells a flap that did not happen: the replica leaves and comes back thirty
// times, the run keeps the last records, and each flap it tells is one of the thirty.
func TestACutRunOfTheISRTellsNoFalseFlap(t *testing.T) {
	const flaps = 30
	for _, shift := range []int{0, 1, 5} { // where the run is cut: on an exit or on a return
		id := [16]byte{2}
		a, b, c := int32(1), int32(2), int32(3)
		buf := newMetaBuffer()
		var recs []metalog.Change
		real := map[[2]int64]bool{}
		at := int64(10_000)
		for i := range flaps + shift {
			recs = append(recs, partChange(id, 0, at, metalog.LeaderUnchanged, []int32{a, c}))
			recs = append(recs, partChange(id, 0, at+300, metalog.LeaderUnchanged, []int32{a, b, c}))
			real[[2]int64{at, at + 300}] = true
			at += 1000 + int64(i)
		}
		buf.add(recs[shift:], 0) // the older records are gone
		topo := &source.Topology{Topics: []source.Topic{{Name: "orders", ID: kafkaclient.TopicIDString(id), Partitions: []source.Partition{{ID: 0, Leader: a, Replicas: []int32{a, b, c}, ISR: []int32{a, b, c}}}}}}
		got, lost := buf.take(1<<40, 1<<40)
		if lost {
			t.Fatal("lost")
		}
		out, _, _ := newMetaDates(got, topo, nil).trips(topo)
		if len(out) == 0 || len(out) > metaKeepRun/2 {
			t.Errorf("shift %d: %d flaps from a run of %d records", shift, len(out), metaKeepRun)
		}
		for _, f := range out {
			if f.Broker != b || !real[[2]int64{f.OutMs, f.BackMs}] || !slices.Equal(f.ISR, []int32{a, c}) {
				t.Errorf("shift %d: a flap that did not happen: %+v", shift, f)
			}
		}
	}
}

// A replica that stays out while the others come and go: the record of its exit falls out of the run, which then
// begins with the replica out. Its return is no flap whose exit is known, so none is told (it would carry the date
// of the first record kept as the date of the exit).
func TestACutRunThatBeginsWithTheReplicaOutTellsNoFlap(t *testing.T) {
	id := [16]byte{5}
	a, b, c := int32(1), int32(2), int32(3)
	buf := newMetaBuffer()
	recs := []metalog.Change{partChange(id, 0, 1000, metalog.LeaderUnchanged, []int32{a, c})} // b out
	for i := range 20 {                                                                       // c comes and goes while b is out
		isr := []int32{a}
		if i%2 == 1 {
			isr = []int32{a, c}
		}
		recs = append(recs, partChange(id, 0, int64(2000+i*100), metalog.LeaderUnchanged, isr))
	}
	recs = append(recs, partChange(id, 0, 9000, metalog.LeaderUnchanged, []int32{a, b, c})) // b back
	buf.add(recs, 0)
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders", ID: kafkaclient.TopicIDString(id), Partitions: []source.Partition{{ID: 0, Leader: a, Replicas: []int32{a, b, c}, ISR: []int32{a, b, c}}}}}}
	got, _ := buf.take(1<<40, 1<<40)
	if l := got.isr[partKey{kafkaclient.TopicIDString(id), 0}]; !l.cut || l.recs[0].TimeMs == 1000 {
		t.Fatalf("the run must have lost the exit of b: %+v", l)
	}
	flaps, _, _ := newMetaDates(got, topo, nil).trips(topo)
	for _, f := range flaps {
		if f.Broker == b {
			t.Errorf("a flap of b whose exit is not known: %+v", f)
		}
	}
	// The same story in a run that holds it all tells the flap, from the exit.
	whole := newMetaBuffer()
	whole.keep = 100
	whole.add(recs, 0)
	got, _ = whole.take(1<<40, 1<<40)
	flaps, _, _ = newMetaDates(got, topo, nil).trips(topo)
	if i := slices.IndexFunc(flaps, func(f store.ISRFlap) bool { return f.Broker == b }); i < 0 || flaps[i].OutMs != 1000 || flaps[i].BackMs != 9000 {
		t.Errorf("the flap of b in a whole run: %+v", flaps)
	}
}

// A run of the leader that was cut tells only the round trips it holds whole, and never one it cannot know.
func TestACutRunOfTheLeaderTellsNoFalseRoundTrip(t *testing.T) {
	id := [16]byte{3}
	home, away := int32(1), int32(2)
	buf := newMetaBuffer()
	var recs []metalog.Change
	real := map[[2]int64]bool{}
	at := int64(10_000)
	for range 20 {
		recs = append(recs, partChange(id, 0, at, away, nil), partChange(id, 0, at+300, home, nil))
		real[[2]int64{at, at + 300}] = true
		at += 1000
	}
	recs = recs[1:] // the first record is gone: a leader that is "away" for the run since before it
	buf.add(recs, 0)
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders", ID: kafkaclient.TopicIDString(id), Partitions: []source.Partition{{ID: 0, Leader: home, Replicas: []int32{home, away}, ISR: []int32{home, away}}}}}}
	got, _ := buf.take(1<<40, 1<<40)
	_, _, out := newMetaDates(got, topo, nil).trips(topo)
	if len(out) == 0 || len(out) > metaKeepRun/2 {
		t.Errorf("%d round trips from a run of %d records", len(out), metaKeepRun)
	}
	for _, r := range out {
		if !real[[2]int64{r.LeftMs, r.BackMs}] || r.Via != away || r.Before != home {
			t.Errorf("a round trip that did not happen: %+v", r)
		}
	}
	// The same trip is told when the run is whole, and is missed when the run is cut in the middle of it.
	one := []metalog.Change{partChange(id, 0, 50, home, nil), partChange(id, 0, 60, away, nil), partChange(id, 0, 70, home, nil)}
	for _, keep := range []int{0, 2} {
		b2 := newMetaBuffer()
		b2.keep = keep
		b2.add(one, 0)
		got, _ = b2.take(1<<40, 1<<40)
		_, _, out := newMetaDates(got, topo, nil).trips(topo)
		if keep == 0 && (len(out) != 1 || out[0].LeftMs != 60 || out[0].BackMs != 70) {
			t.Errorf("trips of a whole run: %+v", out)
		}
		if keep == 2 && len(out) != 0 {
			t.Errorf("trips of a run cut after its departure: %+v", out)
		}
	}
}

// Past the bound a record that needs a new entry is let go, and the capture whose window it was in is not covered.
// The records after the capture are the next window's: it is lost too if they were let go; a window with room is not.
func TestAFullBufferLosesTheWindowItOverflowedAndOnlyThat(t *testing.T) {
	b := newMetaBuffer()
	b.max, b.keep = 5, 1 // a run of one: a newer record takes the place of the older
	id := [16]byte{4}
	add := func(at int64, partitions ...int32) {
		var recs []metalog.Change
		for _, p := range partitions {
			recs = append(recs, partChange(id, p, at, metalog.LeaderUnchanged, []int32{1}))
		}
		b.add(recs, at) // they came when they say
	}
	add(100, 0, 1, 2, 3, 4) // full
	add(110, 0)             // a newer record of an entry held: no room needed
	if b.lost || b.n != 5 {
		t.Fatalf("lost %v with %d entries", b.lost, b.n)
	}
	add(120, 5, 6) // no room
	if _, lost := b.take(150, 150); !lost || b.Overflows() != 1 || b.n != 0 || b.lost {
		t.Errorf("window 1: lost %v, overflows %d, n %d", lost, b.Overflows(), b.n)
	}
	add(200, 0, 1, 2) // room again
	m, lost := b.take(250, 250)
	if lost || len(m.isr) != 3 || b.Overflows() != 1 {
		t.Errorf("window 2: lost %v, %d lists, overflows %d", lost, len(m.isr), b.Overflows())
	}
	// Records let go after the date of a capture are the next window's.
	add(300, 0, 1, 2, 3, 4)
	add(360, 5)                                                  // let go, after the capture at 350
	if _, lost := b.take(350, 350); lost || b.Overflows() != 1 { // the window of 350 is whole
		t.Errorf("window 3: lost %v, overflows %d", lost, b.Overflows())
	}
	if !b.lost || b.lostFrom != 360 {
		t.Fatalf("the record let go at 360 is forgotten: lost %v from %d", b.lost, b.lostFrom)
	}
	if _, lost := b.take(400, 400); !lost || b.Overflows() != 2 {
		t.Errorf("window 4: lost %v, overflows %d", lost, b.Overflows())
	}
	if _, lost := b.take(450, 450); lost {
		t.Error("window 5 lost")
	}
}

// The buffer of a collector that is full leaves the events of the capture their bounds, counts the overflow
// in the state of the collection, and tells it as a gap of the journal (read as "at least" by the restarts). The contexts it let go leave the capture after it bounded too
// (what the subject told before is not known), and the one after that is dated again.
func TestAnOverflowLeavesTheEventsTheirBoundsAndIsCounted(t *testing.T) {
	run := func(room int) (*metaWorld, []store.Event, [3]int64) {
		w, _, p, id := ready0(t)
		a, b, c := p.ISR[0], p.ISR[1], p.ISR[2]
		w.coll.metaBuf.mu.Lock()
		w.coll.metaBuf.max = room
		w.coll.metaBuf.mu.Unlock()
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b} }) // c is out for good
		at := w.clk.Now().Add(-20 * time.Second)
		w.record(at, isrRecord(id, []int32{a, b, c}))
		w.record(at.Add(5*time.Second), isrRecord(id, []int32{a, b}))
		second := w.capture()
		w.coll.metaBuf.mu.Lock()
		w.coll.metaBuf.max = 0 // the room is back
		w.coll.metaBuf.mu.Unlock()
		evs := about(w.journal(store.EvISRShrunk), "orders/0")
		// A second change, then a third.
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a} })
		w.record(w.clk.Now().Add(-20*time.Second), isrRecord(id, []int32{a}))
		third := w.capture()
		w.src.set(func(tp *source.Topology) { partOf(tp, "orders", 0).ISR = []int32{a, b} })
		fourth := w.clk.Now().Add(-20 * time.Second)
		w.record(fourth, isrRecord(id, []int32{a, b}))
		w.capture()
		return w, evs, [3]int64{second, third, fourth.UnixMilli()}
	}
	if _, evs, _ := run(1 << 20); len(evs) != 1 || evs[0].TsLo != evs[0].TsHi {
		t.Fatalf("control: %+v", evs)
	}
	w, evs, at := run(1) // the second record of the partition has no room
	if len(evs) != 1 || evs[0].TsLo >= evs[0].TsHi {
		t.Errorf("an event of a capture that overflowed: %+v, want the bounds of the capture", evs)
	}
	h := w.coll.Health().MetaLog
	if h.Overflows != 1 || h.Gaps != 0 || h.State != "live" {
		t.Errorf("health: %+v", h)
	}
	if gaps := w.journal(store.EvMetadataLogGap); len(gaps) != 1 {
		t.Errorf("gap events %+v, want one for the overflow", gaps)
	}
	if all := about(w.journal(store.EvISRShrunk), "orders/0"); len(all) != 2 || all[1].TsLo >= all[1].TsHi || all[1].TsHi != at[1] {
		t.Errorf("the capture after the overflow: %+v, want the bounds of the capture (its context was let go)", all)
	}
	if exp := about(w.journal(store.EvISRExpanded), "orders/0"); len(exp) != 1 || exp[0].TsLo != at[2] || exp[0].TsHi != at[2] {
		t.Errorf("the capture after that: %+v, want it dated %d", exp, at[2])
	}
	if h := w.coll.Health().MetaLog; h.Overflows != 1 {
		t.Errorf("overflows %d after windows with room", h.Overflows)
	}
}

// ---------------------------------------------------------------- a rack lost at 100,000 partitions

// idBytes is the id of a topic as the log writes it.
func idBytes(t *testing.T, id string) [16]byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil || len(raw) != 16 {
		t.Fatalf("id %q: %v", id, err)
	}
	return [16]byte(raw)
}

// lossChanges tells what the controller writes when a rack is lost: a record for each partition whose ISR changed,
// with the new leader when it moved. A cluster of three racks of replication factor 3 loses a replica in each.
func lossChanges(t *testing.T, before, after *source.Topology) (changes []metalog.Change, leaders int) {
	t.Helper()
	for i := range after.Topics {
		tp := &after.Topics[i]
		old := before.Topic(tp.Name)
		if old == nil {
			continue
		}
		id := idBytes(t, tp.ID)
		for j := range tp.Partitions {
			p, o := &tp.Partitions[j], &old.Partitions[j]
			if slices.Equal(p.ISR, o.ISR) && p.Leader == o.Leader {
				continue
			}
			leader := metalog.LeaderUnchanged
			if p.Leader != o.Leader {
				leader = p.Leader
				leaders++
			}
			changes = append(changes, partChange(id, p.ID, 0, leader, slices.Clone(p.ISR)))
		}
	}
	return changes, leaders
}

// heapNow is the live heap after a collection.
func heapNow() uint64 {
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

// bufferWith fills a new buffer with the changes that build gives (they do not outlive the call) and says what
// it holds, in bytes of heap.
func bufferWith(build func() []metalog.Change) (*metaBuffer, int64) {
	before := heapNow()
	b := newMetaBuffer()
	func() { b.add(build(), 0) }()
	return b, int64(heapNow()) - int64(before)
}

// The loss of a rack at 100,000 partitions: about 100,000 records of ISR and leader come from the controller in a few
// seconds. The buffer holds them under its bound, the capture that follows is dated without being slower than
// one without the log, and the journal of that hour still groups. The figures are in the log of the test.
func TestTheLossOfARackAt100000PartitionsStaysWithinTheBounds(t *testing.T) {
	if testing.Short() || raceDetector {
		t.Skip("a cluster of 100,000 partitions: not under -short or -race")
	}
	ctx := context.Background()
	t0 := start
	clk := clock.NewManual(t0)
	sc, err := sim.New("large", clk)
	if err != nil {
		t.Fatal(err)
	}
	ctl := metalogtest.New(t, metalogtest.Config{User: "reader", Password: "secret"})
	if err := ctl.Log().LoadCapture("../metalog/testdata/3.9.2/topic_create.batches"); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.Controller = &config.Controller{Addresses: []string{ctl.Addr()}, SASL: config.SASL{Mechanism: "PLAIN", Username: "reader", Password: "secret"}}
	open := func() *store.History {
		h, err := store.OpenHistory(ctx, t.TempDir(), cfg.ID, clk, cfg.Retention)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.Close() })
		return h
	}
	withLog, without := open(), open()
	coll := New(cfg, sc, withLog, Options{Clock: clk, MetaLog: metaDelays})
	runCtx, cancel := context.WithCancel(ctx)
	t.Cleanup(func() { cancel(); coll.stopMetaLog() })
	coll.StartMetaLog(runCtx)

	// waitRead waits until the reader has handed over what the log holds.
	waitRead := func() {
		t.Helper()
		deadline := time.Now().Add(3 * time.Minute)
		for h := coll.Health().MetaLog; h == nil || h.State != "live" || h.Offset != ctl.Log().HighWatermark() || h.CaughtUpAt == 0; h = coll.Health().MetaLog {
			if time.Now().After(deadline) {
				t.Fatalf("the reader does not catch up: %+v", h)
			}
			time.Sleep(10 * time.Millisecond)
		}
		from := ctl.Count(kmsg.Fetch)
		for ctl.Count(kmsg.Fetch) < from+2 {
			if time.Now().After(deadline) {
				t.Fatal("the reader does not fetch")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitRead()

	// The capture before the loss, for the two histories.
	read := func() *source.Topology {
		topo, err := sc.Topology(kafkaclient.Cycle(ctx))
		if err != nil {
			t.Fatal(err)
		}
		return topo
	}
	ingest := func(c *Cluster, h *store.History, topo *source.Topology) (metaTime, ingestTime time.Duration) {
		t.Helper()
		b := time.Now()
		var ex *store.Exact
		taken := func() {}
		if c != nil { // without the log: no cluster of its own, no exact
			ex, taken = c.exactFor(topo)
		}
		metaTime = time.Since(b)
		b = time.Now()
		if _, _, err := h.IngestWith(ctx, topo, "ok", 0, ex); err != nil {
			t.Fatal(err)
		}
		ingestTime = time.Since(b)
		taken()
		return metaTime, ingestTime
	}
	first := read()
	counts := first.Counts()
	t.Logf("cluster: %d brokers, %d topics, %d partitions, %d replicas", counts.Brokers, counts.Topics, counts.Partitions, counts.Replicas)
	if counts.Partitions < 98000 {
		t.Fatalf("the cluster is too small: %+v", counts)
	}
	ingest(coll, withLog, first)
	if _, ingestTime := ingest(nil, without, first); ingestTime == 0 {
		t.Fatal("no ingestion")
	}

	// The loss of a rack: the controller writes it in batches of 1000 records, 50 ms apart.
	clk.Advance(30 * time.Second)
	if err := sc.RackDown("dc-a"); err != nil {
		t.Fatal(err)
	}
	after := read()
	changes, leaders := lossChanges(t, first, after)
	t.Logf("the loss of dc-a: %d records of ISR, %d of them with a new leader", len(changes), leaders)
	if len(changes) < 90_000 {
		t.Fatalf("a rack of three does not take a replica of each partition: %d records", len(changes))
	}
	began := time.Now()
	at := clk.Now().Add(-20 * time.Second).UnixMilli()
	for i := 0; i < len(changes); i += 1000 {
		var values [][]byte
		for _, c := range changes[i:min(i+1000, len(changes))] {
			pc := metalogtest.PartitionChange{ISR: c.ISR}
			if c.Leader != metalog.LeaderUnchanged {
				pc.Leader = metalogtest.Leader(c.Leader)
			}
			values = append(values, metalogtest.PartitionChangeRecord(c.TopicID, c.Partition, pc))
		}
		ctl.Log().Append(at+int64(i/1000)*50, values...)
	}
	waitRead()
	t.Logf("the reader handed over %d records in %s", len(changes), time.Since(began).Round(10*time.Millisecond))
	coll.metaBuf.mu.Lock()
	entries := coll.metaBuf.n
	coll.metaBuf.mu.Unlock()
	t.Logf("the buffer holds %d entries (the bound is %d)", entries, metaMaxEntries)
	if entries > metaMaxEntries || entries < len(changes) {
		t.Errorf("entries: %d for %d records", entries, len(changes))
	}

	// (a) What the buffer weighs, apart from the log the fake controller holds.
	buf, grew := bufferWith(func() []metalog.Change {
		out := make([]metalog.Change, len(changes))
		for i, c := range changes {
			out[i] = c
			out[i].TimeMs = at
			out[i].ISR = slices.Clone(c.ISR) // the decoder allocates the lists of each record
		}
		return out
	})
	t.Logf("(a) the buffer of %d records: %.1f MiB of heap, %d bytes an entry", len(changes), float64(grew)/(1<<20), grew/int64(max(buf.n, 1)))
	flood, grewFull := bufferWith(func() []metalog.Change {
		out := make([]metalog.Change, 0, 2*metaMaxEntries)
		for i := range 2 * metaMaxEntries { // twice the bound, each record a partition of its own
			out = append(out, partChange([16]byte{byte(i), byte(i >> 8), byte(i >> 16), 1}, int32(i%7), at, int32(i%12), []int32{int32(i % 12), 3}))
		}
		return out
	})
	_, floodLost := flood.take(at, at)
	t.Logf("(a) at the bound: %d entries, %.1f MiB of heap, %d bytes an entry, the overflow is said: %v", metaMaxEntries, float64(grewFull)/(1<<20), grewFull/int64(metaMaxEntries), floodLost)
	if !floodLost || flood.Overflows() != 1 || flood.n != 0 {
		t.Errorf("a flood of twice the bound: lost %v, overflows %d, entries %d", floodLost, flood.Overflows(), flood.n)
	}
	if grewFull > 256<<20 {
		t.Errorf("the buffer at its bound holds %d MiB", grewFull>>20)
	}

	// (b) The capture, with the log and without it, on the same topology. One pair is noisy (the second ingestion
	// finds a heap already warm, the reader of the log and the collection of the heap run beside it: from -12 % to +27 % a pair on
	// the development VM): three pairs, on histories of their own, the order alternated, and the medians are
	// compared. The first pair is on the two histories that (c) reads; the others are on new ones, which the
	// capture before the loss brings to the same starting point, and the buffer is given the records again.
	type pair struct{ with, without, meta time.Duration }
	var pairs [3]pair
	// dated says how many events the log gave their own date in a history (the same reading as (c) below): a pair
	// whose ingestion with the log did not use it would cost less, and the test would pass more easily.
	dated := func(h *store.History) int {
		t.Helper()
		groups, _, err := h.EventGroups(ctx, t0.UnixMilli(), clk.Now().UnixMilli()+1000, store.EventFilter{}, 1000)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, g := range groups {
			if g.TsLo == g.TsHi {
				n += g.Count
			}
		}
		return n
	}
	var datedFirst int
	for i := range pairs {
		hWith, hWithout := withLog, without
		if i > 0 {
			hWith, hWithout = open(), open()
			ingest(nil, hWith, first)
			ingest(nil, hWithout, first)
			_, trailed := coll.metaFor(first) // the trail of the log at the capture before the loss, as the first pair had it
			trailed()
			again := newMetaBuffer() // not the one of the reader: what it took is its context, and the same records would be dropped
			records := make([]metalog.Change, len(changes))
			for j, c := range changes {
				records[j] = c
				records[j].TimeMs = at + int64(j/1000)*50
				records[j].ISR = slices.Clone(c.ISR)
			}
			again.add(records, clk.Now().UnixMilli())
			coll.mu.Lock()
			coll.metaBuf = again
			coll.mu.Unlock()
		}
		if i%2 == 0 {
			pairs[i].meta, pairs[i].with = ingest(coll, hWith, after)
			_, pairs[i].without = ingest(nil, hWithout, after)
		} else {
			_, pairs[i].without = ingest(nil, hWithout, after)
			pairs[i].meta, pairs[i].with = ingest(coll, hWith, after)
		}
		if n := dated(hWith); i == 0 {
			datedFirst = n
			if n < len(changes) {
				t.Fatalf("pair 1: the log dated %d events in the history with the log, for %d records", n, len(changes))
			}
		} else if n != datedFirst {
			t.Fatalf("pair %d: the log dated %d events in the history with the log, %d in pair 1: the ingestion did not use the log as the first pair did", i+1, n, datedFirst)
		}
		if n := dated(hWithout); n != 0 {
			t.Fatalf("pair %d: %d events dated by the log in the history without it", i+1, n)
		}
	}
	med := func(f func(pair) time.Duration) time.Duration {
		d := []time.Duration{f(pairs[0]), f(pairs[1]), f(pairs[2])}
		slices.Sort(d)
		return d[1]
	}
	withIngest, withoutIngest := med(func(p pair) time.Duration { return p.with }), med(func(p pair) time.Duration { return p.without })
	var shown []string
	for i, p := range pairs {
		order := "with first"
		if i%2 == 1 {
			order = "without first"
		}
		shown = append(shown, fmt.Sprintf("%s with / %s without (%+.1f %%, %s)", p.with.Round(time.Millisecond), p.without.Round(time.Millisecond), 100*(float64(p.with)/float64(p.without)-1), order))
	}
	t.Logf("(b) the capture of %d partitions, three pairs: %s", counts.Partitions, strings.Join(shown, "; "))
	t.Logf("(b) medians: ingestion %s with the log, %s without it (%+.1f %%); the log gave its dates in %s",
		withIngest.Round(time.Millisecond), withoutIngest.Round(time.Millisecond),
		100*(float64(withIngest)/float64(withoutIngest)-1), med(func(p pair) time.Duration { return p.meta }).Round(time.Millisecond))
	if factor := slowFactor(t); float64(withIngest) > ingestRatio(factor)*float64(withoutIngest) {
		t.Errorf("the ingestion with the log takes %s (median of three), %.0f %% more than the %s without it (limit %.0f %%, KONCIERGE_TEST_SLOW factor %v); the pairs: %s", withIngest, 100*(float64(withIngest)/float64(withoutIngest)-1), withoutIngest, 100*(ingestRatio(factor)-1), factor, strings.Join(shown, "; "))
	}
	if h := coll.Health().MetaLog; h.Overflows != 0 || h.Gaps != 0 {
		t.Errorf("health: %+v", h)
	}

	// (c) The journal of the hour of the loss.
	from, to := t0.UnixMilli(), clk.Now().UnixMilli()+1000
	for _, c := range []struct {
		name string
		h    *store.History
	}{{"without the log", without}, {"with the log", withLog}} {
		b := time.Now()
		groups, next, err := c.h.EventGroups(ctx, from, to, store.EventFilter{}, 1000)
		took := time.Since(b)
		if err != nil || next != 0 {
			t.Fatalf("groups: %v %d", err, next)
		}
		events, exact := 0, 0
		byType := map[string]int{}
		for _, g := range groups {
			events += g.Count
			byType[g.Type]++
			if g.TsLo == g.TsHi {
				exact += g.Count
			}
		}
		t.Logf("(c) %s: %d groups for %d events (%d with their own date), read in %s; groups by type %v", c.name, len(groups), events, exact, took.Round(time.Millisecond), byType)
		if len(groups) > 20 {
			t.Errorf("%s: the journal of the loss is %d groups", c.name, len(groups))
		}
	}
	runtime.KeepAlive(buf)
}

// A subject keeps the record that began each run of its values: a record that tells the same value again does not
// replace it, one that tells another is kept after it.
func TestTheBufferKeepsTheStartOfTheRunOfAValue(t *testing.T) {
	b := newMetaBuffer()
	fenced := func(at int64, f int8) metalog.Change {
		return metalog.Change{Type: metalog.TypeBrokerRegistrationChange, BrokerID: 4, TimeMs: at, Fenced: f}
	}
	cfg := func(at int64, v *string) metalog.Change {
		return metalog.Change{Type: metalog.TypeConfig, TimeMs: at, ResourceType: resTopic, ResourceName: "t", ConfigKey: "k", ConfigValue: v}
	}
	at := func(l *metaList) (out []int64) {
		for _, r := range l.recs {
			out = append(out, r.TimeMs)
		}
		return out
	}
	b.add([]metalog.Change{fenced(100, 1), fenced(200, 1), cfg(100, sp("a")), cfg(200, sp("a")), cfg(300, nil), cfg(400, nil)}, 0)
	if got := at(b.brokers[4]); !slices.Equal(got, []int64{100}) {
		t.Fatalf("a second fencing was kept: %v", got)
	}
	if l := b.configs[cfgKey{resTopic, "t", "k"}]; !slices.Equal(at(l), []int64{100, 300}) || l.recs[1].ConfigValue != nil {
		t.Fatalf("the configuration keeps the start of each run of values: %v", at(l))
	}
	b.add([]metalog.Change{fenced(300, -1)}, 0)
	if got := at(b.brokers[4]); !slices.Equal(got, []int64{100, 300}) || b.brokers[4].recs[1].Fenced != -1 {
		t.Fatalf("an unfencing is kept after the fencing: %v", got)
	}
	b.add([]metalog.Change{fenced(500, 1)}, 0)
	if got := at(b.brokers[4]); !slices.Equal(got, []int64{100, 300, 500}) {
		t.Fatalf("a fencing after an unfencing is kept: %v", got)
	}
	if b.n != 9 { // the lists of the brokers (3) and of the configuration (2), the list of the runs (4: every fact is kept)
		t.Errorf("entries: %d, want 9", b.n)
	}
	// A record that tells the value its context told is not kept either.
	b.take(1<<40, 1<<40)
	b.add([]metalog.Change{fenced(600, 1)}, 1)
	if l := b.brokers[4]; len(l.recs) != 0 || l.ctx == nil || b.n != 4 {
		t.Errorf("a fencing told again after the take: %+v, %d entries", l, b.n)
	}
}

// ---------------------------------------------------------------- the window by arrival, and the context

// A capture takes the records that came up to its date, whatever the clock of the controller says on them: a clock an
// hour ahead or an hour behind does not move the window.
func TestAWindowIsCutByTheInstantTheRecordsCameNotByTheClockOfTheController(t *testing.T) {
	b := newMetaBuffer()
	id := [16]byte{5}
	const hour = 3_600_000
	b.add([]metalog.Change{partChange(id, 0, 100+hour, metalog.LeaderUnchanged, []int32{1})}, 100) // the clock is ahead
	b.add([]metalog.Change{partChange(id, 0, 200-hour, metalog.LeaderUnchanged, []int32{2})}, 200) // the clock is behind
	b.add([]metalog.Change{partChange(id, 0, 300, metalog.LeaderUnchanged, []int32{3})}, 300)
	k := partKey{kafkaclient.TopicIDString(id), 0}
	m, lost := b.take(250, 250)
	if l := m.isr[k]; lost || l == nil || len(l.recs) != 2 || l.recs[0].TimeMs != 100+hour || l.recs[1].TimeMs != 200-hour {
		t.Fatalf("window of 250: lost %v, %+v", lost, m.isr[k])
	}
	if l := b.isr[k]; l == nil || len(l.recs) != 1 || l.recs[0].TimeMs != 300 || l.ctx == nil || l.ctx.TimeMs != 200-hour {
		t.Errorf("what is left for the next one: %+v", l)
	}
}

// The last record a capture took stays as the context of its subject, and weighs in the bound like the others.
func TestTheLastRecordTakenStaysAsTheContextAndCountsInTheBound(t *testing.T) {
	b := newMetaBuffer()
	id := [16]byte{6}
	k := partKey{kafkaclient.TopicIDString(id), 0}
	for i := range 3 {
		b.add([]metalog.Change{partChange(id, 0, int64(1000+i), metalog.LeaderUnchanged, []int32{int32(i)})}, int64(100*(i+1)))
	}
	m, _ := b.take(250, 250)
	if l := m.isr[k]; len(l.recs) != 2 || l.ctx != nil {
		t.Errorf("first window: %+v", l)
	}
	if l := b.isr[k]; b.n != 2 || len(l.recs) != 1 || l.ctx == nil || l.ctx.TimeMs != 1001 {
		t.Errorf("after the first take: %d entries, %+v", b.n, l)
	}
	m, _ = b.take(1<<40, 1<<40)
	if l := m.isr[k]; len(l.recs) != 1 || l.ctx == nil || l.ctx.TimeMs != 1001 {
		t.Errorf("second window: %+v", l)
	}
	if l := b.isr[k]; b.n != 1 || len(l.recs) != 0 || l.ctx == nil || l.ctx.TimeMs != 1002 {
		t.Errorf("after the second take: %d entries, %+v", b.n, l)
	}
	if m, _ := b.take(1<<40, 1<<40); len(m.isr) != 0 {
		t.Errorf("a context is no window: %+v", m.isr)
	}
}

// A buffer that is full lets the contexts go before it loses a window; a subject whose context went is not dated
// for its next records, and is again once a capture has taken one. A subject that has had no record since the reader
// began has no context to lose.
func TestAFullBufferLetsTheContextsGoAndForgetsTheirSubjects(t *testing.T) {
	b := newMetaBuffer()
	b.max = 6
	id := [16]byte{7}
	key := func(p int32) partKey { return partKey{kafkaclient.TopicIDString(id), p} }
	add := func(seen int64, partitions ...int32) {
		for _, p := range partitions {
			b.add([]metalog.Change{partChange(id, p, seen, metalog.LeaderUnchanged, []int32{1})}, seen)
		}
	}
	add(10, 0, 1, 2)
	b.take(10, 10) // three contexts
	if b.n != 3 {
		t.Fatalf("entries %d", b.n)
	}
	add(20, 3, 4, 5, 6) // the fourth needs room: one context goes
	if b.lost || b.n != 6 || len(b.forgotten) != 1 {
		t.Fatalf("lost %v, %d entries, %d forgotten", b.lost, b.n, len(b.forgotten))
	}
	var gone int32 = -1
	for p := range int32(3) {
		if b.isr[key(p)] == nil {
			gone = p
		}
	}
	if gone < 0 {
		t.Fatal("no context went")
	}
	if !b.forgets(kindISR, key(gone)) {
		t.Fatalf("subject %d is not forgotten: %v", gone, b.forgotten)
	}
	b.take(20, 20) // the window is whole: no overflow
	if b.Overflows() != 0 {
		t.Errorf("overflows %d", b.Overflows())
	}
	add(30, gone, 9) // the subject that lost its context, and one that never had any
	m, _ := b.take(30, 30)
	if l := m.isr[key(gone)]; l == nil || !l.ctxLost {
		t.Errorf("a subject whose context went is told to have none: %+v", l)
	}
	if l := m.isr[key(9)]; l == nil || l.ctxLost || l.ctx != nil {
		t.Errorf("a subject that never had one: %+v", l)
	}
	if b.forgets(kindISR, key(gone)) {
		t.Error("the subject stays forgotten once a capture has taken a record of it")
	}
}

// A window that was lost leaves the contexts out of date (a record let go may have been the last of a subject): none is
// kept.
func TestALostWindowLeavesNoContext(t *testing.T) {
	b := newMetaBuffer()
	b.max = 2
	id := [16]byte{8}
	add := func(seen int64, partitions ...int32) {
		for _, p := range partitions {
			b.add([]metalog.Change{partChange(id, p, seen, metalog.LeaderUnchanged, []int32{1})}, seen)
		}
	}
	add(10, 0, 1)
	b.take(10, 10)
	add(20, 2, 3, 4, 5) // two contexts go, then there is no room
	if _, lost := b.take(30, 30); !lost {
		t.Fatal("the window is not lost")
	}
	for k, l := range b.isr {
		if l.ctx != nil {
			t.Errorf("subject %v keeps a context %+v after a lost window", k, l.ctx)
		}
	}
	if b.n != 0 {
		t.Errorf("entries %d", b.n)
	}
}
