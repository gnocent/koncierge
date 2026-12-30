package clusters

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestLiveOf(t *testing.T) {
	const min = int64(60_000)
	now := 100 * min
	topo := func(at int64) diag.Input {
		tp := source.Topic{Name: "a", Partitions: []source.Partition{
			{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 3}},
			{ID: 1, Leader: 3, Replicas: []int32{3, 2, 1}, ISR: []int32{3, 1}},
		}}
		return diag.Input{Topology: &source.Topology{At: at, Brokers: []source.Broker{{ID: 1, Host: "m1", Rack: "r"}, {ID: 3, Host: "m3", Rack: "r"}},
			Topics: []source.Topic{tp}}, Known: map[int32]source.Broker{2: {ID: 2, Host: "m2", Rack: "r"}}}
	}
	base := liveInput{Now: now, EveryMs: 30_000, In: topo(now), Ended: 2}

	// Nothing: the measure of the latest capture, no course.
	out, course := liveOf(base)
	if out.At != now || out.Stale || out.Operation != nil || out.Forecast != nil || course != nil || out.Ended != 2 ||
		out.Now.UnderReplicated != 2 || out.Now.LeadersAway != nil || out.Now.Copies == nil || *out.Now.Copies != (liveCopies{2, 3}) {
		t.Fatalf("nothing: %+v %+v", out, out.Now)
	}
	if out, _ = liveOf(liveInput{Now: now, EveryMs: 30_000}); out.At != 0 || out.Now != nil {
		t.Fatalf("no capture: %+v", out)
	}

	defs := []operations.UnitDef{{ID: "1", Brokers: []int32{1}, Rack: "r"}, {ID: "2", Brokers: []int32{2}, Rack: "r"}, {ID: "3", Brokers: []int32{3}, Rack: "r"}}
	usual := &operations.Usual{DownMs: min, SyncMs: min}

	// Programmed: every unit is to come from its start; without a usual duration nothing is forecast.
	in := base
	in.Operation = &operationDetail{Operation: store.Operation{ID: 1, Start: 200 * min, Parallel: 1}, State: "programmed", Defs: defs}
	out, course = liveOf(in)
	if out.Forecast != nil || out.Ahead != nil || course != nil || out.Impact["2"].Missing.Of != 2 {
		t.Fatalf("programmed, not known: %+v", out)
	}
	in.Usual = usual
	out, _ = liveOf(in)
	if out.Forecast == nil || len(out.Forecast.Units) != 3 || out.Forecast.Units[0].Down != 200*min || len(out.Ahead) == 0 {
		t.Fatalf("programmed: %+v", out.Forecast)
	}

	// Active: broker 2, restarted a second time, waits from its latest departure.
	before := operations.Snapshot{At: 10 * min, Leaders: map[int32]int{1: 1, 2: 1, 3: 0}}
	st := &operations.State{Op: store.Operation{ID: 1, Started: 10 * min, Parallel: 1}, Defs: defs, Before: before, Cur: operations.TakeSnapshot(topo(now), nil), At: now,
		Units: []store.OperationUnit{{Unit: "1", State: store.UnitPending}, {Unit: "2", State: store.UnitDown, Down: now - 3*min, Restarts: 2}, {Unit: "3", State: store.UnitPending}},
		Held:  []operations.ExpectedAlert{{ID: "broker_lost:2"}}}
	in = base
	in.State, in.Usual = st, usual
	in.Operation = &operationDetail{Operation: st.Op, State: "active", Defs: defs}
	out, course = liveOf(in)
	if out.Forecast == nil || out.Forecast.Late == nil || out.Forecast.Late.Since != now-3*min || len(out.Held) != 1 || *out.Now.LeadersAway != 1 {
		t.Fatalf("active: %+v %+v", out.Forecast, out.Now)
	}
	if course == nil || course.From != 10*min || course.To != now || *course.Away != 1 || len(course.Stops) != 1 || course.Stops[0] != (operations.LeaderStop{Down: now - 3*min, Leaders: 1}) {
		t.Fatalf("course: %+v", course)
	}
	// Frozen: the captures stopped, nothing is forecast.
	in.In = topo(now - 5*min)
	if out, _ = liveOf(in); !out.Stale || out.Forecast != nil || out.Ahead != nil {
		t.Fatalf("frozen: %+v", out)
	}

	// Seen without a declaration; the one back is not shown.
	in = base
	in.Seen = []seenGroupOut{
		{From: now - 5*min, Restarts: []seenRestartOut{{Broker: 2, Down: now - 5*min, State: operations.SeenDown}}},
		{From: now - 50*min, To: now - 40*min, Restarts: []seenRestartOut{{Broker: 1, State: operations.SeenChecked}}},
	}
	in.Episodes = []store.Episode{
		{ID: 1, Kind: diag.KindBrokerLost, Subject: "2", Severity: diag.Severe, Opened: now - 4*min, Notified: now - 3*min},
		{ID: 2, Kind: diag.KindOutOfISR, Items: []string{"2"}, Severity: diag.Warn, Opened: now - 4*min},
		{ID: 3, Kind: diag.KindBrokerLost, Subject: "1", Severity: diag.Severe, Opened: now - 4*min},
	}
	out, course = liveOf(in)
	if len(out.SeenOpen) != 1 || out.SeenOpen[0].Alerts != (liveAlerts{Sent: 1, Open: 2, Episode: 1}) || out.SeenOpen[0].UsualMs != 0 ||
		course == nil || course.From != now-5*min || course.Away != nil {
		t.Fatalf("seen: %+v %+v", out.SeenOpen, course)
	}

	// A broker stopped that the operation in progress does not cover is said beside it; one that it covers is its unit.
	beside := *st
	beside.Defs = []operations.UnitDef{defs[0], defs[2]}
	in.State, in.Operation = &beside, &operationDetail{Operation: st.Op, State: "active", Defs: beside.Defs}
	in.Usual = usual
	if out, course = liveOf(in); len(out.SeenOpen) != 1 || out.SeenOpen[0].UsualMs != min || course.From != 10*min {
		t.Fatalf("outside the scope: %+v", out.SeenOpen)
	}
	in.State, in.Operation = st, &operationDetail{Operation: st.Op, State: "active", Defs: defs}
	if out, _ = liveOf(in); len(out.SeenOpen) != 0 {
		t.Fatalf("a unit said twice: %+v", out.SeenOpen)
	}
}

func TestOperationsLiveRoute(t *testing.T) {
	r := rigWith(t, openCluster)
	rc := r.ready()
	var out operationsLive
	if st := r.get("/api/v1/clusters/demo/operations/live", &out); st != 200 || out.At == 0 || out.Now == nil || out.Operation != nil || out.Ended != 0 {
		t.Fatalf("nothing: %d %+v", st, out)
	}
	if st, body := r.post("/api/v1/clusters/demo/operations", opBody("machine", 2, r.clk.Now().Add(2*time.Hour).UnixMilli())); st != http.StatusCreated {
		t.Fatalf("programmed: %d %s", st, body)
	}
	out = operationsLive{}
	if r.get("/api/v1/clusters/demo/operations/live", &out); out.Operation == nil || out.Operation.State != "programmed" || len(out.Next) != 1 || len(out.Impact) != 3 || out.Course != nil {
		t.Fatalf("programmed: %+v", out)
	}
	if rc.n.Load() != 0 {
		t.Fatalf("the cluster was read %d times", rc.n.Load())
	}
	st, body := r.post("/api/v1/clusters/demo/operations", opBody("machine", 1, 0))
	if st != http.StatusCreated {
		t.Fatalf("declare: %d %s", st, body)
	}
	r.run(2) // a capture after the start, for the course
	if err := r.c.ops.Step(r.ctx); err != nil {
		t.Fatal(err)
	}
	out = operationsLive{}
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	memo := r.c.fleetNow()
	defer func() {
		if r.c.fleetNow() != memo {
			t.Error("reading the screen made a diagnosis of its own")
		}
	}()
	if r.get("/api/v1/clusters/demo/operations/live", &out); out.Operation == nil || out.Operation.State != "active" || out.Operation.Before != nil || out.Course == nil || len(out.Next) != 1 {
		t.Fatalf("active: %+v", out)
	}
}

// No alert held is told as an empty list; a follow-up not read yet tells nothing.
func TestLiveOfNothingHeld(t *testing.T) {
	for name, held := range map[string][]operations.ExpectedAlert{"read": {}, "not read": nil} {
		st := &operations.State{Op: store.Operation{ID: 1}, Held: held}
		out, _ := liveOf(liveInput{State: st})
		raw, _ := json.Marshal(out)
		if got := strings.Contains(string(raw), `"held":[]`); got != (held != nil) || held == nil && strings.Contains(string(raw), `"held"`) {
			t.Errorf("%s: %s", name, raw)
		}
	}
}

// The alert of a unit that does not come back: announced only if the operation expects it, sent only if a sending is known.
func TestLiveOfLateAlert(t *testing.T) {
	const min = int64(60_000)
	now := 100 * min
	defs := []operations.UnitDef{{ID: "2", Brokers: []int32{2}}}
	read := func(ago int64, offline int, ep *store.Episode, lost bool, silences ...store.Silence) operations.LateUnit {
		t.Helper()
		down := now - ago*min
		st := &operations.State{Op: store.Operation{ID: 1, Started: 10 * min, Parallel: 1}, Defs: defs, Within: []string{"2"}, At: now,
			Units: []store.OperationUnit{{Unit: "2", State: store.UnitDown, Down: down}}}
		if ago > 10 {
			st.Overdue = []string{"2"}
		}
		in := liveInput{Now: now, EveryMs: 30_000, State: st, Usual: &operations.Usual{DownMs: min, SyncMs: min},
			In:        diag.Input{Topology: &source.Topology{At: now}},
			Operation: &operationDetail{Operation: st.Op, State: "active", Defs: defs}, Silences: silences}
		if lost {
			in.Issues = []diag.Issue{{ID: "broker_lost:2", Kind: diag.KindBrokerLost, Subject: "2", Focus: diag.Focus{Brokers: []int32{2}}, Counts: diag.Counts{Offline: offline}}}
		}
		if ep != nil {
			in.Episodes = []store.Episode{*ep}
		}
		out, _ := liveOf(in)
		if out.Forecast == nil || out.Forecast.Late == nil {
			t.Fatalf("not late: %+v", out.Forecast)
		}
		l := *out.Forecast.Late
		l.Unit, l.Since, l.UsualMs = "", 0, 0
		return l
	}
	for name, c := range map[string]struct{ got, want operations.LateUnit }{
		"held":           {read(3, 0, nil, true), operations.LateUnit{AlertAt: now + 7*min}},
		"partition lost": {read(3, 2, nil, true), operations.LateUnit{}},
		"not diagnosed":  {read(3, 0, nil, false), operations.LateUnit{}},
		"released":       {read(15, 0, &store.Episode{ID: 7, Kind: diag.KindBrokerLost, Subject: "2", Opened: now - 14*min}, true), operations.LateUnit{ReleasedAt: now - 5*min, AlertEpisode: 7}},
		"sent":           {read(15, 0, &store.Episode{ID: 7, Kind: diag.KindBrokerLost, Subject: "2", Opened: now - 14*min, Notified: now - 4*min}, true), operations.LateUnit{AlertEpisode: 7, NotifiedAt: now - 4*min}},
		// The loss was told before the operation was declared, and is still open.
		"sent before the operation": {read(15, 0, &store.Episode{ID: 7, Kind: diag.KindBrokerLost, Subject: "2", Opened: now - 25*min, Notified: now - 20*min}, true), operations.LateUnit{AlertEpisode: 7, NotifiedAt: now - 20*min}},
		"silenced, to come":         {read(3, 0, nil, true, store.Silence{}), operations.LateUnit{}},
		"silenced, delay passed":    {read(15, 0, nil, true, store.Silence{Object: "2"}), operations.LateUnit{}},
		"silence of another":        {read(3, 0, nil, true, store.Silence{Object: "3"}), operations.LateUnit{AlertAt: now + 7*min}},
	} {
		if c.got != c.want {
			t.Errorf("%s: %+v, want %+v", name, c.got, c.want)
		}
	}
}

// An alert is told sent only when a sending of its episode is done or queued: with no channel, or every channel
// filtering it out, nobody received anything, though the engine dated it.
func TestSentOnly(t *testing.T) {
	r := newRig(t)
	st := r.server.Store()
	open := func(id string, channels []string) store.Episode {
		t.Helper()
		a := store.Alert{Cluster: "demo", ID: id, Kind: diag.KindBrokerLost, Since: 1}
		ep, err := st.EnsureEpisode(r.ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		payload := fmt.Sprintf(`{"cluster":"demo","id":%q,"phase":"start","episode":%d}`, id, ep)
		a.Notified = 2
		if err := st.NotifyAlert(r.ctx, a, channels, []byte(payload), 2); err != nil {
			t.Fatal(err)
		}
		return store.Episode{ID: ep, Notified: 2}
	}
	none, queued, done := open("none", nil), open("queued", []string{"webhook"}), open("done", nil)
	if err := st.RecordDelivery(r.ctx, done.ID, "mail", 3, ""); err != nil {
		t.Fatal(err)
	}
	got, err := sentOnly(r.ctx, st, []store.Episode{none, queued, done})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Notified != 0 || got[1].Notified != 2 || got[2].Notified != 2 {
		t.Errorf("%+v", got)
	}
}

// An alert that no channel would hear gives no hour: not to come, not released.
func TestLiveOfLateAlertNoChannel(t *testing.T) {
	const min = int64(60_000)
	now := 100 * min
	defs := []operations.UnitDef{{ID: "2", Brokers: []int32{2}}}
	read := func(untold func(*diag.Issue) bool) operations.LateUnit {
		st := &operations.State{Op: store.Operation{ID: 1, Started: 10 * min, Parallel: 1}, Defs: defs, Within: []string{"2"}, At: now,
			Units: []store.OperationUnit{{Unit: "2", State: store.UnitDown, Down: now - 3*min}}}
		in := liveInput{Now: now, EveryMs: 30_000, State: st, Usual: &operations.Usual{DownMs: min, SyncMs: min},
			In:        diag.Input{Topology: &source.Topology{At: now}},
			Operation: &operationDetail{Operation: st.Op, State: "active", Defs: defs}, Untold: untold,
			Issues: []diag.Issue{{ID: "broker_lost:2", Kind: diag.KindBrokerLost, Subject: "2", Severity: diag.Severe, Focus: diag.Focus{Brokers: []int32{2}}}}}
		out, _ := liveOf(in)
		if out.Forecast == nil || out.Forecast.Late == nil {
			t.Fatalf("not late: %+v", out.Forecast)
		}
		return *out.Forecast.Late
	}
	if l := read(nil); l.AlertAt == 0 {
		t.Errorf("no filter: the hour is told: %+v", l)
	}
	if l := read(func(*diag.Issue) bool { return true }); l.AlertAt != 0 || l.ReleasedAt != 0 {
		t.Errorf("no channel hears it: no hour: %+v", l)
	}
}
