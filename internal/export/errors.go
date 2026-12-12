package export

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
)

// Error is what a sink returns when a send fails. Kind is a short word that is
// safe to publish on /metrics and in the logs, and Detail a sentence the sink
// vouches for: neither holds a secret or a URL with credentials.
type Error struct {
	Kind   string
	Detail string
	// Permanent says that no new try can fix it: the target refused what it was
	// given and would refuse it again. The runner then moves the events on instead
	// of holding the target at the same place for ever. What a fix of the
	// configuration or the end of an outage cures (credentials, network, a target
	// that is down or busy) is never permanent: nothing is lost while it lasts.
	Permanent bool
	// Refused, with Permanent, counts the events of the send that the target
	// refused for good, the others having been taken. 0 says that the sink does not
	// know, and every event of the send then counts as refused.
	Refused int
	// tooLarge says that the target refused the size of the request (413): a sink
	// that can cut it in smaller ones does.
	tooLarge bool
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Kind
	}
	return e.Kind + ": " + e.Detail
}

// Permanent says whether a send failed for good: see Error.Permanent.
func Permanent(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Permanent
}

// Kinds that the runner finds by itself in the errors of the standard library.
const (
	KindTimeout  = "timeout"
	KindCanceled = "canceled"
	KindConnect  = "connect"
	KindDNS      = "dns"
	KindTLS      = "tls"
	KindPanic    = "panic"
	KindOther    = "error"
)

// Kinds that the sinks share, because they mean the same to both.
const (
	// KindUnauthorized is a target that refuses the credentials or the privileges
	// (HTTP 401 or 403).
	KindUnauthorized = "unauthorized"
	// KindRejected is a target that refuses what it is given, in a request or one
	// document at a time, and that is not asked again for that request.
	KindRejected = "rejected"
	// KindUnavailable is a target that is busy or down (429, 502, 503, 504) for as
	// long as the sink could wait.
	KindUnavailable = "unavailable"
)

// KindOf says what failed, in a word. The text of an error from the network
// layer names a URL, which may carry a token in its query: only the word is kept.
func KindOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	var (
		dns     *net.DNSError
		op      *net.OpError
		unknown x509.UnknownAuthorityError
		invalid x509.CertificateInvalidError
		host    x509.HostnameError
		verify  *tls.CertificateVerificationError
		record  tls.RecordHeaderError
		ne      net.Error
	)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return KindTimeout
	case errors.Is(err, context.Canceled):
		return KindCanceled
	case errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &host), errors.As(err, &verify), errors.As(err, &record):
		return KindTLS
	case errors.As(err, &dns):
		return KindDNS
	case errors.As(err, &ne) && ne.Timeout():
		return KindTimeout
	case errors.As(err, &op):
		return KindConnect
	}
	return KindOther
}

// detailOf is the part of an error that may be written: the sentence a sink
// vouched for, nothing otherwise.
func detailOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Detail
	}
	return ""
}
