package diag

import (
	"fmt"
	"testing"
	"time"
)

var certNow = time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)

const (
	certWarn   = 30 * 24 * time.Hour
	certSevere = 7 * 24 * time.Hour
)

func certIn(target string, d time.Duration) CertEnd {
	return CertEnd{Target: target, Source: "broker", Subject: "CN=" + target, Role: "leaf", NotAfter: certNow.Add(d)}
}

func certDays(n float64) time.Duration { return time.Duration(n * float64(24*time.Hour)) }

func TestCertThresholds(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   time.Duration
		want string // "" for no problem
	}{
		{"31 days", certDays(31), ""},
		{"30 days exactly", certDays(30), ""},
		{"29 days", certDays(29), Warn},
		{"7 days exactly", certDays(7), Warn},
		{"6 days", certDays(6), Severe},
		{"expired", -time.Hour, Severe},
		{"ends now", 0, Severe},
	} {
		iss, ok := CertIssue([]CertEnd{certIn("b1:9093", tc.in)}, certNow, certWarn, certSevere, 1000)
		if tc.want == "" {
			if ok {
				t.Errorf("%s: a problem: %+v", tc.name, iss)
			}
			continue
		}
		if !ok || iss.Severity != tc.want || iss.ID != KindCertExpiring || iss.Kind != KindCertExpiring || iss.Total != 1 || len(iss.Items) != 1 {
			t.Errorf("%s: %+v %v, want %s", tc.name, iss, ok, tc.want)
		}
	}
	if _, ok := CertIssue(nil, certNow, certWarn, certSevere, 0); ok {
		t.Error("no certificate, a problem")
	}
	if ItemsOf(KindCertExpiring) != "" {
		t.Error("the objects of cert_expiring are no topics and no groups")
	}
}

// The problem is as severe as its worst certificate, the nearest comes first, and the ones that are far enough are left out.
func TestCertWorstSeverityAndOrder(t *testing.T) {
	iss, ok := CertIssue([]CertEnd{
		certIn("far:9093", certDays(200)),
		certIn("warn:9093", certDays(20)),
		certIn("severe:9093", certDays(2)),
		certIn("late:9093", -certDays(3)),
		certIn("warn2:9093", certDays(10)),
	}, certNow, certWarn, certSevere, 5000)
	if !ok || iss.Severity != Severe || iss.Total != 4 {
		t.Fatalf("%+v", iss)
	}
	var names []string
	for _, it := range iss.Items {
		names = append(names, it.Name)
	}
	if fmt.Sprint(names) != "[late:9093 severe:9093 warn2:9093 warn:9093]" {
		t.Fatalf("order: %v", names)
	}
	if !iss.Items[0].Expired || iss.Items[1].Expired {
		t.Errorf("expired flags: %+v", iss.Items)
	}
	if iss.Items[1].NotAfter != certNow.Add(certDays(2)).UnixMilli() {
		t.Errorf("not_after: %d", iss.Items[1].NotAfter)
	}
	// the nearest is past: the problem is as old as its end
	if iss.Since != certNow.Add(-certDays(3)).UnixMilli() {
		t.Errorf("since an expired certificate: %d", iss.Since)
	}
	// none past: as old as it was first seen
	iss, _ = CertIssue([]CertEnd{certIn("warn:9093", certDays(20))}, certNow, certWarn, certSevere, 5000)
	if iss.Since != 5000 || iss.Severity != Warn {
		t.Errorf("since: %+v", iss)
	}
}

// 36 brokers that end at the same minute are one object that says how many they are and names the first;
// another kind of source, or another minute, is another object.
func TestCertGroupsWhatEndsTogether(t *testing.T) {
	var certs []CertEnd
	for i := 36; i >= 1; i-- {
		c := certIn(fmt.Sprintf("kafka-%02d:9093", i), certDays(12))
		c.NotAfter = c.NotAfter.Add(time.Duration(i) * time.Second) // the same minute, not the same second
		certs = append(certs, c)
	}
	certs = append(certs, CertEnd{Target: "ctl-1:9094", Source: "controller", Role: "leaf", NotAfter: certNow.Add(certDays(12))})
	other := certIn("kafka-37:9093", certDays(12)+2*time.Minute)
	certs = append(certs, other)
	iss, ok := CertIssue(certs, certNow, certWarn, certSevere, 1)
	if !ok || iss.Total != 3 || len(iss.Items) != 3 {
		t.Fatalf("%+v", iss)
	}
	var group *Item
	for i := range iss.Items {
		if iss.Items[i].Group != nil && iss.Items[i].Group.Count == 36 {
			group = &iss.Items[i]
		}
	}
	if group == nil || group.Source != "broker" || group.Name != "kafka-01:9093" || fmt.Sprint(group.Group.Targets) != "[kafka-01:9093 kafka-02:9093 kafka-03:9093]" {
		t.Fatalf("the group: %+v in %+v", group, iss.Items)
	}
	for _, it := range iss.Items {
		if it.Group != nil && it.Group.Count < 2 {
			t.Errorf("a single target names no group: %+v", it)
		}
	}
	if iss.Items[len(iss.Items)-1].Name != "kafka-37:9093" {
		t.Errorf("the farthest last: %+v", iss.Items)
	}
}

// The certificate that ends first is the one that is told: an intermediate authority that ends before the leaf.
func TestCertTellsTheIntermediate(t *testing.T) {
	c := CertEnd{Target: "kafka-1:9093", Source: "broker", Subject: "CN=Issuing CA", Role: "intermediate", NotAfter: certNow.Add(certDays(20))}
	iss, ok := CertIssue([]CertEnd{c}, certNow, certWarn, certSevere, 1)
	if !ok || iss.Items[0].Role != "intermediate" || iss.Items[0].Subject != "CN=Issuing CA" {
		t.Fatalf("%+v", iss)
	}
}

// A file says what it serves, and two files that serve different things stay apart.
func TestCertFilesKeepWhatTheyServe(t *testing.T) {
	end := certNow.Add(certDays(5))
	iss, _ := CertIssue([]CertEnd{
		{Target: "/etc/k/client.pem", Source: "client", For: "cluster", Role: "leaf", NotAfter: end},
		{Target: "/etc/k/client.pem", Source: "client", For: "registry", Role: "leaf", NotAfter: end},
	}, certNow, certWarn, certSevere, 1)
	if iss.Total != 2 || iss.Items[0].For == iss.Items[1].For {
		t.Fatalf("%+v", iss.Items)
	}
}

// At most 50 objects, the nearest, and the real total.
func TestCertCeiling(t *testing.T) {
	var certs []CertEnd
	for i := 0; i < 80; i++ {
		certs = append(certs, certIn(fmt.Sprintf("host-%02d:9093", i), certDays(10)+time.Duration(i)*time.Hour))
	}
	iss, ok := CertIssue(certs, certNow, certWarn, certSevere, 1)
	if !ok || len(iss.Items) != maxItems || iss.Total != 80 || iss.Items[0].Name != "host-00:9093" || iss.Items[49].Name != "host-49:9093" {
		t.Fatalf("%d items, total %d", len(iss.Items), iss.Total)
	}
	// the severity counts the objects that are cut too
	certs = append(certs, certIn("late:9093", -certDays(1)+0))
	certs[len(certs)-1].Source = "registry" // sorted first anyway
	if iss, _ = CertIssue(certs, certNow, certWarn, certSevere, 1); iss.Severity != Severe {
		t.Errorf("severity: %s", iss.Severity)
	}
}

// A certificate that is renewed (a far end at the next reading) leaves the problem, and the problem when it was the last.
func TestCertRenewalEndsTheProblem(t *testing.T) {
	certs := []CertEnd{certIn("a:9093", certDays(5)), certIn("b:9093", certDays(6))}
	if iss, _ := CertIssue(certs, certNow, certWarn, certSevere, 1); iss.Total != 2 {
		t.Fatalf("%+v", iss)
	}
	certs[0].NotAfter = certNow.Add(certDays(365))
	iss, ok := CertIssue(certs, certNow, certWarn, certSevere, 1)
	if !ok || iss.Total != 1 || iss.Items[0].Name != "b:9093" {
		t.Fatalf("%+v", iss)
	}
	certs[1].NotAfter = certNow.Add(certDays(365))
	if _, ok = CertIssue(certs, certNow, certWarn, certSevere, 1); ok {
		t.Fatal("nothing left, still a problem")
	}
}

// An end that is a guess (a file of authorities while no server was read) is a warning at most, expired or not.
func TestCertSoftEndIsNeverSevere(t *testing.T) {
	for name, d := range map[string]time.Duration{"near": certDays(2), "past": -certDays(3)} {
		iss, ok := CertIssue([]CertEnd{{Target: "/etc/k/ca.pem", Source: "authority", For: "cluster", Role: "root", NotAfter: certNow.Add(d), Soft: true}},
			certNow, certWarn, certSevere, 1)
		if !ok || iss.Severity != Warn || iss.Items[0].Severe {
			t.Errorf("%s: %+v", name, iss)
		}
	}
	// Next to a certain end, the problem is the certain one's.
	iss, _ := CertIssue([]CertEnd{
		{Target: "/etc/k/ca.pem", Source: "authority", Role: "root", NotAfter: certNow.Add(-certDays(3)), Soft: true},
		certIn("b1", certDays(2)),
	}, certNow, certWarn, certSevere, 1)
	if iss.Severity != Severe {
		t.Errorf("%+v", iss)
	}
}
