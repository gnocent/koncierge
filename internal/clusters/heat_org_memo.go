package clusters

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The grid of the lists over 7 or 15 days reads every series of the period (25,000 topics, 8 s on the large preset): it is
// kept by key (cluster, kind of list, measure, unit, filters, period) and made again in the background, so that an answer is
// at hand after the first.
const (
	// orgMemoSpan is the shortest period that is kept: a day is fast and always fresh.
	orgMemoSpan = 7 * 24 * time.Hour
	// orgMemoEvery is the age from which a key is made again, in the background, when it is asked for.
	orgMemoEvery = 5 * time.Minute
	// liveMemoFor is how long an answer of the present over less than orgMemoSpan is given again; it is never made in the background.
	liveMemoFor = time.Minute
	// orgMemoForget is how long a key that nobody asks for is kept.
	orgMemoForget = 15 * time.Minute
	// orgMemoKeys bounds the memory: at most this many keys, each an answer of 48 rows and one (about 100 KB for 90 columns, four
	// times that for 200 rows); the one asked for least recently goes first. 64 keys are some 6 to 25 MB.
	orgMemoKeys = 64
)

// orgMemo keeps the answers of the grid. The zero value is ready.
type orgMemo struct {
	mu      sync.Mutex
	entries map[string]*orgMemoEntry
	// wg counts the refreshes running: a test waits for them.
	wg sync.WaitGroup
}

type orgMemoEntry struct {
	body       []byte
	computedAt time.Time
	lastAsked  time.Time
	// flight is the computation under way, on the first answer or a refresh: those who ask meanwhile wait for it, none starts another.
	flight *orgFlight
}

type orgFlight struct {
	done   chan struct{}
	body   []byte
	status int
}

// getFor is get for an answer that is good for life only: past it, the key is made again and waited for.
func (m *orgMemo) getFor(ctx context.Context, key string, life time.Duration, now func() time.Time, to int64, compute func(to int64) ([]byte, int)) (body []byte, status int, hit bool) {
	m.mu.Lock()
	if e := m.entries[key]; e != nil && e.body != nil && now().Sub(e.computedAt) >= life {
		delete(m.entries, key)
	}
	m.mu.Unlock()
	return m.get(ctx, key, now, to, compute)
}

// get gives the answer of a key. compute makes it (the answer and its status, for the date `to` of the window in Unix ms): it runs once
// at a time per key. A key not made yet waits for it; a key made gives its answer at once, and, when it is `orgMemoEvery` old, is made
// again in the background. Only an answer of 200 is kept. hit says that the answer was there.
func (m *orgMemo) get(ctx context.Context, key string, now func() time.Time, to int64, compute func(to int64) ([]byte, int)) (body []byte, status int, hit bool) {
	m.mu.Lock()
	t := now()
	m.sweepLocked(t)
	e := m.entries[key]
	if e != nil && e.body != nil {
		e.lastAsked = t
		if t.Sub(e.computedAt) >= orgMemoEvery && e.flight == nil {
			f := &orgFlight{done: make(chan struct{})}
			e.flight = f
			m.wg.Add(1)
			go func() {
				defer m.wg.Done()
				b, st := compute(now().UnixMilli())
				m.mu.Lock()
				defer m.mu.Unlock()
				if st == http.StatusOK {
					e.body, e.computedAt = b, now()
				}
				e.flight = nil
				close(f.done)
			}()
		}
		b := e.body
		m.mu.Unlock()
		return b, http.StatusOK, true
	}
	if e != nil && e.flight != nil {
		f := e.flight
		m.mu.Unlock()
		select {
		case <-f.done:
			return f.body, f.status, false
		case <-ctx.Done():
			return nil, http.StatusServiceUnavailable, false
		}
	}
	f := &orgFlight{done: make(chan struct{})}
	if m.entries == nil {
		m.entries = map[string]*orgMemoEntry{}
	}
	e = &orgMemoEntry{lastAsked: t, flight: f}
	m.entries[key] = e
	m.mu.Unlock()

	b, st := compute(to)
	m.mu.Lock()
	defer m.mu.Unlock()
	f.body, f.status = b, st
	if st == http.StatusOK {
		e.body, e.computedAt = b, now()
		// The bound is kept when an answer is kept: a key being made may be there over it, for as long as it takes.
		defer m.evictLocked(key)
	} else if m.entries[key] == e {
		delete(m.entries, key)
	}
	e.flight = nil
	close(f.done)
	return b, st, false
}

// sweepLocked forgets the keys that nobody has asked for during orgMemoForget.
func (m *orgMemo) sweepLocked(now time.Time) {
	for k, e := range m.entries {
		if e.flight == nil && now.Sub(e.lastAsked) >= orgMemoForget {
			delete(m.entries, k)
		}
	}
}

// evictLocked keeps at most orgMemoKeys keys (those being made not counted out), the one just made excepted: the least recently asked goes first.
func (m *orgMemo) evictLocked(keep string) {
	for len(m.entries) > orgMemoKeys {
		oldest, at := "", time.Time{}
		for k, e := range m.entries {
			if k != keep && e.flight == nil && (oldest == "" || e.lastAsked.Before(at)) {
				oldest, at = k, e.lastAsked
			}
		}
		if oldest == "" {
			return
		}
		delete(m.entries, oldest)
	}
}

// size is how many keys are kept.
func (m *orgMemo) size() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

// captureWriter takes the answer of a handler in memory.
type captureWriter struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func (c *captureWriter) Header() http.Header {
	if c.header == nil {
		c.header = http.Header{}
	}
	return c.header
}
func (c *captureWriter) WriteHeader(status int)      { c.status = status }
func (c *captureWriter) Write(b []byte) (int, error) { return c.buf.Write(b) }

// orgHeat answers the grid.
func (h *handlers) orgHeat(w http.ResponseWriter, r *http.Request) {
	h.keptOverWeek(w, r, h.orgHeatNow)
}

// keptOverWeek answers with now: over a day, at once; over 7 days or more of the present, from the memo.
func (h *handlers) keptOverWeek(w http.ResponseWriter, r *http.Request, now http.HandlerFunc) {
	h.kept(w, r, now, 0)
}

// keptLive is keptOverWeek that also keeps, for liveMemoFor, the answers of the present over a shorter period.
func (h *handlers) keptLive(w http.ResponseWriter, r *http.Request, now http.HandlerFunc) {
	h.kept(w, r, now, liveMemoFor)
}

func (h *handlers) kept(w http.ResponseWriter, r *http.Request, now http.HandlerFunc, life time.Duration) {
	if r.URL.Query().Get("at") != "" {
		now(w, r)
		return
	}
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	span := time.Duration(to-from) * time.Millisecond
	short := span < orgMemoSpan
	// A short window that does not end now is another question each time.
	if short && (life == 0 || h.reg.clk.Now().Sub(time.UnixMilli(to)).Abs() > life) {
		now(w, r)
		return
	}
	// The key is the question without its dates (the window is the same length each time and ends when the answer was made),
	// and what the caller may read.
	q := url.Values{}
	for k, v := range r.URL.Query() {
		if k != "from" && k != "to" {
			q[k] = v
		}
	}
	u := h.s.User(r)
	key := strings.Join([]string{c.Cfg.ID, r.URL.Path, q.Encode(), strconv.FormatInt(int64(span/time.Millisecond), 10),
		fmt.Sprint(u.RoleOn(c.Cfg.ID), u.Unmasked, u.Super)}, "\x00")
	compute := func(end int64) ([]byte, int) {
		r2 := r.Clone(context.WithoutCancel(r.Context()))
		v := r2.URL.Query()
		v.Set("to", strconv.FormatInt(end, 10))
		v.Set("from", strconv.FormatInt(end-int64(span/time.Millisecond), 10))
		r2.URL.RawQuery = v.Encode()
		cw := &captureWriter{status: http.StatusOK}
		now(cw, r2)
		return cw.buf.Bytes(), cw.status
	}
	var body []byte
	var status int
	if short {
		body, status, _ = h.reg.orgMemo.getFor(r.Context(), key, life, h.reg.clk.Now, to, compute)
	} else {
		body, status, _ = h.reg.orgMemo.get(r.Context(), key, h.reg.clk.Now, to, compute)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
