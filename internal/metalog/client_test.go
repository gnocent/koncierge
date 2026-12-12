package metalog

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// What a refused authentication or handshake looks like, wherever franz-go and Go put it.
func TestAuthFailureIsToldFromACut(t *testing.T) {
	t.Parallel()
	wrap := func(err error) error {
		return fmt.Errorf("fetch: %w", &transportError{fmt.Errorf("unable to dial: %w", err)})
	}
	for name, err := range map[string]error{
		"wrong password":       wrap(fmt.Errorf("%w: invalid credentials", kerr.SaslAuthenticationFailed)),
		"mechanism refused":    wrap(kerr.UnsupportedSaslMechanism),
		"illegal sasl state":   wrap(kerr.IllegalSaslState),
		"unknown authority":    wrap(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}),
		"unknown authority 2":  wrap(x509.UnknownAuthorityError{}),
		"expired certificate":  wrap(x509.CertificateInvalidError{Reason: x509.Expired}),
		"wrong host name":      wrap(x509.HostnameError{Certificate: &x509.Certificate{}, Host: "a"}),
		"not a TLS server":     wrap(tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}),
		"alert in handshake":   wrap(tls.AlertError(42)),
		"alert after it":       wrap(&net.OpError{Op: "remote error", Err: errors.New("tls: bad certificate")}),
		"not wrapped, as read": kerr.SaslAuthenticationFailed,
	} {
		if !authFailure(err) {
			t.Errorf("%s: %v is not seen as an authentication failure", name, err)
		}
	}
	for name, err := range map[string]error{
		"nil":               nil,
		"eof":               wrap(io.EOF),
		"first read eof":    wrap(&kgo.ErrFirstReadEOF{}),
		"refused":           wrap(&net.OpError{Op: "dial", Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}),
		"step ran out":      wrap(os.ErrDeadlineExceeded),
		"not the leader":    wrap(kerr.NotLeaderForPartition),
		"no right":          fmt.Errorf("fetch: %w", kerr.ClusterAuthorizationFailed),
		"fenced":            fmt.Errorf("fetch: %w", kerr.FencedLeaderEpoch),
		"a dial that fails": wrap(&net.OpError{Op: "dial", Err: errors.New("no route to host")}),
	} {
		if authFailure(err) {
			t.Errorf("%s: %v is seen as an authentication failure", name, err)
		}
	}
	// it does not move the reader to another address
	if moves(wrap(kerr.SaslAuthenticationFailed)) || moves(wrap(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}})) {
		t.Error("an authentication failure moves the reader")
	}
	if !moves(wrap(io.EOF)) {
		t.Error("a cut does not move the reader")
	}
}

// The client of the reader and that of the probe keep franz-go's loop of metadata
// refreshes, which asks a controller for a Metadata that it does not serve, opens a
// connection for it (ApiVersions, SASL) and tries again every MetadataMinAge: the
// options push it to the hour, the longest that franz-go accepts.
func TestTheClientsDoNotRefreshMetadataButOnceAnHour(t *testing.T) {
	t.Parallel()
	cl, err := kgo.NewClient(clientOpts([]kgo.Opt{kgo.SeedBrokers("127.0.0.1:1"), kgo.MetadataMaxAge(time.Minute), kgo.MetadataMinAge(time.Second)})...)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if got := cl.OptValue(kgo.MetadataMaxAge); got != time.Hour {
		t.Errorf("metadata max age %v, want an hour", got)
	}
	if got := cl.OptValue(kgo.MetadataMinAge); got != time.Hour {
		t.Errorf("metadata min age %v, want an hour", got)
	}
}

// A controller that is not available yet, as a quorum that elects its leader answers (seen on 4.4.0
// when the leader of the quorum restarts), is asked again elsewhere: it is not a failure of the reading.
func TestAnElectionInProgressTurnsToAnotherAddress(t *testing.T) {
	t.Parallel()
	for _, err := range []error{
		fmt.Errorf("describe quorum: %w", kerr.BrokerNotAvailable),
		fmt.Errorf("describe quorum: %w", kerr.LeaderNotAvailable),
		fmt.Errorf("fetch at offset 3: %w", kerr.NotLeaderForPartition),
	} {
		if !moves(err) {
			t.Errorf("%v does not turn to another address", err)
		}
	}
	if moves(fmt.Errorf("describe quorum: %w", kerr.ClusterAuthorizationFailed)) {
		t.Error("a refusal turns to another address")
	}
}
