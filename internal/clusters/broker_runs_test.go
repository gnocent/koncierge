package clusters

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/source"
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

// The departures are listed over 90 days, past the weeks of the topology, and `from` says where what is known starts.
func TestBrokerRunsOverNinetyDays(t *testing.T) {
	const day = 24 * time.Hour
	r := newRig(t)
	r.run(6)
	r.c.src = quietSource{r.c.src}
	left := []store.NewEvent{{Type: store.EvBrokerLeft, Severity: store.SevWarn, Subject: "1", Details: map[string]any{"how": store.HowClean}}}
	if ok, err := r.c.hist.RecordEvents(context.Background(), 0, left); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	read := func() (got runsOut) {
		if st := r.get("/api/v1/clusters/demo/brokers/1/runs", &got); st != 200 {
			t.Fatalf("status %d", st)
		}
		return got
	}
	r.clk.Advance(40 * day)
	r.run(2)
	if got := read(); len(got.Items) != 1 || got.From < t0.UnixMilli() || got.From > t0.Add(time.Hour).UnixMilli() {
		t.Errorf("40 days later: %+v", got)
	}
	r.clk.Advance(60 * day)
	r.run(2)
	if got := read(); len(got.Items) != 0 || got.From != got.At-(90*day).Milliseconds() {
		t.Errorf("100 days later: %+v", got)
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

func TestBrokerRunsUsual(t *testing.T) {
	r := newRig(t)
	r.run(6)
	r.c.src = quietSource{r.c.src}
	// A return of `down` ms, its copies back `sync` ms after it and its leaderships `lead` ms after it (0: not measured).
	back := func(broker, how string, down, sync, lead int64) {
		r.run(2)
		d := map[string]any{"how": how, "down_ms": down}
		r.run(2)
		ev := []store.NewEvent{{Type: store.EvBrokerRestarted, Severity: store.SevInfo, Subject: broker, Details: d}}
		last := r.c.coll.Latest().Topology.At
		if sync > 0 {
			d["synced_at"] = last + sync
		}
		if lead > 0 {
			d["led_at"] = last + lead
		}
		if ok, err := r.c.hist.RecordEvents(context.Background(), 0, ev); err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
	}
	read := func(broker string) (got runsOut) {
		r.run(2)
		if st := r.get("/api/v1/clusters/demo/brokers/"+broker+"/runs", &got); st != 200 {
			t.Fatalf("status %d", st)
		}
		return got
	}
	if got := read("2"); got.Usual != nil || got.Now != nil {
		t.Errorf("no stop known: %+v", got)
	}
	back("1", store.HowClean, 10_000, 4_000, 0)
	back("1", store.HowAbrupt, 900_000, 900_000, 900_000)
	back("1", store.HowClean, 30_000, 8_000, 0)
	r.run(2)
	now := r.clk.Now().UnixMilli()
	release := []store.NewEvent{{Type: store.EvBrokerReleaseChanged, Severity: store.SevInfo, Subject: "1",
		Details: map[string]any{"line_before": "3.9", "line": "4.0", "patch": "4.0.1", "at": now}}}
	if ok, err := r.c.hist.RecordEvents(context.Background(), 0, release); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	got := read("1")
	if u := got.Usual; u == nil || *u != (runUsual{DownMs: 20_000, SyncMs: 6_000, Runs: 2, Of: "self"}) {
		t.Errorf("own: %+v", u)
	}
	if len(got.Items) != 3 || got.Items[0].Release == nil || *got.Items[0].Release != (runRelease{From: "3.9", To: "4.0.1"}) ||
		got.Items[1].Release != nil || got.Items[0].SyncedAt == 0 || got.Items[0].LedAt != 0 {
		t.Errorf("lines: %+v", got.Items)
	}
	if u := read("2").Usual; u == nil || u.Of != "others" || u.Runs != 2 || u.DownMs != 20_000 {
		t.Errorf("others: %+v", u)
	}
}

func TestBrokerRunsNow(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}, Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
		{ID: 1, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
	}}}}
	sizes := []source.ReplicaSize{{Topic: "t", Partition: 0, Broker: 1, Size: 500}, {Topic: "t", Partition: 0, Broker: 2, Size: 200}}
	back := []runLine{{LeftAt: 10, BackAt: 20}}
	got := nowOf(topo, sizes, nil, 100, 0, 2, back)
	if got == nil || got.Phase != "catching" || got.InSync != 1 || got.Partitions != 2 || got.BackAt != 20 || got.MissingBytes == nil || *got.MissingBytes != 300 {
		t.Fatalf("catching: %+v", got)
	}
	if got := nowOf(topo, nil, nil, 0, 0, 2, back); got == nil || got.MissingBytes != nil {
		t.Errorf("sizes not read: %+v", got)
	}
	if got := nowOf(topo, sizes, nil, 100, 0, 1, back); got != nil {
		t.Errorf("in place: %+v", got)
	}
	if got := nowOf(topo, sizes, nil, 100, 0, 2, []runLine{{BackAt: 20, SyncedAt: 30}}); got != nil {
		t.Errorf("caught up once: %+v", got)
	}
	topo.Brokers = topo.Brokers[:1]
	if got := nowOf(topo, sizes, nil, 100, 0, 2, []runLine{{LeftAt: 40}}); got == nil || got.Phase != "away" || got.LeftAt != 40 || got.MissingBytes != nil {
		t.Errorf("away: %+v", got)
	}
}

// takeOut takes the broker out of the ISR of one partition it follows, in the reading that is served.
func takeOut(t *testing.T, topo *source.Topology, id int32) {
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			p := &topo.Topics[i].Partitions[j]
			if p.Leader != id && slices.Contains(p.ISR, id) {
				p.ISR = slices.DeleteFunc(slices.Clone(p.ISR), func(x int32) bool { return x == id })
				return
			}
		}
	}
	t.Fatal("no partition to take out of")
}

// A return that nothing follows any more and never measured says nothing of a copy that is out today; one measured after the date
// seen was still catching at that date.
func TestBrokerRunsCatchingOnlyWhileFollowedAtTheDateSeen(t *testing.T) {
	for _, after := range []int64{0, 600_000} {
		r := newRig(t)
		r.run(6)
		r.c.src = quietSource{r.c.src}
		d := map[string]any{"how": store.HowClean}
		if after > 0 {
			d["synced_at"] = r.clk.Now().UnixMilli() + after
			d["led_at"] = r.clk.Now().UnixMilli() + after
		}
		ev := []store.NewEvent{{Type: store.EvBrokerRestarted, Severity: store.SevInfo, Subject: "1", Details: d}}
		if ok, err := r.c.hist.RecordEvents(context.Background(), 0, ev); err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
		r.run(2)
		takeOut(t, r.c.coll.Latest().Topology, 1)
		var got runsOut
		if st := r.get("/api/v1/clusters/demo/brokers/1/runs", &got); st != 200 || len(got.Items) != 1 {
			t.Fatalf("status %d, %+v", st, got)
		}
		if after == 0 && got.Now != nil {
			t.Errorf("not followed: %+v", got.Now)
		}
		if after > 0 && (got.Now == nil || got.Now.Phase != "catching" || got.Items[0].SyncedAt != 0 || got.Items[0].LedAt != 0 || got.Usual.SyncMs != 0 || got.Usual.LeadMs != 0) {
			t.Errorf("measured later: %+v %+v %+v", got.Now, got.Items[0], got.Usual)
		}
	}
}

// The bytes missing are those of every copy out of the ISR or nothing; a copy being added is neither late nor missing.
func TestBrokerRunsNowCopiesWithoutLeaderOrBeingAdded(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}, Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
		{ID: 1, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}, Adding: []int32{2}},
	}}}}
	sizes := []source.ReplicaSize{{Topic: "t", Partition: 0, Broker: 1, Size: 500}, {Topic: "t", Partition: 0, Broker: 2, Size: 200}}
	back := []runLine{{LeftAt: 10, BackAt: 20}}
	got := nowOf(topo, sizes, nil, 100, 0, 2, back)
	if got == nil || got.Partitions != 1 || got.InSync != 0 || got.MissingBytes == nil || *got.MissingBytes != 300 {
		t.Fatalf("being added: %+v", got)
	}
	topo.Topics[0].Partitions = append(topo.Topics[0].Partitions, source.Partition{ID: 2, Leader: -1, Replicas: []int32{2, 1}, ISR: []int32{1}})
	if got := nowOf(topo, sizes, nil, 100, 0, 2, back); got == nil || got.Partitions != 2 || got.MissingBytes != nil {
		t.Errorf("one without leader: %+v", got)
	}
}

// A return written at the bounds of a capture is paired and measured from its true date.
func TestRunLinesDateAReturnByItsTrueDate(t *testing.T) {
	lines := runLines([]store.Event{
		{Type: store.EvBrokerRestarted, TsHi: 1_000_000, Details: []byte(`{"down_ms":60000,"at":400000}`)},
		{Type: store.EvBrokerLeft, TsHi: 340_000, Details: []byte(`{}`)},
	})
	if len(lines) != 1 || lines[0].BackAt != 400_000 || lines[0].LeftAt != 340_000 {
		t.Fatalf("%+v", lines)
	}
}

// A broker listed whose latest departure has no return is judged on its copies, its return not dated.
func TestBrokerRunsNowListedAfterADepartureWithoutReturn(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}, Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
	}}}}
	got := nowOf(topo, nil, nil, 0, 0, 2, []runLine{{LeftAt: 40}})
	if got == nil || got.Phase != "catching" || got.LeftAt != 40 || got.BackAt != 0 {
		t.Fatalf("%+v", got)
	}
	// The return was lost: after a day the departure says nothing of a copy out today. A dated return has no such bound.
	topo.At = 40 + 24*time.Hour.Milliseconds()
	if got := nowOf(topo, nil, nil, 0, 0, 2, []runLine{{LeftAt: 40}}); got != nil {
		t.Errorf("a day later: %+v", got)
	}
	if got := nowOf(topo, nil, nil, 0, 0, 2, []runLine{{LeftAt: 40, BackAt: 50}}); got == nil || got.Phase != "catching" {
		t.Errorf("dated return: %+v", got)
	}
}

func TestBrokerRunsUsualCountsMeasuredAbsences(t *testing.T) {
	back := func(down int64) runLine { return runLine{How: store.HowClean, BackAt: 100, DownMs: down} }
	if u := runUsualOf([]runLine{back(10), back(0), back(30), back(0)}, "self"); u == nil || u.Runs != 2 || u.DownMs != 20 {
		t.Errorf("two measured: %+v", u)
	}
	if u := runUsualOf([]runLine{back(0)}, "self"); u == nil || u.Runs != 1 || u.DownMs != 0 {
		t.Errorf("none measured: %+v", u)
	}
}

func TestBrokerRunsUsualIgnoresAStopOfADay(t *testing.T) {
	back := func(down int64) runLine { return runLine{How: store.HowClean, BackAt: 100, DownMs: down} }
	long := (20 * time.Hour).Milliseconds()
	if u := runUsualOf([]runLine{back(long)}, "self"); u != nil {
		t.Errorf("a stop of 20 h alone: %+v", u)
	}
	if u := runUsualOf([]runLine{back(long), back(60000)}, "self"); u == nil || u.Runs != 1 || u.DownMs != 60000 {
		t.Errorf("beside one of 60 s: %+v", u)
	}
}
