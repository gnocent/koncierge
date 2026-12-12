package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// The preset kafka4 has the certificates of its spec, relative to its clock, and the problem says them: the
// client certificate of Koncierge near its end first after the registry that has ended, the eight brokers
// that share their end in one line. A preset without any has no problem, nor does a clock that moves on bring one.
func TestTheSimulatedCertificatesMakeTheProblem(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\n")
	r.run(2)
	p := r.certProblem()
	if p == nil || p.Severity != diag.Severe || p.Total != 6 || len(p.Items) != 6 {
		t.Fatalf("%+v", p)
	}
	day := 24 * time.Hour
	now := r.clk.Now()
	left := func(i int) time.Duration { return time.UnixMilli(p.Items[i].NotAfter).Sub(now) }
	if o := p.Items[0]; o.Source != collector.CertRegistry || !o.Expired || !o.Severe || left(0) > -2*day || left(0) < -3*day {
		t.Errorf("expired registry first: %+v", o)
	}
	if o := p.Items[1]; o.Source != collector.CertClient || o.Subject != "CN=koncierge-prod" || !o.Severe || o.Expired || left(1) < 6*day || left(1) > 7*day {
		t.Errorf("client certificate: %+v", o)
	}
	if o := p.Items[2]; o.Source != collector.CertBroker || o.Group == nil || o.Group.Count != 8 || len(o.Group.Targets) != 3 || o.Severe {
		t.Errorf("eight brokers: %+v", o)
	}
	if o := p.Items[3]; len(o.Name) < 40 || o.Source != collector.CertBroker {
		t.Errorf("long host name: %+v", o)
	}
	if o := p.Items[5]; o.Source != collector.CertAuthority || o.Role != "root" {
		t.Errorf("authority: %+v", o)
	}
	if p.WithinMs != (30 * day).Milliseconds() {
		t.Errorf("within: %d", p.WithinMs)
	}

	// the other presets have none
	plain := newRig(t)
	plain.run(2)
	if p := plain.certProblem(); p != nil {
		t.Errorf("small: %+v", p)
	}
}
