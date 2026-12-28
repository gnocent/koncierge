package clusters

import (
	"testing"

	"koncierge/internal/connect"
)

// A cause names the setting that its line cites, never its value: the longest key when two are cited, the same at every reading.
func TestCauseNamesItsSetting(t *testing.T) {
	failed := func(line string, cfg map[string]string) connect.Connector {
		return connect.Connector{State: connect.Running, Config: cfg, Tasks: []connect.Task{{State: connect.Failed, Trace: "org.apache.kafka.common.config.ConfigException: " + line}}}
	}
	cfg := map[string]string{"name": "x", "topics": "a", "connection.url": "u", "connection.user": "v", "a.url": "w", "b.url": "z", "s3.bucket.name": "b"}
	for line, want := range map[string]string{
		"Invalid value for configuration connection.url.":           "connection.url",
		"a.url and connection.user are both wrong":                  "connection.user",
		"b.url or a.url is wrong":                                   "a.url",
		"xconnection.url, connection.url.extra and name and topics": "",
	} {
		cn := failed(line, cfg)
		for range 100 {
			if got := causesOf(cn)[0].Setting; got != want {
				t.Fatalf("%q: %q, want %q", line, got, want)
			}
		}
	}
	if got := causesOf(failed("Missing required configuration: The specified bucket does not exist", cfg)); got[0].Setting != "" {
		t.Errorf("another code never guesses: %+v", got)
	}
	gone := connect.Connector{State: connect.Failed, Config: cfg, Trace: "com.amazonaws.services.s3.model.AmazonS3Exception: The specified bucket does not exist"}
	if got := causesOf(gone); len(got) != 1 || got[0].Code != "target_missing" || got[0].Setting != "s3.bucket.name" {
		t.Errorf("missing bucket: %+v", got)
	}
}
