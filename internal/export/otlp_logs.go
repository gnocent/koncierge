package export

import (
	"maps"
	"slices"
	"strings"
	"time"

	cpb "go.opentelemetry.io/proto/otlp/common/v1"
	lpb "go.opentelemetry.io/proto/otlp/logs/v1"
	rpb "go.opentelemetry.io/proto/otlp/resource/v1"

	"koncierge/internal/buildinfo"
)

// otlpLogsBatch turns events into requests: one log record per event, under the
// resource of its cluster, handed to send as soon as a request is full. As with
// the metrics, past a failure of send it does nothing more and done gives the
// error.
type otlpLogsBatch struct {
	observed uint64
	resource func(cluster string) *rpb.Resource
	send     func(data *lpb.LogsData, records int) error

	// resources are kept from one request to the next, scopes are those of the
	// request being filled.
	resources map[string]*rpb.Resource
	scopes    map[string]*lpb.ScopeLogs
	rls       []*lpb.ResourceLogs

	records, size int
	err           error
}

func newOTLPLogsBatch(observed time.Time, resource func(string) *rpb.Resource, send func(*lpb.LogsData, int) error) *otlpLogsBatch {
	return &otlpLogsBatch{observed: uint64(observed.UnixNano()), resource: resource, send: send,
		resources: map[string]*rpb.Resource{}, scopes: map[string]*lpb.ScopeLogs{}}
}

// done sends what is left and says whether everything went through.
func (b *otlpLogsBatch) done() error {
	b.flush()
	return b.err
}

func (b *otlpLogsBatch) flush() {
	if b.err == nil && b.records > 0 {
		b.err = b.send(&lpb.LogsData{ResourceLogs: b.rls}, b.records)
	}
	b.rls, b.records, b.size = nil, 0, 0
	clear(b.scopes)
}

// event adds the log record of an event: the time it happened and the time it
// is read, its severity, the sentence as the body, and what identifies and
// describes it as attributes.
func (b *otlpLogsBatch) event(e *Event) {
	if b.err != nil {
		return
	}
	scope := b.scopes[e.Cluster]
	if scope == nil {
		res := b.resources[e.Cluster]
		if res == nil {
			res = b.resource(e.Cluster)
			b.resources[e.Cluster] = res
		}
		scope = &lpb.ScopeLogs{Scope: &cpb.InstrumentationScope{Name: otlpScope, Version: buildinfo.Version}}
		b.rls = append(b.rls, &lpb.ResourceLogs{Resource: res, ScopeLogs: []*lpb.ScopeLogs{scope}})
		b.scopes[e.Cluster] = scope
	}
	attrs := []*cpb.KeyValue{otlpStr("event.id", e.ID), otlpStr("event.source", e.Source), otlpStr("event.type", e.Type)}
	if e.Subject != "" {
		attrs = append(attrs, otlpStr("subject", e.Subject))
	}
	if e.Link != "" {
		attrs = append(attrs, otlpStr("url.path", e.Link))
	}
	for _, name := range slices.Sorted(maps.Keys(e.Fields)) {
		attrs = append(attrs, otlpStr("koncierge."+name, e.Fields[name]))
	}
	rec := &lpb.LogRecord{
		ObservedTimeUnixNano: b.observed,
		SeverityNumber:       otlpSeverity(e.Severity),
		SeverityText:         otlpUTF8(e.Severity),
		Body:                 otlpValue(e.Message),
		Attributes:           attrs,
	}
	if !e.At.IsZero() {
		rec.TimeUnixNano = uint64(e.At.UnixNano())
	}
	scope.LogRecords = append(scope.LogRecords, rec)
	b.records++
	b.size += 64 + len(e.Message) + otlpAttrsSize(attrs)
	if b.records >= otlpMaxItems || b.size >= otlpMaxBytes {
		b.flush()
	}
}

// otlpSeverity maps the severities of Koncierge (info, warn, severe) to those of
// OpenTelemetry: severe is an error. An event with no severity, such as an
// action, is information.
func otlpSeverity(s string) lpb.SeverityNumber {
	switch strings.ToLower(s) {
	case "severe", "error":
		return lpb.SeverityNumber_SEVERITY_NUMBER_ERROR
	case "warn", "warning":
		return lpb.SeverityNumber_SEVERITY_NUMBER_WARN
	}
	return lpb.SeverityNumber_SEVERITY_NUMBER_INFO
}
