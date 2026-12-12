package selfwatch

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

var t0 = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

type feed struct {
	clk *clock.Manual
	in  []ClusterInput
}

func (f *feed) read() []ClusterInput { return f.in }

func newFeed(clusters ...string) (*Watcher, *feed) {
	f := &feed{clk: clock.NewManual(t0)}
	for _, id := range clusters {
		f.in = append(f.in, ClusterInput{ID: id, Name: id, Started: true, Sources: []SourceInput{
			{Source: SrcMetadata, Configured: true, Tried: true, EveryMs: 30_000, AtMs: t0.UnixMilli() - 1_000, OKAtMs: t0.UnixMilli() - 1_000},
		}})
	}
	return New(f.clk, f.read), f
}

func TestWatcherKeepsAnHourOfAgeAndNothingMore(t *testing.T) {
	w, f := newFeed("a")
	for i := 0; i < 800; i++ { // 800 samplings of 5 s: over an hour
		now := f.clk.Now().UnixMilli()
		f.in[0].Sources[0].AtMs, f.in[0].Sources[0].OKAtMs = now-2_000, now-2_000
		w.Sample()
		f.clk.Advance(SampleEvery)
	}
	pts := w.Curve("a", SrcMetadata)
	if len(pts) < 700 || len(pts) > 730 {
		t.Fatalf("%d points", len(pts))
	}
	if span := pts[len(pts)-1].At - pts[0].At; span > CurveSpan.Milliseconds() || span < CurveSpan.Milliseconds()-10_000 {
		t.Errorf("span %d ms", span)
	}
	if pts[0].AgeMs != 2_000 {
		t.Errorf("age: %+v", pts[0])
	}
	// A cluster that leaves the configuration leaves its curve.
	f.in = nil
	w.Sample()
	if len(w.Curve("a", SrcMetadata)) != 0 || len(w.Clusters(nil)) != 0 {
		t.Error("a cluster that is gone is kept")
	}
}

func TestWatcherGroupsErrorsByMotifAndScrubsThem(t *testing.T) {
	w, f := newFeed("a", "b")
	fail := func(i int, at int64, err string) {
		s := &f.in[i].Sources[0]
		s.Err, s.AtMs, s.OKAtMs = err, at, f.clk.Now().UnixMilli()-100_000
	}
	fail(0, 1, `Get "http://connect.example:8083/connectors?apikey=TOPSECRET": dial tcp 10.0.0.1:8083: i/o timeout`)
	w.Sample()
	w.Sample() // the same attempt seen twice counts once
	f.clk.Advance(30 * time.Second)
	fail(0, 2, `Get "http://connect.example:8083/connectors?apikey=TOPSECRET": dial tcp 10.0.0.2:8083: i/o timeout`)
	w.Sample()
	fail(1, 3, "other failure")
	w.Sample()
	all := w.Errors(nil)
	if len(all) != 2 {
		t.Fatalf("%+v", all)
	}
	var a ErrorGroup
	for _, g := range all {
		if g.Cluster == "a" {
			a = g
		}
	}
	if a.Count != 2 || strings.Contains(a.Sample, "TOPSECRET") || strings.Contains(a.Sample, "/connectors") || !strings.Contains(a.Sample, "http://connect.example:8083") {
		t.Errorf("%+v", a)
	}
	if only := w.Errors(func(id string) bool { return id == "b" }); len(only) != 1 || only[0].Cluster != "b" {
		t.Errorf("filtered: %+v", only)
	}
}

func TestWatcherKeepsTheLast200Kinds(t *testing.T) {
	w, f := newFeed("a")
	for i := 0; i < MaxErrors+50; i++ {
		s := &f.in[0].Sources[0]
		s.Err, s.AtMs, s.OKAtMs = fmt.Sprintf("kind %c%c%c failed", 'a'+i%26, 'a'+(i/26)%26, 'a'+(i/676)%26), int64(i+1), 1
		w.Sample()
		f.clk.Advance(time.Second)
	}
	got := w.Errors(nil)
	if len(got) != MaxErrors {
		t.Fatalf("%d kinds", len(got))
	}
	if !strings.Contains(got[0].Sample, "kind") || got[0].LastAt < got[len(got)-1].LastAt {
		t.Errorf("order: %+v ... %+v", got[0], got[len(got)-1])
	}
}

func TestWatcherClustersFilteredByVisibility(t *testing.T) {
	w, _ := newFeed("a", "b", "c")
	w.Sample()
	got := w.Clusters(func(id string) bool { return id != "b" })
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
		t.Errorf("%+v", got)
	}
}
