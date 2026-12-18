package promtext

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/netsafe"
)

// DefaultTimeout bounds one call when the endpoint gives none.
const DefaultTimeout = 10 * time.Second

// Endpoint is where an agent listens: a jmx_exporter, a Jolokia, a node_exporter.
type Endpoint struct {
	Scheme string // "http" (the default) or "https"
	Host   string
	Port   int
	Path   string // "/metrics", "/jolokia/"; the reader of the endpoint has a default
	// Username and Password make a basic authentication when Username is not empty.
	// They are never printed.
	Username, Password string
	// TLS is the configuration of an https endpoint (nil: the system defaults). The
	// connections are kept per configuration pointer: give the same pointer to every
	// call to the same agents.
	TLS *tls.Config
	// Timeout bounds a whole call, connection and body included (DefaultTimeout
	// when it is not positive).
	Timeout time.Duration
	// TLSSeen, when set, is told of the TLS state of each https answer, before its status is judged.
	// It is called at every call: the one that sets it keeps what it needs and lets the rest go.
	TLSSeen func(cs *tls.ConnectionState)
}

// URL is the address of the endpoint, without any credential.
func (e Endpoint) URL() string {
	scheme := e.Scheme
	if scheme == "" {
		scheme = "http"
	}
	path := e.Path
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return scheme + "://" + net.JoinHostPort(e.Host, strconv.Itoa(e.Port)) + path
}

func (e Endpoint) timeout() time.Duration {
	if e.Timeout > 0 {
		return e.Timeout
	}
	return DefaultTimeout
}

// ErrUnauthorized is the error of an agent that refuses the credentials (401) or
// the caller (403): errors.Is tells it from the other failures.
var ErrUnauthorized = errors.New("not authorized")

// StatusError is the error of an answer other than 200.
type StatusError struct{ Code int }

func (e *StatusError) Error() string {
	return fmt.Sprintf("HTTP %d %s", e.Code, http.StatusText(e.Code))
}

func (e *StatusError) Is(target error) bool {
	return target == ErrUnauthorized && (e.Code == http.StatusUnauthorized || e.Code == http.StatusForbidden)
}

// Request is what a call adds to the endpoint.
type Request struct {
	Method      string // GET by default
	Query       string // raw query, without the "?"
	Body        []byte
	ContentType string
	Accept      string
}

// Fetcher calls the endpoints. It keeps one HTTP transport per TLS configuration,
// so that the connections to the agents are reused from one round to the next. It
// is safe for concurrent use; its zero value is ready.
type Fetcher struct {
	mu         sync.Mutex
	transports map[*tls.Config]*http.Transport
}

func (f *Fetcher) transport(c *tls.Config) *http.Transport {
	f.mu.Lock()
	defer f.mu.Unlock()
	if tr, ok := f.transports[c]; ok {
		return tr
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = c
	if f.transports == nil {
		f.transports = map[*tls.Config]*http.Transport{}
	}
	f.transports[c] = tr
	return tr
}

// Close drops the idle connections.
func (f *Fetcher) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, tr := range f.transports {
		tr.CloseIdleConnections()
	}
}

// Do calls the endpoint and, if the agent answers 200, gives the body to read.
// A redirection is followed for a GET only (a POST would turn into a GET and lose
// its body). A 401 or 403 is an ErrUnauthorized, any other status a *StatusError,
// a call that does not finish in time an error that wraps context.DeadlineExceeded.
func (f *Fetcher) Do(ctx context.Context, e Endpoint, rq Request, read func(body io.Reader) error) error {
	timeout := e.timeout()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	method := rq.Method
	if method == "" {
		method = http.MethodGet
	}
	u := e.URL()
	if rq.Query != "" {
		u += "?" + rq.Query
	}
	var body io.Reader
	if rq.Body != nil {
		body = bytes.NewReader(rq.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if rq.ContentType != "" {
		req.Header.Set("Content-Type", rq.ContentType)
	}
	if rq.Accept != "" {
		req.Header.Set("Accept", rq.Accept)
	}
	if e.Username != "" {
		req.SetBasicAuth(e.Username, e.Password)
	}
	client := &http.Client{
		Transport: f.transport(e.TLS),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if via[0].Method != http.MethodGet {
				return http.ErrUseLastResponse
			}
			return netsafe.SameOrigin(req, via)
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return explain(ctx, err, timeout)
	}
	defer resp.Body.Close()
	if e.TLSSeen != nil && resp.TLS != nil {
		e.TLSSeen(resp.TLS)
	}
	if resp.StatusCode != http.StatusOK {
		if method == http.MethodGet && resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.Header.Get("Location") != "" {
			return fmt.Errorf("HTTP %d: redirection not followed", resp.StatusCode)
		}
		return &StatusError{Code: resp.StatusCode}
	}
	return explain(ctx, read(resp.Body), timeout)
}

// explain says "no answer within 10s" for a call that ran out of time, and drops
// the address that the errors of net/http repeat.
func explain(ctx context.Context, err error, timeout time.Duration) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("no answer within %s: %w", timeout, context.DeadlineExceeded)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
