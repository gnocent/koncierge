package clusters

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// certEnding gives the chain of a certificate that ends at notAfter, for the notes of the collector.
func certEnding(notAfter time.Time) func() []*x509.Certificate {
	return func() []*x509.Certificate {
		return []*x509.Certificate{{Subject: pkix.Name{CommonName: "service"}, NotAfter: notAfter}}
	}
}

func (r *rig) certProblem() *diag.Issue {
	r.t.Helper()
	issues, _, err := r.c.liveIssues(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return issue(issuesOut{Items: issues}, diag.KindCertExpiring)
}

// The problem cert_expiring is worked out from what the collector read and from the thresholds, at each call:
// nothing far from its end, a warning under 30 days, severe under 7, the nearest certificate first, and it ends
// with the renewal of the last one.
func TestCertExpiringIsLiveFromTheCollectorAndTheThresholds(t *testing.T) {
	r := newRig(t)
	r.run(2)
	now := r.clk.Now()
	note := func(target string, in time.Duration) {
		r.c.coll.NoteServiceCert(collector.CertConnect, "connect:main", target, certEnding(now.Add(in)))
	}
	note("kc:8083", 31*24*time.Hour)
	if p := r.certProblem(); p != nil {
		t.Fatalf("31 days: %+v", p)
	}
	r.clk.Advance(time.Minute) // a note a minute at most for the same address
	note("kc:8083", 29*24*time.Hour)
	p := r.certProblem()
	if p == nil || p.Severity != diag.Warn || p.Total != 1 || p.Items[0].Name != "kc:8083" || p.Items[0].Source != collector.CertConnect || p.Items[0].For != "connect:main" {
		t.Fatalf("29 days: %+v", p)
	}
	first := p.Since
	if first != r.clk.Now().UnixMilli() {
		t.Errorf("since: %d, want the date of the first reading that showed it", first)
	}

	r.clk.Advance(time.Hour)
	note2 := func(target string, in time.Duration) {
		r.c.coll.NoteServiceCert(collector.CertRegistry, "registry", target, certEnding(r.clk.Now().Add(in)))
	}
	note2("sr:8081", 6*24*time.Hour)
	p = r.certProblem()
	if p == nil || p.Severity != diag.Severe || p.Total != 2 || p.Items[0].Name != "sr:8081" || p.Since != first {
		t.Fatalf("6 days: %+v (first seen %d)", p, first)
	}

	// the thresholds of the file
	w60 := config.Span(60 * 24 * time.Hour)
	s20 := config.Span(20 * 24 * time.Hour)
	r.reg.SetCertificates(config.Certificates{Warn: &w60, Severe: &s20})
	if p = r.certProblem(); p == nil || p.Severity != diag.Severe || p.Total != 2 {
		t.Fatalf("thresholds of the file: %+v", p)
	}

	// both renewed at the next readings: the problem is gone, and a new one is a new problem
	r.reg.SetCertificates(config.Certificates{})
	r.clk.Advance(time.Minute)
	note("kc:8083", 300*24*time.Hour)
	note2("sr:8081", 300*24*time.Hour)
	if p = r.certProblem(); p != nil {
		t.Fatalf("renewed: %+v", p)
	}
	r.clk.Advance(time.Hour)
	note("kc:8083", 3*24*time.Hour)
	if p = r.certProblem(); p == nil || p.Since != r.clk.Now().UnixMilli() {
		t.Fatalf("a new problem: %+v", p)
	}
}

// An expired certificate is severe, and the problem is as old as its end.
func TestCertExpiringWhenExpired(t *testing.T) {
	r := newRig(t)
	r.run(2)
	end := r.clk.Now().Add(-48 * time.Hour)
	r.c.coll.NoteServiceCert(collector.CertRegistry, "registry", "sr:8081", certEnding(end))
	p := r.certProblem()
	if p == nil || p.Severity != diag.Severe || !p.Items[0].Expired || p.Since != end.UnixMilli() {
		t.Fatalf("%+v", p)
	}
}
