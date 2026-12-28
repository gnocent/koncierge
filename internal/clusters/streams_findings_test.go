package clusters

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/streams"
)

func findingCodes(f []streamFinding) []string {
	out := []string{}
	for _, x := range f {
		out = append(out, x.Code+":"+x.Level)
	}
	return out
}

func behindApp(state string, ageMs int64) *streams.Application {
	return &streams.Application{Name: "app", State: state,
		Subtopologies: []streams.Subtopology{{Index: 0}, {Index: 1, Reads: "r"}},
		Sources:       []streams.Source{{Topic: "in"}},
		Repartitions:  []streams.Repartition{{Topic: "r", BehindMs: &ageMs}},
	}
}

func beforeReport(b streams.Before) *streamsReport {
	return &streamsReport{Apps: map[string]*streamsAppReport{"app": {Members: streamsMembersOut{Before: b}}}}
}

func TestStreamFindingsPutBadBeforeWarn(t *testing.T) {
	got := streamFindingsOf(nil, behindApp("Stable", 120_000), []streamCheckView{
		{Check: streams.CheckNotCompacted, Topic: "n"}, {Check: streams.CheckOneCopy, Topic: "c1"}, {Check: streams.CheckOneCopy, Topic: "c2"}})
	if want := []string{"one_copy:bad", "behind:warn", "not_compacted:warn"}; !reflect.DeepEqual(findingCodes(got), want) {
		t.Fatalf("findings: %v, want %v", findingCodes(got), want)
	}
	if got[0].Topic != "c1" || got[0].Count != 2 || got[1].Step == nil || *got[1].Step != 1 || got[1].Value != 120_000 {
		t.Fatalf("fields: %+v", got)
	}
	if f := streamFindingsOf(nil, behindApp("Stable", 300_000), nil); len(f) != 1 || f[0].Level != levelBad {
		t.Fatalf("5 minutes: %+v", f)
	}
	if f := streamFindingsOf(nil, behindApp("Stable", 59_999), nil); f == nil || len(f) != 0 {
		t.Fatalf("under a minute: %+v", f)
	}
}

func TestAnOldDepartureIsNotAFinding(t *testing.T) {
	b := streams.Before{State: streams.PresenceDropped, Now: 2, Count: 5, DropFrom: 4, DropTo: 7}
	app := behindApp("Stable", 0)
	if f := streamFindingsOf(beforeReport(b), app, nil); len(f) != 0 {
		t.Fatalf("a drop older than 7 days: %+v", f)
	}
	b.Red = true
	f := streamFindingsOf(beforeReport(b), app, nil)
	if len(f) != 1 || f[0].Code != findingInstancesLeft || f[0].Count != 3 || f[0].Before != 5 || f[0].Since != 7 {
		t.Fatalf("a recent drop: %+v", f)
	}
}

// Instances seen again since the drop: its date does not date the present count.
func TestADepartureSeenAgainSinceHasNoDate(t *testing.T) {
	b := streams.Before{State: streams.PresenceDropped, Now: 2, Count: 5, DropFrom: 4, DropTo: 7, Red: true, SeenSince: true}
	f := streamFindingsOf(beforeReport(b), behindApp("Stable", 0), nil)
	if len(f) != 1 || f[0].Code != findingInstancesLeft || f[0].Since != 0 {
		t.Fatalf("%+v", f)
	}
}

func TestStoppedSaysSinceWhen(t *testing.T) {
	b := streams.Before{State: streams.PresenceAbsent, Count: 3, DropTo: 5, Red: true}
	for _, state := range []string{"Empty", "Dead"} {
		f := streamFindingsOf(beforeReport(b), behindApp(state, 9_000_000), nil)
		if len(f) != 1 || f[0].Code != findingStopped || f[0].Level != levelBad || f[0].Before != 3 || f[0].Since != 5 {
			t.Fatalf("%s: %+v", state, f)
		}
	}
	if f := streamFindingsOf(nil, behindApp("Empty", 0), nil); len(f) != 1 || f[0].Before != 0 || f[0].Since != 0 {
		t.Fatalf("nothing known of before: %+v", f)
	}
}

func TestStreamFindingsAreTheSameOnTheListAndOnTheSheet(t *testing.T) {
	r := streamsRig(t)
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var o struct {
		Stores []struct{ Changelog string }
	}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &o)
	store := o.Stores[0].Changelog
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: 1, Brokers: 3,
			Apps: map[string]*streamsAppReport{"orders-enricher": {Members: streamsMembersOut{
				Before: streams.Before{State: streams.PresenceDropped, Now: 1, Count: 2, DropTo: 9, Red: true}}}},
			Checks: map[string][]diag.StreamsTopic{diag.KindStreamsSingleCopy: {{Name: store}}}}
	}
	r.c.streamsPass(r.ctx)
	var l struct {
		Items []struct {
			Name     string          `json:"name"`
			Findings []streamFinding `json:"findings"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/streams", &l)
	var sheet struct {
		Findings []streamFinding `json:"findings"`
	}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &sheet)
	for _, it := range l.Items {
		if it.Name != "orders-enricher" {
			continue
		}
		if want := []string{"behind:bad", "one_copy:bad", "instances_left:warn", "foreign_reader:warn"}; !reflect.DeepEqual(findingCodes(sheet.Findings), want) || !reflect.DeepEqual(it.Findings, sheet.Findings) {
			t.Fatalf("list %+v, sheet %+v", it.Findings, sheet.Findings)
		}
		return
	}
	t.Fatal("no orders-enricher")
}

// At a date the internal topics and the departures are not judged, and a repartition is not dated.
func TestStreamFindingsAtADateJudgeTheSourcesOnly(t *testing.T) {
	si, in := paceInput()
	in.Lags[0].Behind, in.Lags[2].Behind = &diag.Behind{Est: 90_000}, &diag.Behind{Est: 900_000}
	apps := streams.Deduce(si)
	streamsPace(apps, in, false)
	apps[0].State = "Stable"
	f := streamFindingsOf(nil, &apps[0], nil)
	if len(f) != 1 || f[0].Code != findingBehind || f[0].Level != levelWarn || *f[0].Step != 0 || f[0].Value != 90_000 {
		t.Fatalf("sources only: %+v", f)
	}

	r := streamsRig(t)
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var sheet struct {
		Findings []streamFinding `json:"findings"`
	}
	r.get(fmt.Sprintf("/api/v1/clusters/demo/streams/orders-enricher?at=%d", r.clk.Now().Add(-5*time.Minute).UnixMilli()), &sheet)
	if sheet.Findings == nil {
		t.Fatal("findings at a date")
	}
	for _, x := range sheet.Findings {
		if x.Code != findingBehind && x.Code != findingForeignReader && x.Code != findingStopped {
			t.Errorf("judged at a date: %+v", x)
		}
	}
}

// The date of a stop is told only where the history says the stop: not the date of an earlier drop or stop.
func TestStoppedDoesNotDateAnotherEvent(t *testing.T) {
	const h = int64(3600_000)
	stopped := func(iv []streams.Interval, now int64) streamFinding {
		f := streamFindingsOf(beforeReport(streams.BeforeOf(iv, now)), behindApp("Empty", 0), nil)
		return f[0]
	}
	// a drop from 4 to 3 five days ago, a full stop that the last pass has not seen yet
	dropped := []streams.Interval{{From: 0, To: 240 * h, Count: 4}, {From: 240 * h, To: 360 * h, Count: 3}}
	if f := stopped(dropped, 360*h); f.Code != findingStopped || f.Before != 0 || f.Since != 0 {
		t.Fatalf("a drop only: %+v", f)
	}
	// stopped three days ago, run again for 5 hours, stopped again
	again := []streams.Interval{{From: 0, To: 240 * h, Count: 3}, {From: 240 * h, To: 307 * h, Count: 0},
		{From: 307 * h, To: 312 * h, Count: 3}, {From: 312 * h, To: 313 * h, Count: 0}}
	if f := stopped(again, 313*h); f.Before != 3 || f.Since != 0 {
		t.Fatalf("seen after the drop: %+v", f)
	}
	if f := stopped(again[:2], 307*h); f.Before != 3 || f.Since != 240*h {
		t.Fatalf("a stop never followed: %+v", f)
	}
}

func risingReport(lags ...streamsSubLag) *streamsReport {
	return &streamsReport{Apps: map[string]*streamsAppReport{"app": {Lags: lags}}}
}

func TestARisingStepIsAWarningUnlessItIsAlreadyLate(t *testing.T) {
	up := func(i int, now int64) streamsSubLag {
		return streamsSubLag{Index: i, Known: true, NowKnown: true, Rising: true, Now: now}
	}
	f := streamFindingsOf(risingReport(up(0, 2000), up(1, 5000)), behindApp("Stable", 0), nil)
	if len(f) != 1 || f[0].Code != findingRising || f[0].Level != levelWarn || *f[0].Step != 1 || f[0].Value != 5000 {
		t.Fatalf("rising: %+v", f)
	}
	// the same step already late is told once, as late
	if f := streamFindingsOf(risingReport(up(1, 5000)), behindApp("Stable", 120_000), nil); len(f) != 1 || f[0].Code != findingBehind {
		t.Fatalf("late step: %+v", f)
	}
	// a step not judged now, a stopped application, no pass: nothing rising
	stale := up(1, 5000)
	stale.NowKnown = false
	for _, c := range []struct {
		rep   *streamsReport
		state string
	}{{risingReport(stale), "Stable"}, {risingReport(up(1, 5000)), "Empty"}, {nil, "Stable"}} {
		for _, x := range streamFindingsOf(c.rep, behindApp(c.state, 0), nil) {
			if x.Code == findingRising {
				t.Fatalf("%s: %+v", c.state, x)
			}
		}
	}
}
