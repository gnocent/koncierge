package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/store"
)

// apiError is the JSON body of every error: {"error": message, "code": code}.
// Codes: bad_request, not_found, unauthenticated, forbidden, csrf,
// cross_site, throttled, invalid_credentials, no_auth, not_local,
// directory_unavailable, auth_unavailable, storage_full, internal, plus those of the
// cluster routes.
type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

// WriteJSON writes v as the JSON body of a status response, never cached.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes an error body.
func WriteError(w http.ResponseWriter, status int, code, msg string) {
	WriteJSON(w, status, apiError{Error: msg, Code: code})
}

// HTTPError is an error that Fail writes as is: a handler returns it to
// answer with a precise status and code.
type HTTPError struct {
	Status int
	Code   string
	Msg    string
	// Cluster is the cluster whose role was missing, for the journal of the refusals of a 403 `forbidden`: empty, the
	// one of the request ({id}).
	Cluster string
}

func (e *HTTPError) Error() string { return e.Msg }

// Error returns an HTTPError.
func Error(status int, code, msg string) error {
	return &HTTPError{Status: status, Code: code, Msg: msg}
}

// BadRequest returns a 400 bad_request error.
func BadRequest(msg string) error { return Error(http.StatusBadRequest, "bad_request", msg) }

// NotFound returns a 404 not_found error.
func NotFound(msg string) error { return Error(http.StatusNotFound, "not_found", msg) }

// writeDiskFull answers 503 storage_full when err is a write refused for
// want of room (the disk of meta.db is full), and says whether it did. The
// cause is in the journal, as for any failed request.
func (s *Server) writeDiskFull(w http.ResponseWriter, r *http.Request, err error) bool {
	if !s.store.DiskFull(err) {
		return false
	}
	s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	WriteError(w, http.StatusServiceUnavailable, "storage_full", "Koncierge cannot write to its database: the disk is full")
	return true
}

// Fail maps an error to an HTTP answer: an HTTPError as is,
// store.ErrNotFound to 404, a full disk to 503 storage_full, anything else
// to 500 (logged).
func (s *Server) Fail(w http.ResponseWriter, r *http.Request, err error) {
	var he *HTTPError
	switch {
	case errors.As(err, &he):
		if he.Status == http.StatusForbidden && he.Code == "forbidden" {
			s.DeniedOn(r, he.Cluster, "operator")
		}
		WriteError(w, he.Status, he.Code, he.Msg)
	case errors.Is(err, store.ErrNotFound):
		WriteError(w, http.StatusNotFound, "not_found", err.Error())
	case s.writeDiskFull(w, r, err):
	default:
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		WriteError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

// maxBody bounds a JSON request body.
const maxBody = 1 << 20

// DecodeJSON reads a strict JSON body into v: unknown fields are refused,
// as is a body over 1 MiB. The error is a BadRequest.
func DecodeJSON(r *http.Request, v any) error { return DecodeJSONMax(r, v, maxBody) }

// DecodeJSONMax is DecodeJSON for a body that may be larger, up to max bytes.
func DecodeJSONMax(r *http.Request, v any, max int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, max))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return BadRequest("invalid JSON body: " + err.Error())
	}
	return nil
}

// maxDate bounds the dates accepted from a request.
var maxDate = time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC)

// TimeParam reads a date query parameter given in epoch milliseconds or
// RFC 3339; now (the server clock) when absent. The result is UTC.
func (s *Server) TimeParam(r *http.Request, name string) (time.Time, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return s.clock.Now(), nil
	}
	var t time.Time
	if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
		t = time.UnixMilli(ms).UTC()
	} else if t, err = time.Parse(time.RFC3339, v); err != nil {
		return time.Time{}, BadRequest("invalid date " + name + "=" + v)
	}
	if t.Before(time.UnixMilli(0)) || t.After(maxDate) {
		return time.Time{}, BadRequest("date out of range " + name + "=" + v)
	}
	return t.UTC(), nil
}

// spanRe is a relative date: `-PnDTnHnMnS`, days at the largest unit (no week, month or year), at least one part.
var spanRe = regexp.MustCompile(`^-P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

// maxSpan bounds a relative date: a year.
const maxSpan = 366 * 24 * time.Hour

// TimeOrSpanParam is TimeParam for the bounds of a reading of messages, which also take a duration back from now (`-PT15M`, `-P1DT2H`).
// A duration is resolved against the server clock; with a `cursor` it is a 400 (the window of a cursor is the first page's, in dates).
func (s *Server) TimeOrSpanParam(r *http.Request, name string) (time.Time, error) {
	v := r.URL.Query().Get(name)
	if !strings.HasPrefix(v, "-") {
		return s.TimeParam(r, name)
	}
	m := spanRe.FindStringSubmatch(v)
	if m == nil || v == "-P" || strings.HasSuffix(v, "T") {
		return time.Time{}, BadRequest("invalid duration " + name + "=" + v + " (expected -PnDTnHnMnS)")
	}
	if r.URL.Query().Has("cursor") {
		return time.Time{}, BadRequest(name + " as a duration goes with no cursor: the window of a cursor is the first page's")
	}
	var d time.Duration
	for i, unit := range []time.Duration{24 * time.Hour, time.Hour, time.Minute, time.Second} {
		if m[i+1] == "" {
			continue
		}
		n, err := strconv.ParseInt(m[i+1], 10, 64)
		if err != nil || n > int64(maxSpan/unit) {
			return time.Time{}, BadRequest("duration out of range " + name + "=" + v)
		}
		d += time.Duration(n) * unit
	}
	if d <= 0 || d > maxSpan {
		return time.Time{}, BadRequest("duration out of range " + name + "=" + v)
	}
	return s.clock.Now().Add(-d).UTC(), nil
}

// IntParam reads an integer query parameter within [lo, hi]; def when absent.
func IntParam(r *http.Request, name string, def, lo, hi int) (int, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		return 0, BadRequest(fmt.Sprintf("invalid %s=%s (expected an integer from %d to %d)", name, v, lo, hi))
	}
	return n, nil
}

// BoolParam reads a boolean query parameter (1/true/yes/on, 0/false/no/off).
func BoolParam(r *http.Request, name string, def bool) bool {
	switch strings.ToLower(r.URL.Query().Get(name)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// ListParam reads a repeated or comma-separated query parameter.
func ListParam(r *http.Request, name string) []string {
	var out []string
	for _, v := range r.URL.Query()[name] {
		for _, x := range strings.Split(v, ",") {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
	}
	return out
}

// Page is a slice of a list: {"total": n, "offset": o, "items": [...]}.
type Page[T any] struct {
	Total  int `json:"total"`
	Offset int `json:"offset"`
	Items  []T `json:"items"`
}

// Paginate slices items with the limit (1 to 10000, 200 by default) and
// offset query parameters.
func Paginate[T any](r *http.Request, items []T) (Page[T], error) {
	limit, err := IntParam(r, "limit", 200, 1, 10000)
	if err != nil {
		return Page[T]{}, err
	}
	offset, err := IntParam(r, "offset", 0, 0, 1<<30)
	if err != nil {
		return Page[T]{}, err
	}
	p := Page[T]{Total: len(items), Offset: offset, Items: []T{}}
	if offset < len(items) {
		p.Items = items[offset:min(len(items), offset+limit)]
	}
	return p, nil
}
