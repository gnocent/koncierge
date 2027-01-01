package alerts

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A channel that leaves the configuration takes what waited for it: the journal says how many messages and which, once.
func TestARemovedChannelSaysWhatIsLost(t *testing.T) {
	r := newRig(t)
	r.capRig(2)
	r.queue(PhaseStart, "warn", "before1", 1)
	r.queue(PhaseStart, "warn", "before2", 2)
	r.e.Deliver(r.ctx) // two go out and fill the cap of the hour
	if r.sentCount() != 2 {
		t.Fatalf("sent %d", r.sentCount())
	}
	for _, k := range []string{"alpha", "beta", "gamma"} {
		b, _ := json.Marshal(Notification{Cluster: "c", ID: k + ":1", Kind: k, Severity: "warn", Phase: PhaseStart, Episode: 1, At: r.clk.Now().UnixMilli()})
		if err := r.st.Enqueue(r.ctx, []string{"webhook"}, b, r.clk.Now().UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	r.e.Deliver(r.ctx) // the cap keeps the three
	if n, _, _ := r.st.Capped(r.ctx, "webhook"); n != 3 {
		t.Fatalf("kept by the cap: %d", n)
	}
	if lines, _ := r.st.ChannelLines(r.ctx, "webhook"); len(lines) != 3 {
		t.Fatalf("waiting: %d", len(lines))
	}
	cfg := r.cfg
	cfg.Webhook.URL = ""
	gone := New(cfg, r.st, r.clk, quiet())
	for range 2 {
		gone.Deliver(r.ctx)
		r.clk.Advance(time.Minute)
	}
	dropped := 0
	entries, err := r.st.AuditsOf(r.ctx, "c/", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action != "alert.dropped" {
			continue
		}
		dropped++
		var d struct {
			Channel  string
			N        int
			Messages []struct{ Kind string }
		}
		if err := json.Unmarshal(e.Details, &d); err != nil || d.Channel != "webhook" || d.N != 3 || len(d.Messages) != 3 {
			t.Errorf("details: %s %v", e.Details, err)
		}
		for i, k := range []string{"alpha", "beta", "gamma"} {
			if len(d.Messages) == 3 && d.Messages[i].Kind != k {
				t.Errorf("message %d: %s", i, e.Details)
			}
		}
	}
	if dropped != 1 {
		t.Errorf("%d lines alert.dropped: %+v", dropped, entries)
	}
	if lines, _ := r.st.ChannelLines(r.ctx, "webhook"); len(lines) != 0 {
		t.Errorf("left in the outbox: %+v", lines)
	}
}

// In repair mode the channels in force are not those of the settings: nothing waiting is given up, nothing is written.
func TestKeepRemovedKeepsWhatWaits(t *testing.T) {
	r := newRig(t)
	b, _ := json.Marshal(Notification{Cluster: "c", ID: "alpha:1", Kind: "alpha", Severity: "warn", Phase: PhaseStart, Episode: 1, At: r.clk.Now().UnixMilli()})
	if err := r.st.Enqueue(r.ctx, []string{"webhook"}, b, r.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	cfg := r.cfg
	cfg.Webhook.URL = ""
	gone := New(cfg, r.st, r.clk, quiet())
	gone.KeepRemoved()
	for range 2 {
		gone.Deliver(r.ctx)
		r.clk.Advance(time.Minute)
	}
	if lines, _ := r.st.ChannelLines(r.ctx, "webhook"); len(lines) != 1 {
		t.Errorf("kept: %d lines", len(lines))
	}
	entries, err := r.st.AuditsOf(r.ctx, "c/", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == "alert.dropped" {
			t.Errorf("written: %+v", e)
		}
	}
}

// An event has the name of its rule for subject, which is not an object; n counts the lines of the queue, not the alerts of a reminder.
func TestDroppedCountsNotificationsAndLeavesTheSubjectOfAnEvent(t *testing.T) {
	r := newRig(t)
	now := r.clk.Now().UnixMilli()
	for _, n := range []Notification{
		{Cluster: "c", ID: "r:1", Kind: "reminder", Phase: PhaseReminder, At: now, Alerts: []ReminderAlert{{Kind: "a", Subject: "x"}, {Kind: "b", Subject: "y"}, {Kind: "c", Subject: "z"}}},
		{Cluster: "c", ID: "e:1", Kind: KindEvent, Phase: PhaseEvent, Subject: "my-rule", Rule: "my-rule", EventTypes: []string{"topic_deleted"}, Items: []string{"orders"}, At: now},
	} {
		b, _ := json.Marshal(n)
		if err := r.st.Enqueue(r.ctx, []string{"webhook"}, b, now); err != nil {
			t.Fatal(err)
		}
	}
	cfg := r.cfg
	cfg.Webhook.URL = ""
	New(cfg, r.st, r.clk, quiet()).Deliver(r.ctx)
	entries, _ := r.st.AuditsOf(r.ctx, "c/", 20, 0)
	found := false
	for _, e := range entries {
		if e.Action != "alert.dropped" {
			continue
		}
		found = true
		var d struct {
			N        int
			Messages []map[string]any
		}
		if err := json.Unmarshal(e.Details, &d); err != nil || d.N != 2 || len(d.Messages) != 4 {
			t.Errorf("details: %s %v", e.Details, err)
		}
		for _, m := range d.Messages {
			if m["kind"] == "topic_deleted" && m["subject"] != nil {
				t.Errorf("an event names its rule as an object: %v", m)
			}
		}
	}
	if !found {
		t.Error("nothing written")
	}
}

// An empty digest has nothing to say: no line in the journal; the events of a digest say the phase event.
func TestDroppedSaysNothingOfAnEmptyDigestAndNamesTheEventsOfAnother(t *testing.T) {
	r := newRig(t)
	now := r.clk.Now().UnixMilli()
	for _, n := range []Notification{
		{Cluster: "empty", ID: "d:1", Kind: "digest", Phase: PhaseDigest, At: now, Digest: &Digest{}},
		{Cluster: "full", ID: "d:2", Kind: "digest", Phase: PhaseDigest, At: now, Digest: &Digest{Events: []DigestEvent{{Rule: "my-rule"}}}},
	} {
		b, _ := json.Marshal(n)
		if err := r.st.Enqueue(r.ctx, []string{"webhook"}, b, now); err != nil {
			t.Fatal(err)
		}
	}
	cfg := r.cfg
	cfg.Webhook.URL = ""
	New(cfg, r.st, r.clk, quiet()).Deliver(r.ctx)
	if es, _ := r.st.AuditsOf(r.ctx, "empty/", 20, 0); len(es) != 0 {
		t.Errorf("the empty digest is said: %+v", es)
	}
	es, _ := r.st.AuditsOf(r.ctx, "full/", 20, 0)
	if len(es) != 1 || !strings.Contains(string(es[0].Details), `"phase":"event"`) {
		t.Errorf("events of a digest: %+v", es)
	}
	if lines, _ := r.st.ChannelLines(r.ctx, "webhook"); len(lines) != 0 {
		t.Errorf("left: %+v", lines)
	}
}

// The journal names the gesture that runs, not the kind of the request, and keeps the first three objects of a message and their number.
func TestDroppedNamesTheGestureAndKeepsThreeObjects(t *testing.T) {
	away := Notification{Cluster: "c", Phase: PhaseApproval, Approval: &ApprovalInfo{ID: 3, State: ApprovalAsked, Kind: "placement.leaders", Target: "c", Gesture: "placement.leadersAway"}}
	if m := away.droppedMessages(); len(m) != 1 || m[0]["kind"] != "placement.leadersAway" {
		t.Errorf("dropped: %v", m)
	}
	if l := away.lostApproval(); l == nil || l.Kind != "placement.leadersAway" {
		t.Errorf("lost: %+v", l)
	}
	plain := Notification{Cluster: "c", Phase: PhaseApproval, Approval: &ApprovalInfo{ID: 3, State: ApprovalAsked, Kind: "topic.delete", Target: "orders"}}
	if m := plain.droppedMessages(); m[0]["kind"] != "topic.delete" {
		t.Errorf("another kind is said as it is: %v", m)
	}
	many := Notification{Cluster: "c", Kind: "topic_offline", Phase: PhaseStart, Items: []string{"a", "b", "c", "d", "e"}}
	m := many.droppedMessages()[0]
	if items, _ := m["items"].([]string); len(items) != 3 || m["total"] != 5 {
		t.Errorf("objects: %v", m)
	}
	few := Notification{Cluster: "c", Kind: "topic_offline", Phase: PhaseStart, Items: []string{"a", "b"}}
	if m := few.droppedMessages()[0]; m["total"] != nil || len(m["items"].([]string)) != 2 {
		t.Errorf("two objects: %v", m)
	}
}
