package alerts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// A webhook that carries headers from files sends them, and never follows a redirection with them; one
// that carries none follows it to the same origin only.
func TestAWebhookWithHeadersSendsThemAndDoesNotFollowARedirection(t *testing.T) {
	var second atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { second.Add(1) }))
	defer other.Close()
	var auth atomic.Value
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		auth.Store(q.Header.Get("X-Token"))
		if q.URL.Path == "/same" {
			http.Redirect(w, q, "/ok", http.StatusFound)
			return
		}
		if q.URL.Path == "/moved" {
			http.Redirect(w, q, other.URL, http.StatusFound)
			return
		}
		w.WriteHeader(200)
	}))
	defer first.Close()

	hdr := map[string]string{"X-Token": "s3cret"}
	if err := postWebhook(context.Background(), first.URL+"/ok", hdr, Notification{}); err != nil {
		t.Fatalf("ok: %v", err)
	}
	if auth.Load() != "s3cret" {
		t.Errorf("header sent: %v", auth.Load())
	}
	err := postWebhook(context.Background(), first.URL+"/moved", hdr, Notification{})
	var se *statusError
	if !errors.As(err, &se) || se.Code != 302 {
		t.Fatalf("redirection with a header: %v", err)
	}
	if second.Load() != 0 {
		t.Errorf("the second server received %d request(s)", second.Load())
	}
	// No header: a redirection is not followed too, and the error says so.
	err = postWebhook(context.Background(), first.URL+"/moved", nil, Notification{})
	if !errors.As(err, &se) || se.Code != 302 || !strings.Contains(err.Error(), "redirection not followed") {
		t.Fatalf("without header: %v", err)
	}
	if second.Load() != 0 {
		t.Errorf("without header, the other origin received %d request(s)", second.Load())
	}
	// ... but one to the same origin is followed.
	if err := postWebhook(context.Background(), first.URL+"/same", nil, Notification{}); err != nil {
		t.Fatalf("same origin: %v", err)
	}
}
