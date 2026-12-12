package export

import (
	"testing"
	"time"

	lpb "go.opentelemetry.io/proto/otlp/logs/v1"
	rpb "go.opentelemetry.io/proto/otlp/resource/v1"
)

// The phase event of an alert (a notification of alerts.events) goes to both targets as the other
// phases do: neither the OTLP encoding nor the Elastic one knows the phases, the type is a value.
func TestThePhaseEventOfAnAlertIsExportedLikeTheOthers(t *testing.T) {
	at := time.Date(2026, 11, 15, 14, 2, 0, 0, time.UTC)
	e := &Event{
		Cluster: "prod", ID: "n:7", At: at, Source: SourceAlert, Type: "alert.event", Severity: "severe", Subject: "topics-prod-supprimes",
		Message: "[prod] 2 topics deleted", Link: "/c/prod/alerts",
		Fields: map[string]string{"rule": "topics-prod-supprimes", "event_types": "topic_deleted", "total": "2", "items": "prod.a,prod.b",
			"since": "2026-11-15T14:01:00Z", "last": "2026-11-15T14:01:30Z"},
	}
	_, doc := esEventDoc(e)
	expect(t, "elastic", roundTrip(t, doc), map[string]any{
		"event.type": "alert.event", "event.severity": "severe", "event.category": "alert", "kafka.cluster.name": "prod",
		"koncierge.subject": "topics-prod-supprimes", "koncierge.rule": "topics-prod-supprimes", "koncierge.event_types": "topic_deleted",
		"koncierge.total": "2", "koncierge.items": "prod.a,prod.b", "koncierge.since": "2026-11-15T14:01:00Z", "koncierge.last": "2026-11-15T14:01:30Z",
	})

	var sent *lpb.LogsData
	batch := newOTLPLogsBatch(at, func(string) *rpb.Resource { return &rpb.Resource{} }, func(d *lpb.LogsData, _ int) error {
		sent = d
		return nil
	})
	batch.event(e)
	if err := batch.done(); err != nil || sent == nil {
		t.Fatalf("send: %v %v", sent, err)
	}
	rec := sent.ResourceLogs[0].ScopeLogs[0].LogRecords[0]
	got := map[string]string{}
	for _, kv := range rec.Attributes {
		got[kv.Key] = kv.Value.GetStringValue()
	}
	if got["event.type"] != "alert.event" || got["koncierge.rule"] != "topics-prod-supprimes" || got["koncierge.total"] != "2" ||
		got["koncierge.last"] != "2026-11-15T14:01:30Z" || rec.SeverityText != "severe" || rec.Body.GetStringValue() != e.Message {
		t.Errorf("record %+v, attributes %v", rec, got)
	}
}
