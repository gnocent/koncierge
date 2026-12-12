package clusters

import (
	"context"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The runs of a broker, from the simulator through the collector and the store to the route: the chain on `jbod`.
func TestBrokerRunsOnJbod(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(48) // twelve minutes: the script of the preset plays (the broker 2 five times, the 4 leaves, the 5 returns without a directory)
	var got runsOut
	if st := r.get("/api/v1/clusters/demo/brokers/2/runs", &got); st != 200 {
		t.Fatalf("status %d", st)
	}
	if got.State != runsLive || got.Restarts24h == nil || *got.Restarts24h != 5 || got.AtLeast || len(got.Items) != 5 || got.StartedAt == 0 {
		t.Fatalf("broker 2: %+v", got)
	}
	var clean, notClean, paired int64
	for _, l := range got.Items {
		// A stop shorter than a capture is never listed absent: its line has a return and no departure, told by the log.
		if l.BackAt == 0 || (l.LeftAt > 0 && l.BackAt <= l.LeftAt) || l.DownMs <= 0 {
			t.Fatalf("a line is not a return: %+v", l)
		}
		paired += min(l.LeftAt, 1)
		if l.How == store.HowClean {
			clean++
		} else {
			notClean++
		}
	}
	// The stops asked are clean (by the shutdown), the kills never are.
	if clean != 3 || notClean != 2 || paired < 2 {
		t.Errorf("how: %d clean, %d not, %d paired, want 3, 2 and at least 2: %+v", clean, notClean, paired, got.Items)
	}

	// The broker 4 left and is not back: a line, not counted.
	var gone runsOut
	r.get("/api/v1/clusters/demo/brokers/4/runs", &gone)
	if len(gone.Items) != 1 || gone.Items[0].BackAt != 0 || gone.Items[0].LeftAt == 0 || gone.Restarts24h == nil || *gone.Restarts24h != 0 || gone.StartedAt != 0 {
		t.Errorf("broker 4: %+v", gone)
	}

	// A date before the first departure: nothing yet.
	var past runsOut
	r.get("/api/v1/clusters/demo/brokers/2/runs?at="+itoa(got.Items[len(got.Items)-1].LeftAt-1000), &past)
	if len(past.Items) != 0 || past.Live {
		t.Errorf("past: %+v", past)
	}
	if st := r.get("/api/v1/clusters/demo/brokers/x/runs", nil); st != 400 {
		t.Errorf("a broker that is not a number: %d", st)
	}
}

// Without a log of the metadata to read, the restarts are not counted (never 0) and the lines are the history's.
func TestBrokerRunsNotDeclared(t *testing.T) {
	r := newRig(t)
	r.run(6)
	r.c.src = quietSource{r.c.src} // a source that does not tell its runs, and no controllers declared
	var got runsOut
	if st := r.get("/api/v1/clusters/demo/brokers/1/runs", &got); st != 200 {
		t.Fatalf("status %d", st)
	}
	if got.State != runsNotDeclared || got.Restarts24h != nil || got.Items == nil || len(got.Items) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestRunLinesPairADepartureWithItsReturn(t *testing.T) {
	ev := func(typ string, ts int64, d string) store.Event {
		return store.Event{Type: typ, TsHi: ts, Details: []byte(d)}
	}
	lines := runLines([]store.Event{ // newest first
		ev(store.EvBrokerRestarted, 900_000, `{"how":"unknown"}`),            // alone: the window did not hold its departure
		ev(store.EvBrokerLeft, 700_000, `{"how":"abrupt","how_by":"fetch"}`), // not back
		ev(store.EvBrokerRestarted, 500_000, `{"down_ms":60000,"how":"clean","how_by":"shutdown"}`),
		ev(store.EvBrokerLeft, 440_000, `{"how":"clean","how_by":"shutdown"}`),
	})
	if len(lines) != 3 || lines[0].BackAt != 900_000 || lines[0].LeftAt != 0 || lines[1].LeftAt != 700_000 || lines[1].BackAt != 0 ||
		lines[2].LeftAt != 440_000 || lines[2].BackAt != 500_000 || lines[2].How != "clean" {
		t.Fatalf("%+v", lines)
	}
}

// A broker the cluster never had is a 404, not a 0.
func TestBrokerRunsOfAnUnknownBrokerIsNotFound(t *testing.T) {
	r := newRig(t)
	r.run(6)
	if st := r.get("/api/v1/clusters/demo/brokers/9999/runs", nil); st != 404 {
		t.Errorf("status %d, want 404", st)
	}
}

// While the reader of the log is being built nothing was observed: no count, never a 0 that stands for nothing seen.
func TestBrokerRunsHasNoCountBeforeTheReadingBegan(t *testing.T) {
	r := newRig(t)
	r.run(6)
	r.c.src = quietSource{r.c.src}
	r.c.Cfg.Controller = &config.Controller{}
	var got runsOut
	if st := r.get("/api/v1/clusters/demo/brokers/1/runs", &got); st != 200 || got.Restarts24h != nil {
		t.Errorf("status %d, %+v: want no count", st, got)
	}
	if _, ok := r.c.restartValues(r.c.coll.Latest().Topology.At+7, []int32{1}); ok {
		t.Error("the rule reads a 0 before the reading began")
	}
}

// A return written at the bounds of a capture counts at its true date, not at the date of the bounds.
func TestARestartIsCountedAtItsTrueDate(t *testing.T) {
	ev := func(hi int64, d string) store.Event {
		return store.Event{Type: store.EvBrokerRestarted, Subject: "2", TsHi: hi, Details: []byte(d)}
	}
	got := restartCounts([]store.Event{ev(1_000_000, `{"at":100}`), ev(1_000_000, `{"how":"unknown"}`), ev(1_000_000, `{"at":999999}`)}, 500_000)
	if got["2"] != 2 {
		t.Errorf("counts %v, want 2 (the one of 100 is older)", got)
	}
}

// The returns of a broker that restarts in a loop do not push those of the others out of the page read.
func TestALoopOfOneBrokerDoesNotEraseTheRestartsOfAnother(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(8)
	defer func(n int) { eventsPage = n }(eventsPage)
	eventsPage = 3
	at := r.clk.Now().UnixMilli() - 1000
	evs := []store.NewEvent{{Type: store.EvBrokerRestarted, Severity: store.SevInfo, Subject: "6", Details: map[string]any{"at": at}}}
	for range 10 {
		evs = append(evs, store.NewEvent{Type: store.EvBrokerRestarted, Severity: store.SevInfo, Subject: "1", Details: map[string]any{"at": at}})
	}
	if ok, err := r.c.hist.RecordEvents(context.Background(), 0, evs); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	values, ok := r.c.restartValues(at+1, []int32{1, 6})
	if !ok || values[1] != 10 || values[6] != 1 {
		t.Errorf("%v %v", values, ok)
	}
}

// The span the log of the metadata was not read is the latest one whose bounds are known; a gap of the collection or one without a start gives none.
func TestTheGapOfTheLogIsTheLatestOneWithBounds(t *testing.T) {
	evs := []store.Event{
		{Type: store.EvCollectionGap, TsLo: 50, TsHi: 60},
		{Type: store.EvMetadataLogGap, TsLo: 0, TsHi: 500},
		{Type: store.EvMetadataLogGap, TsLo: 300, TsHi: 400},
		{Type: store.EvMetadataLogGap, TsLo: 100, TsHi: 200},
	}
	if from, to := latestMetaGap(evs); from != 300 || to != 400 {
		t.Errorf("%d %d, want 300 400", from, to)
	}
	if from, to := latestMetaGap(evs[:2]); from != 0 || to != 0 {
		t.Errorf("%d %d, want none", from, to)
	}
}
