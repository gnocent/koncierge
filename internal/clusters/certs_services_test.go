package clusters

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/connect"
	"koncierge/internal/registry"
)

// The ordinary https answers of the registry and of Connect reach the certificates of the collector of the
// cluster, under the For of each; a client that is not watched, or in clear, notes nothing.
func TestTheRegistryAndConnectNoteTheirCertificate(t *testing.T) {
	answer := func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/connectors") {
			w.Write([]byte("{}"))
		} else {
			w.Write([]byte("[]"))
		}
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(answer))
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	tls := config.ClientTLS{CAFile: ca, SkipHostnameVerify: true}
	sr, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}, TLS: tls}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cn, err := connect.New(config.Connect{Name: "main", URLs: []string{srv.URL}, TLS: tls}, nil)
	if err != nil {
		t.Fatal(err)
	}
	clear := httptest.NewServer(http.HandlerFunc(answer))
	defer clear.Close()
	other, _ := connect.New(config.Connect{Name: "plain", URLs: []string{clear.URL}}, nil)

	cfg := config.Cluster{ID: "certs-services"}
	c := &Cluster{Cfg: cfg, coll: collector.New(cfg, nil, nil, collector.Options{}), schemas: sr,
		connects: []*connectCluster{{cfg: config.Connect{Name: "main"}, client: cn}, {cfg: config.Connect{Name: "plain"}, client: other}, {cfg: config.Connect{Name: "broken"}}}}
	c.watchServiceCerts()

	ctx := context.Background()
	if _, err := sr.Subjects(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.Connectors(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Connectors(ctx); err != nil {
		t.Fatal(err)
	}
	got := map[string]collector.CertState{}
	for _, s := range c.coll.CertExpiries() {
		got[s.For] = s
	}
	if len(got) != 2 {
		t.Fatalf("the registry and the connect in TLS only: %+v", c.coll.CertExpiries())
	}
	for forWhat, kind := range map[string]string{"registry": collector.CertRegistry, "connect:main": collector.CertConnect} {
		s, ok := got[forWhat]
		if !ok || s.Kind != kind || s.Target != srv.Listener.Addr().String() || !s.NotAfter.Equal(srv.Certificate().NotAfter) || !s.Verified {
			t.Fatalf("%s: %+v", forWhat, s)
		}
	}
}
