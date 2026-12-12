package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

// metaCall is one question put to a fake Meta.
type metaCall struct {
	typ, subject string
	lo, hi       int64
	keys         []string
}

// fakeMeta answers with the date set for a type and a subject, whatever the window, as a log of
// metadata that recorded a change would. For a configuration it answers only when one of the keys it
// saw change (cfgKeys) is among those asked for, as the collector will.
type fakeMeta struct {
	dates   map[string]int64
	cfgKeys []string
	calls   []metaCall
}

func newFakeMeta() *fakeMeta { return &fakeMeta{dates: map[string]int64{}} }

func (f *fakeMeta) set(typ, subject string, at int64) *fakeMeta {
	f.dates[typ+"|"+subject] = at
	return f
}

func (f *fakeMeta) At(typ, subject string, lo, hi int64, keys []string) (int64, bool) {
	f.calls = append(f.calls, metaCall{typ, subject, lo, hi, slices.Clone(keys)})
	at, ok := f.dates[typ+"|"+subject]
	if !ok {
		return 0, false
	}
	if typ == EvTopicConfigChanged || typ == EvBrokerConfigChanged {
		if !slices.ContainsFunc(keys, func(k string) bool { return slices.Contains(f.cfgKeys, k) }) {
			return 0, false
		}
	}
	return at, true
}

func (f *fakeMeta) asked(typ string) []metaCall {
	var out []metaCall
	for _, c := range f.calls {
		if c.typ == typ {
			out = append(out, c)
		}
	}
	return out
}

// metaCase is a gesture of the table of the genres the log of metadata dates: a topology before, one
// after, and the event the capture deduces from them, with what the store asks the log about it.
type metaCase struct {
	name    string
	prep    func(t *source.Topology) // the first capture
	mutate  func(t *source.Topology) // the second
	typ     string
	subject string
	keys    []string
}

func part(t *source.Topology, topic string, id int32) *source.Partition {
	for i := range t.Topics {
		if t.Topics[i].Name == topic {
			return &t.Topics[i].Partitions[id]
		}
	}
	panic("no topic " + topic)
}

func metaCases() []metaCase {
	noop := func(*source.Topology) {}
	return []metaCase{
		{"topic created", noop, func(t *source.Topology) {
			addTopic(t, "payments", "id-pay", 2, nil)
			t.Sort()
			fillSizes(t, 1<<30)
		}, EvTopicCreated, "payments", nil},
		{"topic deleted", noop, func(t *source.Topology) {
			t.Topics = slices.DeleteFunc(t.Topics, func(tp source.Topic) bool { return tp.Name == "orders" })
			fillSizes(t, 1<<30)
		}, EvTopicDeleted, "orders", nil},
		{"topic config changed", noop, func(t *source.Topology) {
			for i := range t.Topics {
				if t.Topics[i].Name == "clickstream" {
					t.Topics[i].Config = map[string]string{"retention.ms": "7200000", "cleanup.policy": "compact"}
				}
			}
		}, EvTopicConfigChanged, "clickstream", []string{"cleanup.policy", "retention.ms"}},
		{"broker config changed", noop, func(t *source.Topology) {
			t.Brokers[2].Config = map[string]string{"log.dirs": "/data2"}
		}, EvBrokerConfigChanged, "3", []string{"log.dirs"}},
		{"broker joined", noop, func(t *source.Topology) {
			t.Brokers = append(t.Brokers, source.Broker{ID: 7, Host: "kafka-d", Port: 9091, Rack: "dc-d", Config: map[string]string{"log.dirs": "/data"}})
			t.Sort()
		}, EvBrokerJoined, "7", nil},
		{"broker left", noop, func(t *source.Topology) {
			t.Brokers = slices.DeleteFunc(t.Brokers, func(b source.Broker) bool { return b.ID == 2 })
			t.LogDirs = slices.DeleteFunc(t.LogDirs, func(d source.LogDir) bool { return d.Broker == 2 })
			t.ReplicaSizes = nil
		}, EvBrokerLeft, "2", nil},
		{"leader changed", noop, func(t *source.Topology) {
			p := part(t, "orders", 0)
			p.Leader, p.LeaderEpoch = 3, 2
		}, EvLeaderChanged, "orders/0", nil},
		{"partition offline", noop, func(t *source.Topology) {
			p := part(t, "orders", 0)
			p.Leader, p.LeaderEpoch = -1, 2
		}, EvPartitionOffline, "orders/0", nil},
		{"partition online", func(t *source.Topology) {
			p := part(t, "orders", 0)
			p.Leader, p.LeaderEpoch = -1, 2
		}, func(t *source.Topology) {
			p := part(t, "orders", 0)
			p.Leader, p.LeaderEpoch = 1, 3
		}, EvPartitionOnline, "orders/0", nil},
		{"isr shrunk", noop, func(t *source.Topology) {
			part(t, "orders", 0).ISR = []int32{1, 3}
		}, EvISRShrunk, "orders/0", nil},
		{"isr expanded", func(t *source.Topology) {
			part(t, "orders", 0).ISR = []int32{1, 3}
		}, func(t *source.Topology) {
			part(t, "orders", 0).ISR = []int32{1, 3, 5}
		}, EvISRExpanded, "orders/0", nil},
		{"reassignment started", noop, func(t *source.Topology) {
			part(t, "orders", 0).Adding = []int32{2}
		}, EvReassignStarted, "orders/0", nil},
		{"reassignment finished", func(t *source.Topology) {
			part(t, "orders", 0).Adding = []int32{2}
		}, func(t *source.Topology) {
			part(t, "orders", 0).Adding = nil
		}, EvReassignFinished, "orders/0", nil},
		{"replicas changed", noop, func(t *source.Topology) {
			part(t, "orders", 0).Replicas = []int32{1, 3, 6}
		}, EvReplicasChanged, "orders/0", nil},
	}
}

// metaEnv is a history with its first capture done (prepared by the case), and the second to come.
func metaEnv(t *testing.T, c metaCase) (e *henv, first, second *source.Topology) {
	t.Helper()
	e = newHEnv(t)
	first = baseTopo(hist0.UnixMilli())
	c.prep(first)
	e.ingest(first, CaptureOK)
	second = next(first, 30*time.Second)
	c.mutate(second)
	return e, first, second
}

// Every kind of event the log of metadata dates is written ts_lo = ts_hi at the date it gives, with
// the content the capture deduced, and the store asks it for the subject and the keys that it
// documents, in the window the capture would have written.
func TestEveryKindTheMetaLogDatesIsWrittenAtItsDate(t *testing.T) {
	for _, c := range metaCases() {
		t.Run(c.name, func(t *testing.T) {
			e, first, second := metaEnv(t, c)
			at := first.At + 12_345
			f := newFakeMeta().set(c.typ, c.subject, at)
			f.cfgKeys = c.keys
			_, evs := e.ingestWith(second, &Exact{Meta: f})
			ev := eventOf(t, evs, c.typ)
			if ev.TsLo != at || ev.TsHi != at || ev.Subject != c.subject {
				t.Fatalf("event %+v, want ts_lo = ts_hi = %d for %s", ev, at, c.subject)
			}
			asked := f.asked(c.typ)
			want := metaCall{c.typ, c.subject, first.At, second.At, c.keys}
			if len(asked) != 1 || asked[0].typ != want.typ || asked[0].subject != want.subject || asked[0].lo != want.lo || asked[0].hi != want.hi || !slices.Equal(asked[0].keys, want.keys) {
				t.Errorf("asked %+v, want one call %+v", asked, want)
			}
			// The journal gives it back as written, and it is the only event the fake dated.
			read, _, err := e.h.Events(e.ctx, first.At, second.At, []string{c.typ}, 10, nil)
			if err != nil || len(read) != 1 || read[0].TsLo != at || read[0].TsHi != at {
				t.Errorf("read back: %+v %v", read, err)
			}
			for _, o := range evs {
				if o.Type != c.typ && o.TsLo == o.TsHi {
					t.Errorf("an event the log did not date is dated: %+v", o)
				}
			}
		})
	}
}

// Without a date from the log (a nil Meta, or one that has none) the events are those of Ingest.
func TestWithoutADateFromTheMetaLogTheEventsKeepTheBoundsOfTheCapture(t *testing.T) {
	for _, c := range metaCases() {
		for _, m := range []struct {
			name string
			ex   *Exact
		}{{"no Exact", nil}, {"nil Meta", &Exact{}}, {"no record", &Exact{Meta: newFakeMeta()}}} {
			t.Run(c.name+"/"+m.name, func(t *testing.T) {
				e, first, second := metaEnv(t, c)
				_, evs := e.ingestWith(second, m.ex)
				ev := eventOf(t, evs, c.typ)
				if ev.TsLo != first.At || ev.TsHi != second.At {
					t.Errorf("event %+v, want ts_lo %d and ts_hi %d", ev, first.At, second.At)
				}
			})
		}
	}
}

// A date out of ]lo, hi], before the last capture written, before the week of the file, or after the
// capture, is not the log's to give: the event keeps the bounds of the capture.
func TestADateOutOfTheBoundsOfTheCaptureIsNotTaken(t *testing.T) {
	leader := metaCases()[6]
	run := func(t *testing.T, at func(first, second int64) int64, wantDated bool) {
		e, first, second := metaEnv(t, leader)
		f := newFakeMeta().set(leader.typ, leader.subject, at(first.At, second.At))
		_, evs := e.ingestWith(second, &Exact{Meta: f})
		ev := eventOf(t, evs, leader.typ)
		if wantDated && (ev.TsLo != ev.TsHi || ev.TsHi != at(first.At, second.At)) {
			t.Errorf("event %+v, want it dated %d", ev, at(first.At, second.At))
		}
		if !wantDated && (ev.TsLo != first.At || ev.TsHi != second.At) {
			t.Errorf("event %+v, want the bounds %d and %d", ev, first.At, second.At)
		}
	}
	for _, c := range []struct {
		name  string
		at    func(first, second int64) int64
		dated bool
	}{
		{"the low bound is open", func(f, s int64) int64 { return f }, false},
		{"before the low bound", func(f, s int64) int64 { return f - 1 }, false},
		{"after the capture", func(f, s int64) int64 { return s + 1 }, false},
		{"zero", func(f, s int64) int64 { return 0 }, false},
		{"just after the low bound", func(f, s int64) int64 { return f + 1 }, true},
		{"the high bound is closed", func(f, s int64) int64 { return s }, true},
	} {
		t.Run(c.name, func(t *testing.T) { run(t, c.at, c.dated) })
	}
}

// The journal and the export follow the date past the last capture written: a failed capture counts,
// though the events compare with the last one that read the cluster.
func TestADateBeforeTheLastCaptureWrittenIsNotTaken(t *testing.T) {
	leader := metaCases()[6]
	for _, c := range []struct {
		name  string
		at    int64 // after the first capture
		dated bool
	}{{"before the failed capture", 5_000, false}, {"after it", 15_000, true}} {
		t.Run(c.name, func(t *testing.T) {
			e, first, _ := metaEnv(t, leader)
			if err := e.h.RecordFailure(e.ctx, first.At+10_000, context.DeadlineExceeded); err != nil {
				t.Fatal(err)
			}
			third := next(first, 30*time.Second)
			leader.mutate(third)
			f := newFakeMeta().set(leader.typ, leader.subject, first.At+c.at)
			_, evs := e.ingestWith(third, &Exact{Meta: f})
			ev := eventOf(t, evs, leader.typ)
			if c.dated && (ev.TsLo != first.At+c.at || ev.TsHi != first.At+c.at) {
				t.Errorf("event %+v, want it dated %d", ev, first.At+c.at)
			}
			if !c.dated && (ev.TsLo != first.At || ev.TsHi != third.At) {
				t.Errorf("event %+v, want the bounds %d and %d", ev, first.At, third.At)
			}
		})
	}
}

// An event is stored in the file of the week of its capture: a date before that week is not taken.
func TestADateBeforeTheWeekOfTheFileIsNotTaken(t *testing.T) {
	e := newHEnv(t)
	sunday := time.Date(2026, 11, 1, 23, 59, 40, 0, time.UTC) // the last seconds of 2026-W44
	monday := time.Date(2026, 11, 2, 0, 0, 20, 0, time.UTC)
	first := baseTopo(sunday.UnixMilli())
	e.ingest(first, CaptureOK)
	second := next(first, monday.Sub(sunday))
	week := WeekOf(second.At).FromMs
	part(second, "orders", 0).Leader = 3
	f := newFakeMeta().set(EvLeaderChanged, "orders/0", week-1_000)
	_, evs := e.ingestWith(second, &Exact{Meta: f})
	if ev := eventOf(t, evs, EvLeaderChanged); ev.TsLo != first.At || ev.TsHi != second.At {
		t.Errorf("event %+v, want the bounds %d and %d", ev, first.At, second.At)
	}
	// In the week, the same gesture is taken.
	third := next(second, 30*time.Second)
	part(third, "orders", 0).Leader = 5
	f = newFakeMeta().set(EvLeaderChanged, "orders/0", second.At+10_000)
	_, evs = e.ingestWith(third, &Exact{Meta: f})
	if ev := eventOf(t, evs, EvLeaderChanged); ev.TsLo != second.At+10_000 || ev.TsHi != second.At+10_000 {
		t.Errorf("event %+v, want it dated %d", ev, second.At+10_000)
	}
}

// A configuration is dated only through the keys that changed: the log is asked for those, and a
// record about another key does not date the change.
func TestAConfigurationIsDatedOnlyByTheKeysThatChanged(t *testing.T) {
	c := metaCases()[2]
	at := hist0.UnixMilli() + 9_000
	for _, k := range []struct {
		name  string
		saw   []string
		dated bool
	}{
		{"one of the keys changed", []string{"retention.ms"}, true},
		{"another key", []string{"segment.bytes"}, false},
		{"no key", nil, false},
	} {
		t.Run(k.name, func(t *testing.T) {
			e, first, second := metaEnv(t, c)
			f := newFakeMeta().set(c.typ, c.subject, at)
			f.cfgKeys = k.saw
			_, evs := e.ingestWith(second, &Exact{Meta: f})
			ev := eventOf(t, evs, c.typ)
			if k.dated && (ev.TsLo != at || ev.TsHi != at) {
				t.Errorf("event %+v, want it dated %d", ev, at)
			}
			if !k.dated && (ev.TsLo != first.At || ev.TsHi != second.At) {
				t.Errorf("event %+v, want the bounds %d and %d", ev, first.At, second.At)
			}
		})
	}
	// The minimum of in-sync replicas alone: no key changed, so nothing to ask.
	none := metaCase{prep: func(*source.Topology) {}, mutate: func(*source.Topology) {}}
	e, first, second := metaEnv(t, none)
	for i := range second.Topics {
		if second.Topics[i].Name == "orders" {
			second.Topics[i].MinISR = 1
		}
	}
	f := newFakeMeta().set(EvTopicConfigChanged, "orders", at)
	f.cfgKeys = []string{"min.insync.replicas"}
	_, evs := e.ingestWith(second, &Exact{Meta: f})
	ev := eventOf(t, evs, EvTopicConfigChanged)
	if ev.TsLo != first.At || ev.TsHi != second.At || len(f.asked(EvTopicConfigChanged)) != 0 {
		t.Errorf("event %+v after %+v, want the bounds and no question", ev, f.calls)
	}
}

// The log is asked about the kinds it dates and no other: a group or the quorum is not its business.
func TestTheMetaLogIsAskedOnlyAboutTheKindsItDates(t *testing.T) {
	e, first, _ := metaEnv(t, metaCases()[0])
	second := next(first, 30*time.Second)
	second.Quorum.LeaderID = 3
	second.Quorum.LeaderEpoch = 4
	second.Groups[0].State = "PreparingRebalance"
	// A fourth partition for orders: partitions_added is written, and the log does not date it.
	for i := range second.Topics {
		if second.Topics[i].Name == "orders" {
			second.Topics[i].Partitions = append(second.Topics[i].Partitions, source.Partition{ID: 3, Leader: 1, LeaderEpoch: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}})
		}
	}
	second.Sort()
	fillSizes(second, 1<<30)
	f := newFakeMeta()
	_, evs := e.ingestWith(second, &Exact{Meta: f})
	for _, want := range []string{EvQuorumLeaderChanged, EvGroupStateChanged, EvPartitionsAdded} {
		eventOf(t, evs, want)
	}
	dated := []string{EvTopicCreated, EvTopicDeleted, EvTopicConfigChanged, EvBrokerConfigChanged, EvBrokerJoined, EvBrokerLeft, EvLeaderChanged,
		EvPartitionOffline, EvPartitionOnline, EvISRShrunk, EvISRExpanded, EvReassignStarted, EvReassignFinished, EvReplicasChanged}
	for _, c := range f.calls {
		if !slices.Contains(dated, c.typ) {
			t.Errorf("the log was asked about %s", c.typ)
		}
	}
}

// A departure is dated by the log before it is by the last fetch of the quorum, which stands when the
// log has no date of its own.
func TestABrokerThatLeftIsDatedByTheMetaLogBeforeItsLastFetch(t *testing.T) {
	left := metaCases()[5]
	for _, c := range []struct {
		name      string
		journal   int64 // from the first capture; 0: none
		fetch     int64
		wantAt    int64 // 0: the bounds of the capture
		wantFetch bool
	}{
		{"both", 7_000, 11_000, 7_000, true},
		{"the log only", 7_000, 0, 7_000, false},
		{"the fetch only", 0, 11_000, 11_000, true},
		{"the log out of the bounds, the fetch stands", -3_000, 11_000, 11_000, true},
		{"neither", 0, 0, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, first, second := metaEnv(t, left)
			f := newFakeMeta()
			if c.journal != 0 {
				f.set(EvBrokerLeft, "2", first.At+c.journal)
			}
			if c.fetch != 0 {
				second.Quorum.LastFetch = map[int32]int64{2: first.At + c.fetch}
			}
			_, evs := e.ingestWith(second, &Exact{Meta: f})
			ev := eventOf(t, evs, EvBrokerLeft)
			switch {
			case c.wantAt == 0 && (ev.TsLo != first.At || ev.TsHi != second.At):
				t.Errorf("event %+v, want the bounds", ev)
			case c.wantAt != 0 && c.journal > 0 && (ev.TsLo != ev.TsHi || ev.TsHi != first.At+c.wantAt):
				t.Errorf("event %+v, want ts_lo = ts_hi = %d", ev, first.At+c.wantAt)
			case c.wantAt != 0 && c.journal <= 0 && (ev.TsLo != first.At || ev.TsHi != first.At+c.wantAt):
				// The date of a fetch is the end of the window only, as before the log.
				t.Errorf("event %+v, want ts_lo %d and ts_hi %d", ev, first.At, first.At+c.wantAt)
			}
			var d map[string]any
			if err := json.Unmarshal(ev.Details, &d); err != nil {
				t.Fatal(err)
			}
			if _, has := d["last_fetch"]; has != c.wantFetch {
				t.Errorf("details %s, last_fetch expected: %v", ev.Details, c.wantFetch)
			}
			if got := len(f.asked(EvBrokerLeft)); got != 1 {
				t.Errorf("the log was asked %d times about the departure, want 1 (%s)", got, fmt.Sprint(f.calls))
			}
		})
	}
}

// A stretch of the log of metadata that was lost is written once, as an event of its own: ts_lo is the
// last instant the reader was up to date, ts_hi the instant it resumed, the offsets lost are in the
// details. The journal gives it back as written.
func TestAGapOfTheMetaLogIsWrittenWithItsBoundsAndItsOffsets(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	from, to := first.At+5_000, first.At+20_000
	_, evs := e.ingestWith(second, &Exact{MetaGaps: []MetaGap{{FromMs: from, ToMs: to, FromOffset: 1204, ToOffset: 1890}}})
	wantEvents(t, evs, EvMetadataLogGap)
	ev := eventOf(t, evs, EvMetadataLogGap)
	if ev.TsLo != from || ev.TsHi != to || ev.Severity != SevInfo || ev.Subject != MetaLogSubject {
		t.Errorf("event %+v, want ]%d, %d], info, subject %s", ev, from, to, MetaLogSubject)
	}
	if string(ev.Details) != `{"from_offset":1204,"to_offset":1890}` {
		t.Errorf("details %s", ev.Details)
	}
	read, _, err := e.h.Events(e.ctx, first.At, second.At, []string{EvMetadataLogGap}, 10, nil)
	if err != nil || len(read) != 1 || read[0].TsLo != from || read[0].TsHi != to || string(read[0].Details) != string(ev.Details) {
		t.Errorf("read back: %+v %v", read, err)
	}
}

// Each gap given is an event; none given, none written, and the events of a capture are those of
// Ingest whatever Exact holds.
func TestNoGapOfTheMetaLogNoEvent(t *testing.T) {
	for _, m := range []struct {
		name string
		ex   *Exact
	}{{"no Exact", nil}, {"empty Exact", &Exact{}}, {"empty list", &Exact{MetaGaps: []MetaGap{}}}} {
		t.Run(m.name, func(t *testing.T) {
			c := metaCases()[6]
			e, first, second := metaEnv(t, c)
			_, evs := e.ingestWith(second, m.ex)
			wantEvents(t, evs, c.typ)
			if ev := eventOf(t, evs, c.typ); ev.TsLo != first.At || ev.TsHi != second.At {
				t.Errorf("event %+v, want the bounds %d and %d", ev, first.At, second.At)
			}
		})
	}
	e, first := exactEnv(t)
	_, evs := e.ingestWith(next(first, 30*time.Second), &Exact{MetaGaps: []MetaGap{{FromMs: first.At + 1, ToMs: first.At + 2, FromOffset: 1, ToOffset: 2}, {FromMs: first.At + 3, ToMs: first.At + 4, FromOffset: 3, ToOffset: 9}}})
	wantEvents(t, evs, EvMetadataLogGap, EvMetadataLogGap)
}

// A gap is never lost for its date: the journal is read past the last write and by the week of the
// file, so a date outside those bounds is brought back into them, as eventAt does for a rebalance.
func TestAGapOutOfTheBoundsOfTheCaptureIsBroughtBackIn(t *testing.T) {
	e, first := exactEnv(t)
	if err := e.h.RecordFailure(e.ctx, first.At+10_000, context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	second := next(first, 30*time.Second)
	week := WeekOf(second.At).FromMs
	gaps := []MetaGap{
		{FromMs: first.At + 2_000, ToMs: first.At + 4_000, FromOffset: 1, ToOffset: 2},   // ends before the last write
		{FromMs: first.At + 12_000, ToMs: second.At + 9_000, FromOffset: 3, ToOffset: 4}, // ends after the capture
		{FromMs: week - 5_000, ToMs: week - 1_000, FromOffset: 5, ToOffset: 6},           // ends before the week
		{FromMs: first.At + 25_000, ToMs: first.At + 20_000, FromOffset: 7, ToOffset: 8}, // starts after it ends
	}
	_, evs := e.ingestWith(second, &Exact{MetaGaps: gaps})
	wantEvents(t, evs, EvMetadataLogGap, EvMetadataLogGap, EvMetadataLogGap, EvMetadataLogGap)
	for i, want := range []struct{ lo, hi int64 }{
		{first.At + 2_000, first.At + 10_000}, // hi: the failed capture, the last write
		{first.At + 12_000, second.At},
		{week - 5_000, first.At + 10_000}, // the file of the week of the capture holds it, hi not before the last write
		{0, first.At + 20_000},
	} {
		if ev := evs[i]; ev.TsHi != want.hi || ev.TsLo != want.lo {
			t.Errorf("gap %d: event %+v, want ]%d, %d]", i, ev, want.lo, want.hi)
		}
	}
}

// --- what only the log of metadata sees: a flap of the ISR, a topic or a leader that came and went ---

// roundTrips builds an Exact holding one entry of each list, whose first date is a and whose second is b.
func roundTrips(a, b int64) map[string]*Exact {
	return map[string]*Exact{
		"flap":   {ISRFlaps: []ISRFlap{{Topic: "orders", Partition: 0, Broker: 3, ISR: []int32{1, 5}, OutMs: a, BackMs: b}}},
		"topic":  {TopicRoundTrips: []TopicRoundTrip{{Name: "scratch", ID: "id-scratch", CreatedMs: a, DeletedMs: b}}},
		"leader": {LeaderRoundTrips: []LeaderRoundTrip{{Topic: "orders", Partition: 0, Before: 1, Via: 2, LeftMs: a, BackMs: b}}},
	}
}

// A replica out of the ISR for 4.1 s between two captures is one isr_shrunk at the date of the exit,
// ts_lo = ts_hi, in the details of a captured one plus the time it stayed out.
func TestAFlapOfTheISRIsOneExactLineWithTheTimeItStayedOut(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	out := first.At + 12_000
	_, evs := e.ingestWith(second, &Exact{ISRFlaps: []ISRFlap{{Topic: "orders", Partition: 0, Broker: 3, ISR: []int32{1, 5}, OutMs: out, BackMs: out + 4_100}}})
	wantEvents(t, evs, EvISRShrunk)
	ev := evs[0]
	if ev.TsLo != out || ev.TsHi != out || ev.Severity != SevWarn || ev.Subject != "orders/0" {
		t.Errorf("event %+v, want exactly %d, warn, orders/0", ev, out)
	}
	if string(ev.Details) != `{"isr":[1,5],"removed":[3],"returned_after_ms":4100}` {
		t.Errorf("details %s", ev.Details)
	}
	read, _, err := e.h.Events(e.ctx, first.At, second.At, []string{EvISRShrunk}, 10, nil)
	if err != nil || len(read) != 1 || read[0].TsLo != out || read[0].TsHi != out || string(read[0].Details) != string(ev.Details) {
		t.Errorf("read back: %+v %v", read, err)
	}
}

// A topic created and deleted between two captures is two exact lines with its name and its id, and
// no partition count: the record does not tell it.
func TestATopicCreatedAndDeletedBetweenTwoCapturesIsTwoExactLines(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	created, deleted := first.At+5_000, first.At+19_000
	_, evs := e.ingestWith(second, &Exact{TopicRoundTrips: []TopicRoundTrip{{Name: "scratch", ID: "id-scratch", CreatedMs: created, DeletedMs: deleted}}})
	wantEvents(t, evs, EvTopicCreated, EvTopicDeleted)
	c, d := eventOf(t, evs, EvTopicCreated), eventOf(t, evs, EvTopicDeleted)
	if c.TsLo != created || c.TsHi != created || c.Severity != SevInfo || c.Subject != "scratch" || string(c.Details) != `{"id":"id-scratch"}` {
		t.Errorf("creation %+v (%s)", c, c.Details)
	}
	if d.TsLo != deleted || d.TsHi != deleted || d.Severity != SevWarn || d.Subject != "scratch" || string(d.Details) != `{"id":"id-scratch"}` {
		t.Errorf("deletion %+v (%s)", d, d.Details)
	}
	read, _, err := e.h.Events(e.ctx, first.At, second.At, []string{EvTopicCreated, EvTopicDeleted}, 10, nil)
	if err != nil || len(read) != 2 {
		t.Errorf("read back: %+v %v", read, err)
	}
}

// A leader that left and came back is two exact changes of leader, in the details of a captured
// one (without the epoch, which the records do not tell).
func TestALeaderThatLeftAndCameBackIsTwoExactChangesOfLeader(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	left, back := first.At+8_000, first.At+9_500
	_, evs := e.ingestWith(second, &Exact{LeaderRoundTrips: []LeaderRoundTrip{{Topic: "orders", Partition: 1, Before: 1, Via: 2, LeftMs: left, BackMs: back}}})
	wantEvents(t, evs, EvLeaderChanged, EvLeaderChanged)
	for i, want := range []struct {
		at      int64
		details string
	}{{left, `{"from":1,"to":2}`}, {back, `{"from":2,"to":1}`}} {
		ev := evs[i]
		if ev.TsLo != want.at || ev.TsHi != want.at || ev.Severity != SevInfo || ev.Subject != "orders/1" || string(ev.Details) != want.details {
			t.Errorf("change %d: %+v (%s), want %d %s", i, ev, ev.Details, want.at, want.details)
		}
	}
}

// Dates outside ]last capture written, this capture] are not written at all (not brought back into
// the bounds, which would give the line a date it did not have, or write it twice), and a round trip
// whose second date is not in the window is not written by halves.
func TestADateOfARoundTripOutOfTheWindowIsNotWritten(t *testing.T) {
	for _, c := range []struct {
		name    string
		a, b    func(first, second int64) int64
		written bool
	}{
		{"just after the low bound", func(f, s int64) int64 { return f + 1 }, func(f, s int64) int64 { return f + 2 }, true},
		{"the high bound is closed", func(f, s int64) int64 { return s - 5 }, func(f, s int64) int64 { return s }, true},
		{"both dates the same", func(f, s int64) int64 { return f + 7 }, func(f, s int64) int64 { return f + 7 }, true},
		{"the low bound is open", func(f, s int64) int64 { return f }, func(f, s int64) int64 { return f + 5 }, false},
		{"before the low bound", func(f, s int64) int64 { return f - 1_000 }, func(f, s int64) int64 { return f + 5 }, false},
		{"the end after the capture", func(f, s int64) int64 { return f + 5 }, func(f, s int64) int64 { return s + 1 }, false},
		{"the end before the start", func(f, s int64) int64 { return f + 9 }, func(f, s int64) int64 { return f + 8 }, false},
		{"zero", func(f, s int64) int64 { return 0 }, func(f, s int64) int64 { return 0 }, false},
	} {
		for kind := range roundTrips(0, 0) {
			t.Run(c.name+"/"+kind, func(t *testing.T) {
				e, first := exactEnv(t)
				second := next(first, 30*time.Second)
				_, evs := e.ingestWith(second, roundTrips(c.a(first.At, second.At), c.b(first.At, second.At))[kind])
				switch n := len(evs); {
				case c.written && n == 0, !c.written && n != 0:
					t.Errorf("written %v, want %v: %v", n != 0, c.written, eventTypes(evs))
				}
				for _, ev := range evs {
					if ev.TsLo != ev.TsHi {
						t.Errorf("event %+v is not exact", ev)
					}
				}
			})
		}
	}
}

// A failed capture counts as the last write: a date before it is not written, one after it is.
func TestADateOfARoundTripBeforeTheLastCaptureWrittenIsNotWritten(t *testing.T) {
	for _, c := range []struct {
		name    string
		a       int64 // after the first capture
		written bool
	}{{"before the failed capture", 5_000, false}, {"after it", 15_000, true}} {
		for kind := range roundTrips(0, 0) {
			t.Run(c.name+"/"+kind, func(t *testing.T) {
				e, first := exactEnv(t)
				if err := e.h.RecordFailure(e.ctx, first.At+10_000, context.DeadlineExceeded); err != nil {
					t.Fatal(err)
				}
				third := next(first, 30*time.Second)
				_, evs := e.ingestWith(third, roundTrips(first.At+c.a, first.At+c.a+500)[kind])
				if (len(evs) != 0) != c.written {
					t.Errorf("written %v, want %v: %v", len(evs) != 0, c.written, eventTypes(evs))
				}
			})
		}
	}
}

// An event is stored in the file of the week of its capture: a date before that week is not written.
func TestADateOfARoundTripBeforeTheWeekOfTheFileIsNotWritten(t *testing.T) {
	for kind := range roundTrips(0, 0) {
		t.Run(kind, func(t *testing.T) {
			e := newHEnv(t)
			sunday := time.Date(2026, 11, 1, 23, 59, 40, 0, time.UTC) // the last seconds of 2026-W44
			monday := time.Date(2026, 11, 2, 0, 0, 20, 0, time.UTC)
			first := baseTopo(sunday.UnixMilli())
			e.ingest(first, CaptureOK)
			second := next(first, monday.Sub(sunday))
			week := WeekOf(second.At).FromMs
			_, evs := e.ingestWith(second, roundTrips(week-1_000, week+2_000)[kind])
			wantEvents(t, evs)
			// In the week, the same gesture is written.
			third := next(second, 30*time.Second)
			_, evs = e.ingestWith(third, roundTrips(week+25_000, week+27_000)[kind])
			if len(evs) == 0 {
				t.Errorf("nothing written in the week")
			}
		})
	}
}

// No list, an empty one, or no Exact: the events of a capture are those of Ingest, and the same
// capture with one entry adds only its lines.
func TestNoRoundTripNothingNew(t *testing.T) {
	for _, m := range []struct {
		name string
		ex   *Exact
	}{
		{"no Exact", nil}, {"empty Exact", &Exact{}},
		{"empty lists", &Exact{ISRFlaps: []ISRFlap{}, TopicRoundTrips: []TopicRoundTrip{}, LeaderRoundTrips: []LeaderRoundTrip{}}},
	} {
		t.Run(m.name, func(t *testing.T) {
			c := metaCases()[6]
			e, first, second := metaEnv(t, c)
			_, evs := e.ingestWith(second, m.ex)
			wantEvents(t, evs, c.typ)
			if ev := eventOf(t, evs, c.typ); ev.TsLo != first.At || ev.TsHi != second.At {
				t.Errorf("event %+v, want the bounds %d and %d", ev, first.At, second.At)
			}
		})
	}
	// Along with what the capture deduces, the lists add only their own lines.
	c := metaCases()[6]
	e, first, second := metaEnv(t, c)
	_, evs := e.ingestWith(second, roundTrips(first.At+1_000, first.At+2_000)["flap"])
	wantEvents(t, evs, c.typ, EvISRShrunk)
}
