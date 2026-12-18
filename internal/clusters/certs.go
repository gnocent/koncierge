package clusters

import (
	"crypto/x509"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/restclient"
	"koncierge/internal/sim"
)

// certProblem is what a cluster keeps for the problem cert_expiring: the thresholds of alerts.certificates
// and when the problem was first seen.
type certProblem struct {
	cfg atomic.Pointer[config.Certificates] // nil: the defaults

	mu    sync.Mutex
	since int64 // Unix ms of the first reading that showed the problem; 0 while there is none
}

// SetCertificates gives every cluster alerts.certificates: how long before its end a certificate is a
// warning, and a severe one. Without it the defaults of the file hold.
func (r *Registry) SetCertificates(t config.Certificates) {
	for _, c := range r.list {
		c.certProblem.cfg.Store(&t)
	}
}

func (c *Cluster) certThresholds() (warn, severe time.Duration) {
	var t config.Certificates
	if p := c.certProblem.cfg.Load(); p != nil {
		t = *p
	}
	return t.WarnBefore(), t.SevereBefore()
}

// certIssue is the problem cert_expiring of the cluster, worked out at each call from the certificates
// that the collector last read and the thresholds of the configuration; nothing when none is near its end.
// It does not wait for a reading of the cluster: a certificate that has ended is the reason there is none.
func (c *Cluster) certIssue() []diag.Issue {
	if c.coll == nil {
		return nil
	}
	now := time.Now()
	if c.clk != nil {
		now = c.clk.Now()
	}
	certs := c.coll.CertExpiries()
	list := make([]diag.CertEnd, 0, len(certs))
	for _, s := range certs {
		list = append(list, diag.CertEnd{Target: s.Target, Source: s.Kind, For: s.For, Subject: s.Subject, Role: s.Role, NotAfter: s.NotAfter, Soft: s.Soft})
	}
	warn, severe := c.certThresholds()
	iss, ok := diag.CertIssue(list, now, warn, severe, 0)
	if !ok {
		c.certSeen(now, false)
		return nil
	}
	if iss.Since == 0 { // none has ended: as old as the first reading that showed it
		iss.Since = c.certSeen(now, true)
	}
	return []diag.Issue{iss}
}

// certSeen gives when the problem was first seen, and forgets it when the problem is gone, so that the next
// one is a new one. open says that the problem exists now.
func (c *Cluster) certSeen(now time.Time, open bool) int64 {
	c.certProblem.mu.Lock()
	defer c.certProblem.mu.Unlock()
	if !open {
		c.certProblem.since = 0
		return 0
	}
	if c.certProblem.since == 0 {
		c.certProblem.since = now.UnixMilli()
	}
	return c.certProblem.since
}

// watchServiceCerts has the https answers of the registry and of the Connect clusters of the cluster note the
// end of their certificate in the state of its collector, with no request of their own.
func (c *Cluster) watchServiceCerts() {
	if c.coll == nil {
		return
	}
	if c.schemas != nil {
		c.schemas.OnCert(c.noteServiceCert(collector.CertRegistry, "registry"))
	}
	for _, cc := range c.connects {
		if cc.client != nil {
			cc.client.OnCert(c.noteServiceCert(collector.CertConnect, "connect:"+cc.cfg.Name))
		}
	}
}

func (c *Cluster) noteServiceCert(kind, forWhat string) restclient.CertSeen {
	return func(addr string, chain func() []*x509.Certificate) {
		c.coll.NoteServiceCert(kind, forWhat, addr, chain)
	}
}

// simCertStates are the certificates of a simulated cluster, as the collector reads them from a real one.
func simCertStates(ends []sim.CertEnd, now time.Time) []collector.CertState {
	out := make([]collector.CertState, 0, len(ends))
	for _, e := range ends {
		out = append(out, collector.CertState{Target: e.Target, Kind: e.Source, For: e.For, Subject: e.Subject, Role: e.Role,
			NotAfter: e.NotAfter, ReadAt: now, Verified: e.Source != collector.CertClient && e.Source != collector.CertAuthority})
	}
	return out
}

// SetMetricsToken makes /metrics require this bearer token; empty: it stays open.
func (r *Registry) SetMetricsToken(token string) { r.metricsToken = token }
