package collector

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// slowFactor reads KONCIERGE_TEST_SLOW, the factor by which a slower machine stretches the time
// thresholds of the scale tests: a decimal number of 1 or more. Absent, empty or below 1 it is 1;
// an unreadable value is said in the log of the test and counts as 1.
func slowFactor(t testing.TB) float64 {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("KONCIERGE_TEST_SLOW"))
	if raw == "" {
		return 1
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		t.Logf("KONCIERGE_TEST_SLOW=%q is not a number: the factor is 1", raw)
		return 1
	}
	return max(f, 1)
}

// ingestRatio is the largest ratio of the ingestion with the log over the ingestion without it.
func ingestRatio(factor float64) float64 { return 1 + 0.10*factor }

// The defaults of the factor: a ratio of 1.10, and every unusable value gives 1.
func TestSlowFactorKeepsTheDefaultThreshold(t *testing.T) {
	for _, c := range []struct {
		env  string
		want float64
	}{{"", 1}, {"1", 1}, {"0.5", 1}, {"-3", 1}, {"abc", 1}, {"NaN", 1}, {"+Inf", 1}, {"2.5", 2.5}, {" 3 ", 3}} {
		t.Setenv("KONCIERGE_TEST_SLOW", c.env)
		if got := slowFactor(t); got != c.want {
			t.Errorf("KONCIERGE_TEST_SLOW=%q: factor %v, want %v", c.env, got, c.want)
		}
	}
	t.Setenv("KONCIERGE_TEST_SLOW", "")
	if got := ingestRatio(slowFactor(t)); math.Abs(got-1.10) > 1e-9 {
		t.Errorf("default ratio %v, want 1.10", got)
	}
	if got := ingestRatio(3); math.Abs(got-1.30) > 1e-9 {
		t.Errorf("ratio at 3: %v, want 1.30", got)
	}
}
