package connect

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"koncierge/internal/config"
)

func TestHealthOfEachAddress(t *testing.T) {
	serve := func(status int, ctype, body string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", ctype)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	dead := httptest.NewServer(nil)
	deadURL := dead.URL
	dead.Close()
	urls := []string{
		serve(200, "application/json", `{"status":"healthy","message":"ready"}`),
		serve(500, "application/json", `{"status":"unhealthy","message":"flushing"}`),
		serve(404, "text/html", `<html><body>Error 404 Not Found</body></html>`),
		serve(404, "application/json", `{"error_code":404,"message":"HTTP 404 Not Found"}`),
		serve(503, "text/html", `Service Unavailable`),
		serve(418, "text/plain", `tea`),
		deadURL,
	}
	c, err := New(config.Connect{Name: "main", URLs: urls}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Health(context.Background())
	want := []string{HealthHealthy, HealthUnhealthy, HealthStarting, HealthBefore39, HealthStarting, HealthOther, HealthSilent}
	if len(got) != len(want) {
		t.Fatalf("%d answers: %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].State != w || got[i].Address != urls[i] {
			t.Errorf("address %d: %+v, want %s", i, got[i], w)
		}
	}
	if got[1].Message != "flushing" || got[1].Status != 500 || got[6].Status != 0 || got[6].Message == "" {
		t.Errorf("messages: %+v %+v", got[1], got[6])
	}
}

func TestHealthHidesTheCredentialsOfAnAddress(t *testing.T) {
	if got := healthOf("http://u:pw123456@h:8083", 0, nil, context.DeadlineExceeded); got.Address == "http://u:pw123456@h:8083" {
		t.Errorf("credentials shown: %+v", got)
	}
}
