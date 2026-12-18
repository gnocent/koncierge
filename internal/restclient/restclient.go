// Package restclient is the transport that the clients of the REST APIs of the
// ecosystem (the Schema Registry, Kafka Connect) share: several addresses tried
// in turn, a timeout for each call, basic or Bearer authentication, TLS from PEM
// files, and a transport that serves a simulated service inside the process.
// What the services say, and how they say their errors, is the business of each
// client.
package restclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"koncierge/internal/netsafe"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

const (
	// timeout bounds one call to one address.
	timeout = 10 * time.Second
	// maxAnswer bounds an answer: a registry of 10,000 subjects, or 500 connectors
	// with their configuration, fit in a few MiB.
	maxAnswer = 32 << 20
)

// Options describe a service.
type Options struct {
	// Label names the service in the errors ("Schema Registry"), Where its settings
	// ("schema_registry", "connect main").
	Label, Where string
	URLs         []string
	// Username and Password make a basic authentication, Token a Bearer one.
	Username, Password, Token string
	TLS                       config.ClientTLS
	// Accept and ContentType are the media types of the API; the second is sent
	// with a body only.
	Accept, ContentType string
}

// Down says that no address answered: the service was not asked, or not heard.
// Unknown is set for a write: the request may have reached the service before
// the answer failed, so that nothing says whether it was applied.
type Down struct {
	Message string
	Unknown bool
	// cause is the error of the transport, for a write: a caller can tell that the connection
	// was never made (errors.As a *net.OpError whose Op is "dial"), so that nothing was sent.
	cause error
}

func (d *Down) Error() string { return d.Message }

// Unwrap gives the error of the transport behind a write that failed, if any.
func (d *Down) Unwrap() error { return d.cause }

// Client talks to one service. It is safe for concurrent use.
type Client struct {
	opts Options
	urls []string
	auth string // the Authorization header, a secret: never printed
	http *http.Client
	next atomic.Int32 // the address that answered last
	// tls gives the authorities of the TLS settings, nil without TLS settings and for a simulated service.
	tls *TLSSource
	// seen is told of the chain of an https answer, at most once a minute by address; see OnCert.
	seen     atomic.Pointer[CertSeen]
	seenMu   sync.Mutex
	seenLast map[string]time.Time
}

// CertSeen is told that an https address answered: its address as host:port, and the function that
// gives the verified chain of that answer, leaf first (nil when it is not verified), which only the
// notes that are kept need to call.
type CertSeen func(addr string, chain func() []*x509.Certificate)

// certSeenEvery is how rarely the same address is noted: the end of a certificate is not news at every call.
// A variable so that the tests can shorten it.
var certSeenEvery = time.Minute

// OnCert has f told of the chain that the https answers of the client showed, with no request of its own,
// at most once a minute by address. It is set once, before the client is used; nil stops it.
func (c *Client) OnCert(f CertSeen) {
	if f == nil {
		c.seen.Store(nil)
		return
	}
	c.seen.Store(&f)
}

// noteCert tells the watch, if any, of the chain of an answer. An address in clear has no TLS state.
func (c *Client) noteCert(rawURL string, cs *tls.ConnectionState) {
	f := c.seen.Load()
	if f == nil || cs == nil {
		return
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return
	}
	addr := u.Host
	if u.Port() == "" {
		addr = net.JoinHostPort(u.Hostname(), "443")
	}
	now := time.Now()
	c.seenMu.Lock()
	if last, ok := c.seenLast[addr]; ok && now.Sub(last) < certSeenEvery {
		c.seenMu.Unlock()
		return
	}
	if c.seenLast == nil {
		c.seenLast = map[string]time.Time{}
	}
	c.seenLast[addr] = now
	c.seenMu.Unlock()
	(*f)(addr, func() []*x509.Certificate { return c.VerifiedChain(cs) })
}

// New builds the client of a service. A nil transport is the network, with the
// TLS settings of the options; a simulated service gives its own, which serves
// without any network.
func New(o Options, rt http.RoundTripper) (*Client, error) {
	if len(o.URLs) == 0 {
		return nil, errors.New(o.Where + ".urls is required")
	}
	c := &Client{opts: o, http: &http.Client{Timeout: timeout, CheckRedirect: netsafe.SameOrigin}}
	for _, u := range o.URLs {
		c.urls = append(c.urls, strings.TrimRight(u, "/"))
	}
	switch {
	case o.Token != "":
		c.auth = "Bearer " + o.Token
	case o.Username != "":
		c.auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(o.Username+":"+o.Password))
	}
	if rt == nil {
		src, err := NewTLSSource(o.Where, o.TLS)
		if err != nil {
			return nil, err
		}
		c.tls = src
		if src == nil {
			rt = newTransport(nil)
		} else {
			rt = &reloadingTransport{src: src}
		}
	}
	c.http.Transport = rt
	return c, nil
}

// VerifiedChain gives the chain that verified an https answer (resp.TLS), from its leaf to its
// root, for kafkaclient.Expiry; nil when it is not verified. It is the chain that Verify builds
// when skip_hostname_verify leaves the standard verification out.
func (c *Client) VerifiedChain(cs *tls.ConnectionState) []*x509.Certificate {
	if cs == nil {
		return nil
	}
	return kafkaclient.VerifiedChain(*cs, c.tls.Roots())
}

// TLSConfig is the transport of an https client from PEM files, for the readers of the
// agents of metrics, which have their own HTTP client; nil when nothing is set. It is the
// configuration of the moment: see TLSSource for one that follows the file of authorities.
func TLSConfig(where string, t config.ClientTLS) (*tls.Config, error) {
	src, err := NewTLSSource(where, t)
	return src.Config(), err
}

// newTransport is the transport of an https client, with the TLS configuration tc (nil: the defaults).
func newTransport(tc *tls.Config) *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tc
	return tr
}

// TLSSource is the TLS configuration of an https client from PEM files, that follows the file of
// authorities: Config gives a new *tls.Config when the file changed on disk (a rotation of the
// authority dropped by the operator), the same one otherwise. A file that cannot be read or holds no
// authority leaves the previous ones in place (see kafkaclient.CAReloader). The client certificate is
// followed in the same way by its own reloader. The connections that are open ask nothing: only the
// next handshake is judged by the new authorities.
type TLSSource struct {
	ca   *kafkaclient.CAReloader // nil: the system's authorities
	base *tls.Config             // all but the authorities
	skip bool

	mu   sync.Mutex
	pool *x509.CertPool
	tc   *tls.Config
}

// NewTLSSource reads the settings once, which is a configuration error when they cannot be read;
// nil when nothing is set.
func NewTLSSource(where string, t config.ClientTLS) (*TLSSource, error) {
	if !t.Set() {
		return nil, nil
	}
	s := &TLSSource{base: &tls.Config{MinVersion: tls.VersionTLS12}, skip: t.SkipHostnameVerify}
	if t.CAFile != "" {
		ca, err := kafkaclient.NewCAReloader(where+" authorities", t.CAFile, func() (*x509.CertPool, error) {
			pem, err := os.ReadFile(t.CAFile)
			if err != nil {
				return nil, fmt.Errorf("%s.tls.ca_file: %w", where, err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("%s.tls.ca_file %s: no PEM certificate", where, t.CAFile)
			}
			return pool, nil
		})
		if err != nil {
			return nil, err
		}
		s.ca, s.pool = ca, ca.Current()
	}
	if t.CertFile != "" {
		rl, err := kafkaclient.NewCertReloader(where+" client certificate", []string{t.CertFile, t.KeyFile}, func() (tls.Certificate, error) {
			return tls.LoadX509KeyPair(t.CertFile, t.KeyFile)
		})
		if err != nil {
			return nil, fmt.Errorf("%s.tls.cert_file: %w", where, err)
		}
		// not tc.Certificates: the files are read again when they change
		s.base.GetClientCertificate = rl.GetClientCertificate
	}
	s.tc = s.build(s.pool)
	return s, nil
}

// build is the configuration for an authority pool.
func (s *TLSSource) build(pool *x509.CertPool) *tls.Config {
	tc := s.base.Clone()
	tc.RootCAs = pool
	if s.skip {
		// The chain is still verified, the host name is not.
		tc.InsecureSkipVerify = true
		tc.VerifyConnection = func(cs tls.ConnectionState) error {
			_, err := kafkaclient.VerifyChain(pool, cs)
			return err
		}
	}
	return tc
}

// Config gives the configuration to use for the next connections, built again if the file of
// authorities changed. A nil source gives nil.
func (s *TLSSource) Config() *tls.Config {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ca != nil {
		if pool := s.ca.Pool(); pool != s.pool {
			s.pool, s.tc = pool, s.build(pool)
		}
	}
	return s.tc
}

// Roots gives the authorities of the last configuration given, without looking at the file; nil for the system's.
func (s *TLSSource) Roots() *x509.CertPool {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pool
}

// reloadingTransport is the transport of a client whose TLS configuration follows its source: it is
// built again when the source gives another one, and the idle connections of the old one are closed.
// A request on the old one goes on until it ends.
type reloadingTransport struct {
	src *TLSSource

	mu sync.Mutex
	tc *tls.Config
	tr *http.Transport
}

func (t *reloadingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	tc := t.src.Config()
	t.mu.Lock()
	if t.tr == nil || tc != t.tc {
		if t.tr != nil {
			t.tr.CloseIdleConnections()
		}
		t.tc, t.tr = tc, newTransport(tc)
	}
	tr := t.tr
	t.mu.Unlock()
	return tr.RoundTrip(req)
}

// Do sends a request to the first address that answers and gives the status and
// the body of the answer. An address that does not answer, or answers 502, 503
// or 504, passes the request to the next one: that is only right for a request
// that does no harm repeated, and the caller says whether it is. A *Down is the
// error when no address answered, the error of ctx when it ended.
func (c *Client) Do(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	start := int(c.next.Load())
	var reasons []string
	for i := range c.urls {
		idx := (start + i) % len(c.urls)
		status, data, err := c.once(ctx, method, c.urls[idx]+path, body)
		switch {
		case ctx.Err() != nil:
			return 0, nil, ctx.Err()
		case err != nil:
			reasons = append(reasons, c.urls[idx]+": "+reason(err))
		case status == http.StatusBadGateway, status == http.StatusServiceUnavailable, status == http.StatusGatewayTimeout:
			reasons = append(reasons, fmt.Sprintf("%s: HTTP %d", c.urls[idx], status))
		default:
			c.next.Store(int32(idx))
			return status, data, nil
		}
	}
	return 0, nil, &Down{Message: c.opts.Label + ": no address answers (" + strings.Join(reasons, "; ") + ")"}
}

// DoWrite sends a write (a creation, a change, a deletion) to the address that answered last, and to
// no other: a request that may have been applied must not be sent again to another address. It
// gives the status and the body of any answer, 502, 503 and 504 included, like Do. A *Down with
// Unknown set is the error when the address did not answer (a timeout, a broken connection, a
// gateway that fails): the write may or may not have been applied, and only a new reading of the
// service tells. The error of ctx is the error when it ended.
func (c *Client) DoWrite(ctx context.Context, method, path string, body []byte) (int, []byte, error) {
	idx := int(c.next.Load()) % len(c.urls)
	status, data, err := c.once(ctx, method, c.urls[idx]+path, body)
	var why string
	var cause error
	switch {
	case ctx.Err() != nil:
		return 0, nil, ctx.Err()
	case err != nil:
		why, cause = reason(err), err
	case status == http.StatusBadGateway, status == http.StatusServiceUnavailable, status == http.StatusGatewayTimeout:
		why = fmt.Sprintf("HTTP %d", status)
	default:
		return status, data, nil
	}
	return 0, nil, &Down{Message: c.opts.Label + ": " + c.urls[idx] + ": " + why + ": state unknown, the request may have been applied: read the state again", Unknown: true, cause: cause}
}

func (c *Client) once(ctx context.Context, method, rawURL string, body []byte) (int, []byte, error) {
	return c.onceWith(c.http, ctx, method, rawURL, body)
}

// Addresses gives the addresses of the service, without a final slash.
func (c *Client) Addresses() []string { return slices.Clone(c.urls) }

// DoAt sends a request to the address i only (never to another), with its own time limit instead of the usual one: for what asks each
// address apart. It gives the status and the body of any answer; an address that does not answer is the error of the transport.
func (c *Client) DoAt(ctx context.Context, i int, limit time.Duration, method, path string) (int, []byte, error) {
	hc := *c.http
	hc.Timeout = limit
	status, data, err := c.onceWith(&hc, ctx, method, c.urls[i]+path, nil)
	if err != nil {
		err = errors.New(reason(err))
	}
	return status, data, err
}

func (c *Client) onceWith(hc *http.Client, ctx context.Context, method, rawURL string, body []byte) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", c.opts.Accept)
	if body != nil {
		req.Header.Set("Content-Type", c.opts.ContentType)
	}
	if c.auth != "" {
		req.Header.Set("Authorization", c.auth)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	c.noteCert(rawURL, resp.TLS)
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.Header.Get("Location") != "" {
		return 0, nil, fmt.Errorf("HTTP %d: redirection not followed", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err == nil && len(data) > maxAnswer {
		err = errors.New("the answer is too large")
	}
	return resp.StatusCode, data, err
}

// reason says why a call failed, without the address that the error repeats.
func reason(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return err.Error()
}

// InProcess is a transport that serves the requests of an http.Client with h,
// without any network, whatever the address: for a simulated service.
func InProcess(h http.Handler) http.RoundTripper { return inProcess{h} }

type inProcess struct{ h http.Handler }

func (p inProcess) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body == nil {
		req = req.Clone(req.Context())
		req.Body = http.NoBody
	}
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, req)
	resp := w.Result()
	resp.Request = req
	return resp, nil
}
