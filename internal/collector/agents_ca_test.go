package collector

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/promtext"
)

// The authority of the agents replaced on disk judges the next readings, with no restart: each cycle asks
// the targets again, and they carry the transport of the file as it is then. The agents of the brokers and
// those of the hosts follow their own file.
func TestAgentsFollowTheirFileOfAuthorities(t *testing.T) {
	oldCh := newChain(t, inDays(3650), inDays(60))
	newCh := newChain(t, inDays(3650), inDays(60))
	var cert atomic.Pointer[tls.Certificate]
	serve := func(ch *chain) {
		cert.Store(&tls.Certificate{Certificate: [][]byte{ch.leaf.Raw}, PrivateKey: ch.leafKey})
	}
	serve(oldCh)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "up 1\n") }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{*cert.Load()}, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{Certificates: []tls.Certificate{*cert.Load()}}, nil
	}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	addr := u.Host
	_, port := splitAddress(addr)

	dir := t.TempDir()
	brokersCA := pemFile(t, dir, "brokers.pem", oldCh.root)
	hostsCA := pemFile(t, dir, "hosts.pem", oldCh.root)
	at := time.Now().Add(-time.Hour)
	stamp := func(file string, n int) {
		d := at.Add(time.Duration(n) * time.Second)
		if err := os.Chtimes(file, d, d); err != nil {
			t.Fatal(err)
		}
	}
	stamp(brokersCA, 0)
	stamp(hostsCA, 0)
	cfg := config.Cluster{ID: "agents-ca", Bootstrap: []string{addr},
		Metrics: &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: port, Scheme: "https", TLS: config.ClientTLS{CAFile: brokersCA, SkipHostnameVerify: true}}},
		Hosts:   config.Hosts{Agent: config.Agent{Port: port, Scheme: "https", TLS: config.ClientTLS{CAFile: hostsCA, SkipHostnameVerify: true}}}}
	c := New(cfg, nil, nil, Options{Clock: clock.NewManual(start)})
	withTopology(c, addr)
	topo := c.Latest().Topology

	var f promtext.Fetcher // one for all the rounds, as the agents have
	defer f.Close()
	read := func(ep promtext.Endpoint) error {
		srv.CloseClientConnections()
		return f.Do(context.Background(), ep, promtext.Request{}, func(r io.Reader) error { _, err := io.Copy(io.Discard, r); return err })
	}
	both := func() (b, h error) {
		return read(c.brokerTargets(topo)[0].ep), read(c.hostTargets(topo)[0].ep)
	}
	if b, h := both(); b != nil || h != nil {
		t.Fatalf("the authorities of the files: %v, %v", b, h)
	}
	serve(newCh)
	if b, h := both(); b == nil || h == nil {
		t.Fatalf("a certificate of an authority that the files do not hold was accepted: %v, %v", b, h)
	}
	pemFile(t, dir, "brokers.pem", oldCh.root, newCh.root)
	stamp(brokersCA, 1)
	if b, h := both(); b != nil || h == nil {
		t.Fatalf("only the file of the brokers holds the new authority: %v, %v", b, h)
	}
	pemFile(t, dir, "hosts.pem", newCh.root)
	stamp(hostsCA, 1)
	if b, h := both(); b != nil || h != nil {
		t.Fatalf("the two files hold the new authority: %v, %v", b, h)
	}
}
