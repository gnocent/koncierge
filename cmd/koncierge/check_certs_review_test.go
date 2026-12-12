package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// A file of authorities during a rotation holds the old root, which has ended, and the new one: only the
// one that serves is judged, and the old one is a line of information, not a failure.
func TestCheckJudgesAFileOfAuthoritiesByThoseThatServe(t *testing.T) {
	fixClock(t)
	old := mkChain(t, "old", inDays(-20), inDays(-20), inDays(-20))
	fresh := mkChain(t, "broker", inDays(3650), inDays(3000), inDays(200))
	pool := pemFile(t, "pool.pem", old.root.cert, fresh.root.cert)
	addr := tlsListener(t, fresh.serving())
	c := config.Cluster{ID: "c", TLS: config.TLS{Enabled: true, CAFile: pool, SkipHostnameVerify: true}}
	var out bytes.Buffer
	if ok := checkCertificates(context.Background(), c, []string{addr}, config.Certificates{}, &out); !ok {
		t.Fatalf("a root that serves nothing and has ended fails the check:\n%s", out.String())
	}
	got := certLines(out.String())
	want := []string{
		fmt.Sprintf("  ok      certificate            authority file %s: root CN=Root CA, expires %s (3650 d)", pool, day(inDays(3650))),
		fmt.Sprintf("  ok      certificate            authority file %s: unused authority root CN=Root CA, expired since %s (20 d ago)", pool, day(inDays(-20))),
		fmt.Sprintf("  ok      certificate            broker %s: CN=broker, expires %s (200 d)", addr, day(inDays(200))),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// While no server could be read, nothing says which authority serves: the file is a warning, never a failure.
func TestCheckJudgesAFileOfAuthoritiesWithoutAServerAsAWarning(t *testing.T) {
	fixClock(t)
	old := mkChain(t, "old", inDays(-20), inDays(-20), inDays(-20))
	pool := pemFile(t, "pool.pem", old.root.cert)
	c := config.Cluster{ID: "c", TLS: config.TLS{Enabled: true, CAFile: pool}}
	var out bytes.Buffer
	checkCertificates(context.Background(), c, nil, config.Certificates{}, &out)
	want := fmt.Sprintf("  warn    certificate            authority file %s: root CN=Root CA, expired since %s (20 d ago); no server read to tell which authority serves", pool, day(inDays(-20)))
	if got := certLines(out.String()); len(got) != 1 || got[0] != want {
		t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), want)
	}
}

// A server that stands on an authority that has ended is a real failure of the file.
func TestCheckFailsAFileWhoseServingAuthorityHasEnded(t *testing.T) {
	fixClock(t)
	old := mkChain(t, "broker", inDays(-20), inDays(3000), inDays(200))
	pool := pemFile(t, "pool.pem", old.root.cert)
	addr := tlsListener(t, old.serving())
	c := config.Cluster{ID: "c", TLS: config.TLS{Enabled: true, CAFile: pool, SkipHostnameVerify: true}}
	var out bytes.Buffer
	if checkCertificates(context.Background(), c, []string{addr}, config.Certificates{}, &out) {
		t.Fatal("an expired authority that signs the chain read is a failure")
	}
	if want := fmt.Sprintf("  failed  certificate            authority file %s: root CN=Root CA, expired since %s (20 d ago)", pool, day(inDays(-20))); !strings.Contains(out.String(), want) {
		t.Fatalf("missing %q in:\n%s", want, out.String())
	}
}
