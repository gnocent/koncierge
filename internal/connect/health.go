package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// What /health of a worker says (Connect 3.9 and after). Asked of each address apart, never in the way of a page: a worker in
// difficulty answers 500 after 10 s, so the limit is longer than that.
const healthLimit = 15 * time.Second

// The states of a worker, as /health tells them.
const (
	HealthHealthy   = "healthy"    // 200
	HealthUnhealthy = "unhealthy"  // 500 with the JSON of Connect
	HealthStarting  = "starting"   // 404 or 503 that is not Connect's JSON: Jetty is up, the REST API not yet
	HealthBefore39  = "before_3_9" // 404 with the JSON of Connect: no such route, a Connect before 3.9
	HealthSilent    = "silent"     // no answer, or none in time: nothing is said of the worker
	HealthOther     = "other"      // any other answer
)

// WorkerHealth is what an address said of its worker.
type WorkerHealth struct {
	Address string `json:"address"`
	State   string `json:"state"`
	Status  int    `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
}

// Health asks /health of each address of the cluster, at the same time, each with its 15 s. It never fails as a whole: an address
// that does not answer is silent. The order is that of the addresses.
func (c *Client) Health(ctx context.Context) []WorkerHealth {
	addrs := c.rest.Addresses()
	out := make([]WorkerHealth, len(addrs))
	done := make(chan struct{})
	for i, a := range addrs {
		go func() {
			defer func() { done <- struct{}{} }()
			status, data, err := c.rest.DoAt(ctx, i, healthLimit, http.MethodGet, "/health")
			out[i] = healthOf(a, status, data, err)
		}()
	}
	for range addrs {
		<-done
	}
	return out
}

// healthOf reads one answer. A 404 or 503 whose body is not the JSON of Connect (an error_code) is Jetty or a proxy: a worker that
// starts, not a Connect that has no /health.
func healthOf(addr string, status int, data []byte, err error) WorkerHealth {
	h := WorkerHealth{Address: hideIn(addr, nil), Status: status}
	if err != nil {
		h.State, h.Status = HealthSilent, 0
		if !errors.Is(err, context.Canceled) {
			h.Message = hideIn(err.Error(), nil)
		}
		return h
	}
	var body struct {
		Status    string `json:"status"`
		Message   string `json:"message"`
		ErrorCode *int   `json:"error_code"`
	}
	isJSON := json.Unmarshal(bytes.TrimSpace(data), &body) == nil
	h.Message = hideIn(strings.Join(strings.Fields(body.Message), " "), nil) // before it is cut: half an address shows no secret
	if len(h.Message) > 300 {
		h.Message = h.Message[:300] + "…"
	}
	switch {
	case status == http.StatusOK:
		h.State = HealthHealthy
	case status == http.StatusInternalServerError && isJSON && body.Status == "unhealthy":
		h.State = HealthUnhealthy
	case status == http.StatusNotFound && isJSON && body.ErrorCode != nil:
		h.State = HealthBefore39
	case status == http.StatusNotFound || status == http.StatusServiceUnavailable:
		h.State, h.Message = HealthStarting, ""
	default:
		h.State = HealthOther
	}
	return h
}
