package assistant

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A stream over the cap says so, instead of being cut short without a word.
func TestStreamOverTheCapSaysTooMuch(t *testing.T) {
	old := maxStreamBytes
	maxStreamBytes = 1 << 10
	t.Cleanup(func() { maxStreamBytes = old })
	body := strings.Repeat("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n", 100) + "data: [DONE]\n\n"
	_, _, err := readStream(strings.NewReader(body), func(string) {}, 0)
	if !errors.Is(err, errStreamTooBig) || !strings.Contains(err.Error(), "answered too much") {
		t.Fatalf("err = %v", err)
	}
	maxStreamBytes = 1 << 20
	if _, _, err := readStream(strings.NewReader(body), func(string) {}, 0); err != nil {
		t.Fatal(err)
	}
}

// A model that goes round in circles is stopped and asked again, once: the
// person gets the second answer in seconds, not an error at the end of the budget.
func TestAModelThatThinksOnIsAskedAgain(t *testing.T) {
	old := maxThought
	maxThought = 1_000
	t.Cleanup(func() { maxThought = old })
	for _, name := range []string{"reasoning", "reasoning_content"} {
		var asked atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			think := func(n int) {
				for i := 0; i < n && r.Context().Err() == nil; i++ {
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"\",%q:%q}}]}\n\n", name, strings.Repeat("a", 100))
				}
			}
			if asked.Add(1) == 1 {
				think(100_000) // never a word
				return
			}
			think(30) // over the cap: the second time is given its time
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"three brokers\"}}]}\n\ndata: [DONE]\n\n")
		}))
		l := &llm{url: srv.URL, model: "m", http: srv.Client()}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		m, _, err := l.ask(ctx, []message{{Role: "user", Content: "how many brokers?"}}, nil, func(string) {})
		cancel()
		srv.Close()
		if err != nil || m.Content != "three brokers" || asked.Load() != 2 {
			t.Fatalf("%s: %q, %v, asked %d times", name, m.Content, err, asked.Load())
		}
	}
}

// Thinking within the cap, or after a first word or a first call, stops nothing.
func TestAModelMayThink(t *testing.T) {
	think := func(n int) string {
		return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"reasoning\":%q}}]}\n\n", strings.Repeat("a", n))
	}
	const word = "data: {\"choices\":[{\"delta\":{\"content\":\"yes\"}}]}\n\n"
	const call = "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"a\",\"function\":{\"name\":\"clusters\",\"arguments\":\"{}\"}}]}}]}\n\n"
	for name, body := range map[string]string{
		"within the cap": think(900) + word,
		"after a word":   think(900) + word + think(900),
		"after a call":   think(900) + call + think(900),
	} {
		if _, _, err := readStream(strings.NewReader(body+"data: [DONE]\n\n"), func(string) {}, 1_000); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := readStream(strings.NewReader(think(900)+think(900)+word), func(string) {}, 1_000); !errors.Is(err, errThinksOn) {
		t.Errorf("over the cap: %v", err)
	}
}
