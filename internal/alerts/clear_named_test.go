package alerts

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// A broker is a number: the title, the reminder and the digest say the word before it, and only for brokers.
func TestABrokerIsNamedAndNotOnlyNumbered(t *testing.T) {
	for _, c := range []struct {
		n    Notification
		want string
	}{
		{Notification{Kind: "disk_full", Items: []string{"3"}, Total: 1}, "Disque presque plein (broker 3)"},
		{Notification{Kind: "disk_full", Items: []string{"3", "4"}, Total: 2}, "Disque presque plein (2 brokers)"},
		{Notification{Kind: "rule_crossed", Subject: "slow_writes", Scope: "broker", Items: []string{"5"}, Total: 1}, "Seuil franchi, écritures lentes (broker 5)"},
		{Notification{Kind: "rule_crossed", Subject: "retard", Scope: "group", Items: []string{"5"}, Total: 1}, "Seuil franchi, retard (5)"},
		{Notification{Kind: "broker_lost", Subject: "5", Items: []string{"5"}, Total: 1}, "Broker perdu, 5"},
	} {
		c.n.Cluster, c.n.Phase, c.n.Severity, c.n.Lang = "c", PhaseStart, "warn", "fr"
		if got := c.n.clearHeadline(); got != "[À surveiller] c : "+c.want {
			t.Errorf("title %q, want %q", got, c.want)
		}
	}
	list := Notification{Cluster: "c", Kind: KindReminder, Phase: PhaseReminder, Severity: "warn", At: t1230, Lang: "fr", Total: 2, Alerts: []ReminderAlert{
		{Kind: "disk_full", Severity: "warn", Items: []string{"1", "3", "5"}, Total: 7, Since: t1230},
		{Kind: "rule_crossed", Severity: "warn", Subject: "slow_writes", Scope: "broker", Items: []string{"5"}, Total: 1, Since: t1230},
	}}
	digest := Notification{Cluster: "c", Phase: PhaseDigest, Severity: "warn", Lang: "en", Digest: &Digest{Top: []DigestEntry{
		{Kind: "disk_full", Severity: "warn", Items: []string{"1", "3", "5"}, Total: 7},
		{Kind: "rule_crossed", Severity: "warn", Subject: "slow_writes", Scope: "broker", Items: []string{"5"}},
	}}}
	for _, c := range []struct{ got, want string }{
		{list.clearBody(), "Disque presque plein (brokers 1, 3, 5 et 4 de plus)"},
		{list.clearBody(), "écritures lentes (broker 5)"},
		{digest.clearBody(), "Disk almost full (brokers 1, 3, 5 and 4 more)"},
		{digest.clearBody(), "slow writes (broker 5)"},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("%q is not in\n%s", c.want, c.got)
		}
	}
	// The scope, and the total of an entry of the digest, serve the clear text only: a program that reads the message does not see them.
	for _, n := range []Notification{list, digest} {
		b, err := json.Marshal(n.rendered())
		if err != nil || strings.Contains(string(b), "scope") || n.Digest != nil && strings.Contains(string(b), `"total":7`) {
			t.Errorf("rendered: %s, %v", b, err)
		}
	}
	if list.Alerts[1].Scope != "broker" || digest.Digest.Top[1].Scope != "broker" {
		t.Error("what is rendered took the scope from the message itself")
	}
}

// What a threshold counts reaches the reminder that waits in the queue, and the digest, from the figures of its diagnosis.
func TestTheScopeOfAThresholdReachesItsReminderAndItsDigest(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(15 * time.Minute))
	r.diagnoser(func(context.Context, string, diag.Issue) (Diagnosis, error) {
		return Diagnosis{Summary: "s", Facts: []Fact{{Label: "Broker 5", Value: "1 s", Link: "/c/c/b/5"}}}, nil
	})
	slow := diag.Issue{ID: "rule_crossed:slow_writes", Kind: diag.KindRuleCrossed, Subject: "slow_writes", Severity: diag.Warn, Total: 1, Items: []diag.Item{{Name: "5"}}}
	id := r.opened(slow)
	r.clk.Advance(16 * time.Minute)
	r.tick(slow)
	r.e.Remind(r.ctx)
	lines, err := r.st.ChannelLines(r.ctx, "webhook")
	if err != nil || len(lines) != 1 {
		t.Fatalf("%d lines, %v", len(lines), err)
	}
	var n Notification
	if err := json.Unmarshal(lines[0].Payload, &n); err != nil || n.Phase != PhaseReminder || n.Alerts[0].Scope != "broker" {
		t.Fatalf("reminder: %+v, %v", n, err)
	}
	start := digestLine(t, Notification{Cluster: "c", ID: slow.ID, Episode: id, Kind: slow.Kind, Subject: slow.Subject, Severity: "warn", Phase: PhaseStart, Scope: "broker", Items: []string{"5"}, Total: 1})
	if d := r.e.buildDigest(r.ctx, "webhook", "c", append(lines[:0:0], start), r.clk.Now().UnixMilli()).Digest; len(d.Top) != 1 || d.Top[0].Scope != "broker" || d.Top[0].Total != 1 {
		t.Errorf("digest: %+v", d)
	}
}
