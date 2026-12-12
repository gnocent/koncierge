package connect

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/config"
)

func offsetsClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(config.Connect{Name: "c", URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStopAndOffsets(t *testing.T) {
	var got []string
	c := offsetsClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		switch {
		case r.URL.Path == "/connectors/s/stop":
			w.WriteHeader(204)
		case r.Method == "GET":
			w.Write([]byte(`{"offsets":[{"partition":{"filename":"f"},"offset":{"position":6}}]}`))
		case r.Method == "PATCH":
			w.Write([]byte(`{"message":"The Connect framework-managed offsets for this connector have been altered successfully. However, ..."}`))
		default:
			w.Write([]byte(`{"message":"The offsets for this connector have been reset successfully"}`))
		}
	})
	ctx := context.Background()
	if err := c.Stop(ctx, "s"); err != nil {
		t.Fatal(err)
	}
	offs, err := c.SourceOffsets(ctx, "s")
	if err != nil || len(offs) != 1 || offs[0].Offset["position"] != float64(6) {
		t.Fatalf("offsets %v %v", offs, err)
	}
	out, err := c.AlterOffsets(ctx, "s", []Offset{{Partition: map[string]any{"filename": "f"}}})
	if err != nil || !out.FrameworkOnly {
		t.Fatalf("alter %v %v", out, err)
	}
	if !strings.Contains(got[2], `"offset":null`) {
		t.Fatalf("a nil offset must be sent as null: %s", got[2])
	}
	out, err = c.ResetOffsets(ctx, "s")
	if err != nil || out.FrameworkOnly || !strings.Contains(out.Message, "reset") {
		t.Fatalf("reset %v %v", out, err)
	}
}

func TestUnsupported(t *testing.T) {
	cases := []struct {
		status      int
		msg         string
		unsupported bool
	}{
		{404, "Connector x not found", false},
		{404, "Unknown connector x", false},
		{404, "HTTP 404 Not Found", true},
		{404, "", true},
		{405, "HTTP 405 Method Not Allowed", true},
		{400, "Connectors must be in the STOPPED state", false},
	}
	for _, tc := range cases {
		c := offsetsClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			if tc.msg != "" {
				w.Write([]byte(`{"error_code":1,"message":"` + tc.msg + `"}`))
			}
		})
		err := c.Stop(context.Background(), "x")
		if Unsupported(err) != tc.unsupported {
			t.Errorf("%d %q: unsupported %v", tc.status, tc.msg, Unsupported(err))
		}
		if tc.status == 404 && !tc.unsupported && !NotFound(err) {
			t.Errorf("%q must stay NotFound", tc.msg)
		}
	}
}

func TestStopUnknownAndSecret(t *testing.T) {
	c := offsetsClient(t, func(w http.ResponseWriter, r *http.Request) {
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	})
	if err := c.Stop(context.Background(), "x"); !StateUnknown(err) {
		t.Fatalf("a write without answer must be unknown: %v", err)
	}
	c = offsetsClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`{"message":"bad password=hunter22 here"}`))
	})
	err := c.Stop(context.Background(), "x")
	if err == nil || strings.Contains(err.Error(), "hunter22") {
		t.Fatalf("secret leaked: %v", err)
	}
}
