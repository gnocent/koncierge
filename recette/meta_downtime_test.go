//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"
)

// T3.3 of the v21, closed in the v23 (23-2, T3.30) (recette/pass-meta.sh downtime): Koncierge stopped during an incident, with the reading
// of the log of the metadata (__cluster_metadata) on. The scenario is the one of
// TestKonciergeStoppedDuringAnIncident (recette/pass-offsets.sh downtime), on the bench of the controllers,
// where the log can date what happened:
//   - Koncierge is killed after the reader is live and two captures are made;
//   - while it is down a topic is created and the broker 4 is stopped (and stays stopped);
//   - Koncierge is started again on its data.
//
// What is expected (the oracles are the clock of the test and the Metadata that the test asks every 100 ms,
// without Koncierge, as in TestMetaLogOnARealKafka):
//   - each event of the stop (topic_created, broker_left, the isr_shrunk of the partitions the broker 4
//     followed) is exact (ts_lo = ts_hi) and within 1 s of its oracle (the instant Metadata, asked every 100 ms,
//     first shows it; for isr_shrunk, the ISR of the partition without the broker 4), told once: the capture that comes
//     after the stop kept, with the last one before it, the position of the reader (offset and epoch, in the
//     meta row of the week file), and the restart read the log again from there before the first capture;
//   - the journal tells the stop with one collection_gap of the right bounds (told when the stop exceeds 3
//     topology intervals: the captures are the bounds of the stop, the log dates what happened in it); the
//     reader is live again with no gap;
//   - an event produced after the resumption is exact and within 1 s of its gesture, as before.
//
// Whatever the journal holds is also logged as "fact:" lines (the widths of the events, the threshold of the gap).
func TestMetaDowntimeOnARealKafka(t *testing.T) {
	b := metaUp(t)
	r := &metaRun{t: t, b: b, ver: b.version}
	b.tool("kafka-topics.sh", "--create", "--topic", metaFollow, "--replica-assignment", "1:2:4,2:3:4,3:4:1")

	srv := offsKoncierge(t, metaCluster(metaID, "broker", "broker-banc"))
	r.c = srv.client()
	waitDump(t, "the reader of the log to be live", 3*time.Minute, func() bool {
		st := r.state()
		return st.Log != nil && st.Log.State == "live"
	}, func() { r.dump(0) })
	r.calm(2)
	lastBefore := r.state().At
	st := r.state()
	r.fact("before the stop: reader live at offset %d (high watermark %d), last capture %s", st.Log.Offset, st.Log.HighWatermark, stamp(lastBefore))

	// The stop of Koncierge, and the incident that follows.
	srv.cmd.Process.Kill()
	srv.cmd.Wait()
	tKill := time.Now()
	time.Sleep(5 * time.Second)
	created := fmt.Sprintf("kc-meta-dt-%d", time.Now().Unix()%100000)
	cBefore, cAfter := r.admin(func(ctx context.Context) error {
		_, err := b.adm.CreateTopic(ctx, 3, 3, nil, created)
		return err
	})
	time.Sleep(5 * time.Second)
	began := nowMs()
	var stoppedAt int64
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		dockerRun("stop", "-t", "60", "kc-meta-n4")
		stoppedAt = nowMs()
	}()
	// The oracles of the stop, read every 100 ms without Koncierge: the first Metadata that no longer lists the
	// broker 4, and the first that shows the broker 4 out of the ISR of each partition it follows (as isrShrunk of
	// recette/meta_test.go does). The duration of docker stop is no oracle: it only bounds them.
	var gone int64
	shrunk := map[string]int64{}
	b.until("the broker 4 to leave Metadata and its ISRs", 90*time.Second, func() bool {
		v, err := b.view(metaFollow)
		if err != nil {
			return false
		}
		at := nowMs()
		if gone == 0 && !v.brokers[4] {
			gone = at
		}
		for _, p := range v.topics[metaFollow] {
			if k := fmt.Sprint(p.id); shrunk[k] == 0 && !has(p.isr, 4) {
				shrunk[k] = at
			}
		}
		return gone != 0 && len(shrunk) == 3
	})
	wg.Wait()
	t.Cleanup(func() { dockerRun("start", "kc-meta-n4") })
	r.fact("gestures: topic %s created %s .. %s; broker 4 stopped, Metadata drops it %s (%d ms after docker stop began, which returned after %d ms); Metadata shows the ISRs shrunk at %s %s %s",
		created, stamp(cBefore), stamp(cAfter), stamp(gone), gone-began, stoppedAt-began, stamp(shrunk["0"]), stamp(shrunk["1"]), stamp(shrunk["2"]))
	// The stop lasts more than three intervals of topology (45 s), the delay over which two captures stand for a
	// stop of the collection (gapFactor of the collector); the session of the broker expires meanwhile.
	time.Sleep(50 * time.Second)
	up := time.Now()
	srv2 := launch(t, srv.path, srv.addr, srv.dataDir)
	r.c = srv2.client()
	r.fact("Koncierge killed at %s, started again %s later", tKill.Format("15:04:05"), up.Sub(tKill).Round(time.Second))

	waitDump(t, "a capture after the resumption", 90*time.Second, func() bool { return r.state().At > up.UnixMilli() }, func() { r.dump(0) })
	firstAfter := r.state().At
	waitDump(t, "the reader of the log to be live again", 3*time.Minute, func() bool {
		st := r.state()
		return st.Log != nil && st.Log.State == "live"
	}, func() { r.dump(0) })
	st = r.state()
	j, _ := json.Marshal(st.Log)
	r.fact("after the resumption: last capture before the stop %s, first after %s (%s between); health metadata_log: %s",
		stamp(lastBefore), stamp(firstAfter), time.Duration(firstAfter-lastBefore)*time.Millisecond, j)
	// The events of the downtime. Each one is exact and within a second of its oracle (the window: the time of the
	// request and of its answer, or the first Metadata that no longer lists the broker or shows it out of an ISR), and the
	// journal holds it once. No capture of more is waited for: the first capture after the resumption has them.
	type want struct {
		label, typ, subject string
		lo, hi              int64
	}
	events := []want{
		{"topic_created", "topic_created", created, cBefore, cAfter},
		{"broker_left", "broker_left", "4", gone, gone},
	}
	for _, p := range []string{"0", "1", "2"} {
		events = append(events, want{"isr_shrunk " + p, "isr_shrunk", metaFollow + "/" + p, shrunk[p], shrunk[p]})
	}
	for _, w := range events {
		e, ok := r.must(w.label+" of the stop", lastBefore-2000, w.typ, w.subject, w.lo, w.hi)
		if !ok {
			continue
		}
		r.fact("%s of the stop: ts_lo %s, ts_hi %s, %d ms wide (gesture %s .. %s; last capture before %s, first after %s)",
			w.label, stamp(e.TsLo), stamp(e.TsHi), e.TsHi-e.TsLo, stamp(w.lo), stamp(w.hi), stamp(lastBefore), stamp(firstAfter))
		if e.TsHi > firstAfter {
			t.Errorf("%s: ts_hi %s is after the first capture after the resumption %s", w.label, stamp(e.TsHi), stamp(firstAfter))
		}
		n := 0
		for _, x := range offsEvents(r.c, metaID, w.subject, w.typ) {
			if x.TsHi >= lastBefore-2000 {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: %d events in the journal since the stop, want one", w.label, n)
		}
	}

	// The journal tells the stop: one collection_gap between the last capture before and the first after. The
	// collector tells a stop when two captures are more than gapFactor (3) topology intervals apart: here 45 s.
	gaps := offsEvents(r.c, metaID, "", "collection_gap")
	threshold := 3 * metaInterval
	r.fact("collection_gap threshold: 3 x topology_interval = %s; the stop lasted %s between the last capture and the first after", threshold, time.Duration(firstAfter-lastBefore)*time.Millisecond)
	if len(gaps) != 1 {
		t.Errorf("%d collection_gap events, want 1: %v", len(gaps), gaps)
	} else if g := gaps[0]; g.TsLo != lastBefore || g.TsHi != firstAfter || g.num("duration_ms") != firstAfter-lastBefore || g.num("duration_ms") <= threshold.Milliseconds() {
		t.Errorf("collection_gap ts_lo %s, ts_hi %s, %d ms; last capture before %s, first after %s", stamp(g.TsLo), stamp(g.TsHi), g.num("duration_ms"), stamp(lastBefore), stamp(firstAfter))
	} else {
		r.fact("collection_gap: ts_lo %s, ts_hi %s, %v ms", stamp(g.TsLo), stamp(g.TsHi), g.Details["duration_ms"])
	}
	types := map[string]int{}
	for _, e := range offsEvents(r.c, metaID, "") {
		if e.TsHi >= lastBefore-2000 {
			types[e.Type]++
		}
	}
	r.fact("events of the window by type: %v", types)

	// The reader is live again, with no gap, and the log dates what follows: a topic created once it has been live
	// for two captures (the broker 4 is still stopped, so the cluster is never whole: no calm()).
	st = r.state()
	if st.Log == nil || st.Log.State != "live" || st.Log.Gaps != 0 {
		j, _ := json.Marshal(st.Log)
		t.Errorf("the reader after the resumption is not live with no gap: %s", j)
	}
	at := r.state().At
	for i := 0; i < 2; i++ {
		at, _ = r.waitCapture(at, 2*metaInterval+30*time.Second)
	}
	after := fmt.Sprintf("kc-meta-dt2-%d", time.Now().Unix()%100000)
	aBefore, aAfter := r.admin(func(ctx context.Context) error {
		_, err := b.adm.CreateTopic(ctx, 3, 3, nil, after)
		return err
	})
	r.must("topic_created after the resumption", aBefore-2000, "topic_created", after, aBefore, aAfter)
}
