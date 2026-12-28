package clusters

import (
	"encoding/json"
	"strings"
	"testing"
)

// A row of a drawing tells a floor as the full row does: a rate that lacks a partition, a size that lacks a replica.
func TestShortRowKeepsFloors(t *testing.T) {
	rate, size := 12.0, int64(10)
	b, err := json.Marshal(shortOf(&topicOut{Name: "a", Rate: &rate, RatePartial: true, Bytes: &size, SizePartial: true}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"rate_partial":true`, `"size_partial":true`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s missing from %s", want, b)
		}
	}
}
