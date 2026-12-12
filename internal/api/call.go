package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"koncierge/internal/auth"
)

// internalKey marks a request run in process by Call: only code of this
// binary can set it, never a client.
type internalKey struct{}

// Call runs a request through the routes, in process, on behalf of u: an
// assistant tool asks what the screens ask, under the same guard. The role
// of u is checked as for any request; no cookie, CSRF token or header is
// needed, u having been authenticated by the request that called the tool.
// The super administrator flag of u is taken off first: the settings are for a person at
// a screen, never for a tool of the assistant nor the MCP server, whatever they are asked.
// body, when not nil, is sent as JSON. It returns the status and the body
// of the answer.
func (s *Server) Call(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error) {
	u.Super = false
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		payload = b
	}
	req, err := http.NewRequestWithContext(context.WithValue(ctx, internalKey{}, u), method, target, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	rec := &recorder{header: http.Header{}, code: http.StatusOK}
	s.mux.ServeHTTP(rec, req)
	return rec.code, rec.body.Bytes(), nil
}

// recorder keeps the answer of a call in process.
type recorder struct {
	header http.Header
	code   int
	wrote  bool
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) WriteHeader(code int) {
	if !r.wrote {
		r.code, r.wrote = code, true
	}
}

func (r *recorder) Write(b []byte) (int, error) {
	r.wrote = true
	return r.body.Write(b)
}
