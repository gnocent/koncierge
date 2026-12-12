package collector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/promtext"
)

// serveHTTPS serves the chain of the test over HTTP and gives the host:port.
func (ch *chain) serveHTTPS(t *testing.T) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "up 1\n") }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{ch.leaf.Raw}, PrivateKey: ch.leafKey}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return u.Host
}

func readAgent(t *testing.T, c *Cluster, ep promtext.Endpoint) {
	t.Helper()
	var f promtext.Fetcher
	defer f.Close()
	if err := f.Do(context.Background(), ep, promtext.Request{}, func(r io.Reader) error { _, err := io.Copy(io.Discard, r); return err }); err != nil {
		t.Fatal(err)
	}
}

// The ordinary readings of the agents of the brokers and of the hosts note the end of their certificate, with
// skip_hostname_verify too, under the For of their section, and a minute apart at most.
func TestTheAgentsNoteTheirCertificate(t *testing.T) {
	ch := newChain(t, inDays(3650), inDays(12))
	addr := ch.serveHTTPS(t)
	host, port := splitAddress(addr)
	clientTLS := config.ClientTLS{CAFile: pemFile(t, ch.dir, "ca.pem", ch.root), SkipHostnameVerify: true}
	clk := clock.NewManual(start)
	cfg := config.Cluster{ID: "certs-agents", Bootstrap: []string{addr},
		Metrics: &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: port, Scheme: "https", TLS: clientTLS}},
		Hosts:   config.Hosts{Agent: config.Agent{Port: port, Scheme: "https", TLS: clientTLS}}}
	c := New(cfg, nil, nil, Options{Clock: clk})
	withTopology(c, addr)
	topo := c.Latest().Topology

	bt, ht := c.brokerTargets(topo), c.hostTargets(topo)
	if len(bt) != 1 || len(ht) != 1 {
		t.Fatalf("targets: %d %d", len(bt), len(ht))
	}
	readAgent(t, c, bt[0].ep)
	readAgent(t, c, ht[0].ep)
	for _, forWhat := range []string{"agent:brokers", "agent:hosts"} {
		var got *CertState
		for _, s := range c.CertExpiries() {
			if s.Kind == CertAgent && s.For == forWhat {
				got = &s
			}
		}
		if got == nil || got.Target != addr || got.Role != "leaf" || !got.NotAfter.Equal(ch.leaf.NotAfter) || !got.Verified || !got.ReadAt.Equal(start) {
			t.Fatalf("%s (%s): %+v in %+v", forWhat, host, got, c.CertExpiries())
		}
	}

	// half a minute later nothing is noted again; a minute later it is
	clk.Advance(30 * time.Second)
	readAgent(t, c, bt[0].ep)
	if s := c.CertExpiries()[0]; !s.ReadAt.Equal(start) {
		t.Fatalf("noted again within the minute: %+v", s)
	}
	clk.Advance(31 * time.Second)
	readAgent(t, c, bt[0].ep)
	for _, s := range c.CertExpiries() {
		if s.For == "agent:brokers" && !s.ReadAt.Equal(start.Add(61*time.Second)) {
			t.Fatalf("not noted when due: %+v", s)
		}
	}
}

// An agent in clear shows no certificate, and a cluster that has no TLS keeps none.
func TestAnAgentInClearNotesNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "up 1\n") }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	_, port := splitAddress(u.Host)
	c := certCluster(t, config.Cluster{Bootstrap: []string{u.Host}, Metrics: &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: port}}})
	withTopology(c, u.Host)
	readAgent(t, c, c.brokerTargets(c.Latest().Topology)[0].ep)
	if got := c.CertExpiries(); len(got) != 0 {
		t.Fatalf("an agent in clear: %+v", got)
	}
}

// The registry and Connect note through NoteServiceCert: the chain is asked of the function only when the
// address is due, an unverified chain is not kept, and a renewed certificate replaces the old one.
func TestServiceCertsAreNotedOncePerMinute(t *testing.T) {
	clk := clock.NewManual(start)
	c := New(config.Cluster{ID: "certs-services"}, nil, nil, Options{Clock: clk})
	asked := 0
	old := newChain(t, inDays(3650), inDays(5))
	renewed := newChain(t, inDays(3650), inDays(300))
	chainOf := func(ch *chain) func() []*x509.Certificate {
		return func() []*x509.Certificate { asked++; return []*x509.Certificate{ch.leaf, ch.root} }
	}
	c.NoteServiceCert(CertRegistry, "registry", "sr:8081", chainOf(old))
	c.NoteServiceCert(CertRegistry, "registry", "sr:8081", chainOf(renewed))
	c.NoteServiceCert(CertConnect, "connect:main", "kc:8083", chainOf(old))
	if asked != 2 {
		t.Fatalf("the chain is asked once a minute by address: %d", asked)
	}
	got := c.CertExpiries()
	if len(got) != 2 || got[0].Kind != CertConnect && got[0].Kind != CertRegistry {
		t.Fatalf("%+v", got)
	}
	for _, s := range got {
		if !s.NotAfter.Equal(old.leaf.NotAfter) || !s.Verified || s.Role != "leaf" {
			t.Fatalf("%+v", s)
		}
	}
	if got[0].For == got[1].For {
		t.Fatalf("each service has its own For: %+v", got)
	}

	clk.Advance(time.Minute)
	c.NoteServiceCert(CertRegistry, "registry", "sr:8081", chainOf(renewed))
	c.NoteServiceCert(CertConnect, "connect:main", "kc:8083", func() []*x509.Certificate { return nil })
	var sr, kc CertState
	for _, s := range c.CertExpiries() {
		if s.Kind == CertRegistry {
			sr = s
		} else {
			kc = s
		}
	}
	if !sr.NotAfter.Equal(renewed.leaf.NotAfter) {
		t.Fatalf("the renewed certificate replaces the old one: %+v", sr)
	}
	if !kc.NotAfter.Equal(old.leaf.NotAfter) {
		t.Fatalf("an unverified chain keeps the last note: %+v", kc)
	}
}
