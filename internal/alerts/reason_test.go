package alerts

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	refused := func() error {
		l, _ := net.Listen("tcp", "127.0.0.1:0")
		addr := l.Addr().String()
		l.Close()
		_, err := net.DialTimeout("tcp", addr, time.Second)
		return err
	}()
	for want, err := range map[string]error{
		ReasonTimeout: fmt.Errorf("x: %w", context.DeadlineExceeded),
		ReasonRefused: refused,
		ReasonDNS:     &net.DNSError{Err: "no such host", Name: "x.invalid", IsNotFound: true},
		ReasonTLS:     tls.RecordHeaderError{Msg: "oops"},
		ReasonStatus:  &statusError{Code: 500, Status: "500 Internal Server Error"},
		ReasonSMTP:    &textproto.Error{Code: 550, Msg: "no relay"},
		ReasonConfig:  fmt.Errorf("%w: a password", errPermanent),
		ReasonOther:   errors.New("something else"),
	} {
		if got := classify(err); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
	if !errors.Is(refused, syscall.ECONNREFUSED) {
		t.Skip("no refused connection on this machine")
	}
}

// A failure of a channel is noted with its class and since when; a success after it clears it. The route
// never carries the text of the error or the address.
func TestDeliverRecordsTheReasonAndClearsItOnSuccess(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.code = 500
	r.tick(lost)
	eps := r.episodes("open")
	if len(eps) != 1 {
		t.Fatalf("%+v", eps)
	}
	ds, err := r.st.Deliveries(r.ctx, []int64{eps[0].ID})
	if err != nil || len(ds[eps[0].ID]) != 1 || ds[eps[0].ID][0].ErrorClass != ReasonStatus || ds[eps[0].ID][0].First != 0 {
		t.Fatalf("after a failure: %+v %v", ds, err)
	}
	since := ds[eps[0].ID][0].ErrorSince
	st, _ := r.st.ChannelStates(r.ctx, nil)
	if st["webhook"].Reason != ReasonStatus || st["webhook"].NotReached != 1 || st["webhook"].FailingSince != since {
		t.Errorf("state: %+v", st)
	}
	r.clk.Advance(time.Minute)
	r.tick(lost) // fails again: the run keeps its start
	if ds, _ := r.st.Deliveries(r.ctx, []int64{eps[0].ID}); ds[eps[0].ID][0].ErrorSince != since {
		t.Errorf("the run of failures began at %d, then %d", since, ds[eps[0].ID][0].ErrorSince)
	}
	r.code = 200
	r.clk.Advance(2 * time.Hour)
	r.tick(lost)
	ds, _ = r.st.Deliveries(r.ctx, []int64{eps[0].ID})
	d := ds[eps[0].ID][0]
	if d.ErrorClass != "" || d.ErrorSince != 0 || d.First == 0 || d.Sent != 1 {
		t.Errorf("after a success: %+v", d)
	}
	if st, _ := r.st.ChannelStates(r.ctx, nil); len(st) != 0 {
		t.Errorf("states: %+v", st)
	}
	// The audit trail keeps the error as it was, with its class.
	entries, _ := r.st.AuditsOf(r.ctx, "c/", 20, 0)
	found := false
	for _, e := range entries {
		if e.Action == "alert.failed" {
			found = found || strings.Contains(fmt.Sprint(e.Details), "reason")
		}
	}
	if !found {
		t.Errorf("no failure with its reason in the audit trail: %+v", entries)
	}
}

// The class of a webhook that hangs, as the engine meets it.
func TestClassOfAHangingWebhook(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := postWebhook(ctx, srv.URL, nil, Notification{Cluster: "c"})
	if got := classify(err); got != ReasonTimeout {
		t.Errorf("%v: %q", err, got)
	}
}
