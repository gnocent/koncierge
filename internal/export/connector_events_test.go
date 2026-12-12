package export

import (
	"encoding/json"
	"testing"
	"time"

	lpb "go.opentelemetry.io/proto/otlp/logs/v1"
	rpb "go.opentelemetry.io/proto/otlp/resource/v1"
)

// The events of the connectors of Kafka Connect (types with a dot, details of the
// failure) go to both targets as the other events of the journal do: the type is a
// value, never a name, and the details are fields.
func TestTheEventsOfConnectorsAreEncodedLikeTheOthers(t *testing.T) {
	at := time.Date(2026, 11, 7, 14, 30, 0, 0, time.UTC)
	details := json.RawMessage(`{"connect":"main","connector":"orders-sink","failed_tasks":1,"state":"RUNNING","trace":"org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded ← x.Y: Schema 7 not found"}`)
	e := &Event{
		Cluster: "prod", ID: "h:prod:2026-W45:12", At: at, Source: SourceHistory, Type: "connector.failed", Severity: "warn",
		Subject: "main/orders-sink", Message: "connector.failed main/orders-sink: boom", Link: "/c/prod/events?at=1", Fields: Flatten(details),
	}
	_, doc := esEventDoc(e)
	expect(t, "elastic", roundTrip(t, doc), map[string]any{
		"event.type": "connector.failed", "event.severity": "warn", "event.category": "history", "kafka.cluster.name": "prod",
		"koncierge.subject": "main/orders-sink", "koncierge.connect": "main", "koncierge.connector": "orders-sink", "koncierge.failed_tasks": "1",
		"koncierge.state": "RUNNING", "koncierge.trace": "org.apache.kafka.connect.errors.ConnectException: Tolerance exceeded ← x.Y: Schema 7 not found",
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
	if got["event.type"] != "connector.failed" || got["subject"] != "main/orders-sink" || got["koncierge.connector"] != "orders-sink" || got["koncierge.failed_tasks"] != "1" ||
		rec.SeverityText != "warn" || rec.Body.GetStringValue() != e.Message {
		t.Errorf("record %+v, attributes %v", rec, got)
	}
}
