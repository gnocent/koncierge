package collector

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The failure of the reading by topic is said when it appears or changes, and when it ends: never at every round.
func TestTheProblemOfTheReadingByTopicIsLoggedOnceNotAtEveryRound(t *testing.T) {
	var buf bytes.Buffer
	c := New(config.Cluster{ID: "x"}, nil, nil, Options{Log: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))})
	rec := &brokerRec{}
	lines := func() int { return strings.Count(buf.String(), "\n") }
	for _, step := range []struct {
		problem string
		lines   int
		level   string
	}{
		{"", 0, ""}, {"mbean missing", 1, "WARN"}, {"mbean missing", 1, ""}, {"timeout", 2, "WARN"}, {"timeout", 2, ""}, {"", 3, "INFO"}, {"", 3, ""},
	} {
		c.noteTopicsProblem(rec, 3, step.problem)
		if got := lines(); got != step.lines {
			t.Fatalf("after %q: %d lines, want %d: %s", step.problem, got, step.lines, buf.String())
		}
		if step.level != "" && !strings.Contains(buf.String()[strings.LastIndex(strings.TrimSpace(buf.String()), "\n")+1:], "level="+step.level) {
			t.Errorf("after %q: not a %s line: %s", step.problem, step.level, buf.String())
		}
	}
}
