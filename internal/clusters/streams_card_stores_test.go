package clusters

import (
	"context"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/streams"
)

// The factor of the changelogs counted is the smallest and the largest that the topology of the pass knows; a factor
// not known is not counted (never 0 taken for a factor).
func TestStreamsCopiesOfTheChangelogs(t *testing.T) {
	app := &streams.Application{Stores: []streams.Store{{Changelog: "a"}, {Changelog: "b"}, {Changelog: "c"}, {Changelog: "d"}}}
	facts := streamsFacts{Topics: map[string]streams.TopicFacts{"a": {Replicas: 3}, "b": {Replicas: 2}, "c": {Replicas: 0}}}
	if lo, hi := streamsCopiesOf(app, facts); lo != 2 || hi != 3 {
		t.Fatalf("copies: %d to %d, wanted 2 to 3", lo, hi)
	}
	if lo, hi := streamsCopiesOf(app, streamsFacts{}); lo != 0 || hi != 0 {
		t.Fatalf("nothing known: %d to %d", lo, hi)
	}
}

// The card says that the pass judged the lag rising, and the sheet the copies the pass knows.
func TestStreamsCardRisingAndCopiesComeFromThePass(t *testing.T) {
	r := streamsRig(t)
	st := streams.State{CopiesMin: 2, CopiesMax: 3}
	lags := []streamsSubLag{{Known: true, NowKnown: true}, {Known: true, NowKnown: true, Rising: true}}
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: 1, Apps: map[string]*streamsAppReport{"orders-enricher": {State: &st, Lags: lags}}}
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var l struct {
		Items []struct {
			Name   string `json:"name"`
			Rising *bool  `json:"lag_rising"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/streams", &l)
	found := false
	for _, it := range l.Items {
		if it.Name != "orders-enricher" {
			continue
		}
		found = true
		if it.Rising == nil || !*it.Rising {
			t.Fatalf("lag rising: %v", it.Rising)
		}
	}
	if !found {
		t.Fatal("no card")
	}
	var o struct {
		State *streamStateView `json:"kept_state"`
	}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &o)
	if o.State == nil || o.State.CopiesMin != 2 || o.State.CopiesMax != 3 {
		t.Fatalf("copies: %+v", o.State)
	}
}

func stepsApp() *streams.Application {
	return &streams.Application{Name: "app",
		Subtopologies: []streams.Subtopology{{Index: 0, Stores: []string{}}, {Index: 1, Reads: "r", Stores: []string{"s", "t"}}},
		Sources:       []streams.Source{{Topic: "a", Lag: 3, LagKnown: true}, {Topic: "b", Lag: 4, LagKnown: true}},
		Repartitions:  []streams.Repartition{{Topic: "r"}},
		Stores:        []streams.Store{{Name: "s", Changelog: "s-log", Subtopology: 1}, {Name: "t", Changelog: "t-log", Subtopology: 1, Approx: true}},
	}
}

// A step carries the lag of what it reads, unknown without a position, and its stores with the size and the copies that
// the pass knows, null for the others.
func TestStreamCardStepsCarryTheirStoresAndCopies(t *testing.T) {
	old := int64(90_000)
	app := stepsApp()
	app.Sources[1].BehindMs = &old
	rep := &streamsReport{Apps: map[string]*streamsAppReport{"app": {
		State:       &streams.State{Stores: []streams.StoreState{{Name: "s", Changelog: "s-log", Bytes: 10, Complete: true}, {Name: "t", Changelog: "t-log", Bytes: 5}}},
		StoreCopies: streamsStoreCopiesOf(app, streamsFacts{Topics: map[string]streams.TopicFacts{"s-log": {Replicas: 3}, "t-log": {}}}),
	}}}
	steps := streamCardStepsOf(rep, app)
	if len(steps) != 2 || !steps[0].LagKnown || steps[0].Lag != 7 || steps[0].BehindMs == nil || *steps[0].BehindMs != old || steps[1].LagKnown || steps[1].Reads != "r" {
		t.Fatalf("steps: %+v", steps)
	}
	if steps[1].BehindMs != nil {
		t.Fatalf("age of a reading not known: %d", *steps[1].BehindMs)
	}
	// Beside a topic whose messages have no age, an age under a minute is not the step's; from a minute it is a minimum.
	young := int64(2000)
	app.Sources[1].BehindMs = &young
	if got := streamCardStepsOf(nil, app)[0].BehindMs; got != nil {
		t.Fatalf("age of 2 s beside a topic without age: %d", *got)
	}
	app.Sources[1].BehindMs = &old
	// Up to date is an age of 0, which a topic without position takes away.
	up := stepsApp()
	up.Sources = []streams.Source{{Topic: "a", LagKnown: true}, {Topic: "b", LagKnown: true}}
	if got := streamCardStepsOf(nil, up)[0].BehindMs; got == nil || *got != 0 {
		t.Fatalf("age of a step up to date: %v", got)
	}
	up.Sources[1].LagKnown = false
	if got := streamCardStepsOf(nil, up)[0].BehindMs; got != nil {
		t.Fatalf("age beside a topic not read: %d", *got)
	}

	s := steps[1].Stores
	if len(s) != 2 || s[0].Bytes == nil || *s[0].Bytes != 10 || s[0].Copies == nil || *s[0].Copies != 3 || s[1].Bytes != nil || s[1].Copies != nil || !s[1].Approx {
		t.Fatalf("stores: %+v", s)
	}

	r := streamsRig(t)
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var o struct {
		State *streamStateView `json:"kept_state"`
	}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &o)
	if o.State == nil || len(o.State.Stores) == 0 || o.State.Stores[0].Copies == nil || *o.State.Stores[0].Copies != o.State.CopiesMin {
		t.Fatalf("copies of the sheet: %+v", o.State)
	}
}

// At a date the steps are told, never a size nor a number of copies.
func TestStreamCardStepsAtADateSayNoSize(t *testing.T) {
	r := streamsRig(t)
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var l struct {
		Items []struct {
			Name  string       `json:"name"`
			Steps []streamStep `json:"steps"`
		} `json:"items"`
	}
	r.get(fmt.Sprintf("/api/v1/clusters/demo/streams?at=%d", r.clk.Now().Add(-5*time.Minute).UnixMilli()), &l)
	stores := 0
	for _, it := range l.Items {
		for _, st := range it.Steps {
			for _, s := range st.Stores {
				stores++
				if s.Bytes != nil || s.Copies != nil {
					t.Fatalf("%s: %+v", it.Name, s)
				}
			}
		}
	}
	if stores == 0 {
		t.Fatalf("no store in the steps: %+v", l.Items)
	}
}
