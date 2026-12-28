package connect

import (
	"strings"
	"testing"
)

// The configuration names the address by a reference, so that its password is known from the trace alone.
func TestATraceLosesThePasswordOfAnAddress(t *testing.T) {
	for _, address := range []string{"mongodb://admin:S3cret@mongo:27017", "jdbc:oracle:thin:scott/S3cret@//db:1521/svc"} {
		trace := scrub("org.apache.kafka.connect.errors.ConnectException: Cannot open "+address+"\nCaused by: java.io.IOException: refused by "+address, nil)
		said := []string{trace, TraceStart(trace), Words(trace), Words("java.io.IOException: refused by " + address)}
		for _, c := range Classify(trace) {
			said = append(said, c.Line)
		}
		for _, s := range said {
			if strings.Contains(s, "S3cret") {
				t.Errorf("a secret: %q", s)
			}
		}
	}
}

// The names that end in password are those of the settings: a trace that quotes them holds no secret, even one that no setting gave.
func TestNoSecretLeavesByALongerName(t *testing.T) {
	trace := `Failed with sslpassword=aaaa1 trustStorePassword=bbbb2 sasl.jaas.config=Login required username="u" password="cccc3"; jdbc:postgresql://app:dddd4@db/x`
	got := scrub(trace, nil)
	for _, secret := range []string{"aaaa1", "bbbb2", "cccc3", "dddd4"} {
		if strings.Contains(got, secret) {
			t.Errorf("%s is in clear: %s", secret, got)
		}
	}
}
