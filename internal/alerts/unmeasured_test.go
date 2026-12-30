package alerts

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

const mutedAt = int64(1_767_000_000_000)

func mutedIssue(total int, items ...diag.Item) diag.Issue {
	return diag.Issue{ID: "rule_crossed:cpu", Kind: diag.KindRuleCrossed, Severity: diag.Severe, Subject: "cpu", Total: total, Items: items}
}

func muted(name string, at int64) diag.Item {
	return diag.Item{Name: name, Unmeasured: true, MeasuredAt: at}
}

// lastReminder is the text of the last reminder that a channel received.
func (r *rig) lastReminder() (Notification, string) {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.got) - 1; i >= 0; i-- {
		if r.got[i].Phase == PhaseReminder {
			return r.got[i], r.got[i].Text()
		}
	}
	r.t.Fatal("no reminder")
	return Notification{}, ""
}

func remindedAfter(r *rig, issues ...diag.Issue) {
	r.t.Helper()
	r.setNotify(every(15 * time.Minute))
	r.opened(issues...)
	r.clk.Advance(16 * time.Minute)
	r.tick(issues...)
	r.remind()
}

func TestAReminderSaysWhatIsNoLongerMeasured(t *testing.T) {
	date := time.UnixMilli(mutedAt).UTC().Format(time.RFC3339)
	for _, c := range []struct {
		name, want string
		iss        diag.Issue
	}{
		{"all, dated", ", not measured since " + date, mutedIssue(1, muted("4", mutedAt))},
		{"all, not dated", ", no longer measured", mutedIssue(2, muted("4", 0), muted("5", 0))},
		{"a part", ", 1 of 3 no longer measured", mutedIssue(3, muted("4", mutedAt), diag.Item{Name: "5"}, diag.Item{Name: "6"})},
		{"no object listed", "", mutedIssue(2)},
		{"all measured", "", mutedIssue(1, diag.Item{Name: "4"})},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			remindedAfter(r, c.iss)
			n, text := r.lastReminder()
			if c.want == "" {
				if strings.Contains(text, "measured") || n.Alerts[0].Unmeasured != 0 || n.Alerts[0].UnmeasuredSince != 0 {
					t.Errorf("%+v %q", n.Alerts, text)
				}
				return
			}
			if !strings.Contains(text, c.want) {
				t.Errorf("%q does not say %q", text, c.want)
			}
		})
	}
}

func TestTheMeasureThatCameBackBeforeTheSendIsNotSaid(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	r.opened(mutedIssue(1, muted("4", mutedAt)))
	r.clk.Advance(16 * time.Minute)
	r.e.Remind(r.ctx) // queued, not sent: the next pass sends it
	r.tick(mutedIssue(1, diag.Item{Name: "4"}))
	if r.count(PhaseReminder) != 1 {
		t.Fatalf("%s", r.phases())
	}
	if n, text := r.lastReminder(); n.Alerts[0].Unmeasured != 0 || strings.Contains(text, "measured") {
		t.Errorf("%+v %q", n.Alerts, text)
	}
}

func TestTheWebhookCarriesTheMeasuresAndTheDigestLeavesOutAnEndedEntry(t *testing.T) {
	r := newRig(t)
	remindedAfter(r, mutedIssue(1, muted("4", mutedAt)))
	n, _ := r.lastReminder()
	b, _ := genericBody(n)
	if !strings.Contains(string(b), `"unmeasured":1`) || !strings.Contains(string(b), `"unmeasured_since":`) {
		t.Errorf("json: %s", b)
	}
	d := &Digest{List: []DigestEntry{
		{Episode: 0, ID: "rule_crossed:cpu", Kind: diag.KindRuleCrossed, Subject: "cpu", Severity: "severe"},
		{Episode: 0, ID: "rule_crossed:cpu", Kind: diag.KindRuleCrossed, Subject: "cpu", Severity: "severe", Ended: true},
	}}
	d.summarize()
	got, err := r.e.refreshDigest(r.ctx, Notification{Cluster: "c", Phase: PhaseDigest, Digest: d}, "webhook")
	if err != nil {
		t.Fatal(err)
	}
	list := got.Digest.List
	if list[0].Unmeasured != 1 || list[0].Of != 1 || list[0].UnmeasuredSince != mutedAt || list[1].Unmeasured != 0 || list[1].UnmeasuredSince != 0 {
		t.Fatalf("%+v", list)
	}
	text := got.Text()
	if strings.Count(text, "not measured since") != 1 {
		t.Errorf("%q", text)
	}
}

func TestTheLinkOfAMeasuredAlertIsEmptyAgain(t *testing.T) {
	r := newRig(t)
	r.tick(mutedIssue(1, muted("4", mutedAt)))
	as, _ := r.st.Alerts(r.ctx, "c")
	if l := as[0].Link; l.Mute != 1 || !l.MuteAll || l.MuteAt != mutedAt {
		t.Fatalf("%+v", l)
	}
	r.tick(mutedIssue(1, diag.Item{Name: "4"}))
	as, _ = r.st.Alerts(r.ctx, "c")
	if l := as[0].Link; l.Mute != 0 || l.MuteAll || l.MuteAt != 0 {
		t.Errorf("%+v", l)
	}
}
