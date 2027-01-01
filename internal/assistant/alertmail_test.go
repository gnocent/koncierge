package assistant

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// The two courriers of the mock-up (.claude/maquettes-063.md), from the diagnosis of a real threshold and of a real mix of versions,
// to the text of the mail. The diagnosis and its plain text are the real ones; what the engine adds to the notification (announce, which
// is not reachable from here) is set by hand: the kind, subject, severity and objects of the problem, the phase (a start), the language,
// and the scope of the threshold (read by the engine from the links of the figures). The no-break spaces of French are compared as spaces.
func TestTheMailsOfTheMockUpFromTheDiagnosis(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	eng := alerts.New(config.Alerts{}, nil, clock.NewManual(time.Now()), slog.New(slog.NewTextHandler(io.Discard, nil)))
	since := int64(1767123672000)    // 2025-12-30T19:41:12Z
	sinceMix := int64(1767122879000) // 2025-12-30T19:27:59Z
	mail := func(iss diag.Issue, n alerts.Notification) string {
		d, err := b.cat.AlertDiagnoser(b.clk.Now).In("fr").Diagnose(context.Background(), "prod", iss)
		if err != nil {
			t.Fatal(err)
		}
		n.Kind, n.Subject, n.Severity, n.Phase, n.Lang, n.Total, n.Diagnosis, n.Plain = iss.Kind, iss.Subject, iss.Severity, alerts.PhaseStart, "fr", iss.Total, &d, d.Plain
		for _, it := range iss.Items {
			n.Items = append(n.Items, it.Name)
		}
		return strings.NewReplacer("\u00a0", " ", "\u202f", " ").Replace(eng.TextFor(alerts.ChannelMail, n))
	}

	lag := diag.RuleIssue("retard-commandes", "warn", diag.RuleInfo{Metric: "group.lag_messages", Op: ">", Value: 500, Unit: "messages", For: 120_000},
		[]diag.Crossing{{Object: "iot.metrics-app-0014", Value: 6088528}, {Object: "iot.orders-app-0015", Value: 1030019}, {Object: "iot.sync-app-0022", Value: 580342}, {Object: "logistics.events-app-0009", Value: 5419}})
	got := mail(lag, alerts.Notification{Cluster: "kafka-dense-01", Since: since, At: since + 120000, Scope: "group"}) // Scope is set by the engine from the figures' links
	want := `[À surveiller] kafka-dense-01 : Seuil franchi, retard-commandes (4 consumer groups)
Plus de 500 messages de retard pendant 2 min, sur 4 consumer groups.
- iot.metrics-app-0014 : 6 088 528 messages
- iot.orders-app-0015 : 1 030 019 messages
- iot.sync-app-0022 : 580 342 messages
- logistics.events-app-0009 : 5 419 messages

Depuis le 30/12 à 19:41 UTC`
	if got != want {
		t.Errorf("threshold:\n%s\nwant:\n%s", got, want)
	}

	var rels []diag.BrokerRelease
	for i := int32(1); i <= 12; i++ {
		r := diag.BrokerRelease{Broker: i, Line: "4.0", From: sinceMix}
		if i == 12 {
			r.Line = "3.9"
		}
		rels = append(rels, r)
	}
	mixed := diag.Issue{ID: diag.KindBrokersVersionsMixed, Kind: diag.KindBrokersVersionsMixed, Severity: diag.Warn, Total: 12, Counts: diag.Counts{Brokers: 12}, Releases: rels}
	for i := 1; i <= 5; i++ {
		mixed.Items = append(mixed.Items, diag.Item{Name: string(rune('0' + i))})
	}
	got = mail(mixed, alerts.Notification{Cluster: "kafka-upgrade-01", Since: sinceMix, At: sinceMix + 1000})
	want = `[À surveiller] kafka-upgrade-01 : Brokers de versions différentes (12 brokers)
Les 12 brokers ne tournent pas tous dans la même version.
- En 4.0 : 11 brokers
- En 3.9 : broker 12

Depuis le 30/12 à 19:27 UTC`
	if got != want {
		t.Errorf("versions:\n%s\nwant:\n%s", got, want)
	}
}
