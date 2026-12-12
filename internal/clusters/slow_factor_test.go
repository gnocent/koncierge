package clusters

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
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

// throughputBudget is the time the estimate of the throughput at scale may take.
func throughputBudget(factor float64) time.Duration {
	return time.Duration(float64(10*time.Second) * factor)
}

// The defaults of the factor: 10 s for the estimate, and every unusable value gives 1.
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
	if got := throughputBudget(slowFactor(t)); got != 10*time.Second {
		t.Errorf("default budget %v, want 10s", got)
	}
	if got := throughputBudget(2.5); got != 25*time.Second {
		t.Errorf("budget at 2.5: %v, want 25s", got)
	}
}
