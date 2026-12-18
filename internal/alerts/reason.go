package alerts

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/textproto"
	"strings"
	"syscall"
)

// The classes of the reason why a send failed. The page and the routes say these and never the text of
// the error, which can hold an address (a webhook keeps its secret in it): that stays in the audit trail.
const (
	ReasonTimeout = "timeout" // the target did not answer in time
	ReasonRefused = "refused" // the connection was refused (nothing listens)
	ReasonDNS     = "dns"     // the name does not resolve
	ReasonTLS     = "tls"     // the certificate or the secure handshake
	ReasonStatus  = "status"  // a webhook answered with a status other than 2xx
	ReasonSMTP    = "smtp"    // the mail relay refused a command
	ReasonConfig  = "config"  // what is set cannot work: the channel is not configured, a password in clear text
	ReasonOther   = "other"
)

// statusError is the answer of a webhook that is not a success.
type statusError struct {
	Code   int
	Status string
}

func (e *statusError) Error() string {
	if e.Code >= 300 && e.Code < 400 {
		return "webhook answered " + e.Status + ": redirection not followed"
	}
	return "webhook answered " + e.Status
}

// classify says why a send failed, in one word of the list above.
func classify(err error) string {
	var (
		status  *statusError
		mailErr *textproto.Error
		dns     *net.DNSError
		unknown x509.UnknownAuthorityError
		invalid x509.CertificateInvalidError
		host    x509.HostnameError
		verify  *tls.CertificateVerificationError
		header  tls.RecordHeaderError
		ne      net.Error
	)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errPermanent), errors.Is(err, errNoChannel):
		return ReasonConfig
	case errors.As(err, &status):
		return ReasonStatus
	case errors.As(err, &mailErr):
		return ReasonSMTP
	case errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &host), errors.As(err, &verify), errors.As(err, &header),
		strings.Contains(err.Error(), "tls:"):
		return ReasonTLS
	case errors.As(err, &dns):
		return ReasonDNS
	case errors.Is(err, syscall.ECONNREFUSED):
		return ReasonRefused
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return ReasonTimeout
	}
	return ReasonOther
}

// errNoChannel says that the channel is not (or no longer) configured.
var errNoChannel = errors.New("channel not configured")
