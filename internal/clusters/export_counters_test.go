package clusters

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/export"
)

// countingSink is a target that has counters of its own.
type countingSink struct {
	name     string
	counters map[string]int64
}

func (s *countingSink) Name() string                                      { return s.name }
func (s *countingSink) SendMetrics(context.Context, []export.Frame) error { return nil }
func (s *countingSink) SendEvents(context.Context, []export.Event) error  { return nil }
func (s *countingSink) Check(context.Context) error                       { return nil }
func (s *countingSink) Counters() map[string]int64                        { return s.counters }

// The figures that the sinks count themselves are on /metrics, one metric per key
// in the order of the keys, with a HELP line, a single TYPE line and a line per
// target that has the key; the figures of the runner for the frames that were not
// sent again and the events that were given up are there too.
func TestMetricsGiveTheCountersOfTheSinks(t *testing.T) {
	r, reg := exportRig(t, "clusters:\n  - id: demo\n    sim: small\n")
	a := &countingSink{name: "otlp", counters: map[string]int64{"requests": 3, "points": 120, "records": 4}}
	b := &countingSink{name: "elastic", counters: map[string]int64{"docs": 7, "docs_rejected": 1}}
	plain := &countingSink{name: "plain"} // counts nothing
	runner := export.NewRunner(config.Export{Interval: time.Minute, MaxSeries: 60}, reg, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)), a, b, plain)
	reg.SetExport(runner)
	text := r.metrics()

	for _, want := range []string{
		"koncierge_export_requests_total{target=\"otlp\"} 3\n",
		"koncierge_export_points_total{target=\"otlp\"} 120\n",
		"koncierge_export_records_total{target=\"otlp\"} 4\n",
		"koncierge_export_docs_total{target=\"elastic\"} 7\n",
		"koncierge_export_docs_rejected_total{target=\"elastic\"} 1\n",
		"koncierge_export_frames_unchanged_total{target=\"otlp\"} 0\n",
		"koncierge_export_events_rejected_total{target=\"elastic\"} 0\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("/metrics lacks %q", want)
		}
	}
	// A target does not make up a figure it does not count.
	if strings.Contains(text, "koncierge_export_requests_total{target=\"elastic\"}") || strings.Contains(text, "koncierge_export_docs_total{target=\"plain\"}") {
		t.Error("a target has a counter that its sink does not have")
	}

	// In the order of the keys, each documented, each once.
	last := -1
	for _, key := range []string{"docs", "docs_rejected", "points", "records", "requests"} {
		at := strings.Index(text, "# TYPE koncierge_export_"+key+"_total counter\n")
		if at <= last {
			t.Errorf("the metric of %q is at %d, after %d", key, at, last)
		}
		last = at
	}
	help := regexp.MustCompile(`(?m)^# HELP (koncierge_\w+) (\S.*)$`)
	documented := map[string]bool{}
	for _, m := range help.FindAllStringSubmatch(text, -1) {
		documented[m[1]] = true
	}
	types := map[string]int{}
	for _, m := range regexp.MustCompile(`(?m)^# TYPE (koncierge_\w+) `).FindAllStringSubmatch(text, -1) {
		types[m[1]]++
		if types[m[1]] > 1 {
			t.Errorf("%s is declared twice", m[1])
		}
		if !documented[m[1]] {
			t.Errorf("%s has no HELP line", m[1])
		}
	}
	if types["koncierge_export_requests_total"] != 1 {
		t.Errorf("types: %v", types)
	}
}
