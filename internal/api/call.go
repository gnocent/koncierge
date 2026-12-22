package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"

	"koncierge/internal/auth"
)

// internalKey marks a request run in process by Call: only code of this
// binary can set it, never a client.
type internalKey struct{}

// batchKey carries the batch and the source of the writes made under a context.
type batchKey struct{}

type batchVal struct{ batch, source string }

// NewBatchID is a fresh random identifier of a batch of writes.
func NewBatchID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// WithBatch marks the writes made under ctx as one batch from source
// ("assistant", "mcp" or "ui").
func WithBatch(ctx context.Context, batch, source string) context.Context {
	return context.WithValue(ctx, batchKey{}, batchVal{batch, source})
}

// BatchOf is the batch and the source of the writes of r. A request that
// carries none is an ordinary request of the interface: a batch of its own,
// source "ui".
func BatchOf(r *http.Request) (batch, source string) {
	if v, ok := r.Context().Value(batchKey{}).(batchVal); ok {
		return v.batch, v.source
	}
	return NewBatchID(), "ui"
}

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
	return s.call(ctx, u, method, target, body)
}

// clusterAddRoutes are the only two routes of the super administrators that CallClusterAdd runs.
var clusterAddRoutes = []string{"POST /api/v1/clusters/check", "POST /api/v1/clusters"}

// CallClusterAdd runs, in process, the check of a cluster or its add (the assistant "Add a cluster"), for
// a super administrator that the tool of the assistant speaks for, with the Super flag that Call takes
// off. Any other route, and any caller that is not a super administrator, is refused: the routes
// themselves are the ones of the interface, with their own checks, versions and codes.
func (s *Server) CallClusterAdd(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error) {
	if !u.Super || !slices.Contains(clusterAddRoutes, method+" "+target) {
		return http.StatusNotFound, []byte(`{"error":"no such route","code":"not_found"}`), nil
	}
	return s.call(ctx, u, method, target, body)
}

func (s *Server) call(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error) {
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
