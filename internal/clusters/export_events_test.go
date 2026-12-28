package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/export"
	"koncierge/internal/store"
)

// readAll follows a stream from a cursor to its end, in pages of limit, and
// gives the events with the cursor it ended on.
func readAll(t *testing.T, f *EventFeed, stream string, from export.Cursor, limit int) ([]export.Event, export.Cursor) {
	t.Helper()
	var all []export.Event
	for {
		page, err := f.Read(context.Background(), stream, from, limit)
		if err != nil {
			t.Fatalf("%s: %v", stream, err)
		}
		if page.Skipped != 0 {
			t.Fatalf("%s: %d skipped", stream, page.Skipped)
		}
		all = append(all, page.Events...)
		from = page.Next
		if len(page.Events) < limit {
			return all, from
		}
	}
}

func idsOf(events []export.Event) []string {
	out := make([]string, len(events))
	for i, e := range events {
		out[i] = e.ID
	}
	return out
}

func byType(events []export.Event, typ string) *export.Event {
	for i := range events {
		if events[i].Type == typ {
			return &events[i]
		}
	}
	return nil
}

// what a cluster does, an operator does and an alert says reaches the export, each
// as one event with its own words, its screen and its ID.
func TestTheFeedGivesTheThreeSourcesAsEvents(t *testing.T) {
	r, reg := exportRig(t, openCluster)
	ctx := context.Background()
	st := r.server.Store()
	feed := reg.EventFeed(st)
	if got := feed.Streams(); !slices.Equal(got, []string{"history/demo", "audit", "alert"}) {
		t.Fatalf("streams: %v", got)
	}
	r.run(4)
	start := map[string]export.Cursor{}
	for _, s := range feed.Streams() {
		c, err := feed.Start(ctx, s, 0)
		if err != nil {
			t.Fatal(err)
		}
		start[s] = c
	}
	startMs := r.clk.Now().UnixMilli()

	r.apply(actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1})
	r.run(2)
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	for _, a := range []struct {
		actor, action, target string
		details               any
	}{
		{"alice", "login", "10.0.0.7", nil},
		{"alice", "messages.read", "demo/orders/0", map[string]any{"from": 0, "read": 3, "key": "customer-42", "value": "secret"}},
		{"koncierge", "alert.failed", "demo/machine_lost:kafka-b", map[string]any{"channel": "webhook", "tries": 1}},
		{"koncierge", "move.started", "demo/7", map[string]any{"partitions": 12}},
		{"bob", "action.failed.topic.delete", "demo/old", map[string]any{"error": "refused"}},
	} {
		if err := st.Audit(ctx, a.actor, a.action, a.target, a.details); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(time.Second)
	}
	eng := alerts.New(config.Alerts{MinDuration: time.Minute}, st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 2 {
		issues, known, err := r.c.liveIssues(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.Observe(ctx, "demo", issues, known); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(2 * time.Minute)
	}

	// The history: each change once, in the order of the journal, and the same
	// whatever the size of the pages.
	events, _ := readAll(t, feed, "history/demo", start["history/demo"], 1000)
	again, _ := readAll(t, feed, "history/demo", start["history/demo"], 3)
	if len(events) < 10 || !slices.Equal(idsOf(events), idsOf(again)) {
		t.Fatalf("%d events, %d in pages of 3", len(events), len(again))
	}
	seen := map[string]bool{}
	link := regexp.MustCompile(`^/c/demo/events\?at=\d+$`)
	for _, e := range events {
		if seen[e.ID] || !strings.HasPrefix(e.ID, "h:demo:2026-W44:") || e.Cluster != "demo" || e.Source != export.SourceHistory ||
			!link.MatchString(e.Link) || e.Message == "" || e.Severity == "" || e.At.Before(time.UnixMilli(startMs)) {
			t.Fatalf("event %+v", e)
		}
		seen[e.ID] = true
	}
	if e := byType(events, store.EvTopicCreated); e == nil || e.Subject != "fresh" || !strings.HasPrefix(e.Message, "topic created fresh") || e.Fields["partitions"] != "1" {
		t.Errorf("topic created: %+v", e)
	}
	if e := byType(events, store.EvBrokerLeft); e == nil || !strings.HasPrefix(e.Message, "broker left ") || e.Fields["host"] == "" || !strings.Contains(e.Message, e.Fields["host"]) {
		t.Errorf("broker left: %+v", e)
	}
	// The API is the oracle: the same changes, the same journal.
	var page struct {
		Items []struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"items"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/events?from=%d&to=%d&limit=1000", startMs, r.clk.Now().UnixMilli()), &page); status != 200 || len(page.Items) != len(events) {
		t.Fatalf("the API says %d events (status %d), the feed %d", len(page.Items), status, len(events))
	}
	for i, it := range page.Items { // newest first
		e := events[len(events)-1-i]
		if !strings.HasSuffix(e.ID, fmt.Sprintf(":%d", it.ID)) || e.Type != it.Type {
			t.Fatalf("event %d: the API says %+v, the feed %s %s", i, it, e.ID, e.Type)
		}
	}

	// The audit trail: what an operator did to a cluster is an action, the rest
	// the audit; a target that starts with a cluster says which.
	audit, _ := readAll(t, feed, "audit", start["audit"], 1000)
	if len(audit) != 6 {
		t.Fatalf("%d entries: %v", len(audit), idsOf(audit))
	}
	if again, _ := readAll(t, feed, "audit", start["audit"], 2); !slices.Equal(idsOf(audit), idsOf(again)) {
		t.Errorf("pages of 2: %v, then %v", idsOf(audit), idsOf(again))
	}
	create := byType(audit, "action.topic.create")
	if create == nil || create.Source != export.SourceAction || create.Cluster != "demo" || create.Subject != "fresh" || create.Link != "/c/demo/journal" ||
		create.Severity != "info" || create.Fields["actor"] == "" || len(create.Fields) < 2 {
		t.Errorf("action: %+v", create)
	}
	login := byType(audit, "login")
	if login == nil || login.Source != export.SourceAudit || login.Cluster != "" || login.Link != "" || login.Subject != "10.0.0.7" || login.Fields["actor"] != "alice" || login.Message != "alice: login 10.0.0.7" {
		t.Errorf("login: %+v", login)
	}
	read := byType(audit, "messages.read")
	if read == nil || read.Source != export.SourceAudit || read.Cluster != "demo" || read.Subject != "orders/0" || read.Fields["read"] != "3" {
		t.Errorf("read: %+v", read)
	}
	for _, e := range audit {
		for k, v := range e.Fields {
			if k == "key" || k == "value" || strings.Contains(v, "customer-42") || strings.Contains(v, "secret") {
				t.Errorf("what was typed to filter the messages leaves: %s=%s in %+v", k, v, e)
			}
		}
	}
	if e := byType(audit, "alert.failed"); e == nil || e.Severity != "warn" || e.Cluster != "demo" || e.Fields["channel"] != "webhook" {
		t.Errorf("alert.failed: %+v", e)
	}
	if e := byType(audit, "move.started"); e == nil || e.Source != export.SourceAction || e.Subject != "7" || e.Link != "/c/demo/moves?job=7" {
		t.Errorf("move: %+v", e)
	}
	if e := byType(audit, "action.failed.topic.delete"); e == nil || e.Source != export.SourceAction || e.Severity != "warn" {
		t.Errorf("failed action: %+v", e)
	}

	// The alerts: the phase as it would have rung, with no channel at all.
	phases, _ := readAll(t, feed, "alert", start["alert"], 1000)
	var lost *export.Event
	for i, e := range phases {
		if !strings.HasPrefix(e.ID, "n:") || e.Source != export.SourceAlert || e.Type != "alert.start" || e.Cluster != "demo" || e.Link != "/c/demo/alerts" {
			t.Errorf("phase %+v", e)
		}
		if e.Fields["alert"] == "machine_lost:kafka-b" {
			lost = &phases[i]
		}
	}
	if e := lost; e == nil || e.Severity != "severe" || e.Subject != "kafka-b" || !strings.HasPrefix(e.Message, "[severe] demo: machine_lost kafka-b") ||
		e.Fields["kind"] != "machine_lost" || e.Fields["since"] == "" {
		t.Errorf("the lost machine: %+v of %d phases", lost, len(phases))
	}

	// What the audit trail loses to its retention is counted, from the id.
	all, err := st.AuditsAfter(ctx, start["audit"].ID, 100)
	if err != nil || len(all) != 6 {
		t.Fatal(all, err)
	}
	if n, err := st.PruneAudit(ctx, all[3].Ts); err != nil || n != 3 {
		t.Fatalf("pruned %d %v", n, err)
	}
	page2, err := feed.Read(ctx, "audit", start["audit"], 100)
	if err != nil || page2.Skipped != 3 || len(page2.Events) != 3 || page2.Events[0].ID != fmt.Sprintf("a:%d", all[3].ID) {
		t.Errorf("after the pruning: skipped %d, %d events (%v)", page2.Skipped, len(page2.Events), err)
	}
	// Trails that retention emptied keep their place for the cursor, and what is
	// written next has the next id, never one that was used: it is read as new, with
	// no loss counted, and its event is not one that was sent before.
	var auditHead, alertHead int64
	for table, head := range map[string]*int64{"audit": &auditHead, "alert_event": &alertHead} {
		if err := st.Meta.QueryRow(`SELECT coalesce(max(id), 0) FROM ` + table).Scan(head); err != nil {
			t.Fatal(err)
		}
	}
	if auditHead != all[5].ID || alertHead == 0 {
		t.Fatalf("heads %d %d", auditHead, alertHead)
	}
	if _, err := st.PruneAudit(ctx, r.clk.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if page2, err = feed.Read(ctx, "audit", export.Cursor{ID: auditHead}, 100); err != nil || len(page2.Events) != 0 || page2.Next != (export.Cursor{ID: auditHead}) {
		t.Errorf("an emptied trail: %+v %v", page2, err)
	}
	if page2, err = feed.Read(ctx, "alert", export.Cursor{ID: alertHead}, 100); err != nil || len(page2.Events) != 0 || page2.Next != (export.Cursor{ID: alertHead}) {
		t.Errorf("an emptied journal: %+v %v", page2, err)
	}
	if err := st.Audit(ctx, "bob", "login", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := st.Notify(ctx, "demo", nil, []byte(`{"phase":"start","id":"later","cluster":"demo"}`), r.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if page2, err = feed.Read(ctx, "audit", export.Cursor{ID: auditHead}, 100); err != nil || page2.Skipped != 0 || len(page2.Events) != 1 ||
		page2.Events[0].ID != fmt.Sprintf("a:%d", auditHead+1) || page2.Next != (export.Cursor{ID: auditHead + 1}) {
		t.Errorf("an entry after the purge: %+v %v", page2, err)
	}
	if page2, err = feed.Read(ctx, "alert", export.Cursor{ID: alertHead}, 100); err != nil || page2.Skipped != 0 || len(page2.Events) != 1 ||
		page2.Events[0].ID != fmt.Sprintf("n:%d", alertHead+1) || page2.Next != (export.Cursor{ID: alertHead + 1}) {
		t.Errorf("a phase after the purge: %+v %v", page2, err)
	}

	// The places of the targets are kept apart.
	if _, ok, err := feed.LoadCursor(ctx, "otlp", "audit"); ok || err != nil {
		t.Fatalf("a place out of nothing: %v %v", ok, err)
	}
	if err := feed.SaveCursor(ctx, "otlp", "history/demo", export.Cursor{TS: 12, ID: 3}); err != nil {
		t.Fatal(err)
	}
	if c, ok, err := feed.LoadCursor(ctx, "otlp", "history/demo"); !ok || err != nil || c != (export.Cursor{TS: 12, ID: 3}) {
		t.Errorf("place: %+v %v %v", c, ok, err)
	}
	if _, ok, _ := feed.LoadCursor(ctx, "elastic", "history/demo"); ok {
		t.Error("the place of a target is another's")
	}
}

// A week without a change must not make a target look as if it lost events when
// its week goes: the place crosses the quiet stretch.
func TestAQuietWeekMovesThePlaceOn(t *testing.T) {
	r, reg := exportRig(t, "clusters:\n  - id: demo\n    sim: small\n")
	feed := reg.EventFeed(r.server.Store())
	r.run(6)
	cur, err := feed.Start(r.ctx, "history/demo", 0)
	if err != nil {
		t.Fatal(err)
	}
	r.run(2)
	page, err := feed.Read(r.ctx, "history/demo", cur, 100)
	if err != nil || len(page.Events) != 0 || page.Next != cur {
		t.Fatalf("a week begun: %+v %v", page, err)
	}
	r.clk.Advance(7 * 24 * time.Hour)
	r.run(2)
	last, err := r.c.hist.LastCapture(r.ctx)
	if err != nil || last == nil {
		t.Fatal(last, err)
	}
	page, err = feed.Read(r.ctx, "history/demo", cur, 100)
	// The week the test skips is a week in which nothing was read: the journal says so (collection_gap,
	// v15) and that is the one event of the week; the place goes past it, to the last capture.
	if err != nil || len(page.Events) != 1 || page.Events[0].Type != "collection_gap" || page.Skipped != 0 || page.Next.TS != last.TS {
		t.Errorf("the next week: %+v, last capture at %d (%v)", page, last.TS, err)
	}
}

// recSink keeps the events it is given, and fails when it is told to.
type recSink struct {
	mu   sync.Mutex
	ids  []string
	fail bool
}

func (*recSink) Name() string                                      { return "rec" }
func (*recSink) SendMetrics(context.Context, []export.Frame) error { return nil }
func (*recSink) Check(context.Context) error                       { return nil }
func (s *recSink) SendEvents(_ context.Context, events []export.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return &export.Error{Kind: "http_503"}
	}
	s.ids = append(s.ids, idsOf(events)...)
	return nil
}

func (s *recSink) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ids)
}

func (s *recSink) setFail(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = fail
}

// A target that goes down, then Koncierge that restarts: no event is lost, and a
// target that is well gets none twice. The runner, the feed and the stores are the
// real ones.
func TestEventsSurviveACutAndARestart(t *testing.T) {
	r, reg := exportRig(t, openCluster)
	ctx := context.Background()
	st := r.server.Store()
	feed := reg.EventFeed(st)
	cfg := config.Export{Interval: time.Minute, MaxSeries: 100_000}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r.run(4)

	launch := func(sink *recSink) (*export.Runner, func()) {
		runner := export.NewRunner(cfg, reg, r.clk, log, sink)
		runner.SetEvents(feed, feed)
		reg.SetExport(runner)
		rctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { runner.Run(rctx); close(done) }()
		return runner, func() { cancel(); <-done }
	}
	// everything the three sources hold after the first start of the target
	var starts map[string]export.Cursor
	oracle := func() []string {
		var all []string
		for _, s := range feed.Streams() {
			events, _ := readAll(t, feed, s, starts[s], 1000)
			all = append(all, idsOf(events)...)
		}
		slices.Sort(all)
		return all
	}
	// advance the clock until every event the sources hold has gone through
	deliver := func(sinks ...*recSink) {
		t.Helper()
		want := len(oracle())
		deadline := time.Now().Add(10 * time.Second)
		for {
			got := 0
			for _, s := range sinks {
				got += len(s.got())
			}
			if got >= want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d events of %d went through", got, want)
			}
			r.clk.Advance(10 * time.Second)
			time.Sleep(2 * time.Millisecond)
		}
	}
	happen := func(n int) {
		t.Helper()
		for i := range n {
			if err := st.Audit(ctx, "alice", "login", fmt.Sprintf("10.0.0.%d", i), nil); err != nil {
				t.Fatal(err)
			}
			r.clk.Advance(time.Second)
		}
	}

	first := &recSink{}
	runner, stop := launch(first)
	starts = map[string]export.Cursor{}
	for _, s := range feed.Streams() {
		s := s
		deadline := time.Now().Add(5 * time.Second)
		for {
			c, ok, err := feed.LoadCursor(ctx, "rec", s)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				starts[s] = c
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the target did not begin %s", s)
			}
			time.Sleep(time.Millisecond)
		}
	}
	if len(first.got()) != 0 {
		t.Fatalf("the target is given the past: %v", first.got())
	}

	// Events, then the target answers 503 and more come: nothing goes, and it is counted.
	r.sim.MachineDown("kafka-b")
	r.run(8)
	happen(3)
	deliver(first)
	sentBefore := len(first.got())
	first.setFail(true)
	r.sim.MachineUp("kafka-b")
	r.run(8)
	happen(5)
	for range 4 {
		r.clk.Advance(10 * time.Second)
		time.Sleep(5 * time.Millisecond)
	}
	if len(first.got()) != sentBefore {
		t.Errorf("a target that answers 503 took events: %d, then %d", sentBefore, len(first.got()))
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		sinks, _ := runner.Stats()
		if sinks[0].EventErrors > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the failures are not counted")
		}
		r.clk.Advance(10 * time.Second)
		time.Sleep(2 * time.Millisecond)
	}
	first.setFail(false)
	deliver(first)
	if got := first.got(); len(got) != len(oracle()) || len(slices.Compact(slices.Sorted(slices.Values(got)))) != len(got) {
		t.Errorf("after the cut: %d events, %d of them different, %d in the sources", len(got), len(slices.Compact(slices.Sorted(slices.Values(got)))), len(oracle()))
	}
	stop()

	// Koncierge restarts, with events that came while it was stopped.
	happen(4)
	r.sim.MachineDown("kafka-b")
	r.run(8)
	second := &recSink{}
	runner, stop = launch(second)
	defer stop()
	deliver(first, second)
	both := slices.Concat(first.got(), second.got())
	slices.Sort(both)
	if want := oracle(); !slices.Equal(both, want) {
		t.Errorf("after the restart: %d events went through, the sources hold %d", len(both), len(want))
	}
	if len(second.got()) == 0 || len(second.got()) >= len(both) {
		t.Errorf("the second run sent %d of %d: it began again from the start, or sent nothing", len(second.got()), len(both))
	}

	text := r.metrics()
	for _, want := range []string{
		fmt.Sprintf("koncierge_export_events_sent_total{target=\"rec\"} %d\n", len(second.got())),
		"koncierge_export_events_skipped_total{target=\"rec\"} 0\n",
		"koncierge_export_event_errors_total{target=\"rec\"} 0\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("/metrics lacks %q in\n%s", want, text)
		}
	}
}

// The events of the registry are worded in one line, with what says how: the version and what changed, the kind of deletion, the levels.
// A part of a broker line that the event does not have is left out, never worded as <nil>.
func TestABrokerLineLeavesOutWhatTheEventDoesNotHave(t *testing.T) {
	for _, c := range []struct{ typ, details, want string }{
		{store.EvBrokerRestarted, `{"how":"unknown"}`, "broker restarted b: left: unknown"},
		{store.EvBrokerRestarted, `{"down_ms":60000}`, "broker restarted b: away 60000 ms"},
		{store.EvBrokerRestarted, `{}`, "broker restarted b"},
		{store.EvBrokerRestarted, `{"down_ms":60000,"how":"clean"}`, "broker restarted b: away 60000 ms, left: clean"},
		{store.EvBrokerLeft, `{"how":"abrupt"}`, "broker left b: left: abrupt"},
		{store.EvBrokerLeft, `{"host":"h","port":9092}`, "broker left b: h:9092"},
	} {
		if got := historyMessage(store.Event{Type: c.typ, Subject: "b", Details: []byte(c.details)}); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.typ, c.details, got, c.want)
		}
	}
}

func TestTheEventsOfTheRegistryAreWordedForTheExport(t *testing.T) {
	for _, c := range []struct{ typ, details, want string }{
		{store.EvSchemaRegistered, `{"version":3,"id":9,"summary":{"added":1,"removed":0,"changed":2}}`, "schema.registered orders-value: version 3, id 9, +1 -0 fields, 2 changed"},
		{store.EvSchemaDeleted, `{"version":2,"permanent":true}`, "schema.deleted orders-value: version 2, for good"},
		{store.EvSchemaDeleted, `{"version":2,"permanent":false}`, "schema.deleted orders-value: version 2, softly"},
		{store.EvSchemaLevelChanged, `{"scope":"subject","from":"","to":"FULL"}`, "schema.level changed orders-value:  -> FULL (subject)"},
		{store.EvSchemaModeChanged, `{"from":"READWRITE","to":"READONLY"}`, "schema.mode changed orders-value: READWRITE -> READONLY"},
	} {
		if got := historyMessage(store.Event{Type: c.typ, Subject: "orders-value", Details: []byte(c.details)}); got != c.want {
			t.Errorf("%s: %q, want %q", c.typ, got, c.want)
		}
	}
}

// An erasure of positions is worded with its topics, its partitions and its cause.
func TestAnErasureOfPositionsIsWordedForTheExport(t *testing.T) {
	e := store.Event{Type: store.EvOffsetsRemoved, Subject: "billing", Details: []byte(`{"cause":"expired","by":"kafka","topics_total":2,"partitions_total":9}`)}
	if got, want := historyMessage(e), "offsets removed billing: 2 topics, 9 partitions, cause expired"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// A linked alert held behind its root is written to the export once, at its opening: its release
// puts the start on the channel without writing it again.
func TestAHeldLinkedAlertIsExportedOnceAtItsOpening(t *testing.T) {
	r, reg := exportRig(t, openCluster)
	ctx := context.Background()
	st := r.server.Store()
	feed := reg.EventFeed(st)
	start, err := feed.Start(ctx, "alert", 0)
	if err != nil {
		t.Fatal(err)
	}
	var told atomic.Int32 // starts of the linked alert that reached the channel
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var n alerts.Notification
		body, _ := io.ReadAll(q.Body)
		if json.Unmarshal(body, &n) == nil && n.ID == "growing_lag" && n.Phase == alerts.PhaseStart {
			told.Add(1)
		}
		w.WriteHeader(200)
	}))
	defer hook.Close()
	eng := alerts.New(config.Alerts{MinDuration: time.Minute, Webhook: config.AlertWebhook{URL: hook.URL}}, st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rack := diag.Issue{ID: "rack_lost:dc-b", Kind: diag.KindRackLost, Severity: diag.Severe, Subject: "dc-b", Total: 1, Focus: diag.Focus{Brokers: []int32{4, 5}}}
	lag := diag.Issue{ID: "growing_lag", Kind: diag.KindGrowingLag, Severity: diag.Warn, Total: 3,
		Link: &diag.LinkTo{Root: rack.ID, Touching: diag.Touching{Touch: 3, Of: 3, Complete: true}}}
	tick := func(d time.Duration, issues ...diag.Issue) {
		t.Helper()
		r.clk.Advance(d)
		if err := eng.Observe(ctx, "demo", issues, true); err != nil {
			t.Fatal(err)
		}
		eng.Deliver(ctx)
	}
	tick(0, rack)
	tick(2*time.Minute, rack)
	tick(time.Minute, rack, lag)
	tick(3*time.Minute, rack, lag)
	count := func() (starts int) {
		events, _ := readAll(t, feed, "alert", start, 1000)
		for _, e := range events {
			if e.Fields["alert"] == "growing_lag" && e.Type == "alert.start" {
				starts++
			}
		}
		return starts
	}
	if n := count(); n != 1 {
		t.Fatalf("while held: %d starts of the linked alert", n)
	}
	// It is really held: marked with its root, held on the webhook, and nothing reached the channel.
	held := func() []string {
		as, _ := st.Alerts(ctx, "demo")
		for _, a := range as {
			if a.ID == "growing_lag" {
				if a.Link.Root != rack.ID {
					t.Fatalf("not linked: %+v", a.Link)
				}
				return a.Link.Held
			}
		}
		t.Fatal("no alert growing_lag")
		return nil
	}
	if h := held(); len(h) != 1 || h[0] != "webhook" || told.Load() != 0 {
		t.Fatalf("held %v, %d starts on the channel: the test would pass without the hold", h, told.Load())
	}
	// The root ends: the linked alert, still there, is released onto the channel.
	bare := lag // without its root, Correlate draws no link
	bare.Link = nil
	tick(time.Minute, bare)
	tick(3*time.Minute, bare)
	tick(time.Minute, bare)
	if n := count(); n != 1 {
		t.Errorf("after the release: %d starts of the linked alert", n)
	}
	if h := held(); len(h) != 0 || told.Load() != 1 {
		t.Errorf("released: held %v, %d starts on the channel", h, told.Load())
	}
}

// The address of a login stays in the journal of audit: the feed of events does not carry it.
func TestTheExportLeavesOutTheAddressOfALogin(t *testing.T) {
	f := &EventFeed{reg: &Registry{}}
	e := f.auditEvent(store.AuditEntry{Actor: "alice", Action: "login", Details: []byte(`{"ip":"10.0.0.1"}`)})
	if _, ok := e.Fields["ip"]; ok || e.Fields["actor"] != "alice" {
		t.Errorf("%v", e.Fields)
	}
}
