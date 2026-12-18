package assistant

import (
	"errors"
	"strings"
	"testing"
)

// A stream over the cap says so, instead of being cut short without a word.
func TestStreamOverTheCapSaysTooMuch(t *testing.T) {
	old := maxStreamBytes
	maxStreamBytes = 1 << 10
	t.Cleanup(func() { maxStreamBytes = old })
	body := strings.Repeat("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n", 100) + "data: [DONE]\n\n"
	_, _, err := readStream(strings.NewReader(body), func(string) {})
	if !errors.Is(err, errStreamTooBig) || !strings.Contains(err.Error(), "answered too much") {
		t.Fatalf("err = %v", err)
	}
	maxStreamBytes = 1 << 20
	if _, _, err := readStream(strings.NewReader(body), func(string) {}); err != nil {
		t.Fatal(err)
	}
}
