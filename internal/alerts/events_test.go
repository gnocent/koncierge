package alerts

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// at14 is a time of the day of the rig's clock, in milliseconds.
func at14(min, sec int) int64 {
	return time.Date(2026, 11, 1, 14, min, sec, 0, time.UTC).UnixMilli()
}

// journalEvent is an event of the journal of a cluster.
func journalEvent(typ, subject string, ts int64, details string) store.Event {
	return store.Event{Type: typ, Subject: subject, TsLo: ts - 30_000, TsHi: ts, Severity: store.SevInfo, Details: json.RawMessage(details)}
}

var (
	topicsGone  = config.EventRule{Name: "topics-prod-supprimes", Types: []string{"topic_deleted"}, Match: `^prod\.`, Severity: "severe"}
	rightsMoved = config.EventRule{Name: "changements-de-droits", Types: []string{"acl_added", "acl_removed", "topic_config_changed"}}
)

// rigOf is a rig whose engine writes in a language.
func rigOf(t *testing.T, lang string) *rig {
	r := newRig(t)
	r.e.SetLanguage(lang)
	return r
}

// An event of the journal is one notification, said in one line, to the global channels, and the
// payload keeps the shape of the others with the phase event.
func TestAnEventIsOneNotificationInOneLine(t *testing.T) {
	r := rigOf(t, "fr")
	// What alerts.exclude lists are kinds of problems: it does not hold back an event.
	r.e.cfg.Exclude = append(r.e.cfg.Exclude, KindEvent)
	ev := journalEvent("topic_deleted", "prod.paiements.ordres-v2", at14(2, 11), `{"by":"outside"}`)
	if queued, err := r.e.NotifyEvents(r.ctx, "prod-dc1", topicsGone, []store.Event{ev}); err != nil || !queued {
		t.Fatalf("queued %v, %v", queued, err)
	}
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "event:topics-prod-supprimes:event" {
		t.Fatalf("received: %q", got)
	}
	n := r.got[0]
	if n.Cluster != "prod-dc1" || n.Severity != "severe" || n.Rule != "topics-prod-supprimes" || n.Kind != KindEvent || n.Total != 1 ||
		len(n.Items) != 1 || n.Items[0] != "prod.paiements.ordres-v2" || len(n.EventTypes) != 1 || n.EventTypes[0] != "topic_deleted" ||
		n.Since != at14(2, 11) || n.Last != at14(2, 11) || n.By != "outside" || n.At != r.clk.Now().UnixMilli() {
		t.Errorf("notification: %+v", n)
	}
	const line = "[prod-dc1] Topic prod.paiements.ordres-v2 supprimé à 14:02 UTC, hors de Koncierge"
	if got := n.Text(); got != line {
		t.Errorf("text: %q", got)
	}
	if got := n.Headline(); got != line {
		t.Errorf("headline (the subject of the mail): %q", got)
	}
	// The journal the export reads has it with the same shape, and its fields.
	rows, err := r.st.AlertEventsAfter(r.ctx, 0, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("journal: %v %v", rows, err)
	}
	var raw map[string]any
	if err := json.Unmarshal(rows[0].Payload, &raw); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{"phase": "event", "rule": "topics-prod-supprimes", "cluster": "prod-dc1", "severity": "severe", "total": 1.0, "by": "outside", "lang": "fr"} {
		if raw[k] != want {
			t.Errorf("payload %s: %v, want %v", k, raw[k], want)
		}
	}
	for _, k := range []string{"id", "kind", "since", "at", "last", "items", "event_types"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("payload has no %s: %v", k, raw)
		}
	}
	// In English, with no origin the line says none.
	r = rigOf(t, "")
	ev.Details = nil
	if _, err := r.e.NotifyEvents(r.ctx, "prod-dc1", topicsGone, []store.Event{ev}); err != nil {
		t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	if got := r.got[0].Text(); got != "[prod-dc1] Topic prod.paiements.ordres-v2 deleted at 14:02 UTC" {
		t.Errorf("english: %q", got)
	}
}

// A burst of 400 events of a rule is one notification: the count, three names, the two dates.
func TestABatchOf400EventsIsOneNotification(t *testing.T) {
	r := rigOf(t, "fr")
	var batch []store.Event
	for i := range 400 {
		name := fmt.Sprintf("prod.t%03d", i)
		if i < 3 {
			name = "prod." + string(rune('a'+i))
		}
		batch = append(batch, journalEvent("topic_created", name, at14(2, 0)+int64(i)*200, ""))
	}
	rule := config.EventRule{Name: "nouveaux-topics", Types: []string{"topic_created"}}
	if _, err := r.e.NotifyEvents(r.ctx, "prod-dc1", rule, batch); err != nil {
		t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "event:nouveaux-topics:event" {
		t.Fatalf("received: %q", got)
	}
	if got := r.journal(); got != "event:nouveaux-topics:event" {
		t.Errorf("journal: %q", got)
	}
	n := r.got[0]
	if n.Total != 400 || strings.Join(n.Items, " ") != "prod.a prod.b prod.c" || n.Severity != "warn" || n.Since != at14(2, 0) || n.Last != at14(2, 0)+399*200 {
		t.Errorf("notification: %+v", n)
	}
	if got, want := n.Text(), "[prod-dc1] 400 topics créés entre 14:02 et 14:03 UTC : prod.a, prod.b, prod.c et 397 autres"; got != want {
		t.Errorf("text: %q, want %q", got, want)
	}
	r.e.lang = "en"
	n.Lang = "en"
	if got, want := n.Text(), "[prod-dc1] 400 topics created between 14:02 and 14:03 UTC: prod.a, prod.b, prod.c and 397 others"; got != want {
		t.Errorf("english: %q, want %q", got, want)
	}
	// Events of several types of a rule say it, and so does a type that has no sentence of its own.
	mixed := Notification{Cluster: "c", Phase: PhaseEvent, Total: 5, Items: []string{"x"}, EventTypes: []string{"acl_added", "topic_config_changed"}, Since: at14(5, 0), Last: at14(5, 20), Lang: "fr"}
	if got, want := mixed.Text(), "[c] 5 événements (acl_added, topic_config_changed) à 14:05 UTC : x et 4 autres"; got != want {
		t.Errorf("mixed: %q, want %q", got, want)
	}
	other := Notification{Cluster: "c", Phase: PhaseEvent, Total: 1, Items: []string{"3"}, EventTypes: []string{"leader_changed"}, Since: at14(5, 0), Last: at14(5, 0)}
	if got, want := other.Text(), "[c] Event leader_changed: 3 at 14:05 UTC"; got != want {
		t.Errorf("no sentence: %q, want %q", got, want)
	}
}

// The teams that own a topic or a group of the events hear it on top of the global channels, whatever
// the objects the notification names: the owner of the 400th is told too.
func TestAnEventGoesToTheTeamThatOwnsItsTopic(t *testing.T) {
	r := rigOf(t, "en")
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	rule := config.EventRule{Name: "gone", Types: []string{"topic_deleted", "group_deleted"}}

	// A topic that nobody owns: the global channel only.
	r.notify("c", rule, journalEvent("topic_deleted", "clickstream", at14(1, 0), ""))
	if g, p := r.phases(), team.phases(); g != "event:gone:event" || p != "" {
		t.Fatalf("global %q, team %q", g, p)
	}
	// The topic of the team.
	r.notify("c", rule, journalEvent("topic_deleted", "payments.in", at14(2, 0), ""))
	if g, p := r.phases(), team.phases(); g != "event:gone:event event:gone:event" || p != "event:gone:event" {
		t.Fatalf("global %q, team %q", g, p)
	}
	// Its group, and a batch whose owned topic is far past the three it names.
	r.notify("c", rule, journalEvent("group_deleted", "payments-svc", at14(3, 0), ""))
	batch := []store.Event{}
	for i := range 50 {
		batch = append(batch, journalEvent("topic_deleted", fmt.Sprintf("scratch.%d", i), at14(4, i), ""))
	}
	batch = append(batch, journalEvent("topic_deleted", "payments.out", at14(4, 59), ""))
	r.notify("c", rule, batch...)
	if p := team.phases(); p != "event:gone:event event:gone:event event:gone:event" {
		t.Errorf("team: %q", p)
	}
	if n := team.got[2]; n.Total != 51 || len(n.Items) != 3 || n.Items[2] != "scratch.2" {
		t.Errorf("the batch: %+v", n)
	}
	// A broker is no topic: a pattern that matches everything does not make it the team's.
	r.e.SetTeams([]config.Team{{Name: "all", Topics: []string{`.`}, Groups: []string{`.`}, Webhook: config.AlertWebhook{URL: team.URL}}})
	before := len(team.got)
	r.notify("c", config.EventRule{Name: "brokers", Types: []string{"broker_left"}}, journalEvent("broker_left", "3", at14(6, 0), ""))
	if len(team.got) != before {
		t.Errorf("a broker reached a team: %d", len(team.got)-before)
	}
}

// Three events about one object name one object, not "orders and 2 others".
func TestEventsAboutOneObjectAreCountedOnce(t *testing.T) {
	n := Notification{Cluster: "c", Phase: PhaseEvent, Total: 3, Objects: 1, Items: []string{"orders"}, EventTypes: []string{"topic_config_changed"}, Since: at14(5, 0), Last: at14(5, 0), Lang: "fr"}
	if got, want := n.Text(), "[c] 3 configurations de topic modifiées à 14:05 UTC : orders"; got != want {
		t.Errorf("fr: %q, want %q", got, want)
	}
	n.Lang = "en"
	if got, want := n.Text(), "[c] 3 changes of the configuration of a topic at 14:05 UTC: orders"; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
	if got := templateValues(n)["Objets_liste"]; got != "orders" {
		t.Errorf("template: %q", got)
	}
	// A message queued before the count existed keeps counting events.
	n.Objects = 0
	if got := templateValues(n)["Objets_liste"]; got != "orders and 2 more" {
		t.Errorf("without objects: %q", got)
	}
	// The count comes from the events themselves.
	rule := config.EventRule{Name: "r", Types: []string{"topic_config_changed"}}
	e := &Engine{lang: "fr"}
	got := e.eventNotification("c", rule, []store.Event{
		journalEvent("topic_config_changed", "orders", at14(5, 0), ""), journalEvent("topic_config_changed", "orders", at14(5, 1), ""), journalEvent("topic_config_changed", "orders", at14(5, 2), ""),
	}, at14(6, 0))
	if got.Objects != 1 || got.Total != 3 || strings.Join(got.Items, " ") != "orders" {
		t.Errorf("%+v", got)
	}
}

// notify queues the events of a rule and sends what is due.
func (r *rig) notify(cluster string, rule config.EventRule, events ...store.Event) bool {
	r.t.Helper()
	queued, err := r.e.NotifyEvents(r.ctx, cluster, rule, events)
	if err != nil {
		r.t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
	return queued
}

// A silence that runs holds the notification back, and it is not sent when the silence ends; one on
// an object holds back the events of that object only.
func TestASilenceHoldsAnEventBackForGood(t *testing.T) {
	r := rigOf(t, "en")
	until := r.clk.Now().Add(time.Hour).UnixMilli()
	id, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Until: until, Author: "me"})
	if err != nil {
		t.Fatal(err)
	}
	ev := journalEvent("topic_deleted", "prod.a", at14(2, 0), "")
	if r.notify("c", topicsGone, ev) {
		t.Errorf("queued under a silence of the cluster")
	}
	// Another cluster is not covered.
	if !r.notify("other", topicsGone, ev) {
		t.Errorf("the silence of a cluster holds the events of another")
	}
	if err := r.st.LiftSilence(r.ctx, id); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(2 * time.Hour)
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "event:topics-prod-supprimes:event" { // the one of the other cluster
		t.Errorf("received: %q", got)
	}
	if got := r.journal(); got != "event:topics-prod-supprimes:event" {
		t.Errorf("journal: %q", got)
	}

	// A silence of a topic: its events are left out of the batch, the others go.
	r = rigOf(t, "en")
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "prod.a", Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "me"}); err != nil {
		t.Fatal(err)
	}
	if r.notify("c", topicsGone, journalEvent("topic_deleted", "prod.a", at14(2, 0), "")) {
		t.Errorf("queued for a topic under a silence")
	}
	r.notify("c", topicsGone, journalEvent("topic_deleted", "prod.a", at14(2, 0), ""), journalEvent("topic_deleted", "prod.b", at14(2, 5), ""))
	if len(r.got) != 1 || r.got[0].Total != 1 || r.got[0].Items[0] != "prod.b" {
		t.Errorf("received: %+v", r.got)
	}
	// The silence of a topic covers its partitions' events.
	if r.notify("c", config.EventRule{Name: "isr", Types: []string{"isr_shrunk"}}, journalEvent("isr_shrunk", "prod.a/3", at14(3, 0), "")) {
		t.Errorf("queued for a partition of a topic under a silence")
	}
}

// An event is not an alert: no row of the alerts of the cluster, nothing to end, and the
// observation of the problems leaves it as it is.
func TestAnEventLeavesNoAlertBehind(t *testing.T) {
	r := rigOf(t, "en")
	r.notify("c", topicsGone, journalEvent("topic_deleted", "prod.a", at14(2, 0), ""))
	r.tick() // the engine reads the problems of the cluster: none
	r.clk.Advance(time.Hour)
	r.tick()
	known, err := r.st.Alerts(r.ctx, "c")
	if err != nil || len(known) != 0 {
		t.Errorf("alerts: %v %v", known, err)
	}
	if got := r.phases(); got != "event:topics-prod-supprimes:event" {
		t.Errorf("received: %q (no end)", got)
	}
	// Nothing to notify is nothing queued.
	if r.notify("c", topicsGone) {
		t.Errorf("queued with no event")
	}
}

// A silence is judged at the date of the event, not at the time of the sending: an event that happened under a
// silence that ended before the batch was sent is still held back, and one that happened before a silence
// began is sent while the silence runs.
func TestASilenceIsJudgedAtTheDateOfTheEvent(t *testing.T) {
	r := rigOf(t, "en")
	t0 := r.clk.Now().UnixMilli()
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Until: t0 + 10*60_000, Author: "me"}); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(20 * time.Minute) // the batch is sent when the silence is over
	if r.notify("c", topicsGone, journalEvent("topic_deleted", "prod.a", t0+5*60_000, "")) {
		t.Errorf("an event of the silence was sent when it ended")
	}

	r = rigOf(t, "en")
	t0 = r.clk.Now().UnixMilli()
	r.clk.Advance(10 * time.Minute)
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "me"}); err != nil {
		t.Fatal(err)
	}
	if !r.notify("c", topicsGone, journalEvent("topic_deleted", "prod.a", t0+60_000, "")) {
		t.Errorf("an event from before the silence was lost")
	}
}

// An erased position is about a group: its team hears it, and a by that is neither Koncierge nor outside ("kafka") is an
// unknown origin for a rule of events.
func TestAnErasureOfPositionsGoesToTheTeamOfTheGroupAndKafkaIsNoOrigin(t *testing.T) {
	r := rigOf(t, "en")
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	rule := config.EventRule{Name: "erased", Types: []string{"offsets_removed"}}
	ev := journalEvent("offsets_removed", "payments-svc", at14(1, 0), `{"cause":"expired","by":"kafka"}`)
	if kind, name := eventObject(ev.Type, ev.Subject); kind != "group" || name != "payments-svc" {
		t.Fatalf("object: %q %q", kind, name)
	}
	if by := eventBy(ev); by != "" {
		t.Errorf("by kafka read as %q", by)
	}
	if by := eventBy(journalEvent("offsets_removed", "g", at14(1, 0), `{"by":"koncierge"}`)); by != "koncierge" {
		t.Errorf("by koncierge read as %q", by)
	}
	r.notify("c", rule, ev)
	if g, p := r.phases(), team.phases(); g != "event:erased:event" || p != "event:erased:event" {
		t.Errorf("global %q, team %q", g, p)
	}
}
