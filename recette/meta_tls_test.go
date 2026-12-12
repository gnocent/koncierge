//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// T15.2 of the v21 (recette/pass-meta.sh tls and mtls): Koncierge reads the log of the metadata through a
// listener CONTROLLER that is TLS (banc-consoles/meta/compose.tls.yaml, the certificates made by
// banc-consoles/meta/certs.sh), then through one that demands a client certificate (mTLS), with the section
// controller of the cluster: addresses, tls {enabled, ca_file, cert_file, key_file}. The oracles are those of
// TestMetaLogOnARealKafka: the time of the gesture and the first Metadata that shows the effect.
//   - tls: the listener asks nothing of the client; a topic created is an exact topic_created, within 1 s of
//     the gesture, and a controlled stop of the broker 4 an exact broker_left;
//   - mtls: the same with the certificate of Koncierge (CN=koncierge, a principal that has ClusterAction and
//     Describe and nothing else); and a Koncierge without a certificate is refused at the handshake: the reader
//     is not live, the problem metadata_log_unreadable is raised and koncierge check fails on its line controller.
func TestMetaTLSOnARealKafka(t *testing.T)  { metaTLS(t, false) }
func TestMetaMTLSOnARealKafka(t *testing.T) { metaTLS(t, true) }

// metaTLSCluster is the YAML of the cluster of the bench with a section controller in TLS; the certificate of
// Koncierge is given when withCert.
func metaTLSCluster(t *testing.T, id string, withCert bool) string {
	t.Helper()
	dir, err := filepath.Abs("../banc-consoles/meta/certs")
	if err != nil {
		t.Fatal(err)
	}
	tls := fmt.Sprintf("enabled: true, ca_file: %s", filepath.Join(dir, "ca.pem"))
	if withCert {
		tls += fmt.Sprintf(", cert_file: %s, key_file: %s", filepath.Join(dir, "koncierge.crt"), filepath.Join(dir, "koncierge.key"))
	}
	return offsCluster(id, metaPlain[:3], "topology_interval: "+metaInterval.String(), fmt.Sprintf(
		"    controller:\n      addresses: [%s]\n      tls: {%s}\n", strings.Join(metaCtl, ", "), tls))
}

func metaTLS(t *testing.T, mutual bool) {
	label := "tls"
	if mutual {
		label = "mtls"
		t.Setenv("KC_META_CLIENT_AUTH", "required")
	}
	b := metaUp(t, "compose.tls.yaml")
	r := &metaRun{t: t, b: b, ver: b.version}
	b.tool("kafka-topics.sh", "--create", "--topic", metaFollow, "--replica-assignment", "1:2:4,2:3:4,3:4:1")
	if mutual {
		// The principal of the certificate of Koncierge is "koncierge" (the mapping rule of the bench).
		b.acl(true, "koncierge", "ClusterAction", "Describe")
	}

	cluster := metaTLSCluster(t, metaID, mutual)
	out, code := offsCheck(t, cluster)
	line := regexp.MustCompile(`(?m)^  ok +controller +(.*)$`).FindStringSubmatch(out)
	if line == nil || code != 0 {
		t.Fatalf("koncierge check (%s): exit %d, no line ok controller:\n%s", label, code, out)
	}
	r.fact("%s: check exit 0, line controller: %s", label, line[1])

	srv := offsKoncierge(t, cluster)
	r.c = srv.client()
	waitDump(t, "the reader of the log to be live", 3*time.Minute, func() bool {
		st := r.state()
		return st.Log != nil && st.Log.State == "live"
	}, func() { r.dump(0) })
	r.calm(2)
	st := r.state()
	j, _ := json.Marshal(st.Log)
	r.fact("%s: the reader is live through TLS at offset %d (high watermark %d): %s", label, st.Log.Offset, st.Log.HighWatermark, j)

	r.sub("topic_created", func() {
		name := fmt.Sprintf("kc-meta-%s-%d", label, time.Now().Unix()%100000)
		before, after := r.admin(func(ctx context.Context) error {
			_, err := r.b.adm.CreateTopic(ctx, 3, 3, nil, name)
			return err
		})
		r.must(label+" topic_created", before-2000, "topic_created", name, before, after)
	})
	r.sub("broker_stop", func() { r.brokerStop(label+" broker_stop", 0) })
	if p := metaProblem(r.c, metaID); p != nil {
		t.Errorf("%s: the problem metadata_log_unreadable is raised on a reader that reads: %+v", label, *p)
	}

	if !mutual {
		return
	}
	r.sub("no_certificate", func() {
		nocert := metaTLSCluster(t, "nocert", false)
		srv := offsKoncierge(t, nocert)
		c := srv.client()
		state := func() (metaState, bool) { return metaStateOf(c, "nocert") }
		dump := func() {
			s, _ := state()
			j, _ := json.Marshal(s.Log)
			t.Logf("dump: health metadata_log without a certificate: %s", j)
		}
		var s metaState
		var p *metaIssue
		waitDump(t, "the problem metadata_log_unreadable of the Koncierge without a certificate", 2*time.Minute, func() bool {
			s, _ = state()
			p = metaProblem(c, "nocert")
			return p != nil && s.Log != nil
		}, dump)
		r.fact("mtls without a client certificate: the reader is %s, the problem metadata_log_unreadable is raised (%s, subject %q): %s; error: %s",
			s.Log.State, p.Severity, p.Subject, shorten(p.Detail, 200), shorten(s.Log.Error, 200))
		if s.Log.State == "live" {
			t.Errorf("mtls without a client certificate: the reader is live")
		}
		out, code := offsCheck(t, nocert)
		m := checkLine.FindStringSubmatch(out)
		if code == 0 || m == nil || m[1] == "ok" {
			t.Errorf("mtls without a client certificate: koncierge check exit %d, line %v:\n%s", code, m, out)
		} else {
			r.fact("mtls without a client certificate: koncierge check exit %d, line controller: %s %s", code, m[1], shorten(m[2], 200))
		}
	})
}
