package export

// Counter is a sink that counts what it did, since it started: the figures of the
// target as /metrics gives them, one counter per key, as
// koncierge_export_<key>_total. The keys are a fixed set per sink and are all in
// CounterHelp.
type Counter interface {
	Counters() map[string]int64
}

// CounterHelp says what each key of a Counter counts, as the HELP line of its
// metric. The keys of the sinks do not repeat each other: a key has one meaning.
var CounterHelp = map[string]string{
	// OTLP.
	"requests":         "OTLP requests that the target took.",
	"points":           "Data points of the requests that the OTLP target took.",
	"records":          "Log records of the requests that the OTLP target took.",
	"rejected_points":  "Data points that the OTLP target took in a request and refused (partial success).",
	"rejected_records": "Log records that the OTLP target took in a request and refused (partial success).",
	// Elastic.
	"bulk_requests":  "Bulk requests made to Elasticsearch, those that failed included.",
	"docs":           "Documents that Elasticsearch took.",
	"docs_duplicate": "Documents that Elasticsearch already had (409: the same series at the same time, or the same event again).",
	"docs_rejected":  "Documents that Elasticsearch refused for good, or could not take after the retries.",
	"docs_retried":   "Times a document was offered again to Elasticsearch, which could not take it at once (429, 5xx).",
}
