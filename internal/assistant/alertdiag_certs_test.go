package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// certProblem is a problem cert_expiring as the diag package builds it: the client certificate of Koncierge
// that ends first, eight brokers that end together, and a Schema Registry that has ended.
func certProblem(now time.Time) diag.Issue {
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	day := 24 * time.Hour
	return diag.Issue{ID: "cert_expiring", Kind: diag.KindCertExpiring, Severity: diag.Severe, Total: 3, Items: []diag.Item{
		{Name: "https://registry.example:8081", Source: "registry", Subject: "CN=registry", Role: "leaf", NotAfter: ms(-2 * day), Expired: true, Severe: true},
		{Name: "/etc/koncierge/client.pem", Source: "client", Subject: "CN=koncierge-prod", Role: "leaf", NotAfter: ms(6 * day), Severe: true},
		{Name: "kafka-1:9093", Source: "broker", NotAfter: ms(20 * day), Group: &diag.CertGroup{Count: 8, Targets: []string{"kafka-1:9093", "kafka-2:9093", "kafka-3:9093"}}},
	}}
}

// The diagnosis of a certificate that ends names the nearest source, its day and what to do, in both languages.
func TestTheDiagnosisOfCertificatesThatEnd(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	iss := certProblem(now)
	for _, c := range []struct {
		lang, headline, action, fact string
	}{
		{"en", "10 certificates end soon or have ended; the nearest: Schema Registry https://registry.example:8081, ended on 2026-11-13.", "Connections to it fail until then. Renew the https certificate of that service", "Client certificate of Koncierge (CN=koncierge-prod)"},
		{"fr", "10 certificats expirent bientôt ou ont expiré ; le plus proche : Schema Registry https://registry.example:8081, a expiré le 13/11/2026.", "Les connexions qui en dépendent échouent d’ici là. Renouvelez le certificat https de ce service", "Certificat client de Koncierge (CN=koncierge-prod)"},
	} {
		dg := (&AlertDiagnoser{now: func() time.Time { return now }}).In(c.lang)
		d, err := dg.Diagnose(context.Background(), "prod", iss)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(d.Summary, c.headline) || !strings.Contains(d.Summary, c.action) {
			t.Errorf("%s: summary %q, want %q then %q", c.lang, d.Summary, c.headline, c.action)
		}
		var found bool
		for _, f := range d.Facts {
			if f.Label == c.fact && strings.Contains(f.Value, "2026") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no fact %q in %+v", c.lang, c.fact, d.Facts)
		}
	}
}

// One certificate is told alone, with its verb; the client certificate says it is read again without a restart; a group agrees in number.
func TestTheHeadlineOfOneCertificate(t *testing.T) {
	end := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC).UnixMilli()
	one := diag.Issue{Kind: diag.KindCertExpiring, Total: 1, Items: []diag.Item{{Name: "/etc/k/client.pem", Source: "client", Subject: "CN=koncierge-prod", NotAfter: end}}}
	if got, want := headline(one), "Client certificate of Koncierge (CN=koncierge-prod) ends on 2026-11-21."; got != want {
		t.Errorf("en: %q", got)
	}
	if got, want := headlineFR(one), "Certificat client de Koncierge (CN=koncierge-prod) expire le 21/11/2026."; got != want {
		t.Errorf("fr: %q", got)
	}
	if a := certAction(one, false); !strings.Contains(a, "without a restart") {
		t.Errorf("action: %q", a)
	}
	group := diag.Issue{Kind: diag.KindCertExpiring, Total: 1, Items: []diag.Item{{Name: "kafka-1:9093", Source: "broker", NotAfter: end, Group: &diag.CertGroup{Count: 8, Targets: []string{"kafka-1:9093"}}}}}
	if got, want := headline(group), "8 brokers (kafka-1:9093, …) end on 2026-11-21."; got != want {
		t.Errorf("group: %q", got)
	}
	authority := diag.Issue{Kind: diag.KindCertExpiring, Total: 1, Items: []diag.Item{{Name: "/etc/k/ca.pem", Source: "authority", NotAfter: end}}}
	if a := certAction(authority, true); !strings.Contains(a, "qu’au redémarrage") {
		t.Errorf("authority: %q", a)
	}
}
