package restclient_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/restclient"
)

func options(urls ...string) restclient.Options {
	return restclient.Options{Label: "Service", Where: "service", URLs: urls, Accept: "application/json", ContentType: "application/json"}
}

// A read goes on to the next address after a failure; a write does not, and says that its state is unknown.
func TestAWriteIsNotSentToTheNextAddress(t *testing.T) {
	var first, second atomic.Int32
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first.Add(1)
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer busy.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		second.Add(1)
		w.Write([]byte("ok"))
	}))
	defer good.Close()
	c, err := restclient.New(options(busy.URL, good.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	_, _, err = c.DoWrite(ctx, http.MethodPost, "/x", []byte("{}"))
	var down *restclient.Down
	if !errors.As(err, &down) || !down.Unknown || !strings.Contains(err.Error(), "state unknown") || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("write: %v", err)
	}
	if first.Load() != 1 || second.Load() != 0 {
		t.Fatalf("asked: %d, %d", first.Load(), second.Load())
	}
	// A read still passes on, and the address that answered is the one a write goes to afterwards.
	if status, data, err := c.Do(ctx, http.MethodGet, "/x", nil); err != nil || status != 200 || string(data) != "ok" {
		t.Fatalf("read: %d %s %v", status, data, err)
	}
	if status, data, err := c.DoWrite(ctx, http.MethodDelete, "/x", nil); err != nil || status != 200 || string(data) != "ok" {
		t.Fatalf("write after the read: %d %s %v", status, data, err)
	}
	if first.Load() != 2 || second.Load() != 2 {
		t.Errorf("asked: %d, %d", first.Load(), second.Load())
	}
}

// What the service answers to a write, a refusal included, is not an unknown state.
func TestTheAnswerToAWriteIsGivenWhateverItIs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusConflict)
	}))
	defer srv.Close()
	c, _ := restclient.New(options(srv.URL), nil)
	if status, _, err := c.DoWrite(context.Background(), http.MethodPut, "/x", []byte("{}")); err != nil || status != http.StatusConflict {
		t.Errorf("refusal: %d %v", status, err)
	}
}

// A connection that breaks or a timeout leaves a write in an unknown state; a call that was
// cancelled is the error of the context.
func TestABrokenWriteIsUnknownAndACancelledOneIsNot(t *testing.T) {
	broken := roundTripper(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("Client.Timeout exceeded while awaiting headers")
	})
	c, _ := restclient.New(options("http://service.test"), broken)
	_, _, err := c.DoWrite(context.Background(), http.MethodPost, "/x", nil)
	var down *restclient.Down
	if !errors.As(err, &down) || !down.Unknown || !strings.Contains(err.Error(), "Timeout") {
		t.Errorf("timeout: %v", err)
	}
	// A read that fails the same way is not an unknown state.
	_, _, err = c.Do(context.Background(), http.MethodGet, "/x", nil)
	if !errors.As(err, &down) || down.Unknown {
		t.Errorf("read: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err = c.DoWrite(ctx, http.MethodPost, "/x", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A redirection to another origin is not followed: it is a failure that says so.
func TestARedirectionToAnotherOriginIsRefused(t *testing.T) {
	var other atomic.Int32
	away := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { other.Add(1) }))
	defer away.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, away.URL, http.StatusFound)
	}))
	defer srv.Close()
	c, err := restclient.New(options(srv.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.Do(context.Background(), http.MethodGet, "/x", nil)
	if err == nil || !strings.Contains(err.Error(), "redirection not followed") {
		t.Fatalf("error: %v", err)
	}
	if other.Load() != 0 {
		t.Errorf("the other origin received %d request(s)", other.Load())
	}
}
