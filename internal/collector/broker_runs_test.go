package collector

import (
	"os"
	"slices"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
	"koncierge/internal/metalog/metalogtest"
	"koncierge/internal/source"
)

func factsOfChanges(t *testing.T, changes []metalog.Change) map[int32][]string {
	t.Helper()
	b := newMetaBuffer()
	b.add(changes, 0)
	recs, lost := b.take(1<<40, 1<<40)
	if lost {
		t.Fatal("lost")
	}
	out := map[int32][]string{}
	for _, r := range runsOf(recs.runs) {
		out[r.Broker] = append(out[r.Broker], r.Kind)
	}
	return out
}

// Kafka 4.4 fences a stopped broker twice in one epoch, the second time when the session expires: one departure,
// dated at the first, whether the two records are in the window or the second comes alone.
func TestTheCorpusOfAStopThenAStartIsOneDeparture(t *testing.T) {
	var all []metalog.Change
	for _, f := range []string{"broker_stop", "broker_start"} {
		raw, err := os.ReadFile("../metalog/testdata/4.4.0/" + f + ".batches")
		if err != nil {
			t.Fatal(err)
		}
		var counts metalog.Counts
		if _, err := metalog.Decode(raw, &counts, func(c metalog.Change) { all = append(all, c) }); err != nil {
			t.Fatal(err)
		}
	}
	var first int64
	for _, c := range all {
		if c.Type == metalog.TypeBrokerRegistrationChange && c.Fenced == 1 && c.BrokerID == 4 {
			first = c.TimeMs
			break
		}
	}
	b := newMetaBuffer()
	b.add(all, 0)
	recs, _ := b.take(1<<40, 1<<40)
	f, ok := brokerFacts(runsOf(recs.runs))[4]
	if !ok || first == 0 {
		t.Fatalf("no facts for the broker 4 (first fencing %d)", first)
	}
	fenced := 0
	for _, r := range f.Runs {
		if r.Kind == source.BrokerRunFenced {
			fenced++
		}
	}
	if fenced != 1 || f.FencedEpoch != 22 || f.FencedAt != first {
		t.Errorf("%d fencings, FencedAt %d epoch %d, want one, at %d, epoch 22 (runs %+v)", fenced, f.FencedAt, f.FencedEpoch, first, f.Runs)
	}
}

// The runs of a broker are never folded: a controlled shutdown asked (a registration change that fences nothing)
// and every registration enter, the second fencing of an epoch is left out of the facts, not of the list.
func TestTheRunsOfABrokerAreKeptInOrderAndNothingIsFoldedIntoAnother(t *testing.T) {
	inc1, inc2 := [16]byte{1}, [16]byte{2}
	d1, d2 := [16]byte{7}, [16]byte{8}
	reg := func(at int64, inc [16]byte, epoch int64, dirs ...[16]byte) metalog.Change {
		return metalog.Change{Type: metalog.TypeRegisterBroker, BrokerID: 4, TimeMs: at, Incarnation: inc, BrokerEpoch: epoch, LogDirs: dirs, RunKnown: true}
	}
	chg := func(at int64, epoch int64, fenced, shutdown int8) metalog.Change {
		return metalog.Change{Type: metalog.TypeBrokerRegistrationChange, BrokerID: 4, TimeMs: at, BrokerEpoch: epoch, Fenced: fenced, Shutdown: shutdown}
	}
	changes := []metalog.Change{
		reg(100, inc1, 10, d1, d2),
		chg(150, 10, -1, 0), // unfenced: a fact of the run (it takes back an isolement)
		chg(200, 10, 0, 1),  // controlled shutdown asked, nothing fenced
		chg(300, 10, 1, 0),
		chg(9000, 10, 1, 0), // the second fencing of the epoch
		reg(9500, inc2, 30, d1),
	}
	b := newMetaBuffer()
	b.add(changes, 0)
	recs, _ := b.take(1<<40, 1<<40)
	if n := len(recs.runs[4].recs); n != 6 {
		t.Errorf("%d records kept, want the 6 that tell a run", n)
	}
	f := brokerFacts(runsOf(recs.runs))[4]
	var kinds []string
	for _, r := range f.Runs {
		kinds = append(kinds, r.Kind)
	}
	if want := []string{"registered", "unfenced", "shutdown", "fenced", "registered"}; !slices.Equal(kinds, want) {
		t.Errorf("runs %v, want %v", kinds, want)
	}
	if f.ShutdownAt != 200 || f.FencedAt != 300 || f.FencedEpoch != 10 {
		t.Errorf("shutdown %d, fenced %d epoch %d, want 200, 300, 10", f.ShutdownAt, f.FencedAt, f.FencedEpoch)
	}
	want := []string{kafkaclient.TopicIDString(d1), kafkaclient.TopicIDString(d2)}
	if r := f.Runs[0]; r.Incarnation != kafkaclient.TopicIDString(inc1) || !slices.Equal(r.Dirs, want) || r.Epoch != 10 {
		t.Errorf("first registration %+v", r)
	}
	if r := f.Runs[4]; r.Incarnation != kafkaclient.TopicIDString(inc2) || len(r.Dirs) != 1 || r.Epoch != 30 {
		t.Errorf("second registration %+v", r)
	}
	// A registration whose end could not be read is still a registration of the broker, with no run.
	got := factsOfChanges(t, []metalog.Change{{Type: metalog.TypeRegisterBroker, BrokerID: 5, TimeMs: 1}})
	if !slices.Equal(got[5], []string{"registered"}) {
		t.Errorf("unreadable registration: %v", got)
	}
	// The list is bounded.
	many := make([]metalog.Change, 0, 40)
	for i := int64(0); i < 40; i++ {
		many = append(many, reg(i, inc1, i))
	}
	b = newMetaBuffer()
	b.add(many, 0)
	if n := len(b.runs[4].recs); n != metaKeepRuns || !b.runs[4].cut {
		t.Errorf("%d records kept (cut %v), want %d and cut", n, b.runs[4].cut, metaKeepRuns)
	}
}

// A restart between two captures: the departure is in the facts of the capture that follows it, the return in the
// next one; a window the log did not cover gives the facts that were read, and says it was not covered.
func TestTheFactsOfARunComeWithTheCaptureThatTakesThemAndSayWhetherTheLogCoveredIt(t *testing.T) {
	fence := func(epoch int64) []byte { return metalogtest.BrokerRegistrationChangeRun(4, epoch, 1, 0) }
	t.Run("a restart between two captures", func(t *testing.T) {
		w := newMetaWorld(t, metaDelays, false)
		w.ready()
		w.capture()
		w.record(w.clk.Now().Add(-30*time.Second), fence(10))
		out, done := w.coll.metaFor(w.peek())
		done()
		if f, ok := out.brokers[4]; !ok || f.FencedEpoch != 10 || !out.brokersCovered {
			t.Fatalf("first capture: %+v covered %v, want the fencing of the epoch 10, covered", out.brokers, out.brokersCovered)
		}
		w.record(w.clk.Now().Add(-10*time.Second), metalogtest.RegisterBrokerRun(4, 4, [16]byte{9}, 30, [][16]byte{{5}}))
		out, done = w.coll.metaFor(w.peek())
		done()
		f := out.brokers[4]
		if len(f.Runs) != 1 || f.Runs[0].Kind != source.BrokerRunRegistered || f.Runs[0].Epoch != 30 || f.FencedAt != 0 {
			t.Errorf("second capture: %+v, want the registration alone, the departure told once", f)
		}
		if out, _ = w.coll.metaFor(w.peek()); out.brokers != nil {
			t.Errorf("third capture: %+v, want nothing", out.brokers)
		}
	})
	t.Run("a reader that was not live at the capture before", func(t *testing.T) {
		w := newMetaWorld(t, metaDelays, true)
		w.capture()
		w.ctl.Mute(false)
		w.ready()
		w.record(w.clk.Now().Add(-30*time.Second), fence(10))
		out, _ := w.coll.metaFor(w.peek())
		if _, ok := out.brokers[4]; !ok || out.brokersCovered {
			t.Errorf("%+v covered %v, want the fencing that was read, not covered", out.brokers, out.brokersCovered)
		}
	})
}

// runner is a source that tells the runs of its brokers itself, as the simulator will: no log of metadata is read.
type runner struct {
	source.Source
	runs  []source.BrokerRun
	asked [][2]int64
}

func (r *runner) BrokerRuns(since, until int64) []source.BrokerRun {
	r.asked = append(r.asked, [2]int64{since, until})
	var out []source.BrokerRun
	for _, x := range r.runs {
		if x.At > since && x.At <= until {
			out = append(out, x)
		}
	}
	return out
}

// A source that tells its runs is asked for the window of the capture (from the capture before, the first one
// has none), the facts are told as covered, and the history writes the restart once, at its date.
func TestASourceThatTellsItsRunsGivesThemToTheHistory(t *testing.T) {
	r := newRig(t)
	run := &runner{Source: r.sim}
	r.coll = New(r.cfg, run, r.hist, Options{Clock: r.clk})
	t0 := r.clk.Now().UnixMilli()
	run.runs = []source.BrokerRun{
		{Broker: 1, At: t0 - 5000, Epoch: 3, Kind: source.BrokerRunRegistered, Incarnation: "inc-A", Dirs: []string{"d1"}},
		{Broker: 1, At: t0 + 40_000, Epoch: 3, Kind: source.BrokerRunFenced},
		{Broker: 1, At: t0 + 41_000, Epoch: 3, Kind: source.BrokerRunFenced}, // the second of the epoch
		{Broker: 1, At: t0 + 50_000, Epoch: 7, Kind: source.BrokerRunRegistered, Incarnation: "inc-B", Dirs: []string{"d1"}},
	}
	first := r.capture() // the first capture has no window: it asks for nothing past its own date
	r.capture()          // t0+30 s: nothing
	r.capture()          // t0+60 s: the departure and the return
	if len(run.asked) != 3 || run.asked[0][0] != first || run.asked[1] != [2]int64{first, first + 30_000} || run.asked[2] != [2]int64{first + 30_000, first + 60_000} {
		t.Fatalf("windows asked: %v", run.asked)
	}
	evs := r.journal("broker_restarted")
	if len(evs) != 1 || evs[0].Subject != "1" || evs[0].TsHi != t0+50_000 {
		t.Fatalf("restarts: %+v", evs)
	}
}

// The facts keep the order of the log, not the order of their dates.
func TestTheFactsKeepTheOrderOfTheLogWhateverTheirDates(t *testing.T) {
	got := brokerFacts([]source.BrokerRun{
		{Broker: 4, At: 500, Epoch: 10, Kind: source.BrokerRunFenced},
		{Broker: 4, At: 400, Epoch: 30, Kind: source.BrokerRunRegistered},
	})[4]
	if len(got.Runs) != 2 || got.Runs[0].Kind != source.BrokerRunFenced {
		t.Errorf("runs %+v, want the isolement first, as the log has it", got.Runs)
	}
}
