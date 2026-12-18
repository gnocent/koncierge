package promtext

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// endpointOf turns the address of a test server into an endpoint.
func endpointOf(t *testing.T, srv *httptest.Server, path string) Endpoint {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(u.Host)
	n, _ := strconv.Atoi(port)
	return Endpoint{Scheme: u.Scheme, Host: host, Port: n, Path: path}
}

func readAll(dst *string) func(io.Reader) error {
	return func(r io.Reader) error {
		b, err := io.ReadAll(r)
		*dst = string(b)
		return err
	}
}

func TestEndpointURL(t *testing.T) {
	cases := []struct {
		e    Endpoint
		want string
	}{
		{Endpoint{Host: "kafka-1", Port: 9404, Path: "/metrics"}, "http://kafka-1:9404/metrics"},
		{Endpoint{Scheme: "https", Host: "kafka-1", Port: 8778, Path: "jolokia/"}, "https://kafka-1:8778/jolokia/"},
		{Endpoint{Host: "fe80::1", Port: 9100, Path: "/metrics"}, "http://[fe80::1]:9100/metrics"},
		{Endpoint{Host: "10.0.0.4", Port: 9100}, "http://10.0.0.4:9100"},
	}
	for _, c := range cases {
		if got := c.e.URL(); got != c.want {
			t.Errorf("URL() = %q, want %q", got, c.want)
		}
	}
	if s := (Endpoint{Host: "h", Port: 1, Username: "u", Password: "secret-pw"}).URL(); strings.Contains(s, "secret-pw") || strings.Contains(s, "u@") {
		t.Fatalf("the URL leaks the credentials: %s", s)
	}
}

func TestDoGetsTheBodyAndSendsTheCredentials(t *testing.T) {
	var gotUser, gotPass, gotAccept, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, _ = r.BasicAuth()
		gotAccept, gotQuery = r.Header.Get("Accept"), r.URL.RawQuery
		io.WriteString(w, "up 1\n")
	}))
	defer srv.Close()
	e := endpointOf(t, srv, "/metrics")
	e.Username, e.Password = "koncierge", "pw"
	var f Fetcher
	defer f.Close()
	var body string
	if err := f.Do(context.Background(), e, Request{Accept: "text/plain", Query: "a=1"}, readAll(&body)); err != nil {
		t.Fatal(err)
	}
	if body != "up 1\n" || gotUser != "koncierge" || gotPass != "pw" || gotAccept != "text/plain" || gotQuery != "a=1" {
		t.Fatalf("body %q user %q pass %q accept %q query %q", body, gotUser, gotPass, gotAccept, gotQuery)
	}
}

func TestDoWithoutUsernameSendsNoAuthorization(t *testing.T) {
	var header string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Get("Authorization")
	}))
	defer srv.Close()
	var f Fetcher
	var body string
	if err := f.Do(context.Background(), endpointOf(t, srv, "/"), Request{}, readAll(&body)); err != nil || header != "" {
		t.Fatalf("%v %q", err, header)
	}
}

func TestDoClassifiesTheStatuses(t *testing.T) {
	for _, code := range []int{401, 403, 404, 500, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "a body that is not read", code)
		}))
		var f Fetcher
		called := false
		err := f.Do(context.Background(), endpointOf(t, srv, "/"), Request{}, func(io.Reader) error { called = true; return nil })
		srv.Close()
		var se *StatusError
		if !errors.As(err, &se) || se.Code != code {
			t.Fatalf("%d: err = %v", code, err)
		}
		if want := code == 401 || code == 403; errors.Is(err, ErrUnauthorized) != want {
			t.Fatalf("%d: Is(ErrUnauthorized) = %v", code, !want)
		}
		if called {
			t.Fatalf("%d: the body was read", code)
		}
	}
}

func TestDoGivesUpAfterTheTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	e := endpointOf(t, srv, "/")
	e.Timeout = 80 * time.Millisecond
	var f Fetcher
	start := time.Now()
	err := f.Do(context.Background(), e, Request{}, func(io.Reader) error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "no answer within 80ms") {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestDoTimesOutOnASlowBodyToo(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "a 1\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	e := endpointOf(t, srv, "/")
	e.Timeout = 100 * time.Millisecond
	var f Fetcher
	err := f.Do(context.Background(), e, Request{}, func(r io.Reader) error {
		_, err := Scan(r, 0, func(Sample) {})
		return err
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestDoStopsWithItsContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	var f Fetcher
	err := f.Do(ctx, endpointOf(t, srv, "/"), Request{}, func(io.Reader) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestDoReportsAnAnswerCutShort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		io.WriteString(w, "a 1\nb 2\n") // then the server closes: 8 bytes of 1000
	}))
	defer srv.Close()
	var f Fetcher
	err := f.Do(context.Background(), endpointOf(t, srv, "/"), Request{}, func(r io.Reader) error {
		_, err := Scan(r, 0, func(Sample) {})
		return err
	})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v, want an unexpected EOF", err)
	}
}

func TestDoDoesNotRepeatTheAddressInTheError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	e := endpointOf(t, srv, "/secret-path")
	srv.Close() // nobody listens any more
	var f Fetcher
	err := f.Do(context.Background(), e, Request{}, func(io.Reader) error { return nil })
	if err == nil || strings.Contains(err.Error(), "secret-path") {
		t.Fatalf("err = %v", err)
	}
}

func TestRedirectionsAreFollowedForAGetOnly(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/new", http.StatusMovedPermanently) })
	mux.HandleFunc("/new", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.Method+" "+r.URL.Path) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var f Fetcher
	var body string
	if err := f.Do(context.Background(), endpointOf(t, srv, "/old"), Request{}, readAll(&body)); err != nil || body != "GET /new" {
		t.Fatalf("GET: %v %q", err, body)
	}
	err := f.Do(context.Background(), endpointOf(t, srv, "/old"), Request{Method: http.MethodPost, Body: []byte("{}")}, readAll(&body))
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusMovedPermanently {
		t.Fatalf("POST: err = %v, want the 301", err)
	}
}

func TestDoPostsABody(t *testing.T) {
	var method, ctype, got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, ctype, got = r.Method, r.Header.Get("Content-Type"), string(b)
	}))
	defer srv.Close()
	var f Fetcher
	var body string
	err := f.Do(context.Background(), endpointOf(t, srv, "/"), Request{Method: http.MethodPost, Body: []byte(`[1]`), ContentType: "application/json"}, readAll(&body))
	if err != nil || method != "POST" || ctype != "application/json" || got != "[1]" {
		t.Fatalf("%v %s %s %s", err, method, ctype, got)
	}
}

func TestDoOverTLSUsesTheConfigurationOfTheEndpoint(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "up 1\n") }))
	defer srv.Close()
	e := endpointOf(t, srv, "/metrics")
	var f Fetcher
	defer f.Close()
	var body string

	// Without the CA of the server the certificate is refused.
	if err := f.Do(context.Background(), e, Request{}, readAll(&body)); err == nil {
		t.Fatal("an unknown CA was accepted")
	}
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	e.TLS = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if err := f.Do(context.Background(), e, Request{}, readAll(&body)); err != nil || body != "up 1\n" {
		t.Fatalf("%v %q", err, body)
	}
	// The same configuration pointer reuses its transport.
	f.mu.Lock()
	n := len(f.transports)
	f.mu.Unlock()
	if err := f.Do(context.Background(), e, Request{}, readAll(&body)); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.transports) != n {
		t.Fatalf("%d transports after a second call, was %d", len(f.transports), n)
	}
}

// An https answer hands its TLS state to TLSSeen, with skip of the host name or not; an endpoint in clear has
// none to give.
func TestTLSSeenGetsTheStateOfAnHTTPSAnswer(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "up 1\n") }))
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	var f Fetcher
	defer f.Close()
	for name, tc := range map[string]*tls.Config{
		"verified":      {RootCAs: pool},
		"unverified":    {InsecureSkipVerify: true},
		"skip hostname": {RootCAs: pool, InsecureSkipVerify: true},
	} {
		e := endpointOf(t, srv, "/metrics")
		e.TLS = tc
		var seen []*tls.ConnectionState
		e.TLSSeen = func(cs *tls.ConnectionState) { seen = append(seen, cs) }
		var body string
		if err := f.Do(context.Background(), e, Request{}, readAll(&body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(seen) != 1 || !seen[0].PeerCertificates[0].NotAfter.Equal(srv.Certificate().NotAfter) {
			t.Fatalf("%s: the state of the answer is not given: %d", name, len(seen))
		}
	}

	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "up 1\n") }))
	defer plain.Close()
	e := endpointOf(t, plain, "/metrics")
	e.TLSSeen = func(*tls.ConnectionState) { t.Fatal("an answer in clear has no TLS state") }
	var body string
	if err := f.Do(context.Background(), e, Request{}, readAll(&body)); err != nil {
		t.Fatal(err)
	}
}

func TestARedirectToAnotherHostIsRefused(t *testing.T) {
	var hits int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&hits, 1) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer srv.Close()
	var f Fetcher
	var body string
	e := endpointOf(t, srv, "/")
	e.Username, e.Password = "u", "p"
	err := f.Do(context.Background(), e, Request{}, readAll(&body))
	if err == nil || !strings.Contains(err.Error(), "redirection not followed") {
		t.Fatalf("err = %v", err)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Errorf("the other host was reached")
	}
}
