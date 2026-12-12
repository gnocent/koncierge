package clusters

import (
	"encoding/json"
	"io"
	"log/slog"
	"reflect"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
	"koncierge/internal/export"
	"koncierge/internal/store"
)

// The journal says which events notified, from the tracker to the API, for the events of the page
// in one read; an event that notified nothing has no such field.
func TestTheJournalSaysWhatNotified(t *testing.T) {
	e := newEventsRig(t, createdRule, anyTopic)
	// A webhook for everyone, and one for the team that owns the topics prod.*.
	hook := config.AlertWebhook{URL: "http://127.0.0.1:1/hook"}
	e.eng = alerts.New(config.Alerts{Webhook: hook}, e.st, e.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.eng.SetTeams([]config.Team{{Name: "paiements", Topics: []string{"prod.*"}, Webhook: hook}})
	e.restart()
	e.step()
	e.record(store.EvTopicCreated, "prod.x", 1)
	e.record(store.EvTopicDeleted, "old", 1) // matches no rule
	e.step()
	e.wait(eventWindow)
	e.step()
	if len(e.told()) != 2 {
		t.Fatalf("told: %+v", e.told())
	}
	var page struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	from, to := t0.Add(-1).UnixMilli(), e.clk.Now().UnixMilli()
	if status := e.get("/api/v1/clusters/demo/events?types=topic_created,topic_deleted&limit=50&from="+itoa(from)+"&to="+itoa(to), &page); status != 200 {
		t.Fatalf("status %d", status)
	}
	if len(page.Items) != 2 {
		t.Fatalf("%d events", len(page.Items))
	}
	for _, it := range page.Items {
		var typ, subject string
		json.Unmarshal(it["type"], &typ)
		json.Unmarshal(it["subject"], &subject)
		raw, has := it["notified"]
		switch typ {
		case store.EvTopicCreated:
			var got []notifiedOut
			if !has || json.Unmarshal(raw, &got) != nil || len(got) != 2 || got[0].Rule == got[1].Rule {
				t.Errorf("topic_created %s: notified %s", subject, raw)
			}
			want := []channelOut{{Kind: "webhook"}, {Kind: "webhook", Team: "paiements"}}
			for _, n := range got {
				if !reflect.DeepEqual(n.Channels, want) {
					t.Errorf("rule %s: channels %+v, want %+v", n.Rule, n.Channels, want)
				}
			}
		case store.EvTopicDeleted:
			if subject != "old0" || has {
				t.Errorf("topic_deleted %s: notified %s", subject, raw)
			}
		}
	}

	// The export carries the notification as the event alert.event, with what it saw.
	feed := &EventFeed{st: e.st}
	page2, err := feed.Read(e.ctx, "alert", export.Cursor{}, 100)
	if err != nil || len(page2.Events) != 2 {
		t.Fatalf("export: %d events %v", len(page2.Events), err)
	}
	for _, ev := range page2.Events {
		if ev.Type != "alert.event" || ev.Source != export.SourceAlert || ev.Severity != "warn" && ev.Severity != "info" {
			t.Errorf("event %+v", ev)
		}
		if ev.Fields["rule"] != ev.Subject || ev.Fields["event_types"] != store.EvTopicCreated || ev.Fields["total"] != "1" ||
			ev.Fields["items"] != "prod.x0" || ev.Fields["since"] == "" || ev.Fields["last"] == "" {
			t.Errorf("fields of %s: %v", ev.Subject, ev.Fields)
		}
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestChannelsAreToldAsTheQueueNamesThem(t *testing.T) {
	for in, want := range map[string]channelOut{
		"webhook":                {Kind: "webhook"},
		"mail":                   {Kind: "mail"},
		"team:paiements:webhook": {Kind: "webhook", Team: "paiements"},
		"team:a:b:mail":          {Kind: "mail", Team: "a:b"},
	} {
		if got := channelOf(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", in, got, want)
		}
	}
}

// The summed-up journal marks a line with the rules that notified for its events, and how many of
// them: a burst of three is one line, and one notification.
func TestTheSummedUpJournalMarksTheLinesThatNotified(t *testing.T) {
	e := newEventsRig(t, createdRule)
	e.step()
	e.record(store.EvTopicCreated, "prod.x", 3)
	e.record(store.EvTopicDeleted, "old", 1)
	e.step()
	e.wait(eventWindow)
	e.step()
	var page struct {
		Items []struct {
			Type     string        `json:"type"`
			Count    int           `json:"count"`
			Notified []notifiedOut `json:"notified"`
		} `json:"items"`
	}
	from, to := t0.Add(-1).UnixMilli(), e.clk.Now().UnixMilli()
	if status := e.get("/api/v1/clusters/demo/events/groups?types=topic_created,topic_deleted&from="+itoa(from)+"&to="+itoa(to), &page); status != 200 {
		t.Fatalf("status %d", status)
	}
	seen := map[string]bool{}
	for _, g := range page.Items {
		seen[g.Type] = true
		switch g.Type {
		case store.EvTopicCreated:
			if g.Count != 3 || len(g.Notified) != 1 || g.Notified[0].Rule != "topics-crees" || g.Notified[0].Events != 3 {
				t.Errorf("topic_created: %+v", g)
			}
		case store.EvTopicDeleted:
			if len(g.Notified) != 0 {
				t.Errorf("topic_deleted: %+v", g)
			}
		}
	}
	if len(seen) != 2 {
		t.Errorf("lines: %+v", page.Items)
	}
}
