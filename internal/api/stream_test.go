package api

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
)

// The context of a long flow ends with the request, and with the stop of the
// server when it was told which one is; a server that was told nothing never
// ends it.
func TestStreamEndsWithTheRequestAndTheStop(t *testing.T) {
	ended := func(ctx context.Context) bool {
		select {
		case <-ctx.Done():
			return true
		case <-time.After(100 * time.Millisecond):
			return false
		}
	}
	s := New(Options{})
	r := httptest.NewRequest("GET", "/", nil)
	flow, end := s.Stream(r)
	if ended(flow) {
		t.Error("a flow ended by itself")
	}
	end()
	if !ended(flow) {
		t.Error("the cancel function did not end the flow")
	}

	stop, stopped := context.WithCancel(context.Background())
	s.StopWith(stop)
	flow, end = s.Stream(r)
	defer end()
	if ended(flow) {
		t.Error("a flow ended before the stop")
	}
	stopped()
	if !ended(flow) {
		t.Error("the stop did not end the flow")
	}

	req, gone := context.WithCancel(context.Background())
	flow, end = s.Stream(r.WithContext(req))
	defer end()
	gone()
	if !ended(flow) {
		t.Error("the end of the request did not end the flow")
	}
}
