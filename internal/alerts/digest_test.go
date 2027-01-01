package alerts

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/store"
)

func lineOf(t *testing.T, n Notification) store.Outgoing {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return store.Outgoing{Channel: "webhook", Payload: b}
}

// A start and its end in the same hour are one alert, told over; its comment and a reminder are not told.
func TestDigestStartAndEndAreOneAlertOver(t *testing.T) {
	r := newRig(t)
	lines := []store.Outgoing{
		lineOf(t, Notification{Cluster: "c", ID: "a", Kind: "lag", Severity: "warn", Phase: PhaseStart, Episode: 4, Since: 50}),
		lineOf(t, Notification{Cluster: "c", ID: "a", Kind: "lag", Severity: "warn", Phase: PhaseComment, Episode: 4}),
		lineOf(t, Notification{Cluster: "c", ID: "a", Kind: "lag", Severity: "warn", Phase: PhaseEnd, Episode: 4}),
		lineOf(t, Notification{Cluster: "c", ID: "r", Phase: PhaseReminder, Severity: "severe"}),
		lineOf(t, Notification{Cluster: "c", ID: "event:rule1", Phase: PhaseEvent, Subject: "rule1", Total: 3}),
		lineOf(t, Notification{Cluster: "c", ID: "event:rule1", Phase: PhaseEvent, Subject: "rule1", Total: 2}),
	}
	n := r.e.buildDigest(r.ctx, "webhook", "c", lines, 99)
	d := n.Digest
	if n.Phase != PhaseDigest || n.Cluster != "c" || n.Total != 1 || len(d.List) != 1 || !d.List[0].Ended || d.Ended != 1 || d.List[0].Episode != 4 {
		t.Fatalf("%+v %+v", n, d)
	}
	if len(d.Events) != 1 || d.Events[0].Rule != "rule1" || d.Events[0].N != 5 {
		t.Fatalf("events: %+v", d.Events)
	}
	if n.Severity != "warn" || n.Since != 50 {
		t.Fatalf("severity %q since %d: a dropped reminder says nothing", n.Severity, n.Since)
	}
}

// An alert that grew within the hour is told once, with the objects it has now, and with those it had when it ended.
func TestDigestTellsAnAlertThatGrewWithItsLastObjects(t *testing.T) {
	r := newRig(t)
	start := func(total int, items ...string) Notification {
		return Notification{Cluster: "c", ID: "disk_full", Kind: "disk_full", Severity: "warn", Phase: PhaseStart, Episode: 4, Items: items, Total: total}
	}
	grown := []store.Outgoing{lineOf(t, start(1, "5")), lineOf(t, start(9, "1", "3", "5"))}
	over := start(0)
	over.Phase = PhaseEnd
	for _, lines := range [][]store.Outgoing{grown, append(grown[:2:2], lineOf(t, over))} {
		n := r.e.buildDigest(r.ctx, "webhook", "c", lines, 99)
		if d := n.Digest; len(d.List) != 1 || d.List[0].Total != 9 || !slices.Equal(d.List[0].Items, []string{"1", "3", "5"}) || !strings.Contains(n.clearBody(), "(brokers 1, 3, 5 and 6 more)") {
			t.Errorf("%+v\n%s", d, n.clearBody())
		}
	}
}

// 2 000 alerts: five names, the others counted, and the 2 000 episodes in the list; the size of what is told
// does not follow the alerts.
func TestDigestOfTwoThousandAlertsNamesFive(t *testing.T) {
	r := newRig(t)
	var lines []store.Outgoing
	for i := 1; i <= 2000; i++ {
		sev, kind := "warn", "lag"
		if i%400 == 0 {
			sev, kind = "severe", "offline"
		}
		lines = append(lines, lineOf(t, Notification{Cluster: "c", ID: fmt.Sprint("a", i), Kind: kind, Severity: sev, Phase: PhaseStart, Episode: int64(i)}))
	}
	d := r.e.buildDigest(r.ctx, "webhook", "c", lines, 99).Digest
	if len(d.List) != 2000 || len(d.Top) != 5 || d.More != 1995 {
		t.Fatalf("list %d top %d more %d", len(d.List), len(d.Top), d.More)
	}
	if d.Top[0].Severity != "severe" || d.Top[4].Severity != "severe" {
		t.Fatalf("the most severe first: %+v", d.Top)
	}
	if len(d.Types) != 2 || d.Types[0].Kind != "lag" || d.Types[0].N != 1995 || d.Types[1].N != 5 {
		t.Fatalf("types: %+v", d.Types)
	}
	b, _ := json.Marshal(Digest{Types: d.Types, Top: d.Top, More: d.More})
	if len(b) > 1500 {
		t.Fatalf("what is told grows with the alerts: %d bytes", len(b))
	}
}
