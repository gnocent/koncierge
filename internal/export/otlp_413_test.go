package export

import (
	"encoding/hex"
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"koncierge/internal/config"
)

// noisy is a message that gzip does not shrink: its size on the wire is its size.
func noisy(r *rand.Rand, bytes int) string {
	b := make([]byte, bytes/2)
	for i := range b {
		b[i] = byte(r.IntN(256))
	}
	return hex.EncodeToString(b)
}

// tooBig answers 413 to a request above limit bytes on the wire, 200 to the
// others, and remembers which requests it took.
type tooBig struct {
	limit int64
	mu    sync.Mutex
	taken map[int]bool
}

func (b *tooBig) answer(n int, r *http.Request) (int, http.Header, []byte) {
	if r.ContentLength > b.limit {
		return http.StatusRequestEntityTooLarge, nil, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.taken == nil {
		b.taken = map[int]bool{}
	}
	b.taken[n] = true
	return http.StatusOK, nil, nil
}

// idsTaken lists the events that the requests taken hold, once each.
func idsTaken(t *testing.T, rc *otlpFake, b *tooBig) map[string]int {
	t.Helper()
	out := map[string]int{}
	for n, req := range rc.requests() {
		if !b.taken[n+1] {
			continue
		}
		for _, rl := range req.logs {
			for _, sl := range rl.ScopeLogs {
				for _, rec := range sl.LogRecords {
					for _, kv := range rec.Attributes {
						if kv.Key == "event.id" {
							out[otlpText(kv.Value)]++
						}
					}
				}
			}
		}
	}
	return out
}

func events(r *rand.Rand, n, size int, first ...Event) []Event {
	out := append([]Event{}, first...)
	for i := len(out); i < n; i++ {
		out = append(out, Event{Cluster: "c", ID: strconv.Itoa(i), At: at0, Source: SourceHistory, Type: "t", Message: noisy(r, size)})
	}
	return out
}

// A target that takes smaller requests than the page is sent gets the page in
// halves, as many times as it takes: every event arrives once, and nothing is
// given up. Without it the same page would come back at each period, and the
// events behind it would never be sent.
func TestOTLPSplitsWhatTheTargetRefusesForItsSize(t *testing.T) {
	rc := newOTLPFake(t)
	limit := &tooBig{limit: 2_500}
	rc.answer = limit.answer
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	r := rand.New(rand.NewPCG(1, 2))
	all := events(r, 60, 150) // some 9 kB on the wire: a few halvings
	if err := s.SendEvents(t.Context(), all); err != nil {
		t.Fatalf("a page that is too big for the target stays: %v", err)
	}
	got := idsTaken(t, rc, limit)
	if len(got) != len(all) {
		t.Errorf("%d events taken of %d", len(got), len(all))
	}
	for id, n := range got {
		if n != 1 {
			t.Errorf("event %s taken %d times", id, n)
		}
	}
	if c := s.Counts(); c.Records != int64(len(all)) || c.RejectedRecords != 0 {
		t.Errorf("counts: %+v", c)
	}
	n := len(rc.requests())
	if n == len(limit.taken) {
		t.Error("the target refused nothing: the test says nothing")
	}
	if n > 2*len(all) {
		t.Errorf("%d requests for %d events", n, len(all))
	}
}

// A record that is too big alone is refused for good, once the target has shown
// that it takes the others: it is counted and told, and does not hold the rest back.
func TestOTLPGivesUpOnARecordTooBigAlone(t *testing.T) {
	rc := newOTLPFake(t)
	limit := &tooBig{limit: 4_000}
	rc.answer = limit.answer
	var logs strings.Builder
	sink, err := newOTLP(config.ExportOTLP{URL: rc.URL}, otlpLogger(&logs))
	if err != nil {
		t.Fatal(err)
	}
	s := sink.(*otlpSink)
	r := rand.New(rand.NewPCG(3, 4))
	giant := Event{Cluster: "c", ID: "giant", At: at0, Source: SourceHistory, Type: "t", Message: noisy(r, 20_000)}
	all := events(r, 12, 100, Event{Cluster: "c", ID: "0", At: at0, Source: SourceHistory, Type: "t", Message: "first"}, giant)
	err = s.SendEvents(t.Context(), all)
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindRejected || !e.Permanent || e.Refused != 1 {
		t.Fatalf("error %#v", err)
	}
	got := idsTaken(t, rc, limit)
	if len(got) != len(all)-1 || got["giant"] != 0 {
		t.Errorf("%d events taken of %d, the giant one %d times", len(got), len(all), got["giant"])
	}
	if c := s.Counts(); c.Records != int64(len(all)-1) || c.RejectedRecords != 1 {
		t.Errorf("counts: %+v", c)
	}
	if text := logs.String(); !strings.Contains(text, "giant") {
		t.Errorf("the record given up is not told: %q", text)
	}
}
