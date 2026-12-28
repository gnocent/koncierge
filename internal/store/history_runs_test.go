package store

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

func reg(at, epoch int64, inc string, dirs ...string) source.BrokerRun {
	return source.BrokerRun{Broker: 2, At: at, Epoch: epoch, Kind: source.BrokerRunRegistered, Incarnation: inc, Dirs: dirs}
}
func fence(at, epoch int64) source.BrokerRun {
	return source.BrokerRun{Broker: 2, At: at, Epoch: epoch, Kind: source.BrokerRunFenced}
}
func asked(at, epoch int64) source.BrokerRun {
	return source.BrokerRun{Broker: 2, At: at, Epoch: epoch, Kind: source.BrokerRunShutdown}
}

// facts is the Exact of a capture that read these facts of the broker 2, in a window the log covered.
func facts(runs ...source.BrokerRun) *Exact {
	f := BrokerFacts{Runs: runs}
	for _, r := range runs {
		switch {
		case r.Kind == source.BrokerRunFenced && f.FencedAt == 0:
			f.FencedAt, f.FencedEpoch = r.At, r.Epoch
		case r.Kind == source.BrokerRunShutdown && f.ShutdownAt == 0:
			f.ShutdownAt = r.At
		}
	}
	return &Exact{Brokers: map[int32]BrokerFacts{2: f}, BrokersCovered: true}
}

func withoutBroker2(t *source.Topology) {
	t.Brokers = slices.DeleteFunc(t.Brokers, func(b source.Broker) bool { return b.ID == 2 })
	t.LogDirs = slices.DeleteFunc(t.LogDirs, func(d source.LogDir) bool { return d.Broker == 2 })
	t.ReplicaSizes = nil
}

func detailsOf(t *testing.T, ev Event) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(ev.Details, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// runsEnv notes the first incarnation of the broker 2 at the first capture.
func runsEnv(t *testing.T) (*henv, *source.Topology) {
	e, first := exactEnv(t)
	e.ingestWith(next(first, time.Second), facts(reg(first.At, 5, "inc-A", "d1")))
	return e, first
}

// The verdict of a departure is the store's, from the facts, the quorum and the broker still absent or not: never
// clean nor abrupt without a proof (a shutdown asked, or a gap of fetch), otherwise unknown.
func TestHowABrokerLeftIsDecidedByTheStoreAndNeverWithoutProof(t *testing.T) {
	for _, c := range []struct {
		name         string
		runs         func(at int64) []source.BrokerRun
		fetch        func(fence int64) int64 // 0: none
		covered      bool
		absent       bool
		how, by      string
		quorumAbsent bool
	}{
		{"shutdown asked, left at once", func(at int64) []source.BrokerRun { return []source.BrokerRun{asked(at, 5), fence(at+2000, 5)} },
			func(f int64) int64 { return f - 100 }, true, true, HowClean, ByShutdown, false},
		{"shutdown asked, fetch unknown", func(at int64) []source.BrokerRun { return []source.BrokerRun{asked(at, 5), fence(at+2000, 5)} },
			func(f int64) int64 { return 0 }, true, true, HowClean, ByShutdown, false},
		{"shutdown asked, then 8 s without a fetch: no verdict of an interrupted stop", func(at int64) []source.BrokerRun { return []source.BrokerRun{asked(at, 5), fence(at+9000, 5)} },
			func(f int64) int64 { return f - 8000 }, true, true, HowUnknown, "", false},
		{"no shutdown, the fetch follows the isolement closely: clean, deduced", func(at int64) []source.BrokerRun { return []source.BrokerRun{fence(at+2000, 5)} },
			func(f int64) int64 { return f + 500 }, true, true, HowClean, ByFetch, false},
		{"no shutdown, 8 s since the fetch: abrupt, deduced", func(at int64) []source.BrokerRun { return []source.BrokerRun{fence(at+9000, 5)} },
			func(f int64) int64 { return f - 8000 }, true, true, HowAbrupt, ByFetch, false},
		{"no shutdown, 3 s since the fetch: between the two", func(at int64) []source.BrokerRun { return []source.BrokerRun{fence(at+9000, 5)} },
			func(f int64) int64 { return f - 3000 }, true, true, HowUnknown, "", false},
		{"no shutdown, no fetch", func(at int64) []source.BrokerRun { return []source.BrokerRun{fence(at+9000, 5)} },
			func(f int64) int64 { return 0 }, true, true, HowUnknown, "", false},
		{"no shutdown, the controllers are not declared", func(at int64) []source.BrokerRun { return []source.BrokerRun{fence(at+9000, 5)} },
			func(f int64) int64 { return f - 8000 }, true, true, HowUnknown, "", true},
		{"no shutdown, the window was not covered", func(at int64) []source.BrokerRun { return []source.BrokerRun{fence(at+9000, 5)} },
			func(f int64) int64 { return f - 8000 }, false, true, HowUnknown, "", false},
		{"the fetch is later than the isolement: the one of the next incarnation", func(at int64) []source.BrokerRun { return []source.BrokerRun{fence(at+9000, 5)} },
			func(f int64) int64 { return f + 6000 }, true, true, HowUnknown, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, first := runsEnv(t)
			second := next(first, 30*time.Second)
			withoutBroker2(second)
			ex := facts(c.runs(first.At + 1000)...)
			ex.BrokersCovered = c.covered
			second.Quorum.LastFetch = map[int32]int64{2: c.fetch(ex.Brokers[2].FencedAt)}
			if c.quorumAbsent {
				second.Quorum = nil
			}
			_, evs := e.ingestWith(second, ex)
			if c.how == HowClean && c.by == ByFetch { // a clean verdict deduced from the fetch waits for a second look, in place
				wantEvents(t, evs, EvBrokerLeft)
				third := next(second, 30*time.Second)
				withoutBroker2(third)
				third.Quorum.LastFetch = second.Quorum.LastFetch
				_, evs = e.ingestWith(third, nil)
				wantEvents(t, evs)
				evs = e.storedLefts()
			}
			ev := eventOf(t, evs, EvBrokerLeft)
			d := detailsOf(t, ev)
			by, _ := d["how_by"].(string)
			if d["how"] != c.how || by != c.by {
				t.Errorf("how %v by %q, want %s by %q (%s)", d["how"], by, c.how, c.by, ev.Details)
			}
		})
	}
}

// A broker that is still listed, or that the log registers again, has no usable last fetch: it may be the one of the
// new incarnation.
func TestTheFetchOfABrokerThatCameBackTellsNothingOfItsDeparture(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second) // broker 2 is still listed
	fenceAt := first.At + 10_000
	second.Quorum.LastFetch = map[int32]int64{2: fenceAt - 8000}
	_, evs := e.ingestWith(second, facts(fence(fenceAt, 5), reg(fenceAt+3000, 9, "inc-B", "d1")))
	ev := eventOf(t, evs, EvBrokerRestarted)
	d := detailsOf(t, ev)
	if d["how"] != HowUnknown || d["down_ms"] != 3000.0 || ev.TsHi != fenceAt+3000 || ev.Severity != SevInfo {
		t.Errorf("restart %+v, want unknown, away 3000 ms, dated at the return", d)
	}
	if _, has := d["how_by"]; has {
		t.Errorf("a verdict without a proof: %s", ev.Details)
	}
	wantEvents(t, evs, EvBrokerRestarted)
}

// A departure that the log tells and the broker's return in the same window: the restart carries how it left.
func TestARestartCarriesHowTheBrokerLeft(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	withoutBroker2(second)
	fenceAt := first.At + 10_000
	second.Quorum.LastFetch = map[int32]int64{2: fenceAt + 300}
	_, evs := e.ingestWith(second, facts(asked(fenceAt-2000, 5), fence(fenceAt, 5)))
	wantEvents(t, evs, EvBrokerLeft)
	third := next(second, 30*time.Second)
	_, evs = e.ingestWith(third, facts(reg(fenceAt+25_000, 9, "inc-B", "d1")))
	ev := eventOf(t, evs, EvBrokerRestarted)
	d := detailsOf(t, ev)
	if d["how"] != HowClean || d["how_by"] != ByShutdown || d["down_ms"] != 25_000.0 || ev.TsHi != fenceAt+25_000 {
		t.Errorf("restart %s at %d", ev.Details, ev.TsHi)
	}
}

// Kafka 4.4 isolates a stopped broker twice in the same epoch: the second one, in a later capture, says nothing, and
// a registration of the same incarnation is no restart.
func TestASecondIsolementOfTheSameEpochAndAnIncarnationKnownTellNothing(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	withoutBroker2(second)
	second.Quorum.LastFetch = map[int32]int64{2: first.At + 10_100}
	_, evs := e.ingestWith(second, facts(fence(first.At+10_000, 5)))
	wantEvents(t, evs, EvBrokerLeft)
	second, evs = e.confirm(second)
	wantEvents(t, evs)
	third := next(second, 30*time.Second)
	withoutBroker2(third)
	_, evs = e.ingestWith(third, facts(fence(first.At+40_000, 5)))
	wantEvents(t, evs)
	// The same incarnation registers again (a new version of the metadata): not a restart.
	fourth := next(third, 30*time.Second)
	_, evs = e.ingestWith(fourth, facts(reg(first.At+70_000, 6, "inc-A", "d1")))
	wantEvents(t, evs)
}

// confirm is the capture after one that saw broker 2 gone: still gone, the same last fetch (the verdict deduced
// from the fetch waits for it).
func (e *henv) confirm(prev *source.Topology) (*source.Topology, []Event) {
	c := next(prev, 30*time.Second)
	withoutBroker2(c)
	c.Quorum.LastFetch = prev.Quorum.LastFetch
	_, evs := e.ingestWith(c, nil)
	return c, evs
}

// The first registration seen of a broker only notes its incarnation, unless the departure is known too.
func TestTheFirstRegistrationOfABrokerIsNoRestart(t *testing.T) {
	e, first := exactEnv(t)
	_, evs := e.ingestWith(next(first, 30*time.Second), facts(reg(first.At+1000, 5, "inc-A", "d1")))
	wantEvents(t, evs)
	// Departure and return in the window of the first contact: a restart, how it left unknown.
	e2, f2 := exactEnv(t)
	_, evs = e2.ingestWith(next(f2, 30*time.Second), facts(fence(f2.At+1000, 4), reg(f2.At+9000, 5, "inc-A", "d1")))
	ev := eventOf(t, evs, EvBrokerRestarted)
	if d := detailsOf(t, ev); d["how"] != HowUnknown || d["down_ms"] != 8000.0 {
		t.Errorf("restart %s", ev.Details)
	}
}

// What changes in the directories is told between two incarnations, as sets, and an empty list is not known.
func TestTheLogDirectoriesAreComparedBetweenTwoIncarnations(t *testing.T) {
	for _, c := range []struct {
		name         string
		before, now  []string
		told         bool
		added, taken []string
	}{
		{"one less", []string{"d1", "d2"}, []string{"d1"}, true, []string{}, []string{"d2"}},
		{"a new one, the order is not the configuration's", []string{"d1", "d2"}, []string{"d3", "d2", "d1"}, true, []string{"d3"}, []string{}},
		{"the same, in another order", []string{"d1", "d2"}, []string{"d2", "d1"}, false, nil, nil},
		{"the list of the return is empty: unknown", []string{"d1", "d2"}, nil, false, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, first := exactEnv(t)
			e.ingestWith(next(first, time.Second), facts(reg(first.At, 5, "inc-A", c.before...)))
			_, evs := e.ingestWith(next(first, 30*time.Second), facts(reg(first.At+20_000, 9, "inc-B", c.now...)))
			if !c.told {
				wantEvents(t, evs, EvBrokerRestarted)
				return
			}
			wantEvents(t, evs, EvBrokerRestarted, EvBrokerLogDirsChanged)
			ev := eventOf(t, evs, EvBrokerLogDirsChanged)
			d := detailsOf(t, ev)
			if ev.Severity != SevWarn || d["before"] != float64(len(c.before)) || d["now"] != float64(len(c.now)) ||
				!slices.Equal(anyStrings(d["added"]), c.added) || !slices.Equal(anyStrings(d["removed"]), c.taken) {
				t.Errorf("%s", ev.Details)
			}
		})
	}
}

// A return outside the window of the capture is written at the bounds of the capture, never lost.
func TestAReturnOutsideTheWindowIsWrittenAtTheBounds(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	_, evs := e.ingestWith(second, facts(reg(first.At-100_000, 9, "inc-B", "d1")))
	ev := eventOf(t, evs, EvBrokerRestarted)
	if ev.TsHi != second.At || ev.TsLo != first.At+1000 {
		t.Errorf("bounds %d..%d, want %d..%d", ev.TsLo, ev.TsHi, first.At+1000, second.At)
	}
}

// A restart of Koncierge: the log is read again from the position kept, the facts come again, and the history,
// which kept the incarnation and the epoch isolated, tells nothing twice.
func TestAfterAStopOfKonciergeTheSameFactsAreNotToldTwice(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	withoutBroker2(second)
	second.Quorum.LastFetch = map[int32]int64{2: first.At + 10_100}
	run := []source.BrokerRun{fence(first.At+10_000, 5)}
	_, evs := e.ingestWith(second, facts(run...))
	wantEvents(t, evs, EvBrokerLeft)
	second, evs = e.confirm(second)
	wantEvents(t, evs)
	third := next(second, 30*time.Second)
	_, evs = e.ingestWith(third, facts(reg(first.At+50_000, 9, "inc-B", "d1")))
	wantEvents(t, evs, EvBrokerRestarted)
	e.reopen()
	fourth := next(third, 30*time.Second)
	_, evs = e.ingestWith(fourth, facts(fence(first.At+10_000, 5), reg(first.At+50_000, 9, "inc-B", "d1")))
	wantEvents(t, evs)
	if n := e.count(fourth.At, `SELECT count(*) FROM event WHERE type = ?`, EvBrokerRestarted); n != 1 {
		t.Errorf("%d restarts written, want 1", n)
	}
}

// A failed capture keeps the runs, and opens a new week with them: the restart after it is told once, and the
// departure told before is not told again.
func TestAWeekOpenedByAFailedCaptureKeepsTheRuns(t *testing.T) {
	e, first := runsEnv(t)
	week2 := WeekOf(first.At).ToMs + 1000
	if week2 <= first.At {
		t.Fatal("the week does not end after the capture")
	}
	if err := e.h.RecordFailure(e.ctx, week2, errors.New("down")); err != nil {
		t.Fatal(err)
	}
	if e.count(week2, `SELECT count(*) FROM meta WHERE key = 'broker_runs'`) != 1 {
		t.Fatal("the new week does not hold the runs")
	}
	e.reopen()
	after := next(first, 0)
	after.At = week2 + 30_000
	_, evs := e.ingestWith(after, facts(reg(week2+20_000, 9, "inc-B", "d1")))
	ev := eventOf(t, evs, EvBrokerRestarted)
	if d := detailsOf(t, ev); d["how"] != HowUnknown {
		t.Errorf("%s", ev.Details)
	}
	_, evs = e.ingestWith(next(after, 30*time.Second), facts(reg(week2+20_000, 9, "inc-B", "d1")))
	wantEvents(t, evs)
}

// A broker that left and is registered again in the window, though the capture no longer lists it: the last fetch
// may be the one of the new incarnation, no verdict by it.
func TestAbsentButRegisteredAgainTheFetchIsNotAProof(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	withoutBroker2(second)
	fenceAt := first.At + 10_000
	second.Quorum.LastFetch = map[int32]int64{2: fenceAt - 8000}
	_, evs := e.ingestWith(second, facts(fence(fenceAt, 5), reg(fenceAt+4000, 9, "inc-B", "d1")))
	if d := detailsOf(t, eventOf(t, evs, EvBrokerRestarted)); d["how"] != HowUnknown {
		t.Errorf("restart %v", d)
	}
}

// An isolement read in the same capture as a Metadata that still lists the broker is an ordinary delay of metadata,
// not a proof of anything: the verdict waits for the capture that no longer lists it, and reads the last fetch then.
func TestAnIsolementReadWhileMetadataStillListsTheBrokerIsDecidedWhenItIsGone(t *testing.T) {
	for _, c := range []struct {
		name  string
		ask   bool
		fetch int64 // gap to the isolement, negative: before it
		how   string
		by    string
	}{
		{"abrupt", false, -8000, HowAbrupt, ByFetch},
		{"clean by the fetch", false, 300, HowClean, ByFetch},
		{"shutdown asked, 8 s without a fetch: unknown", true, -8000, HowUnknown, ""},
		{"clean by the shutdown, close", true, -100, HowClean, ByShutdown},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, first := runsEnv(t)
			fenceAt := first.At + 10_000
			second := next(first, 15*time.Second) // broker 2 still listed
			second.Quorum.LastFetch = map[int32]int64{2: fenceAt + c.fetch}
			runs := []source.BrokerRun{fence(fenceAt, 5)}
			if c.ask {
				runs = []source.BrokerRun{asked(fenceAt-2000, 5), fence(fenceAt, 5)}
			}
			_, evs := e.ingestWith(second, facts(runs...))
			wantEvents(t, evs) // nothing yet
			third := next(second, 15*time.Second)
			withoutBroker2(third)
			third.Quorum.LastFetch = second.Quorum.LastFetch
			_, evs = e.ingestWith(third, nil)
			d := detailsOf(t, eventOf(t, evs, EvBrokerLeft))
			by, _ := d["how_by"].(string)
			if d["how"] != c.how || by != c.by {
				t.Errorf("how %v by %q, want %s by %q", d["how"], by, c.how, c.by)
			}
		})
	}
}

// A fact of an epoch earlier than the one the history holds (the log read again, a late fact) is ignored: the
// broker that came back does not leave again.
func TestAFactOfAnEarlierEpochThanTheHistoryHoldsIsIgnored(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	_, evs := e.ingestWith(second, facts(reg(first.At+20_000, 9, "inc-B", "d1")))
	wantEvents(t, evs, EvBrokerRestarted)
	third := next(second, 30*time.Second)
	withoutBroker2(third)
	third.Quorum.LastFetch = map[int32]int64{2: first.At + 10_100}
	_, evs = e.ingestWith(third, facts(fence(first.At+10_000, 7)))
	wantEvents(t, evs, EvBrokerLeft)
	if d := detailsOf(t, eventOf(t, evs, EvBrokerLeft)); d["how"] != HowUnknown {
		t.Errorf("the isolement of an earlier epoch told how the broker left: %v", d)
	}
}

// An isolement that an unfencing takes back (a pause of the GC, a cut of the network) is no departure: the real
// stop that follows, in the same epoch, is told with its own verdict.
func TestAnUnfencingTakesTheIsolementBackAndTheRealStopIsTold(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	unfence := source.BrokerRun{Broker: 2, At: first.At + 12_000, Epoch: 5, Kind: source.BrokerRunUnfenced}
	_, evs := e.ingestWith(second, facts(fence(first.At+10_000, 5), unfence))
	wantEvents(t, evs)
	third := next(second, 30*time.Second)
	withoutBroker2(third)
	stopAt := first.At + 40_000
	third.Quorum.LastFetch = map[int32]int64{2: stopAt + 300}
	_, evs = e.ingestWith(third, facts(fence(stopAt, 5)))
	wantEvents(t, evs, EvBrokerLeft)
	_, evs = e.confirm(third)
	wantEvents(t, evs)
	if d := detailsOf(t, eventOf(t, e.storedLefts(), EvBrokerLeft)); d["how"] != HowClean || d["how_by"] != ByFetch {
		t.Errorf("the real stop: %v, want clean by the fetch", d)
	}
}

// A killed process started again at once fetches before it is listed: the clean verdict deduced from the fetch is
// given only if the next capture still finds the broker absent with the same last fetch.
func TestACleanVerdictByTheFetchIsGivenOnlyIfTheFetchDidNotChange(t *testing.T) {
	e, first := runsEnv(t)
	fenceAt := first.At + 10_000
	second := next(first, 30*time.Second)
	withoutBroker2(second)
	second.Quorum.LastFetch = map[int32]int64{2: fenceAt + 300}
	_, evs := e.ingestWith(second, facts(fence(fenceAt, 5)))
	wantEvents(t, evs, EvBrokerLeft)
	third := next(second, 30*time.Second)
	withoutBroker2(third)
	third.Quorum.LastFetch = map[int32]int64{2: fenceAt + 1500} // the new incarnation fetches
	_, evs = e.ingestWith(third, nil)
	wantEvents(t, evs)
	if d := detailsOf(t, eventOf(t, e.storedLefts(), EvBrokerLeft)); d["how"] != HowUnknown {
		t.Errorf("verdict %v, want unknown", d)
	}
}

// A return from before the window is written at the bounds of the capture, and its details keep the true date.
func TestAReturnOutsideTheWindowKeepsItsTrueDate(t *testing.T) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	at := first.At - 100_000
	_, evs := e.ingestWith(second, facts(reg(at, 9, "inc-B", "d1")))
	if d := detailsOf(t, eventOf(t, evs, EvBrokerRestarted)); d["at"] != float64(at) {
		t.Errorf("details %v, want at %d", d, at)
	}
	_, evs = e.ingestWith(next(second, 30*time.Second), facts(reg(second.At+1000, 10, "inc-C", "d1")))
	if d := detailsOf(t, eventOf(t, evs, EvBrokerRestarted)); d["at"] != nil {
		t.Errorf("a return inside the window carries a date: %v", d)
	}
}

// The runs are written again only when they changed or the week is new, not at every capture.
func TestTheRunsAreNotWrittenAgainWhenNothingChanged(t *testing.T) {
	e, first := runsEnv(t)
	d, err := e.h.week(e.ctx, WeekOf(first.At), false)
	if err != nil || d == nil {
		t.Fatal(err)
	}
	if _, err := d.w.ExecContext(e.ctx, `UPDATE meta SET value = 'mark' WHERE key = 'broker_runs'`); err != nil {
		t.Fatal(err)
	}
	second := next(first, 30*time.Second)
	e.ingestWith(second, facts())
	if e.count(first.At, `SELECT count(*) FROM meta WHERE key = 'broker_runs' AND value = 'mark'`) != 1 {
		t.Error("the runs were written again with nothing changed")
	}
	e.ingestWith(next(second, 30*time.Second), facts(reg(second.At+1000, 9, "inc-B", "d1")))
	if e.count(first.At, `SELECT count(*) FROM meta WHERE key = 'broker_runs' AND value = 'mark'`) != 0 {
		t.Error("a change of the runs was not written")
	}
}

// storedLefts reads the broker_left events back from the store, whatever capture wrote them.
func (e *henv) storedLefts() []Event {
	e.t.Helper()
	all, _ := e.readAll(EventCursor{}, 100)
	return slices.DeleteFunc(all, func(ev Event) bool { return ev.Type != EvBrokerLeft })
}

// A clean departure deduced from the fetch is written at once, at the exact date of the log of metadata, with
// how unknown; the second look completes the same event in place, and only if the fetch did not change.
func TestACleanDepartureByTheFetchIsWrittenAtOnceAtItsExactDateAndCompletedLater(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(map[bool]string{false: "fetch unchanged", true: "fetch changed"}[changed], func(t *testing.T) {
			e, first := runsEnv(t)
			fenceAt := first.At + 5000
			second := next(first, 15*time.Second)
			withoutBroker2(second)
			second.Quorum.LastFetch = map[int32]int64{2: fenceAt + 300}
			ex := facts(fence(fenceAt, 5))
			ex.Meta = newFakeMeta().set(EvBrokerLeft, "2", fenceAt)
			_, evs := e.ingestWith(second, ex)
			ev := eventOf(t, evs, EvBrokerLeft)
			if ev.TsLo != fenceAt || ev.TsHi != fenceAt || detailsOf(t, ev)["how"] != HowUnknown {
				t.Fatalf("at the first look: %d..%d %s, want %d exact, unknown", ev.TsLo, ev.TsHi, ev.Details, fenceAt)
			}
			third := next(second, 15*time.Second)
			withoutBroker2(third)
			third.Quorum.LastFetch = map[int32]int64{2: fenceAt + 300}
			if changed {
				third.Quorum.LastFetch[2] = fenceAt + 1500
			}
			_, evs = e.ingestWith(third, nil)
			wantEvents(t, evs)
			got := e.storedLefts()
			if len(got) != 1 {
				t.Fatalf("%d broker_left in the store, want 1", len(got))
			}
			d := detailsOf(t, got[0])
			if got[0].ID != ev.ID || got[0].TsLo != fenceAt || got[0].TsHi != fenceAt {
				t.Errorf("event %+v moved, want the same at %d", got[0], fenceAt)
			}
			if changed {
				if d["how"] != HowUnknown {
					t.Errorf("verdict %v, want unknown", d)
				}
			} else if d["how"] != HowClean || d["how_by"] != ByFetch {
				t.Errorf("verdict %v, want clean by the fetch", d)
			}
		})
	}
}

// behind takes the broker 2 out of every ISR; its leaderships go to the next replica.
func behind(t *source.Topology) {
	for i := range t.Topics {
		for j := range t.Topics[i].Partitions {
			p := &t.Topics[i].Partitions[j]
			p.ISR = slices.DeleteFunc(p.ISR, func(id int32) bool { return id == 2 })
			if p.Leader == 2 && len(p.ISR) > 0 {
				p.Leader, p.LeaderEpoch = p.ISR[0], p.LeaderEpoch+1
			}
		}
	}
}

// inSync gives the broker 2 its place back in every ISR, its leaderships still elsewhere.
func inSync(t *source.Topology) {
	for i := range t.Topics {
		for j := range t.Topics[i].Partitions {
			p := &t.Topics[i].Partitions[j]
			if slices.Contains(p.Replicas, 2) && !slices.Contains(p.ISR, 2) {
				p.ISR = append(p.ISR, 2)
			}
		}
	}
}

// leads gives the broker 2 back the partitions it is the preferred leader of.
func leads(t *source.Topology) {
	for i := range t.Topics {
		for j := range t.Topics[i].Partitions {
			p := &t.Topics[i].Partitions[j]
			if p.Replicas[0] == 2 {
				p.Leader, p.LeaderEpoch = 2, p.LeaderEpoch+1
			}
		}
	}
}

// restarting is a history where the broker 2 just came back, out of the ISR.
func restarting(t *testing.T) (*henv, *source.Topology) {
	e, first := runsEnv(t)
	second := next(first, 30*time.Second)
	behind(second)
	_, evs := e.ingestWith(second, facts(reg(first.At+20_000, 9, "inc-B", "d1")))
	if !slices.ContainsFunc(evs, func(ev Event) bool { return ev.Type == EvBrokerRestarted }) {
		t.Fatalf("no restart: %v", evs)
	}
	return e, second
}

// restarts are the details of the restarts stored, oldest first.
func (e *henv) restarts() (out []map[string]any) {
	e.t.Helper()
	all, _ := e.readAll(EventCursor{}, 1000)
	for _, ev := range all {
		if ev.Type == EvBrokerRestarted {
			out = append(out, detailsOf(e.t, ev))
		}
	}
	return out
}

func TestARestartSaysWhenItsCopiesAreBack(t *testing.T) {
	e, second := restarting(t)
	if d := e.restarts()[0]; d["synced_at"] != nil || d["led_at"] != nil {
		t.Fatalf("not caught up yet: %v", d)
	}
	e.reopen() // the open restart is kept
	third := next(second, 30*time.Second)
	inSync(third)
	e.ingestWith(third, nil)
	if d := e.restarts()[0]; d["synced_at"] != float64(third.At) || d["led_at"] != nil {
		t.Errorf("%v, want synced_at %d and no led_at", d, third.At)
	}

	// The log of the metadata dates the last return in an ISR.
	e, second = restarting(t)
	third = next(second, 30*time.Second)
	inSync(third)
	meta := newFakeMeta()
	for _, tp := range third.Topics {
		for _, p := range tp.Partitions {
			meta.set(EvISRExpanded, source.PartitionKey(tp.Name, p.ID), second.At+7000)
		}
	}
	ex := &Exact{Meta: meta}
	e.ingestWith(third, ex)
	if d := e.restarts()[0]; d["synced_at"] != float64(second.At+7000) {
		t.Errorf("%v, want synced_at %d", d, second.At+7000)
	}

	// It left again before it was back: never measured, and the next restart has its own.
	e, second = restarting(t)
	third = next(second, 30*time.Second)
	behind(third)
	e.ingestWith(third, facts(fence(third.At-1000, 9)))
	fourth := next(third, 30*time.Second)
	inSync(fourth)
	e.ingestWith(fourth, nil)
	if d := e.restarts()[0]; d["synced_at"] != nil {
		t.Errorf("left again: %v", d)
	}

	// The week changed while it was catching up: not measured.
	e, second = restarting(t)
	third = next(second, 8*24*time.Hour)
	inSync(third)
	e.ingestWith(third, nil)
	if d := e.restarts()[0]; d["synced_at"] != nil {
		t.Errorf("another week: %v", d)
	}
}

func TestARestartSaysWhenItLeadsAgain(t *testing.T) {
	e, second := restarting(t)
	third := next(second, 30*time.Second)
	inSync(third)
	e.ingestWith(third, nil)
	fourth := next(third, 90*time.Second)
	leads(fourth)
	e.ingestWith(fourth, nil)
	if d := e.restarts()[0]; d["synced_at"] != float64(third.At) || d["led_at"] != float64(fourth.At) {
		t.Errorf("%v, want synced_at %d, led_at %d", d, third.At, fourth.At)
	}
}

// A copy that a reassignment is adding to the broker does not hold its catch up.
func TestARestartDoesNotWaitForACopyBeingAdded(t *testing.T) {
	e, second := restarting(t)
	third := next(second, 30*time.Second)
	inSync(third)
	p := &third.Topics[0].Partitions[0]
	p.Replicas, p.Adding = append(slices.DeleteFunc(p.Replicas, func(id int32) bool { return id == 2 }), 2), []int32{2}
	p.ISR = slices.DeleteFunc(p.ISR, func(id int32) bool { return id == 2 })
	if p.Leader == 2 {
		p.Leader = p.ISR[0]
	}
	e.ingestWith(third, nil)
	if d := e.restarts()[0]; d["synced_at"] != float64(third.At) {
		t.Errorf("%v, want synced_at %d", d, third.At)
	}
}

// Without a dated event, a gap of the collection leaves the catch up not measured; an out and back of the ISR dates it.
func TestARestartIsNotDatedByTheCaptureThatFollowsAHole(t *testing.T) {
	e, second := restarting(t)
	e.h.SetGapOver(time.Minute)
	third := next(second, 10*time.Minute)
	inSync(third)
	e.ingestWith(third, nil)
	fourth := next(third, 30*time.Second)
	leads(fourth)
	e.ingestWith(fourth, nil)
	if d := e.restarts()[0]; d["synced_at"] != nil || d["led_at"] != float64(fourth.At) {
		t.Errorf("after a hole: %v, want no synced_at, led_at %d", d, fourth.At)
	}

	e, first := runsEnv(t)
	second = next(first, 30*time.Second)
	ex := facts(reg(first.At+20_000, 9, "inc-B", "d1"))
	ex.ISRFlaps = []ISRFlap{{Topic: second.Topics[0].Name, Partition: 0, Broker: 2, OutMs: first.At + 21_000, BackMs: first.At + 25_000}}
	e.ingestWith(second, ex)
	if d := e.restarts()[0]; d["synced_at"] != float64(first.At+25_000) {
		t.Errorf("out and back: %v, want synced_at %d", d, first.At+25_000)
	}
}

// A second departure that only the listing sees ends the wait: the second return does not date the first restart.
func TestARestartIsNoLongerFollowedOnceTheBrokerLeavesTheListing(t *testing.T) {
	e, second := restarting(t)
	third := next(second, 30*time.Second)
	withoutBroker2(third)
	e.ingestWith(third, nil)
	fourth := next(second, 60*time.Second)
	inSync(fourth)
	e.ingestWith(fourth, nil)
	if d := e.restarts()[0]; d["synced_at"] != nil || d["led_at"] != nil {
		t.Errorf("left again unseen: %v", d)
	}
}
